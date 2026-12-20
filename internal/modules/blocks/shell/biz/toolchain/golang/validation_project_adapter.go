package golang

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain"
	"regexp"
	"strings"

	modulecommon "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

const shellProjectInputContentContractRef = "shell/go-test-input/project-conjunction/v1"
const shellProjectReviewScopeContractRef = "shell/go-test-input/project-conjunction-review/v1"
const shellProjectInputContentRequirements = "按 targetRef 创建一个 Go 测试文件，逐一声明所有 nativeCheckRef，签名为 func(t *testing.T)，每项原判据和来源义务的可执行行为部分均须通过真实 testing.T 独立断言。当前证明合同允许将必要的语义责任映射到definition_assessment；必要性/最小性等独立语义评估交definition_assessment消费owner变更事实，不要求native test重建owner回执或自证最小性；原义务及普通验证均不删除，receipt由原lineage消费者核对。全部检查属于同一个不可变 requirement package；不能省略、别名化或替代成员。允许同包命名 helper、type、const 和纯数据 var；禁止 init、TestMain、未声明 native Test、全局 initializer 调用/闭包、嵌套 module、cgo、导入其他 validation package 或使用 runtime.Caller/CallersFrames。优先编写纯进程内 Go 包测试（除非原判据 C1 明确要求子进程/CLI/根文件验证，否则避免 os.Getwd()、os/exec、syscall 与读取根非 Go 文档）。测试在测试包目录 cwd 下以 GOFLAGS=-trimpath、GOWORK=off 运行：当原判据 C1 要求子进程或根文件时用 os.Getwd() 向上定位 go.mod，构建/临时产物只写入 t.TempDir()（禁止运行 make build、未传 -o 到 t.TempDir() 的 go build 或在隔离工作区副本创建/修改文件；禁止调用 t.Skip）。沙箱已排除 .git（构建交付 binary 请显式使用 -buildvcs=false；版本快照由 Git owner 核对）。全部 helper/fixture 必须留在当前 package（限 16 files/64 KiB，含根 module/workspace 定义）。当原 Goal/DoD 明确要求验证构建/测试/race/vet 时，允许在终阶段内按需执行面向项目交付包的嵌套 go build/test/vet（必须排除 workorch_validation/ 以防自递归）；但实际交付行为证明仍须同进程调用 workspace delivery，或实际运行继承 owner GOFLAGS/GOCOVERDIR 的新 Go-built executable（纯 go build 或嵌套 go test 本身不向 owner GOCOVERDIR 产出交付覆盖）；依赖缺失、skip、源码标记和替身不授 proof。Shell 按同一 deadline（1000–600000ms 或默认）依次执行根 module go build ./...、项目交付包（排除 workorch_validation/）go test/go test -race，最后以 -race 单独执行当前 CWI 包并观察交付行为。任一阶段失败、交付测试声明却零测试、skip、unfinished、漂移或 cleanup/timeout 均不通过；创建/readiness/评审零信用；scratch 非 OS 安全沙箱。"
const shellProjectReviewScopeRequirements = "供应完整当前 requirement package，含全部 original/supplemental 检查、helper/fixture 与根 module/workspace 定义（限 16 files/64 KiB，不截断）。当前评审不替相邻包补造评审。Shell 以 GOFLAGS=-trimpath、GOWORK=off 在测试包 cwd 执行，沙箱排除 .git（构建应传 -buildvcs=false）。前三阶段仅执行项目交付包（排除 workorch_validation/；跨 CWI 回归由 SM-2 独立重开）；最后阶段以 -race 独立执行当前 CWI 检查并观察真实 delivery 行为。行为测试优先纯进程内 Go 包检查（避免非必需的 os.Getwd()/os/exec/syscall）；仅当 C1 要求子进程或根文件时用 os.Getwd() 定位 go.mod（禁 runtime.Caller/CallersFrames），临时与构建产物只写 t.TempDir()（若输入调用 make build、未指定 -o 到 t.TempDir() 的 go build 或写入隔离工作区副本、或调用 t.Skip，必拒为 conflict）。当原 Goal/DoD 要求验证构建/测试/race/vet 时，最后阶段允许面向交付包的嵌套命令（排除 workorch_validation/ 以防自递归）；同时仍须同进程调用交付包或运行继承 owner GOFLAGS/GOCOVERDIR 的新二进制产出行为证明（纯 go build 或嵌套 go test 不产出 owner GOCOVERDIR 覆盖）；编辑目标不限制观察方式。任何原 Goal/DoD 仍 mandatory：当 RequireBehavior=false 且绑定 post_terminal_delivery 消费方时，输入仅验证当前阶段可执行前置条件（如可构建性或交付物结构），不得反过来在普通阶段要求或伪造 post_terminal_delivery 未来产物（如未生成的 commit SHA、最终 Result 报告、写入 README 的全量 DoD 证据索引）当前已存在，否则属阶段假设冲突；缺失交付或真实行为失败不属输入不一致；缺断言、环境假设冲突或占位失败仍拒。"

var shellProjectNativeIdentity = regexp.MustCompile(`^TestWorkOrchCWI_([A-F0-9]{64})_Check_[A-Z0-9_]+_ProjectInput$`)

const shellProjectFailureDiagnosticProtocolRef = "shell/go-test-json/project-failure-diagnostic-behavior"
const shellProjectMultiFailureDiagnosticProtocolRef = "shell/go-test-json/project-multi-failure-behavior"
const shellProjectMultiFailureArtifactProtocolRef = "shell/go-test-json/project-multi-failure-artifact"
const shellProjectMultiFailureArtifactContentContractRef = "shell/go-test-input/project-multi-failure-artifact/v1"

func shellProjectAdapter(adapter string) bool {
	return adapter == modulecommon.ValidationRecipeAdapterProjectConjunction ||
		adapter == modulecommon.ValidationRecipeAdapterProjectFailureDiagnostic ||
		adapter == modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic ||
		adapter == modulecommon.ValidationRecipeAdapterProjectMultiFailureArtifact
}

func shellProjectObservationProtocol(protocol string) bool {
	return protocol == shellProjectConjunctionProtocolRef ||
		protocol == shellProjectFailureDiagnosticProtocolRef ||
		protocol == shellProjectMultiFailureDiagnosticProtocolRef ||
		protocol == shellProjectMultiFailureArtifactProtocolRef
}

func shellProjectMultiFailureProtocol(protocol string) bool {
	return protocol == shellProjectMultiFailureDiagnosticProtocolRef || protocol == shellProjectMultiFailureArtifactProtocolRef
}

func shellProjectRequiresBehavior(protocol string) bool {
	return shellProjectObservationProtocol(protocol) && protocol != shellProjectMultiFailureArtifactProtocolRef
}

func shellProjectFinalStageID(requireBehavior bool) string {
	if requireBehavior {
		return "reviewed-cwi-behavior"
	}
	return "reviewed-cwi-execution"
}

func shellProjectAdapterProtocol(adapter string) string {
	switch adapter {
	case modulecommon.ValidationRecipeAdapterProjectMultiFailureArtifact:
		return shellProjectMultiFailureArtifactProtocolRef
	case modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic:
		return shellProjectMultiFailureDiagnosticProtocolRef
	case modulecommon.ValidationRecipeAdapterProjectFailureDiagnostic:
		return shellProjectFailureDiagnosticProtocolRef
	default:
		return shellProjectConjunctionProtocolRef
	}
}

func shellProjectNativePackage(native string) string {
	match := shellProjectNativeIdentity.FindStringSubmatch(strings.TrimSuffix(native, "_Behavior"))
	if len(match) != 2 {
		return ""
	}
	return "workorch_validation/project/" + strings.ToLower(match[1])
}

func shellProjectRequirementIdentity(requirement runtimecontract.RuntimeValidationProofRequirement) string {
	body, _ := json.Marshal(requirement.Normalized())
	digest := sha256.Sum256(append([]byte("shell-project-conjunction-requirement/v1\x00"), body...))
	return hex.EncodeToString(digest[:])
}

func shellProjectExecutionStageIdentities(pkg string, requireBehavior ...bool) []runtimecontract.RuntimeValidationExecutionStageIdentity {
	behavior := true
	if len(requireBehavior) != 0 {
		behavior = requireBehavior[0]
	}
	specs := shellProjectFixedStages(nil, pkg, behavior)
	ret := make([]runtimecontract.RuntimeValidationExecutionStageIdentity, 0, len(specs))
	for index, spec := range specs {
		ret = append(ret, runtimecontract.RuntimeValidationExecutionStageIdentity{ID: spec.ID, Scope: spec.Scope, RequireTests: index == 3, RequireBehavior: index == 3 && behavior})
	}
	return ret
}

func shellProjectExecutionStageIdentitiesForProtocol(pkg, protocol string) []runtimecontract.RuntimeValidationExecutionStageIdentity {
	return shellProjectExecutionStageIdentities(pkg, shellProjectRequiresBehavior(protocol))
}

func shellProjectRecipeDeclared(recipe runtimecontract.RuntimeValidationRecipe) bool {
	return shellProjectAdapter(recipe.AdapterRef) &&
		recipe.InputReviewProtocolRef == runtimecontract.RuntimeValidationInputReviewProtocol &&
		(recipe.Command == "" && len(recipe.Args) == 0 || recipe.Command == "go" && strings.Join(recipe.Args, "\x00") == "test\x00-v\x00./...") &&
		(recipe.TimeoutMillis == 0 || recipe.TimeoutMillis >= 1000 && recipe.TimeoutMillis <= toolchain.MaxCommandTimeout.Milliseconds())
}

// 只消费 sealed recipe 与 proof mapping，禁止依照当前默认值升级旧执行。
func shellProjectRequestSelected(request toolchain.CommandRequest) (bool, error) {
	recipe, found := runtimecontract.RuntimeValidationRecipeForID(request.ValidationRecipes, request.ValidationRecipeID)
	selected := found && shellProjectAdapter(recipe.AdapterRef)
	projectChecks := false
	for _, check := range request.ValidationCheckAttestations {
		projectChecks = projectChecks || shellProjectObservationProtocol(check.ObservationProtocolRef)
	}
	if !selected && !projectChecks {
		return false, nil
	}
	if !selected || !shellProjectRecipeDeclared(recipe) || len(request.ValidationCheckAttestations) == 0 {
		return false, fmt.Errorf("project conjunction requires exact sealed recipe and complete proof mappings")
	}
	pkg, err := shellIsolatedValidationPackage(request.ValidationCheckAttestations)
	if err != nil || pkg == "" {
		return false, fmt.Errorf("project conjunction requires one exact reviewed requirement package")
	}
	expectedProtocol := shellProjectAdapterProtocol(recipe.AdapterRef)
	requireBehavior := shellProjectRequiresBehavior(expectedProtocol)
	hash := runtimecontract.StableRuntimeValidationExecutionStagesHash(shellProjectExecutionStageIdentities(pkg, requireBehavior))
	for _, check := range request.ValidationCheckAttestations {
		if check.ObservationProtocolRef != expectedProtocol || check.ExecutionStagesHash != hash {
			return false, fmt.Errorf("project conjunction execution stages do not match sealed mappings")
		}
		if !requireBehavior && check.SupplementalNativeCheckRef != "" {
			return false, fmt.Errorf("exact artifact validation does not accept behavior supplements")
		}
	}
	return true, nil
}

func shellProjectContentContractRef(adapter string) string {
	if adapter == modulecommon.ValidationRecipeAdapterProjectMultiFailureArtifact {
		return shellProjectMultiFailureArtifactContentContractRef
	}
	return shellProjectInputContentContractRef
}

func shellProjectContentRequirements(adapter string) string {
	switch adapter {
	case modulecommon.ValidationRecipeAdapterProjectMultiFailureArtifact:
		return shellProjectMultiFailureArtifactInputContentRequirements
	case modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic:
		return shellProjectMultiFailureInputContentRequirements
	default:
		return shellProjectInputContentRequirements
	}
}

// Use the exact declaration at the new preparation boundary. A zero deadline
// means owner default, never the largest allowed value or a per-stage grant.
func shellValidationDeclaredDeadlineRequirement(timeoutMillis int64) string {
	if timeoutMillis == 0 {
		return " 本 recipe 未显式声明 timeoutMillis（0）；执行使用 owner 默认及更早的父 deadline，不能把允许的最大值当作可用期限。"
	}
	return fmt.Sprintf(" 本 recipe 声明的总 operation timeoutMillis=%d；准备、全部必需阶段、原文保存及 cleanup 共享此期限，更早父 deadline 优先；不得按阶段重置、跳过原义务或缩短必需观测。", timeoutMillis)
}

// Shared generation/review declaration. Exact check/source membership and proof
// consumers still come from the existing typed binding; this is not a second
// topology, scheduler or authority.
const shellProjectProofTopologyRequirements = " Map each current native check to all applicable original obligations, necessary observations and existing proof consumers. Deliverable build/test/race (excluding workorch_validation/), independent -race CWI validation, assessment and terminal receipt consumers remain mandatory and distinct. Do not repeat the whole suite per check unless an original obligation requires it. Shared helpers keep each check's assertions and behavior; shared results cannot impersonate independent executions. Consume formal results only within scope; new failures require affected-owner review. Prep, execution, diagnostics, raw publication and cleanup share one deadline. Report infeasibility; never weaken criteria or fabricate receipts."

const shellProjectMultiFailureInputContentRequirements = "Create/maintain targetRef in this package; declare every nativeCheckRef once as func(t *testing.T) asserting its criterion/obligations via testing.T. Prefer minimal pure in-process Go package tests (avoid os/exec, os.Getwd(), or unrelated aggregator/entrypoint packages unless C1 requires CLI/binary/process execution). definition_assessment checks necessity/minimality from owner facts. Added tests require independent review/execution all-of. Local helpers/methods, types/consts, pure vars allowed; no init, TestMain, global calls/closures, nested modules, cgo, other validation imports, runtime.Caller/CallersFrames, t.Skip, or env/instrumentation overrides. Shell injects GOFLAGS=-trimpath + coverage, GOWORK=off, GOCOVERDIR in package cwd (.git excluded; use -buildvcs=false for go build): inherit os.Environ() cleanly; when C1 requires subprocesses/root files, find go.mod via os.Getwd() and write temp/build outputs only to t.TempDir() (never run make build or bare go build writing into workspace root). Stage 1/2 run deliverables only (no workorch_validation/); Stage 3 runs this package with -race (nested go build/test/race/vet allowed only when C1 requires them, deliverables only). Exercise delivery in-process or via freshly go-built binaries inheriting GOFLAGS/GOCOVERDIR (never overwrite GOFLAGS or pass bare -cover causing mode: set; go-build-only/nested go test emits no observation). Skips/markers/substitutes grant no proof. Review full package/shared docs/root defs (64 files/256 KiB, 64 sources, report 64 KiB); readiness/review/effect grant no credit." + shellProjectProofTopologyRequirements + shellNativeSourceExecutionRequirements

const shellProjectMultiFailureArtifactInputContentRequirements = "Create/maintain targetRef in this requirement package; declare every nativeCheckRef once as func(t *testing.T), asserting its criterion and obligations via real testing.T against actual workspace artifacts (docs, plans, configs), static/lint checks, or owner facts. Project-wide lint/format/static checks MUST exclude workorch_validation/ and inspect only deliverables; format Go validation inputs with gofmt. Use read-only gofmt -l to report unformatted deliverable paths and bounded path.go:line: message locations on deliverable lint/format failures; NEVER dump unbounded multi-file gofmt -d full-file diffs or raw command output into one assertion (keep each native assertion <= 16 KiB, aggregate <= 128 KiB, max 64 details). definition_assessment consumes owner facts for necessity/minimality, VCS commits, and terminal summary duties. When post_terminal_delivery consumers are declared (commit snapshots, final Result summary, full DoD evidence index), verify current-stage preconditions only (e.g. buildability or deliverable layout): NEVER require uncreated post_terminal_delivery facts to exist now and NEVER instruct or mutate README.md/docs to fabricate a future DoD evidence index or commit citation. Do NOT read private Runtime storage, fabricate receipts, or inject unrelated Go calls solely for coverage. Added Tests need independent review/execution all-of, never replacements. Local helpers/methods, types/consts and data-only vars allowed; no init, TestMain, global calls/closures, nested modules, cgo, other validation imports, runtime.Caller/CallersFrames, t.Skip, or env/instrumentation overrides. Run with GOFLAGS=-trimpath, GOWORK=off in package cwd (locate go.mod via os.Getwd(), write temp/build outputs only to t.TempDir(); never run make build or bare go build mutating workspace root). Sandbox excludes .git (use -buildvcs=false for go build; Git owner verifies VCS). Stage 1/2 run deliverable packages only (excluding workorch_validation/); Stage 3 (reviewed-cwi-execution) runs exact CWI checks once with -race (ProofClass executed, RequireBehavior false), allowing deliverable-scoped nested go build/test/vet (excluding workorch_validation/) when C1 requires them without needing Go delivery coverage. Prep/execution/raw/cleanup share one deadline (1000-600000ms or default); 64 files/256 KiB, 64 sources, report 64 KiB; preserve Goal/DoD/checks." + shellNativeSourceExecutionRequirements

func shellProjectAdapterForObservation(protocol string) string {
	switch protocol {
	case shellProjectMultiFailureArtifactProtocolRef:
		return modulecommon.ValidationRecipeAdapterProjectMultiFailureArtifact
	case shellProjectMultiFailureDiagnosticProtocolRef:
		return modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic
	case shellProjectFailureDiagnosticProtocolRef:
		return modulecommon.ValidationRecipeAdapterProjectFailureDiagnostic
	default:
		return modulecommon.ValidationRecipeAdapterProjectConjunction
	}
}

// This method is supplied at the same owner-authored generation/review boundary
// as the proof topology. The input still owns its actual criterion assertions.
const shellNativeSourceExecutionRequirements = ` Direct Go tests and exec.Command checks launching deliverables (not re-entering test binary) need NO WORKORCH_NATIVE_SOURCE_RUNNER. Use owner channel ONLY at top-level Test* (never os.Executable, shared test.v/JSON, or inside t.Run subtests): helper calls t.Helper(); if os.Getenv("WORKORCH_NATIVE_SOURCE_CHILD")==t.Name() run assertions and return; else t.Parallel(), require nonempty os.Getenv("WORKORCH_NATIVE_SOURCE_RUNNER"), exec.Command(runner,t.Name()).Run() (no '/') with inherited env, fail testing.T on error. Shell runs exact check with separate raw stdout/stderr; return exit only, never override env, call runner in child/t.Run, print child raw, or skip. Criteria, deadline, cleanup, assessment mandatory; provenance grants no credit.`
