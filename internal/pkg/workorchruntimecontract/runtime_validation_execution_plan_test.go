package workorchruntimecontract

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestExecutionPlanBindsMethodDeadlineChecksAndFrozenSubject(t *testing.T) {
	_, _, _, b := semanticInputReviewFixture(t)
	s := b.InputReview
	s.Recipe = &RuntimeValidationRecipe{ID: b.ValidationRecipeID, Command: "owner-tool", TimeoutMillis: 300000}
	s.ExecutionPlan = &RuntimeValidationExecutionPlan{TimeoutMillis: 300000, Stages: []RuntimeValidationPlannedStage{{Identity: RuntimeValidationExecutionStageIdentity{ID: "ordinary", Scope: "whole", RequireTests: true}, Command: "owner-tool", Args: []string{"all"}, Instrumentation: []string{"independent_observation"}, RequiredCheckRefs: b.RequiredCheckRefs}}}
	for i := range b.CheckAttestations {
		b.CheckAttestations[i].ExecutionStagesHash = StableRuntimeValidationExecutionStagesHash([]RuntimeValidationExecutionStageIdentity{s.ExecutionPlan.Stages[0].Identity})
	}
	s.Hash = StableRuntimeValidationInputReviewSubjectHash(*s, b)
	if err := s.ValidateAgainstBinding(b); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	var frozen RuntimeValidationProofRequirementBinding
	if err = json.Unmarshal(raw, &frozen); err != nil || !reflect.DeepEqual(frozen, b) {
		t.Fatal("frozen method changed", err)
	}
	baseHash := s.Hash
	withEnv := b.Clone()
	withEnv.InputReview.ExecutionPlan.ExecutionEnvironment = &RuntimeValidationExecutionEnvironment{
		ProcessPrivilege:            RuntimeValidationProcessPrivilegeUnprivilegedHost,
		WorkspaceIsolation:          RuntimeValidationWorkspaceIsolationEphemeralCopy,
		UnprivilegedUserNamespace:   RuntimeValidationUserNamespaceRestricted,
		NetworkScope:                RuntimeValidationNetworkScopeHostLoopback,
		VCSMetadata:                 RuntimeValidationVCSMetadataExcluded,
		NestedCommandScope:          RuntimeValidationNestedCommandScopeExcludedHarness,
		BehaviorCoverageObservation: RuntimeValidationCoverageObservationInProcessOrBuiltChild,
		ProcessEnvironment:          RuntimeValidationProcessEnvironmentSanitizedEphemeralHome,
		ExternalExecutionScope:      RuntimeValidationExternalExecutionLocalWorkspaceOnly,
		WorkspaceMutation:           RuntimeValidationWorkspaceMutationReadOnlyEphemeralCopy,
	}
	withEnv.InputReview.Hash = StableRuntimeValidationInputReviewSubjectHash(*withEnv.InputReview, withEnv)
	if withEnv.InputReview.Hash == baseHash {
		t.Fatal("executionEnvironment did not participate in frozen subject hash")
	}
	altEnv := withEnv.Clone()
	altEnv.InputReview.ExecutionPlan.ExecutionEnvironment.ProcessEnvironment = RuntimeValidationProcessEnvironmentInheritedHost
	if StableRuntimeValidationInputReviewSubjectHash(*altEnv.InputReview, altEnv) == withEnv.InputReview.Hash {
		t.Fatal("ProcessEnvironment did not participate in frozen subject hash")
	}
	if err := withEnv.InputReview.ValidateAgainstBinding(withEnv); err != nil {
		t.Fatalf("valid executionEnvironment rejected: %v", err)
	}
	clonedEnv := withEnv.InputReview.ExecutionPlan.Clone()
	clonedEnv.ExecutionEnvironment.UnprivilegedUserNamespace = RuntimeValidationUserNamespaceAllowed
	if withEnv.InputReview.ExecutionPlan.ExecutionEnvironment.UnprivilegedUserNamespace != RuntimeValidationUserNamespaceRestricted {
		t.Fatal("ExecutionPlan.Clone aliased ExecutionEnvironment")
	}
	for _, arm := range []string{"timeout", "unbound-deadline", "missing-check", "unknown-check", "duplicate-stage", "weaken-stage", "command", "instrumentation", "env-privilege", "env-userns", "env-vcs", "env-nested", "env-coverage", "env-process-env", "env-process-env-empty", "env-external-scope", "env-external-scope-empty", "env-workspace-mutation", "env-workspace-mutation-empty"} {
		t.Run(arm, func(t *testing.T) {
			v := b.Clone()
			if strings.HasPrefix(arm, "env-") {
				v = withEnv.Clone()
			}
			p := v.InputReview.ExecutionPlan
			switch arm {
			case "timeout":
				p.TimeoutMillis++
			case "unbound-deadline":
				v.InputReview.Recipe = nil
			case "missing-check":
				p.Stages[0].RequiredCheckRefs = nil
			case "unknown-check":
				p.Stages[0].RequiredCheckRefs = []string{"unknown"}
			case "duplicate-stage":
				p.Stages = append(p.Stages, p.Stages[0])
			case "weaken-stage":
				p.Stages[0].Identity.RequireTests = false
			case "command":
				p.Stages[0].Args[0] = "different"
			case "instrumentation":
				p.Stages[0].Instrumentation[0] = "different"
			case "env-privilege":
				p.ExecutionEnvironment.ProcessPrivilege = "privileged"
			case "env-userns":
				p.ExecutionEnvironment.UnprivilegedUserNamespace = "bogus"
			case "env-vcs":
				p.ExecutionEnvironment.VCSMetadata = "bogus"
			case "env-nested":
				p.ExecutionEnvironment.NestedCommandScope = "bogus"
			case "env-coverage":
				p.ExecutionEnvironment.BehaviorCoverageObservation = "bogus"
			case "env-process-env":
				p.ExecutionEnvironment.ProcessEnvironment = "bogus"
			case "env-process-env-empty":
				p.ExecutionEnvironment.ProcessEnvironment = ""
			case "env-external-scope":
				p.ExecutionEnvironment.ExternalExecutionScope = "bogus"
			case "env-external-scope-empty":
				p.ExecutionEnvironment.ExternalExecutionScope = ""
			case "env-workspace-mutation":
				p.ExecutionEnvironment.WorkspaceMutation = "bogus"
			case "env-workspace-mutation-empty":
				p.ExecutionEnvironment.WorkspaceMutation = ""
			}
			if v.InputReview.ValidateAgainstBinding(v) == nil {
				t.Fatal("changed method retained original subject identity")
			}
			if arm != "command" && arm != "instrumentation" {
				v.InputReview.Hash = StableRuntimeValidationInputReviewSubjectHash(*v.InputReview, v)
				if v.InputReview.ValidateAgainstBinding(v) == nil {
					t.Fatal("self hash bypassed method/obligation invariant")
				}
			}
			if err := frozen.InputReview.ValidateAgainstBinding(frozen); err != nil || !reflect.DeepEqual(b, frozen) {
				t.Fatal("clone/new method mutated frozen input", err)
			}
		})
	}
}
