package shell

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash"
	"os"
	"os/exec"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// Shell-private 执行事实生产器。公开 owner 封套负责原文持久化、完整性及
// receipt 接纳边界；runner 本身不授予 Runtime proof 或 repair authority。
const shellProjectConjunctionProtocolRef = "shell/go-test-json/project-conjunction-behavior"

type shellProjectStageSpec struct {
	ID            string
	Scope         string
	Args          []string
	JSON          bool
	RequireTests  bool
	NativeSources []runtimecontract.RuntimeValidationDiagnosticSource
}

// facts 中 argv 是实际 OS 进程的准确参数，不是 template/provider 的命令标签。
// 原 bytes 仅留在 owner-local 返回值；公开接线只能传有界事实及原始身份。
type shellProjectStageFact struct {
	ID, Scope                    string
	Argv                         []string
	StartedAt, FinishedAt        string
	ExitCode                     int
	Started, TimedOut            bool
	CleanupFailed                bool
	Stdout, Stderr               shellProjectRawFact
	Packages, Tests, PassedTests int
	TerminalComplete             bool
	KnownFailure                 bool
	FailureCode                  string
	SourceBefore, SourceAfter    string
	DiagnosticSourceRef          string                                                  `json:",omitempty"`
	DiagnosticOriginStageID      string                                                  `json:",omitempty"`
	DiagnosticIsolationRef       string                                                  `json:",omitempty"`
	DiagnosticReproduction       runtimecontract.RuntimeValidationDiagnosticReproduction `json:",omitempty"`
	FailedSourceRefs             []string                                                `json:",omitempty"`
	FailedBuildInputRefs         []string                                                `json:",omitempty"`
	BehaviorTargetRefs           []string                                                `json:",omitempty"`
	NativeExecutions             []shellNativeExecutionFact                              `json:",omitempty"`
	NativeSourceFailure          string                                                  `json:",omitempty"`
	ChangedSourcePaths           []string                                                `json:"-"`
	SkippedTests                 []string                                                `json:"-"`
}

type shellProjectRawFact struct {
	Bytes         int64
	SHA256        string
	SavedBytes    int64
	Complete      bool
	OmittedReason string
	Raw           []byte
}

type shellProjectConjunctionFact struct {
	ProtocolRef        string
	Stages             []shellProjectStageFact
	BehaviorTargetRefs []string
	Complete           bool
	FailureCode        string
	CommitmentHash     string
	NativeSources      []runtimecontract.RuntimeValidationDiagnosticSource `json:",omitempty"`
	FailedSourceInputs []runtimecontract.RuntimeValidationInputReviewFile  `json:",omitempty"`
	SourceInputFailure string                                              `json:",omitempty"`
}

// 原 bytes 不清洗、不摘要；hash 涵盖全部接收 bytes，即使存储边界已满。
// 超界只保留明确标记的前缀，绝不把它标成完整诊断或通过事实。
// Bounds cover all normal and diagnostic stages of one execution, not the
// display envelope. No raw output is put in Runtime authority or model context.
const shellProjectRawOutputMaxBytes = runtimecontract.RuntimeValidationOutputSavedMaxBytes
const shellProjectExecutionRawMaxBytes = 64 * 1024 * 1024

type shellProjectRawBudget struct {
	mu        sync.Mutex
	remaining int
}

func (b *shellProjectRawBudget) take(n int) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	n = min(n, b.remaining)
	b.remaining -= n
	return n
}

type shellProjectRawBuffer struct {
	buf    bytes.Buffer
	hash   hash.Hash
	bytes  int64
	budget *shellProjectRawBudget
}

func newShellProjectRawBuffer() *shellProjectRawBuffer {
	return &shellProjectRawBuffer{hash: sha256.New()}
}

func (b *shellProjectRawBuffer) Write(p []byte) (int, error) {
	n := len(p)
	b.bytes += int64(n)
	_, _ = b.hash.Write(p)
	if remaining := shellProjectRawOutputMaxBytes - b.buf.Len(); remaining > 0 {
		if len(p) > remaining {
			p = p[:remaining]
		}
		if b.budget != nil {
			p = p[:b.budget.take(len(p))]
		}
		_, _ = b.buf.Write(p)
	}
	return n, nil
}

func (b *shellProjectRawBuffer) fact() shellProjectRawFact {
	fact := shellProjectRawFact{Bytes: b.bytes, SHA256: hex.EncodeToString(b.hash.Sum(nil)), SavedBytes: int64(b.buf.Len()), Complete: b.bytes == int64(b.buf.Len()), Raw: append([]byte(nil), b.buf.Bytes()...)}
	if !fact.Complete {
		fact.OmittedReason = "shell_stage_raw_output_capacity_exceeded"
		if b.buf.Len() < shellProjectRawOutputMaxBytes {
			fact.OmittedReason = "shell_execution_raw_output_capacity_exceeded"
		}
	}
	return fact
}

// 与旧 parser 独立，不改变已封存旧协议的语义。完整性严格绑定 package/test
// identity：每个 package 必须 start 后 terminal，每个实际 test 必须 run 后
// terminal。无测试 package 的 skip 可结束 package，但任何 test skip 均拒绝。
func shellProjectJSONCompletion(stdout []byte, complete bool) (packages, tests, passed int, terminal, failed bool, code string) {
	type member struct {
		started bool
		ended   bool
	}
	pkgs, cases := map[string]member{}, map[string]member{}
	invalid, skipped := !complete, false
	scanner := bufio.NewScanner(bytes.NewReader(stdout))
	scanner.Buffer(make([]byte, 4096), shellProjectRawOutputMaxBytes+1)
	for scanner.Scan() {
		if len(bytes.TrimSpace(scanner.Bytes())) == 0 {
			continue
		}
		var event shellGoTestJSONEvent
		if json.Unmarshal(scanner.Bytes(), &event) != nil {
			invalid = true
			continue
		}
		if event.Action == "fail" || event.Action == "build-fail" {
			failed = true
		}
		pkg := event.Package
		if pkg == "" && (event.Action == "build-output" || event.Action == "build-fail") {
			pkg = event.ImportPath
		}
		if pkg == "" || strings.TrimSpace(pkg) != pkg || len(pkg) > 1024 || len(event.Test) > 2048 {
			invalid = true
			continue
		}
		if len(pkgs) > maxNativeCheckSourceFiles || len(cases) > maxNativeCheckWalkNodes {
			invalid = true
			continue
		}
		p := pkgs[pkg]
		if event.Test == "" {
			switch event.Action {
			case "start":
				if p.started || p.ended {
					invalid = true
				}
				p.started = true
			case "pass", "fail", "skip":
				if !p.started || p.ended {
					invalid = true
				}
				p.ended = true
			case "output":
				if !p.started || p.ended {
					invalid = true
				}
			case "build-output", "build-fail":
				// 编译失败仍是已知失败，不能被缺少 package start 覆盖。
			default:
				invalid = true
			}
			pkgs[pkg] = p
			continue
		}
		if !p.started || p.ended {
			invalid = true
		}
		key := pkg + "\x00" + event.Test
		c := cases[key]
		switch event.Action {
		case "run":
			if c.started || c.ended {
				invalid = true
			}
			c.started = true
		case "pass", "fail", "skip":
			if !c.started || c.ended {
				invalid = true
			}
			if event.Action == "pass" && c.started && !c.ended {
				passed++
			}
			c.ended = true
			skipped = skipped || event.Action == "skip"
		case "pause", "cont", "output":
			if !c.started || c.ended {
				invalid = true
			}
		default:
			invalid = true
		}
		cases[key] = c
	}
	invalid = invalid || scanner.Err() != nil || len(pkgs) > maxNativeCheckSourceFiles || len(cases) > maxNativeCheckWalkNodes
	for _, p := range pkgs {
		invalid = invalid || !p.started || !p.ended
	}
	for _, c := range cases {
		invalid = invalid || !c.started || !c.ended
		if c.started {
			tests++
		}
	}
	packages = len(pkgs)
	terminal = !invalid && packages > 0
	switch {
	case failed:
		code = "validation_project_test_failed"
	case invalid || packages == 0:
		code = "validation_project_test_transcript_incomplete"
	case skipped:
		code = "validation_project_test_skipped"
	case tests == 0 || passed == 0:
		code = "validation_project_test_empty"
	}
	return
}

func shellProjectDeliverablePackages(targetRefs []string) ([]string, bool, error) {
	selectors := make([]string, 0, 8)
	hasDeliverableTests := false
	for _, ref := range normalizeShellStrings(targetRefs) {
		if !strings.HasSuffix(ref, ".go") || strings.HasPrefix(ref, "workorch_validation/") || managedValidationSandboxPathExcluded(ref) {
			continue
		}
		dir := path.Dir(ref)
		ignoredSegment := false
		if dir != "." {
			for _, seg := range strings.Split(dir, "/") {
				if seg == "" || strings.HasPrefix(seg, ".") || strings.HasPrefix(seg, "_") || seg == "testdata" || seg == "vendor" {
					ignoredSegment = true
					break
				}
			}
		}
		if ignoredSegment {
			continue
		}
		if strings.HasSuffix(ref, "_test.go") {
			hasDeliverableTests = true
		}
		selector := "."
		if dir != "." {
			top, _, _ := strings.Cut(dir, "/")
			selector = "./" + top + "/..."
		}
		selectors = append(selectors, selector)
	}
	selectors = normalizeShellStrings(selectors)
	slices.Sort(selectors)
	selectors = slices.Compact(selectors)
	if len(selectors) > 56 {
		return nil, false, fmt.Errorf("validation deliverable selector capacity exceeded")
	}
	return selectors, hasDeliverableTests, nil
}

func shellProjectFinalStageArgs(exactArgs []string) []string {
	return shellProjectFinalStageArgsForRace(exactArgs, true)
}

func shellProjectFinalStageArgsForRace(exactArgs []string, withRace bool) []string {
	if len(exactArgs) == 0 {
		return nil
	}
	ret := slices.Clone(exactArgs)
	if withRace && ret[0] == "test" && !slices.Contains(ret[1:], "-race") {
		ret = append([]string{"test", "-race"}, ret[1:]...)
	}
	return ret
}

func shellProjectFinalStageArgsWithSources(exactArgs []string, pkg string, sources []runtimecontract.RuntimeValidationDiagnosticSource) []string {
	return shellProjectFinalStageArgsWithSourcesForRace(exactArgs, pkg, sources, true)
}

func shellProjectFinalStageArgsWithSourcesForRace(exactArgs []string, pkg string, sources []runtimecontract.RuntimeValidationDiagnosticSource, withRace bool) []string {
	ret := shellProjectFinalStageArgsForRace(exactArgs, withRace)
	if len(ret) == 0 || pkg == "" || len(sources) == 0 {
		return ret
	}
	runIdx := -1
	for i := 0; i < len(ret)-1; i++ {
		if ret[i] == "-run" {
			runIdx = i
			break
		}
	}
	if runIdx < 0 {
		return ret
	}
	existing := ret[runIdx+1]
	if !strings.HasPrefix(existing, "^(") || !strings.HasSuffix(existing, ")$") {
		return ret
	}
	var names []string
	for _, item := range strings.Split(strings.TrimSuffix(strings.TrimPrefix(existing, "^("), ")$"), "|") {
		if item != "" {
			names = append(names, item)
		}
	}
	prefix := pkg + "/"
	for _, source := range sources {
		if !strings.HasPrefix(source.InputTargetRef, prefix) {
			continue
		}
		base := path.Base(source.NativeCaseRef)
		if base != "" && base != "." && base != "/" {
			quoted := regexp.QuoteMeta(base)
			if !slices.Contains(names, quoted) {
				names = append(names, quoted)
			}
		}
	}
	slices.Sort(names)
	if len(names) > 0 {
		ret[runIdx+1] = "^(" + strings.Join(names, "|") + ")$"
	}
	return ret
}

func shellProjectFixedStages(exactArgs []string, pkg string, requireBehavior ...bool) []shellProjectStageSpec {
	behavior := true
	if len(requireBehavior) != 0 {
		behavior = requireBehavior[0]
	}
	return shellProjectFixedStagesWithStage3Race(exactArgs, pkg, behavior, true)
}

func shellProjectFixedStagesWithStage3Race(exactArgs []string, pkg string, requireBehavior, stage3Race bool) []shellProjectStageSpec {
	return []shellProjectStageSpec{
		{ID: "project-build", Scope: "root-module:./...", Args: []string{"build", "./..."}},
		{ID: "project-test", Scope: "root-module:deliverables", Args: []string{"test", "-json", "-count=1", "./..."}, JSON: true},
		{ID: "project-race", Scope: "root-module:deliverables", Args: []string{"test", "-race", "-json", "-count=1", "./..."}, JSON: true},
		{ID: shellProjectFinalStageID(requireBehavior), Scope: "reviewed-package:" + pkg, Args: shellProjectFinalStageArgsForRace(exactArgs, stage3Race), JSON: true, RequireTests: true},
	}
}

func shellProjectExecutionStages(exactArgs []string, pkg string, targetRefs []string, requireBehavior bool) ([]shellProjectStageSpec, error) {
	return shellProjectExecutionStagesWithStage3Race(exactArgs, pkg, targetRefs, requireBehavior, true)
}

func shellProjectExecutionStagesWithStage3Race(exactArgs []string, pkg string, targetRefs []string, requireBehavior, stage3Race bool) ([]shellProjectStageSpec, error) {
	selectors, hasDeliverableTests, err := shellProjectDeliverablePackages(targetRefs)
	if err != nil {
		return nil, err
	}
	projectArgs := selectors
	requireProjectTests := hasDeliverableTests
	if len(projectArgs) == 0 {
		// Pure non-Go deliverable (e.g., artifact docs) still verifies the module.
		projectArgs = []string{"./..."}
		requireProjectTests = true
	}
	testArgs := append([]string{"test", "-json", "-count=1"}, projectArgs...)
	raceArgs := append([]string{"test", "-race", "-json", "-count=1"}, projectArgs...)
	return []shellProjectStageSpec{
		{ID: "project-build", Scope: "root-module:./...", Args: []string{"build", "./..."}},
		{ID: "project-test", Scope: "root-module:deliverables", Args: testArgs, JSON: true, RequireTests: requireProjectTests},
		{ID: "project-race", Scope: "root-module:deliverables", Args: raceArgs, JSON: true, RequireTests: requireProjectTests},
		{ID: shellProjectFinalStageID(requireBehavior), Scope: "reviewed-package:" + pkg, Args: shellProjectFinalStageArgsForRace(exactArgs, stage3Race), JSON: true, RequireTests: true},
	}, nil
}

// caller 只能供应同一 operation 的 deadline，禁止无 deadline 或超过 owner 最大期限。
// 原封套仍校验精确 request 期限，每次启动一个 owner process group；正常退出也清理后代。
func runShellProjectStage(ctx context.Context, directory string, env []string, spec shellProjectStageSpec) (shellProjectStageFact, error) {
	return runShellProjectStageWithBudget(ctx, directory, env, spec, &shellProjectRawBudget{remaining: shellProjectExecutionRawMaxBytes})
}

func runShellProjectStageWithBudget(ctx context.Context, directory string, env []string, spec shellProjectStageSpec, budget *shellProjectRawBudget) (shellProjectStageFact, error) {
	fact := shellProjectStageFact{ID: spec.ID, Scope: spec.Scope, Argv: append([]string{"go"}, spec.Args...), ExitCode: -1,
		Stdout: newShellProjectRawBuffer().fact(), Stderr: newShellProjectRawBuffer().fact()}
	deadline, ok := ctx.Deadline()
	if !ok || time.Until(deadline) > MaxCommandTimeout {
		fact.FailureCode = "validation_project_deadline_invalid"
		return fact, fmt.Errorf("复合验证要求不超过 owner 最大期限的单一 deadline")
	}
	if err := ctx.Err(); err != nil {
		fact.TimedOut = err == context.DeadlineExceeded
		fact.FailureCode = "validation_project_context_expired"
		return fact, err
	}
	before, beforeMembers, sourceErr := shellProjectSourceSnapshot(directory)
	if sourceErr != nil {
		fact.FailureCode = "validation_project_source_unavailable"
		return fact, sourceErr
	}
	fact.SourceBefore = before
	stdout, stderr := newShellProjectRawBuffer(), newShellProjectRawBuffer()
	stdout.budget, stderr.budget = budget, budget
	channel, stageEnv, channelErr := startShellNativeChannel(ctx, directory, env, spec, budget)
	if channelErr != nil {
		fact.FailureCode = "validation_native_source_channel_unavailable"
		return fact, channelErr
	}
	cmd := exec.CommandContext(ctx, "go", spec.Args...)
	cmd.Dir, cmd.Env = directory, stageEnv
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return os.ErrProcessDone
		}
		return terminateShellProcessGroup(cmd.Process.Pid)
	}
	cmd.WaitDelay = 2 * time.Second
	cmd.Stdout, cmd.Stderr = stdout, stderr
	fact.StartedAt = time.Now().UTC().Format(time.RFC3339Nano)
	err := cmd.Start()
	if err == nil {
		fact.Started = true
		if channel != nil {
			channel.start(cmd.Process.Pid)
		}
		err = cmd.Wait()
	}
	fact.NativeExecutions, fact.NativeSourceFailure = channel.finish()
	if cmd.Process != nil {
		cleanupErr := terminateShellProcessGroup(cmd.Process.Pid)
		fact.CleanupFailed = cleanupErr != nil
		if err == nil {
			err = cleanupErr
		}
	}
	fact.FinishedAt = time.Now().UTC().Format(time.RFC3339Nano)
	if cmd.ProcessState != nil {
		fact.ExitCode = cmd.ProcessState.ExitCode()
	}
	fact.Stdout, fact.Stderr = stdout.fact(), stderr.fact()
	var afterMembers map[string]string
	fact.SourceAfter, afterMembers, sourceErr = shellProjectSourceSnapshot(directory)
	fact.TimedOut = ctx.Err() == context.DeadlineExceeded
	fact.KnownFailure = fact.Started && fact.ExitCode != 0
	if spec.JSON {
		var jsonFailed bool
		fact.Packages, fact.Tests, fact.PassedTests, fact.TerminalComplete, jsonFailed, fact.FailureCode = shellProjectJSONCompletion(fact.Stdout.Raw, fact.Stdout.Complete)
		if !spec.RequireTests && fact.FailureCode == "validation_project_test_empty" && fact.Tests == 0 && fact.PassedTests == 0 {
			fact.FailureCode = ""
		}
		if fact.Stdout.Complete {
			fact.SkippedTests = shellProjectJSONSkippedTests(fact.Stdout.Raw, 16)
		}
		fact.KnownFailure = fact.KnownFailure || jsonFailed
	} else {
		fact.TerminalComplete = fact.Started && cmd.ProcessState != nil
	}
	if sourceErr == nil && fact.SourceBefore != "" && fact.SourceBefore != fact.SourceAfter {
		fact.ChangedSourcePaths = shellProjectChangedSourcePaths(beforeMembers, afterMembers, 16)
	}
	switch {
	case fact.TimedOut:
		fact.FailureCode = "validation_project_timeout"
	case fact.KnownFailure:
		fact.FailureCode = "validation_project_stage_failed"
	case !fact.Started:
		fact.FailureCode = "validation_project_process_unavailable"
	case fact.CleanupFailed:
		fact.FailureCode = "validation_project_cleanup_failed"
	case fact.NativeSourceFailure != "":
		fact.FailureCode = fact.NativeSourceFailure
	case !fact.Stdout.Complete || !fact.Stderr.Complete:
		fact.FailureCode = "validation_project_output_incomplete"
	case sourceErr != nil || fact.SourceBefore != fact.SourceAfter:
		fact.FailureCode = "validation_project_source_changed"
	}
	if err == nil && fact.FailureCode != "" {
		err = fmt.Errorf("复合验证阶段 %s 拒绝：%s", fact.ID, fact.FailureCode)
	}
	return fact, err
}

// commit 仅对固定四阶段全部真实成功签署合取，包含实际 argv/scope、原 bytes
// 身份和 source pre/post。没有 stage 字符串/marker 的替代通过路径。
// 此私有事实不提供 dispatch/replay 权威；恢复必须使用原 Runtime aggregate/receipt。
func sealShellProjectConjunction(stages []shellProjectStageFact, expected []shellProjectStageSpec, behavior []string) shellProjectConjunctionFact {
	return sealShellProjectConjunctionWithProtocol(shellProjectConjunctionProtocolRef, stages, expected, behavior)
}

func sealShellProjectConjunctionWithProtocol(protocol string, stages []shellProjectStageFact, expected []shellProjectStageSpec, behavior []string) shellProjectConjunctionFact {
	if !shellProjectObservationProtocol(protocol) {
		protocol = shellProjectConjunctionProtocolRef
	}
	requireBehavior := shellProjectRequiresBehavior(protocol)
	fact := shellProjectConjunctionFact{ProtocolRef: protocol, Stages: stages, BehaviorTargetRefs: canonicalShellBehaviorTargets(behavior)}
	expectedStageIDs := []string{"project-build", "project-test", "project-race", shellProjectFinalStageID(requireBehavior)}
	if len(stages) != 4 || len(expected) != 4 || (requireBehavior && len(fact.BehaviorTargetRefs) == 0) {
		fact.FailureCode = "validation_project_conjunction_incomplete"
	} else {
		for index, stage := range stages {
			if stage.ID != expectedStageIDs[index] || stage.ID != expected[index].ID || stage.Scope != expected[index].Scope || strings.Join(stage.Argv, "\x00") != strings.Join(append([]string{"go"}, expected[index].Args...), "\x00") || !shellProjectRawFactValid(stage.Stdout) || !shellProjectRawFactValid(stage.Stderr) || (index > 0 && stage.SourceBefore != stages[index-1].SourceAfter) || !stage.Started || stage.ExitCode != 0 || stage.KnownFailure || stage.TimedOut || stage.CleanupFailed || !stage.Stdout.Complete || !stage.Stderr.Complete || !stage.TerminalComplete || stage.FailureCode != "" || stage.SourceBefore == "" || stage.SourceBefore != stage.SourceAfter || stage.PassedTests != stage.Tests || (expected[index].RequireTests && (stage.Tests == 0 || stage.PassedTests == 0)) {
				fact.FailureCode = "validation_project_conjunction_incomplete"
				break
			}
		}
	}
	fact.Complete = fact.FailureCode == ""
	// Raw 不进入可公开 commitment，身份 bytes/hash 与 completeness 全部保留。
	fact.CommitmentHash = shellProjectConjunctionCommitmentHash(fact)
	return fact
}

func shellProjectConjunctionCommitmentHash(fact shellProjectConjunctionFact) string {
	preimage := fact
	preimage.CommitmentHash = ""
	preimage.Stages = append([]shellProjectStageFact(nil), fact.Stages...)
	for index := range preimage.Stages {
		preimage.Stages[index].Stdout.Raw = nil
		preimage.Stages[index].Stderr.Raw = nil
		preimage.Stages[index].NativeExecutions = append([]shellNativeExecutionFact(nil), preimage.Stages[index].NativeExecutions...)
		for child := range preimage.Stages[index].NativeExecutions {
			preimage.Stages[index].NativeExecutions[child].Stdout.Raw = nil
			preimage.Stages[index].NativeExecutions[child].Stderr.Raw = nil
		}
	}
	body, _ := json.Marshal(preimage)
	digest := sha256.Sum256(body)
	return hex.EncodeToString(digest[:])
}

func shellProjectRawFactValid(fact shellProjectRawFact) bool {
	if !fact.Complete || fact.Bytes != int64(len(fact.Raw)) || fact.SavedBytes != fact.Bytes || fact.OmittedReason != "" {
		return false
	}
	digest := sha256.Sum256(fact.Raw)
	return fact.SHA256 == hex.EncodeToString(digest[:])
}

// 完整副本的 member/content 身份包含旧输入、相邻 harness、fixtures 及
// 非 Go source，避免只核对当前 CWI 或漏掉 go.work.sum。沿用现 owner 上界，
// 不读其它 owner、不跳过现副本中参与执行的普通文件。
func shellProjectSourceSetHash(directory string) (string, error) {
	hashValue, _, err := shellProjectSourceSnapshot(directory)
	return hashValue, err
}

func shellProjectSourceSnapshot(directory string) (string, map[string]string, error) {
	members, err := shellWorkspaceFileRevisions(directory, true)
	if err != nil {
		return "", nil, err
	}
	refs := make([]string, 0, len(members))
	for ref := range members {
		refs = append(refs, ref)
	}
	sort.Strings(refs)
	h := sha256.New()
	_, _ = h.Write([]byte("shell-project-source-set/v1\x00"))
	for _, ref := range refs {
		_, _ = fmt.Fprintf(h, "%d:%s%d:%s", len(ref), ref, len(members[ref]), members[ref])
	}
	return hex.EncodeToString(h.Sum(nil)), members, nil
}

func shellProjectChangedSourcePaths(before, after map[string]string, limit int) []string {
	seen := make(map[string]struct{}, len(before)+len(after))
	paths := make([]string, 0, len(before)+len(after))
	for k := range before {
		if _, ok := seen[k]; !ok {
			seen[k] = struct{}{}
			paths = append(paths, k)
		}
	}
	for k := range after {
		if _, ok := seen[k]; !ok {
			seen[k] = struct{}{}
			paths = append(paths, k)
		}
	}
	sort.Strings(paths)
	changed := make([]string, 0, min(len(paths), max(limit, 1)))
	for _, ref := range paths {
		bVal, bOK := before[ref]
		aVal, aOK := after[ref]
		var entry string
		switch {
		case !bOK && aOK:
			entry = "added:" + ref
		case bOK && !aOK:
			entry = "removed:" + ref
		case bVal != aVal:
			entry = "modified:" + ref
		default:
			continue
		}
		changed = append(changed, entry)
		if limit > 0 && len(changed) >= limit {
			break
		}
	}
	return changed
}

func shellProjectJSONSkippedTests(stdout []byte, limit int) []string {
	seen := map[string]struct{}{}
	var skipped []string
	scanner := bufio.NewScanner(bytes.NewReader(stdout))
	scanner.Buffer(make([]byte, 4096), shellProjectRawOutputMaxBytes+1)
	for scanner.Scan() {
		if len(bytes.TrimSpace(scanner.Bytes())) == 0 {
			continue
		}
		var event shellGoTestJSONEvent
		if json.Unmarshal(scanner.Bytes(), &event) != nil || event.Test == "" || event.Action != "skip" {
			continue
		}
		ref := strings.TrimSpace(event.Package + "/" + event.Test)
		if _, ok := seen[ref]; ok {
			continue
		}
		seen[ref] = struct{}{}
		skipped = append(skipped, ref)
	}
	sort.Strings(skipped)
	if limit > 0 && len(skipped) > limit {
		skipped = skipped[:limit]
	}
	return skipped
}
