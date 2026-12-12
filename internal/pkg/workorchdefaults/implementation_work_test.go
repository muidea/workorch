package workorchdefaults

import (
	"strings"
	"testing"

	"github.com/muidea/workorch/internal/pkg/runtimeprofiledecode"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestDefaultImplementationWorkIsProfileScopedAndDoesNotRequireArtificialRounds(t *testing.T) {
	templates, err := loadEmbeddedTemplates()
	if err != nil {
		t.Fatal(err)
	}
	declarations := 0
	for _, template := range templates {
		profiles := runtimeprofiledecode.Decode(template.ContextHints["profileContracts"])
		if err := runtimecontract.ValidateRuntimeProfileContracts(profiles); err != nil {
			t.Fatalf("%s: %v", template.ID, err)
		}
		for _, profile := range profiles {
			for _, requirement := range profile.EvidenceRequirements {
				if requirement.ImplementationWorkPolicy == nil {
					continue
				}
				declarations++
				if template.ID != "software-dev" || requirement.ID != "*" || requirement.Scope != "dodItem" {
					t.Fatal("software implementation authority leaked to another task or proof purpose")
				}
				if requirement.ImplementationWorkPolicy.MaxUnverifiedEffectRounds != 3 {
					t.Fatalf("software-dev MaxUnverifiedEffectRounds = %d, want 3", requirement.ImplementationWorkPolicy.MaxUnverifiedEffectRounds)
				}
				if len(requirement.ImplementationWorkPolicy.InitialTerminalProofEvidenceRoles) != 1 ||
					requirement.ImplementationWorkPolicy.InitialTerminalProofEvidenceRoles[0] != "template_closeout" {
					t.Fatalf("software-dev InitialTerminalProofEvidenceRoles = %v, want [template_closeout]", requirement.ImplementationWorkPolicy.InitialTerminalProofEvidenceRoles)
				}
				if err := runtimecontract.ValidateRuntimeImplementationWorkAvailability([]runtimecontract.RuntimeProfileContract{profile}); err != nil {
					t.Fatal(err)
				}
				for _, rule := range requirement.LineageAssertions {
					if rule.Kind == runtimecontract.RuntimeLineageCompletedWorkRounds || rule.Kind == runtimecontract.RuntimeLineageRepairThenFreshValidation {
						t.Fatal("default forced artificial rounds or an intentional failure on unrelated projects")
					}
				}
			}
		}
	}
	if declarations != 1 {
		t.Fatalf("expected one bounded default work declaration, got %d", declarations)
	}
}

func TestSoftwareDevPlanningSoulGuidesValidationAndModularTargets(t *testing.T) {
	raw, err := embeddedDefaults.ReadFile("defaults/souls/software-dev/planning.md")
	if err != nil {
		t.Fatal(err)
	}
	content := string(raw)
	for _, want := range []string{"terminal_proof", "priorRounds", "proof_batch", "prospective target", "server.go"} {
		if !strings.Contains(content, want) {
			t.Fatalf("software-dev planning soul missing %q guidance", want)
		}
	}
}

func TestSoftwareDevSoulsGuideExecutionEnvironmentCompatibleValidation(t *testing.T) {
	for _, path := range []string{
		"defaults/souls/software-dev/planning.md",
		"defaults/souls/software-dev/execution.md",
	} {
		raw, err := embeddedDefaults.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		content := string(raw)
		for _, want := range []string{"ExecutionPlan.ExecutionEnvironment", "bwrap", "unshare"} {
			if !strings.Contains(content, want) {
				t.Fatalf("%s missing %q guidance", path, want)
			}
		}
	}

	planningRaw, err := embeddedDefaults.ReadFile("defaults/souls/software-dev/planning.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(planningRaw), "implementation_effect") {
		t.Fatal("software-dev planning soul missing implementation_effect guidance for host-incompatible test isolation")
	}

	executionRaw, err := embeddedDefaults.ReadFile("defaults/souls/software-dev/execution.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"PATH", "go list -deps"} {
		if !strings.Contains(string(executionRaw), want) {
			t.Fatalf("software-dev execution soul missing %q anti-weakening guidance", want)
		}
	}
}

func TestSoftwareDevSoulsGuideInputCapacityConsolidation(t *testing.T) {
	for _, want := range []string{"inputRevision.Capacity", "MaxPostimageBytes", "RemainingBytes", "table-driven"} {
		for _, path := range []string{
			"defaults/souls/software-dev/planning.md",
			"defaults/souls/software-dev/execution.md",
		} {
			raw, err := embeddedDefaults.ReadFile(path)
			if err != nil {
				t.Fatalf("read %s: %v", path, err)
			}
			if !strings.Contains(string(raw), want) {
				t.Fatalf("%s missing %q capacity consolidation guidance", path, want)
			}
		}
	}
}

func TestSoftwareDevSoulsGuideExecutionTopologyAndEnvironmentBounds(t *testing.T) {
	for _, path := range []string{
		"defaults/souls/software-dev/planning.md",
		"defaults/souls/software-dev/execution.md",
	} {
		raw, err := embeddedDefaults.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		content := string(raw)
		for _, want := range []string{"-buildvcs=false", "vcsMetadata", "nestedCommandScope", "workorch_validation/", "processEnvironment", "externalExecutionScope", "sanitized_allowlist_ephemeral_home", "local_workspace_only", "workspaceMutation=read_only_ephemeral_copy", "gofmt -l", "16 KiB", "Tab"} {
			if !strings.Contains(content, want) {
				t.Fatalf("%s missing %q topology/environment guidance", path, want)
			}
		}
	}
	valRaw, err := embeddedDefaults.ReadFile("defaults/souls/software-dev/validation.md")
	if err != nil {
		t.Fatal(err)
	}
	valContent := string(valRaw)
	for _, want := range []string{"workorch_validation/", "processEnvironment", "externalExecutionScope", "sanitized_allowlist_ephemeral_home", "local_workspace_only", "workspaceMutation=read_only_ephemeral_copy", "gofmt -l", "16 KiB", "逐条派生", "模板聚合"} {
		if !strings.Contains(valContent, want) {
			t.Fatalf("software-dev validation soul missing %q boundary guidance", want)
		}
	}
	for _, want := range []string{"一次性", "微修"} {
		for _, path := range []string{
			"defaults/souls/software-dev/planning.md",
			"defaults/souls/software-dev/execution.md",
		} {
			raw, err := embeddedDefaults.ReadFile(path)
			if err != nil {
				t.Fatalf("read %s: %v", path, err)
			}
			if !strings.Contains(string(raw), want) {
				t.Fatalf("%s missing %q single-revision consolidation guidance", path, want)
			}
		}
	}
}
