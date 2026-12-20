package toolchain

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	modulecommon "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/common"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

const (
	ModuleID = modulecommon.ModuleID

	DefaultCommandTimeout           = 60 * time.Second
	MaxCommandTimeout               = 10 * time.Minute
	MaxCommandOutputBytes           = 64 * 1024
	MaxObservedWorkspaceFiles       = 8192
	MaxObservedWorkspaceBytes int64 = 256 * 1024 * 1024

	ValidationTargetSelector          = "workspace-validation-target"
	ProjectRawOutputMaxBytes          = runtimecontract.RuntimeValidationOutputSavedMaxBytes
	ValidationDiagnosticMaxTargetRefs = runtimecontract.RuntimeFailureTargetObservationMaxTargetRefs
)

// Kind identifies a statically registered validation toolchain.
// Unknown protocols or adapters resolve to KindNone and fail closed.
type Kind int

const (
	KindNone Kind = iota
	KindGolang
)

func ResolveAdapterKind(adapterRef string) Kind {
	switch strings.TrimSpace(adapterRef) {
	case modulecommon.ValidationRecipeAdapterProjectNative,
		modulecommon.ValidationRecipeAdapterProjectEntrypoint,
		modulecommon.ValidationRecipeAdapterReviewedEntrypoint,
		modulecommon.ValidationRecipeAdapterIsolatedEntrypoint,
		modulecommon.ValidationRecipeAdapterConjunctiveEntrypoint,
		modulecommon.ValidationRecipeAdapterProjectConjunction,
		modulecommon.ValidationRecipeAdapterProjectFailureDiagnostic,
		modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic,
		modulecommon.ValidationRecipeAdapterProjectMultiFailureArtifact:
		return KindGolang
	default:
		return KindNone
	}
}

func ResolveProtocolKind(protocolRef string) Kind {
	switch strings.TrimSpace(protocolRef) {
	case "shell/go-test-json/v1",
		"shell/go-test-json/workspace-behavior",
		"shell/go-test-json/supplemented-behavior",
		"shell/go-test-json/entrypoint-behavior",
		"shell/go-test-json/isolated-entrypoint-behavior",
		"shell/go-test-json/conjunctive-entrypoint-behavior",
		"shell/go-test-json/project-conjunction-behavior",
		"shell/go-test-json/project-failure-diagnostic-behavior",
		"shell/go-test-json/project-multi-failure-behavior",
		"shell/go-test-json/project-multi-failure-artifact":
		return KindGolang
	default:
		return KindNone
	}
}

// ClosureSpec describes a language-neutral narrowed sandbox copy scope.
// Root metadata files are declared by the toolchain instead of hardcoded in
// the platform sandbox copier.
type ClosureSpec struct {
	IsolatedPackage      string
	RequiredRootFiles    []string
	OptionalRootFiles    []string
	PackageDirs          []string
	DeliverableSelectors []string
	ExtraFiles           []string
}

type CopiedInput struct {
	TargetRef   string
	ContentHash string
	Size        int64
	Mode        uint32
}

type WorkspaceTargetChange struct {
	TargetRef      string
	BeforeRevision string
	AfterRevision  string
}

type FailureDetailIssue struct {
	Code                 string
	Reason               string
	Capacity             bool
	OverflowLocations    []runtimecontract.RuntimeValidationFailureLocation
	OverflowTargetRefs   map[string]struct{}
	OverflowUnattributed bool
}

func (issue FailureDetailIssue) Unavailability() runtimecontract.RuntimeValidationDiagnosticUnavailability {
	if issue.Capacity {
		return runtimecontract.ValidationDiagnosticCapacityExceeded
	}
	return runtimecontract.ValidationDiagnosticAssertionsUnavailable
}

type GoTestJSONDiagnosticRecord struct {
	Action     string
	Package    string
	ImportPath string
	Test       string
	Output     string
}

type GoTestJSONFacts struct {
	Observation       runtimecontract.RuntimeValidationObservation
	DiagnosticOutput  string
	DiagnosticRecords []GoTestJSONDiagnosticRecord
	HasBuildOutput    bool
	CaseOutcomes      map[string]string
	NativeSourceIssue *FailureDetailIssue
}

type NativeCheckInspection struct {
	InputTargetRefs []string
	Code            string
	CheckRef        string
	TargetRefs      []string
}

type StageSpec struct {
	ID            string
	Scope         string
	Args          []string
	JSON          bool
	RequireTests  bool
	NativeSources []runtimecontract.RuntimeValidationDiagnosticSource
}

type RawFact struct {
	Bytes         int64
	SHA256        string
	SavedBytes    int64
	Complete      bool
	OmittedReason string
	Raw           []byte
}

type RawScope struct {
	WorkspaceID  common.WorkspaceID
	RunID        common.RunID
	ExecutionKey string
	StageID      string
	Stream       string
}

func (scope RawScope) Validate() error {
	for _, value := range []string{string(scope.WorkspaceID), string(scope.RunID), scope.ExecutionKey, scope.StageID} {
		if value == "" || len(value) > 1024 || strings.TrimSpace(value) != value || !utf8.ValidString(value) || strings.IndexFunc(value, func(r rune) bool { return r < 32 || r == 127 }) >= 0 {
			return common.ErrInvalidArgument
		}
	}
	if scope.Stream != "stdout" && scope.Stream != "stderr" {
		return common.ErrInvalidArgument
	}
	return nil
}

type RawStore interface {
	Store(ctx context.Context, scope RawScope, raw RawFact) (string, error)
	Close() error
}

type RawBudget struct {
	mu        sync.Mutex
	remaining int
}

func NewRawBudget(limit int) *RawBudget {
	return &RawBudget{remaining: limit}
}

func (b *RawBudget) Take(n int) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	if n > b.remaining {
		n = b.remaining
	}
	b.remaining -= n
	return n
}

func (b *RawBudget) Remaining() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.remaining
}

func (b *RawBudget) SetRemaining(n int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.remaining = n
}

type ProjectStageRawReferences struct {
	StageID       string
	Stdout        string
	Stderr        string
	OmittedReason string
	Native        []ProjectStageRawReferences `json:",omitempty"`
}

type ProjectExecutionResult struct {
	Result      CommandResult
	Conjunction *runtimecontract.RuntimeValidationExecutionConjunction
	Raw         []ProjectStageRawReferences
	StartedAt   time.Time
	FinishedAt  time.Time
	Deadline    time.Time
}

type CommandRequest struct {
	// Actual isolated execution provenance, never provider input or authority.
	ValidationNativeInputs          []runtimecontract.RuntimeValidationInputReviewFile
	ValidationNativeSources         []runtimecontract.RuntimeValidationDiagnosticSource
	WorkspaceID                     common.WorkspaceID
	RunID                           common.RunID
	StepID                          common.StepID
	WorkspaceDeliverableDirectory   string
	WorkspaceInternalDirectory      string
	ValidationRecipeID              string
	Command                         string
	Args                            []string
	TimeoutMillis                   int64
	StateChanging                   bool
	TargetRef                       string
	TargetRefs                      []string
	ValidationScopeTargetRefs       []string
	VerificationScope               string
	BoundedReason                   string
	ValidationScratchDirectory      string
	ValidationScratchAutoCleanup    bool
	ValidationScratchAutoCleanupSet bool
	ValidationEvidence              runtimecontract.RuntimeValidationEvidence
	ManagedValidation               runtimecontract.RuntimeManagedValidation
	EvidencePolicies                []runtimecontract.RuntimeEvidencePolicy
	ValidationRecipes               []runtimecontract.RuntimeValidationRecipe
	ValidationCheckAttestations     []runtimecontract.RuntimeValidationCheckAttestationBinding
	ValidationProofBinding          runtimecontract.RuntimeValidationProofRequirementBinding
	ValidationCopiedInputs          []CopiedInput
	ValidationProjectClosure        *ClosureSpec
	ProjectRawBudget                *RawBudget
}

func (r CommandRequest) EffectiveValidationTargetRefs() []string {
	if r.ValidationProjectClosure != nil && len(r.ValidationCopiedInputs) != 0 {
		refs := make([]string, 0, len(r.ValidationCopiedInputs))
		for _, input := range r.ValidationCopiedInputs {
			refs = append(refs, input.TargetRef)
		}
		return refs
	}
	return r.ValidationScopeTargetRefs
}

type CommandResult struct {
	Status                                   string
	Stage                                    string
	Command                                  string
	ValidationRecipeID                       string
	Args                                     []string
	ActualCommand                            string
	WorkingDirectory                         string
	Stdout                                   string
	Stderr                                   string
	ExitCode                                 int64
	DurationMillis                           int64
	TimeoutMillis                            int64
	OutputTruncated                          bool
	StdoutTruncated                          bool
	StderrTruncated                          bool
	StdoutBytes                              int64
	StderrBytes                              int64
	FailureCode                              string
	FailureMessage                           string
	Summary                                  string
	Reason                                   string
	FailureReason                            string
	UnavailableCommand                       string
	CapabilityMissing                        bool
	ZeroWork                                 bool
	EvidenceQuality                          string
	EvidenceReason                           string
	EvidenceTags                             []string
	TargetRefs                               []string
	CommandNormalization                     string
	MaxOutputBytes                           int64
	ValidationEvidence                       runtimecontract.RuntimeValidationEvidence
	ManagedValidation                        runtimecontract.RuntimeManagedValidation
	ValidationResources                      []runtimecontract.RuntimeValidationResource
	RuntimeDiagnostics                       runtimecontract.RuntimeDiagnostics
	ValidationFailureDiagnostic              *runtimecontract.ValidationFailureDiagnostic
	GoTestJSONFacts                          *GoTestJSONFacts
	ValidationFailureDetailIssue             *FailureDetailIssue
	AssertionDetailsTruncated                bool
	WorkspaceBehaviorTargetRefs              []string
	WorkspaceProcessBehaviorTargetRefs       []string
	WorkspaceProcessBehaviorError            error
	ProtectedBuildInputTargetRefs            []string
	ValidationSourcesUnchanged               bool
	ValidationCopiedInputs                   []CopiedInput
	ProjectStageSpecs                        []StageSpec
	ProjectDiagnosticStageSpecs              []StageSpec
	ValidationFailureTargetCandidatesInvalid bool
	WorkspaceStateChangeFingerprint          runtimecontract.RuntimeWorkspaceStateChangeFingerprint
	ValidationObservation                    *runtimecontract.RuntimeValidationObservation
	WorkspaceTargetChanges                   []WorkspaceTargetChange
	WorkspaceObservedTargetChanges           []WorkspaceTargetChange
	Evidence                                 runtimecontract.RuntimeOperationEvidence
}

// Host supplies platform primitives owned by blocks/shell/biz to language
// toolchains without creating reverse package imports.
type Host struct {
	DefaultTimeout                   time.Duration
	EnvAllowlistKeys                 []string
	FilteredEnv                      func() []string
	CommandSpec                      func(string, []string) (string, []string, error)
	CommandTimeout                   func(int64, time.Duration) (time.Duration, error)
	NormalizeExecutionCommand        func(string, []string) (string, []string, string)
	ValidateCommandPolicy            func(string, []string, string, bool) error
	BaseOutput                       func(CommandRequest, string, []string, string, string, string) CommandResult
	TerminateProcessGroup            func(int) error
	EnsureManagedValidationScratch   func(*CommandRequest, string) (string, error)
	PrepareManagedValidationSandbox  func(*CommandRequest, string) (string, error)
	CopyManagedValidationWorkspace   func(string, string) ([]CopiedInput, error)
	ManagedValidationEnvironment     func([]string, string) []string
	OpenProjectRawStore              func(string) (RawStore, error)
	AttachManagedValidationResources func(*CommandResult, CommandRequest, int, time.Time, time.Time, string)
	WorkspaceFileRevisions           func(string, bool) (map[string]string, error)
}

type LimitedOutputBuffer struct {
	limit int
	total int
	buf   bytes.Buffer
}

func NewLimitedOutputBuffer(limit int) *LimitedOutputBuffer {
	if limit <= 0 {
		limit = MaxCommandOutputBytes
	}
	return &LimitedOutputBuffer{limit: limit}
}

func (b *LimitedOutputBuffer) Write(p []byte) (int, error) {
	if b == nil {
		return len(p), nil
	}
	written := len(p)
	b.total += len(p)
	if b.buf.Len() >= b.limit {
		return written, nil
	}
	remaining := b.limit - b.buf.Len()
	if len(p) > remaining {
		p = p[:remaining]
	}
	_, _ = b.buf.Write(p)
	return written, nil
}

func (b *LimitedOutputBuffer) String() string {
	if b == nil {
		return ""
	}
	return b.buf.String()
}

func (b *LimitedOutputBuffer) Bytes() []byte {
	if b == nil {
		return nil
	}
	return b.buf.Bytes()
}

func (b *LimitedOutputBuffer) Truncated() bool {
	return b != nil && b.total > b.limit
}

func (b *LimitedOutputBuffer) TotalBytes() int {
	if b == nil {
		return 0
	}
	return b.total
}

func NormalizeStrings(values []string) []string {
	ret := make([]string, 0, len(values))
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			ret = append(ret, value)
		}
	}
	return ret
}

func StringIncluded(values []string, expected string) bool {
	expected = strings.TrimSpace(expected)
	for _, value := range values {
		if strings.TrimSpace(value) == expected {
			return true
		}
	}
	return false
}

func CloneRuntimeValidationEvidence(value runtimecontract.RuntimeValidationEvidence) runtimecontract.RuntimeValidationEvidence {
	value.TargetRefs = append([]string(nil), value.TargetRefs...)
	value.CoverageTargets = append([]string(nil), value.CoverageTargets...)
	value.ObservedClaims = append([]string(nil), value.ObservedClaims...)
	return value
}

func RuntimeValidationEvidenceEmpty(value runtimecontract.RuntimeValidationEvidence) bool {
	return strings.TrimSpace(value.Mode) == "" &&
		strings.TrimSpace(value.ObservationType) == "" &&
		strings.TrimSpace(value.Observation) == "" &&
		strings.TrimSpace(value.DiagnosticClass) == "" &&
		strings.TrimSpace(value.FailureClass) == "" &&
		strings.TrimSpace(value.ExpectedFailureClass) == "" &&
		strings.TrimSpace(value.RecommendedEvidenceTargetType) == "" &&
		len(value.TargetRefs) == 0 && len(value.CoverageTargets) == 0 && len(value.ObservedClaims) == 0
}

func InputHasManagedValidation(request CommandRequest) bool {
	managed := request.ManagedValidation
	return managed.RuntimeManaged ||
		strings.TrimSpace(managed.Kind) == runtimecontract.RuntimeBlockKindManagedValidationSession ||
		strings.TrimSpace(managed.OriginalNodeKind) == runtimecontract.RuntimeBlockKindManagedValidationSession
}

func ValidationDiagnosticMayIdentifyImplementationEffect(class string) bool {
	switch strings.TrimSpace(class) {
	case runtimecontract.ValidationDiagnosticBuildFailed,
		runtimecontract.ValidationDiagnosticTestFailed,
		runtimecontract.ValidationDiagnosticImplementationGap:
		return true
	default:
		return false
	}
}

func SandboxExcludedDirectories() []string {
	return []string{".git", "node_modules", "vendor", "dist", "build", ".workorch-data", ".workorch-workspaces"}
}

func SandboxPathExcluded(ref string) bool {
	for _, part := range strings.Split(filepath.ToSlash(ref), "/") {
		for _, excluded := range SandboxExcludedDirectories() {
			if part == excluded {
				return true
			}
		}
	}
	return false
}

func TargetIncludedInIsolatedPackage(ref, isolatedPackage string) bool {
	if isolatedPackage == "" {
		return true
	}
	return !strings.HasPrefix(ref, "workorch_validation/") || ref == isolatedPackage || strings.HasPrefix(ref, isolatedPackage+"/")
}

func ProjectOutputIdentity(raw RawFact) runtimecontract.RuntimeValidationOutputIdentity {
	return runtimecontract.RuntimeValidationOutputIdentity{
		Bytes:         raw.Bytes,
		SHA256:        raw.SHA256,
		SavedBytes:    raw.SavedBytes,
		Complete:      raw.Complete,
		OmittedReason: raw.OmittedReason,
	}
}

func TerminateProcessGroup(pid int) error {
	if pid <= 0 {
		return nil
	}
	err := syscall.Kill(-pid, syscall.SIGKILL)
	if err == nil || errors.Is(err, syscall.ESRCH) {
		return nil
	}
	return err
}

func WorkspaceFileRevisionsFromCallback(host Host, dir string, required bool) (map[string]string, error) {
	if host.WorkspaceFileRevisions == nil {
		return nil, common.ErrInvalidArgument
	}
	return host.WorkspaceFileRevisions(dir, required)
}
