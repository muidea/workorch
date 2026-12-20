package contextregistryports

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/contextregistrycore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/workspaceports"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/fileobservation"
	"github.com/muidea/workorch/internal/pkg/skillhubpreparation"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
)

// source: skillhub_catalog.go

type SkillHubGlobalLister func(context.Context) ([]workorchdefinitioncontract.Skill, error)
type SkillHubWorkspaceLister func(context.Context, string, string) ([]workorchdefinitioncontract.Skill, error)

type skillHubCatalog struct {
	hub           magicevent.Hub
	globalLister  SkillHubGlobalLister
	workspaceList SkillHubWorkspaceLister
}

func NewSkillHubCatalog(hub magicevent.Hub, globalLister SkillHubGlobalLister, workspaceLister SkillHubWorkspaceLister) contextregistrycore.SkillHubSkillCatalog {
	return skillHubCatalog{
		hub:           hub,
		globalLister:  globalLister,
		workspaceList: workspaceLister,
	}
}

func (catalog skillHubCatalog) ListGlobalSkills(ctx context.Context) ([]workorchdefinitioncontract.Skill, error) {
	if catalog.globalLister == nil {
		return nil, nil
	}
	return catalog.globalLister(ctx)
}

func (catalog skillHubCatalog) ListWorkspaceSkills(ctx context.Context, workspaceID string) ([]workorchdefinitioncontract.Skill, error) {
	if catalog.hub == nil {
		return nil, common.ErrInvalidArgument
	}
	if catalog.workspaceList == nil {
		return nil, nil
	}
	workspace, err := workspaceports.ReadWorkspaceRecord(ctx, catalog.hub, common.WorkspaceID(strings.TrimSpace(workspaceID)))
	if err != nil {
		return nil, err
	}
	return catalog.workspaceList(ctx, string(workspace.ID), workspace.DeliverableDirectory)
}

// source: skillhub_preparation_catalog.go

// SkillHubPreparationCatalog keeps the whole observation, even on a metadata
// failure. It is not a readiness receipt or proof of daemon/local agreement.
type SkillHubPreparationCatalog struct {
	Observation    SkillHubPreparationInstructions
	Metadata       []skillhubpreparation.SkillHubPreparationMetadata
	Skills         []workorchdefinitioncontract.Skill
	FailureCode    string
	FailureSkillID string
}

// This explicit operation obtains its own inventory and installed bytes; it
// never accepts a caller-supplied "verified" inventory or retries status.
func ObserveSkillHubPreparationCatalog(ctx context.Context, runner SkillHubPreparationRunner, workspaceID common.WorkspaceID, directory string, global bool) (SkillHubPreparationCatalog, error) {
	value := SkillHubPreparationCatalog{}
	var err error
	value.Observation, err = ObserveSkillHubPreparationInstructions(ctx, runner, workspaceID, directory, global)
	if err != nil {
		value.FailureCode = "installed_observation_failed"
		return value, err
	}
	index := 0
	scope, materialWorkspace := contextregistrycore.SkillScopeWorkspace, string(workspaceID)
	if global {
		scope, materialWorkspace = contextregistrycore.SkillScopeGlobal, ""
	}
	for _, item := range value.Observation.Inventory.Status.Items {
		if global && item.Agent != "codex" {
			continue
		}
		if err := ctx.Err(); err != nil {
			value.FailureCode = "cancelled"
			return value, err
		}
		if index >= len(value.Observation.Instructions) || value.Observation.Instructions[index].SkillID != item.SkillID {
			value.FailureCode = "instruction_mapping_conflict"
			return value, common.ErrConflict
		}
		instruction := value.Observation.Instructions[index]
		metadata, err := skillhubpreparation.ParsePreparationSkillHubMetadata(instruction.Raw)
		if err != nil {
			value.FailureCode, value.FailureSkillID = "invalid_metadata", item.SkillID
			return value, err
		}
		value.Metadata = append(value.Metadata, metadata)
		value.Skills = append(value.Skills, contextregistrycore.MapPreparationSkillHubItem(item, scope, materialWorkspace, value.Observation.Inventory.Status, instruction.Raw, metadata))
		index++
	}
	if index != len(value.Observation.Instructions) {
		value.FailureCode = "instruction_mapping_conflict"
		return value, common.ErrConflict
	}
	return value, nil
}

// source: skillhub_registration.go

func SkillHubRegistrationHome() (string, error) {
	home := os.Getenv("SKILL_HUB_HOME")
	if home == "" {
		user, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		home = filepath.Join(user, ".skill-hub")
	}
	if !filepath.IsAbs(home) || filepath.Clean(home) != home {
		return "", common.ErrConflict
	}
	return home, nil
}

// Registration is only called after the Workspace owner's reservation CAS.
// Recovery queries the original receipt, never repeats registration. The exact
// home is pinned in the child environment and checked against current scope.
func ObserveSkillHubRegistration(ctx context.Context, p skillhubpreparation.RegistrationPlan, query bool) skillhubpreparation.RegistrationObservation {
	o := skillhubpreparation.RegistrationObservation{StartedAt: time.Now().UTC()}
	var commandErr error
	deferFinish := func() skillhubpreparation.RegistrationObservation {
		o.PreserveError(commandErr)
		o.CompletedAt = time.Now().UTC()
		o.StdoutSHA256 = fileobservation.Digest(o.Stdout)
		o.StderrSHA256 = fileobservation.Digest(o.Stderr)
		return o
	}
	home, err := SkillHubRegistrationHome()
	if ctx == nil || p.Validate() != nil || err != nil || home != p.Home || ctx.Err() != nil {
		commandErr = common.ErrConflict
		if err != nil {
			commandErr = err
		}
		if ctx != nil && ctx.Err() != nil {
			commandErr = ctx.Err()
		}
		return deferFinish()
	}
	bound, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	args := []string{"project", "register"}
	if query {
		args = append(args, "--query")
	} else {
		args = append(args, p.Directory)
	}
	args = append(args, "--request-id", p.RequestID, "--json")
	cmd := exec.CommandContext(bound, "skill-hub", args...)
	cmd.Env = append(os.Environ(), "SKILL_HUB_HOME="+p.Home)
	cmd.WaitDelay = 100 * time.Millisecond
	stdout, stderr := &preparationStatusCapture{}, &preparationStatusCapture{}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if commandErr = cmd.Start(); commandErr != nil {
		return deferFinish()
	}
	o.CommandStarted = true
	err = cmd.Wait()
	commandErr = err
	o.Stdout, o.TotalStdoutBytes = stdout.snapshot()
	o.Stderr, o.TotalStderrBytes = stderr.snapshot()
	if cmd.ProcessState != nil && cmd.ProcessState.ExitCode() >= 0 {
		o.ExitCodeKnown = true
		o.ExitCode = cmd.ProcessState.ExitCode()
	}
	o.Complete = bound.Err() == nil && !errors.Is(err, exec.ErrWaitDelay) && uint64(len(o.Stdout)) == o.TotalStdoutBytes && uint64(len(o.Stderr)) == o.TotalStderrBytes
	return deferFinish()
}

// source: skillhub_runner.go

type SkillHubCommandRunner interface {
	RunSkillHub(ctx context.Context, dir string, args ...string) ([]byte, error)
}

type SkillHubExecCommandRunner struct{}

func (SkillHubExecCommandRunner) RunSkillHub(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "skill-hub", args...)
	if strings.TrimSpace(dir) != "" {
		cmd.Dir = dir
	}
	output, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("skill-hub %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(output)))
	}
	return output, nil
}

func ListSkillHubGlobalSkills(ctx context.Context, runner SkillHubCommandRunner) ([]workorchdefinitioncontract.Skill, error) {
	return ListSkillHubSkills(ctx, runner, "", contextregistrycore.SkillScopeGlobal, "", "status", "--global", "--json", "--agent", "codex")
}

func ListSkillHubWorkspaceSkills(ctx context.Context, runner SkillHubCommandRunner, workspaceID string, deliverableDirectory string) ([]workorchdefinitioncontract.Skill, error) {
	deliverableDirectory = strings.TrimSpace(deliverableDirectory)
	if deliverableDirectory == "" {
		return nil, nil
	}
	skillDir := filepath.Join(deliverableDirectory, ".agents", "skills")
	info, err := os.Stat(skillDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	if !info.IsDir() {
		return nil, nil
	}
	return ListSkillHubSkills(ctx, runner, deliverableDirectory, contextregistrycore.SkillScopeWorkspace, workspaceID, "status", "--json")
}

func ListSkillHubSkills(ctx context.Context, runner SkillHubCommandRunner, dir string, scope string, workspaceID string, args ...string) ([]workorchdefinitioncontract.Skill, error) {
	if runner == nil {
		return nil, nil
	}
	output, err := runner.RunSkillHub(ctx, dir, args...)
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	var status contextregistrycore.SkillHubStatus
	if err := json.Unmarshal(output, &status); err != nil {
		return nil, fmt.Errorf("parse skill-hub status: %w", err)
	}
	ret := make([]workorchdefinitioncontract.Skill, 0, len(status.Items))
	seen := map[string]struct{}{}
	for _, item := range status.Items {
		skill := contextregistrycore.MapSkillHubStatusItemWithLocalInstruction(item, scope, workspaceID, status)
		if skill.ID == "" {
			continue
		}
		if _, ok := seen[skill.ID]; ok {
			continue
		}
		seen[skill.ID] = struct{}{}
		ret = append(ret, skill)
	}
	return ret, nil
}

// source: skillhub_reference_observation.go

func preparationInstructionFact(f SkillHubPreparationInstruction) skillhubpreparation.Instruction {
	return skillhubpreparation.Instruction{SkillID: f.SkillID, Path: f.Path, Raw: bytes.Clone(f.Raw), RawSHA256: f.RawSHA256, ObservedSize: f.ObservedSize, ReadBytes: f.ReadBytes, Complete: f.Complete, FailureCode: f.FailureCode}
}

func observePreparationSkillReferences(ctx context.Context, root *os.Root, instructions []SkillHubPreparationInstruction) *skillhubpreparation.References {
	r := &skillhubpreparation.References{Version: skillhubpreparation.ReferencesVersion, StartedAt: time.Now().UTC()}
	defer func() { r.CompletedAt = time.Now().UTC() }()
	fail := func(code string, err error) *skillhubpreparation.References { r.PreserveFailure(code, err); return r }
	facts := make([]skillhubpreparation.Instruction, len(instructions))
	for i, f := range instructions {
		facts[i] = preparationInstructionFact(f)
	}
	plan, code := skillhubpreparation.ReferencePlan(root.Name(), facts)
	if code != "" {
		return fail(code, common.ErrConflict)
	}
	r.First, r.Second = []skillhubpreparation.Reference{}, []skillhubpreparation.Reference{}
	for round := range 2 {
		total := 0
		for i, p := range plan {
			if err := ctx.Err(); err != nil {
				return fail("cancelled", err)
			}
			file, err := readPreparationSkillReference(ctx, root, p, min(SkillHubPreparationInstructionLimit, skillhubpreparation.ReferenceBytesLimit-total))
			ref := skillhubpreparation.Reference{Ref: p.Ref, File: preparationInstructionFact(file)}
			total += len(file.Raw)
			if round == 0 {
				r.First = append(r.First, ref)
			} else {
				r.Second = append(r.Second, ref)
			}
			if err != nil {
				if round == 0 {
					return fail("reference_unavailable", err)
				}
				return fail("reference_reobservation_failed", err)
			}
			if round == 1 && (file.ObservedSize != r.First[i].File.ObservedSize || !bytes.Equal(file.Raw, r.First[i].File.Raw)) {
				return fail("reference_drift", common.ErrConflict)
			}
		}
	}
	return r
}

func readPreparationSkillReference(ctx context.Context, installedRoot *os.Root, p skillhubpreparation.ReferenceRequirement, limit int) (SkillHubPreparationInstruction, error) {
	missing := SkillHubPreparationInstruction{SkillID: p.SkillID, Path: p.Path, RawSHA256: fileobservation.Digest(nil), FailureCode: "reference_root_unavailable"}
	if _, err := preparationInstructionInfo(installedRoot, filepath.Join(filepath.FromSlash(p.SkillID), "SKILL.md")); err != nil {
		return missing, err
	}
	// Pin the individual skill directory, not the whole catalog: even a raced
	// internal symlink cannot escape to a sibling skill's files.
	before, err := installedRoot.Lstat(filepath.FromSlash(p.SkillID))
	if err != nil {
		return missing, err
	}
	if !before.IsDir() || before.Mode()&os.ModeSymlink != 0 {
		return missing, common.ErrConflict
	}
	root, err := installedRoot.OpenRoot(filepath.FromSlash(p.SkillID))
	if err != nil {
		return missing, err
	}
	defer root.Close()
	opened, err := root.Stat(".")
	current, currentErr := installedRoot.Lstat(filepath.FromSlash(p.SkillID))
	if err != nil || currentErr != nil || !os.SameFile(before, opened) || !os.SameFile(before, current) || current.Mode()&os.ModeSymlink != 0 {
		return missing, common.ErrConflict
	}
	f, readErr := readPreparationSkillBytes(ctx, root, filepath.FromSlash(p.Ref), p.SkillID, limit)
	after, err := installedRoot.Lstat(filepath.FromSlash(p.SkillID))
	if err != nil || !os.SameFile(before, after) || after.Mode()&os.ModeSymlink != 0 {
		f.FailureCode = "reference_root_drift"
		return f, common.ErrConflict
	}
	return f, readErr
}

// source: skillhub_preparation.go

const SkillHubPreparationOutputLimit = 1 << 20

// SkillHubPreparationOutput retains the exact captured prefix and the total
// bytes read from stdout/stderr. A prefix is never presented as a complete
// status document; a terminated process cannot prove unobserved output absent.
type SkillHubPreparationOutput struct {
	Bytes            []byte
	TotalBytes       uint64
	Stderr           []byte
	TotalStderrBytes uint64
	CommandStarted   bool
	ExitCodeKnown    bool
	ExitCode         int
}

// This Application-private adapter follows SkillHub's existing status effects:
// it may contact its configured service and persist project inspection state.
// It is explicit work, never a GET/refresh, and must not install/sync/use/repair.
type SkillHubPreparationRunner interface {
	ObserveStatus(context.Context, string, bool) (SkillHubPreparationOutput, error)
}

type SkillHubPreparationExecRunner struct{}

func (SkillHubPreparationExecRunner) ObserveStatus(ctx context.Context, directory string, global bool) (SkillHubPreparationOutput, error) {
	if ctx == nil {
		return SkillHubPreparationOutput{}, common.ErrInvalidArgument
	}
	if _, ok := ctx.Deadline(); !ok {
		return SkillHubPreparationOutput{}, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return SkillHubPreparationOutput{}, err
	}
	if (global && directory != "") || (!global && (!filepath.IsAbs(directory) || filepath.Clean(directory) != directory)) {
		return SkillHubPreparationOutput{}, common.ErrInvalidArgument
	}
	args := []string{"status", "--json"}
	if global {
		args = append(args, "--global")
	}
	cmd := exec.CommandContext(ctx, "skill-hub", args...)
	if !global {
		cmd.Dir = directory
	}
	cmd.WaitDelay = 100 * time.Millisecond
	stdout, stderr := &preparationStatusCapture{}, &preparationStatusCapture{}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if err := cmd.Start(); err != nil {
		return SkillHubPreparationOutput{}, err
	}
	err := cmd.Wait()
	out, outTotal := stdout.snapshot()
	diagnostic, diagnosticTotal := stderr.snapshot()
	value := SkillHubPreparationOutput{Bytes: out, TotalBytes: outTotal, Stderr: diagnostic, TotalStderrBytes: diagnosticTotal, CommandStarted: true}
	if cmd.ProcessState != nil && cmd.ProcessState.ExitCode() >= 0 {
		value.ExitCodeKnown = true
		value.ExitCode = cmd.ProcessState.ExitCode()
	}
	return value, err
}

// Drain both streams without blocking the child or retaining unbounded bytes.
// Total counts only bytes actually read; termination cannot prove missing bytes.
type preparationStatusCapture struct {
	mu    sync.Mutex
	raw   []byte
	total uint64
}

func (w *preparationStatusCapture) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.total += uint64(len(p))
	remaining := SkillHubPreparationOutputLimit - len(w.raw)
	if remaining > len(p) {
		remaining = len(p)
	}
	w.raw = append(w.raw, p[:remaining]...)
	return len(p), nil
}

func (w *preparationStatusCapture) snapshot() ([]byte, uint64) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return bytes.Clone(w.raw), w.total
}

// This is restricted diagnostic data, not an HTTP DTO or readiness proof.
// InventoryComplete means a whole, unambiguous status inventory was observed.
// It does not establish instruction integrity, selection, freshness or readiness.
type SkillHubPreparationObservation struct {
	Version           string
	WorkspaceID       common.WorkspaceID
	Directory         string
	Scope             string
	StartedAt         time.Time
	CompletedAt       time.Time
	RawOutput         []byte
	RawSHA256         string
	TotalOutputBytes  uint64
	OutputComplete    bool
	InventoryComplete bool
	FailureCode       string
	Status            contextregistrycore.SkillHubStatus
	RawStderr         []byte
	StderrSHA256      string
	TotalStderrBytes  uint64
	StderrComplete    bool
	CommandStarted    bool
	EffectContract    string
	ExitCodeKnown     bool
	ExitCode          int
}

func ObserveSkillHubPreparation(ctx context.Context, runner SkillHubPreparationRunner, workspaceID common.WorkspaceID, directory string, global bool) (SkillHubPreparationObservation, error) {
	observation := SkillHubPreparationObservation{Version: "workorch-skillhub-preparation-observation/v2", EffectContract: "skillhub-status-effects/v1", WorkspaceID: workspaceID, Directory: directory, Scope: contextregistrycore.SkillScopeWorkspace, StartedAt: time.Now().UTC()}
	if global {
		observation.Scope = contextregistrycore.SkillScopeGlobal
	}
	fail := func(code string, err error) (SkillHubPreparationObservation, error) {
		observation.FailureCode = code
		observation.CompletedAt = time.Now().UTC()
		return observation, err
	}
	if ctx == nil || runner == nil || workspaceID == "" || (!global && (!filepath.IsAbs(directory) || filepath.Clean(directory) != directory)) || (global && directory != "") {
		return fail("invalid_request", common.ErrInvalidArgument)
	}
	if err := ctx.Err(); err != nil {
		return fail("cancelled", err)
	}
	bounded, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if !global {
		// Absence, dangling links and non-directories are not empty inventories.
		info, err := os.Stat(filepath.Join(directory, ".agents", "skills"))
		if err != nil {
			return fail("workspace_catalog_unavailable", err)
		}
		if !info.IsDir() {
			return fail("workspace_catalog_unavailable", common.ErrConflict)
		}
	}
	output, err := runner.ObserveStatus(bounded, directory, global)
	observation.CommandStarted = output.CommandStarted
	observation.ExitCodeKnown, observation.ExitCode = output.ExitCodeKnown, output.ExitCode
	captured := output.Bytes
	if len(captured) > SkillHubPreparationOutputLimit {
		captured = captured[:SkillHubPreparationOutputLimit]
	}
	observation.RawOutput = bytes.Clone(captured)
	observation.TotalOutputBytes = output.TotalBytes
	sum := sha256.Sum256(observation.RawOutput)
	observation.RawSHA256 = hex.EncodeToString(sum[:])
	diagnostic := output.Stderr
	if len(diagnostic) > SkillHubPreparationOutputLimit {
		diagnostic = diagnostic[:SkillHubPreparationOutputLimit]
	}
	observation.RawStderr = bytes.Clone(diagnostic)
	observation.TotalStderrBytes = output.TotalStderrBytes
	diagnosticSum := sha256.Sum256(observation.RawStderr)
	observation.StderrSHA256 = hex.EncodeToString(diagnosticSum[:])
	observation.StderrComplete = uint64(len(output.Stderr)) == output.TotalStderrBytes && len(output.Stderr) <= SkillHubPreparationOutputLimit
	observation.OutputComplete = uint64(len(output.Bytes)) == output.TotalBytes && len(output.Bytes) <= SkillHubPreparationOutputLimit
	if errors.Is(err, exec.ErrWaitDelay) || bounded.Err() != nil {
		observation.OutputComplete = false
		observation.StderrComplete = false
		if output.ExitCodeKnown && output.ExitCode != 0 {
			return fail("command_failed", errors.Join(err, common.ErrConflict))
		}
		return fail("command_incomplete", errors.Join(err, common.ErrConflict))
	}
	if !observation.OutputComplete || !observation.StderrComplete {
		if output.ExitCodeKnown && output.ExitCode != 0 {
			return fail("command_failed", errors.Join(err, common.ErrConflict))
		}
		return fail("output_incomplete", errors.Join(err, common.ErrConflict))
	}
	if err != nil || (output.ExitCodeKnown && output.ExitCode != 0) {
		if !global && output.CommandStarted && output.ExitCodeKnown && output.ExitCode == 1 && skillhubpreparation.ProjectNotFound(output.Bytes) {
			return fail("project_not_registered", errors.Join(err, common.ErrConflict))
		}
		return fail("command_failed", errors.Join(err, common.ErrConflict))
	}
	if err := bounded.Err(); err != nil {
		return fail("cancelled", err)
	}
	if !skillhubpreparation.ValidStatusDocument(output.Bytes) {
		return fail("invalid_status", common.ErrConflict)
	}
	var document struct {
		contextregistrycore.SkillHubStatus
		Count *int `json:"skill_count"`
	}
	if err := json.Unmarshal(output.Bytes, &document); err != nil {
		return fail("invalid_status", err)
	}
	status := document.SkillHubStatus
	if status.Items == nil || len(status.Items)+len(status.Orphaned) > 1024 || len(status.Agents) > 32 ||
		(global && status.Scope != contextregistrycore.SkillScopeGlobal) ||
		(!global && (status.ProjectPath != directory || status.Scope != "project")) {
		return fail("invalid_status", common.ErrConflict)
	}
	seen := make(map[preparationSkillHubIdentity]struct{}, len(status.Items))
	skillIDs := make(map[string]struct{}, len(status.Items))
	for _, item := range status.Items {
		if !validPreparationStatusIdentity(item.SkillID) || (global && !validPreparationStatusIdentity(item.Agent)) || (!global && item.Agent != "") {
			return fail("invalid_skill_identity", common.ErrConflict)
		}
		key := preparationSkillHubIdentity{item.SkillID, item.Agent}
		if _, duplicate := seen[key]; duplicate {
			return fail("duplicate_skill_identity", common.ErrConflict)
		}
		seen[key] = struct{}{}
		skillIDs[item.SkillID] = struct{}{}
	}
	if document.Count != nil && (*document.Count < 0 || *document.Count != len(skillIDs)) {
		return fail("invalid_status", common.ErrConflict)
	}
	for _, item := range status.Orphaned {
		key := preparationSkillHubIdentity{item.SkillID, item.Agent}
		if !global || !validPreparationStatusIdentity(item.SkillID) || !validPreparationStatusIdentity(item.Agent) {
			return fail("invalid_skill_identity", common.ErrConflict)
		}
		if _, duplicate := seen[key]; duplicate {
			return fail("duplicate_skill_identity", common.ErrConflict)
		}
		seen[key] = struct{}{}
	}
	agents := make(map[string]struct{}, len(status.Agents))
	for _, agent := range status.Agents {
		if !global || !validPreparationStatusIdentity(agent.Name) {
			return fail("invalid_agent_identity", common.ErrConflict)
		}
		if _, duplicate := agents[agent.Name]; duplicate {
			return fail("duplicate_agent_identity", common.ErrConflict)
		}
		agents[agent.Name] = struct{}{}
	}
	if document.Count != nil {
		status.SkillCount = *document.Count
	}
	observation.Status = status
	observation.InventoryComplete = true
	observation.CompletedAt = time.Now().UTC()
	return observation, nil
}

type preparationSkillHubIdentity struct{ skillID, agent string }

func validPreparationStatusIdentity(value string) bool {
	return value != "" && len(value) <= 256 && strings.TrimSpace(value) == value && !strings.ContainsAny(value, "\x00\r\n")
}
