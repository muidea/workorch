package golang

import (
	"os"
	"runtime"
	"testing"

	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestGoTestJSONOutputEventCannotForgeNativePass(t *testing.T) {
	observation := goTestJSONValidationObservation(
		`{"Action":"output","Test":"TestWorkOrchCWI_FAKE","Output":"{\"Action\":\"pass\",\"Test\":\"TestWorkOrchCWI_FAKE\"}"}`,
		"",
	)
	if len(observation.ExecutedChecks) != 0 || len(observation.PassedChecks) != 0 || len(observation.FailedChecks) != 0 || len(observation.SkippedChecks) != 0 {
		t.Fatalf("go test output event forged native pass: %+v", observation)
	}
}

func TestShellObserveValidationExecutionEnvironmentSysctlStates(t *testing.T) {
	if runtime.GOOS != "linux" {
		got := shellObserveValidationExecutionEnvironment(true)
		if got == nil || got.UnprivilegedUserNamespace != runtimecontract.RuntimeValidationUserNamespaceUnavailable {
			t.Fatalf("non-linux environment = %+v", got)
		}
		return
	}
	origRead := shellReadProcFile
	origStat := shellStatProcPath
	t.Cleanup(func() {
		shellReadProcFile = origRead
		shellStatProcPath = origStat
	})

	shellReadProcFile = (func(path string) ([]byte, error) {
		if path == "/proc/sys/kernel/apparmor_restrict_unprivileged_userns" {
			return []byte("1\n"), nil
		}
		return nil, os.ErrNotExist
	})
	if got := shellObserveValidationExecutionEnvironment(true); got.UnprivilegedUserNamespace != runtimecontract.RuntimeValidationUserNamespaceRestricted ||
		got.ProcessPrivilege != runtimecontract.RuntimeValidationProcessPrivilegeUnprivilegedHost ||
		got.WorkspaceIsolation != runtimecontract.RuntimeValidationWorkspaceIsolationEphemeralCopy ||
		got.NetworkScope != runtimecontract.RuntimeValidationNetworkScopeHostLoopback ||
		got.VCSMetadata != runtimecontract.RuntimeValidationVCSMetadataExcluded ||
		got.NestedCommandScope != runtimecontract.RuntimeValidationNestedCommandScopeExcludedHarness ||
		got.BehaviorCoverageObservation != runtimecontract.RuntimeValidationCoverageObservationInProcessOrBuiltChild ||
		got.ProcessEnvironment != runtimecontract.RuntimeValidationProcessEnvironmentSanitizedEphemeralHome ||
		got.ExternalExecutionScope != runtimecontract.RuntimeValidationExternalExecutionLocalWorkspaceOnly {
		t.Fatalf("restricted apparmor environment = %+v", got)
	}
	if got := shellObserveValidationExecutionEnvironment(false); got.BehaviorCoverageObservation != runtimecontract.RuntimeValidationCoverageObservationNotRequired {
		t.Fatalf("artifact coverage observation = %+v", got)
	}

	shellReadProcFile = (func(path string) ([]byte, error) {
		if path == "/proc/sys/kernel/unprivileged_userns_clone" {
			return []byte("0\n"), nil
		}
		return nil, os.ErrNotExist
	})
	if got := shellObserveValidationExecutionEnvironment(true); got.UnprivilegedUserNamespace != runtimecontract.RuntimeValidationUserNamespaceRestricted {
		t.Fatalf("clone=0 environment = %+v", got)
	}

	shellReadProcFile = (func(path string) ([]byte, error) {
		if path == "/proc/sys/kernel/apparmor_restrict_unprivileged_userns" {
			return []byte("0\n"), nil
		}
		return nil, os.ErrNotExist
	})
	if got := shellObserveValidationExecutionEnvironment(true); got.UnprivilegedUserNamespace != runtimecontract.RuntimeValidationUserNamespaceAllowed {
		t.Fatalf("allowed sysctl environment = %+v", got)
	}

	shellReadProcFile = (func(string) ([]byte, error) { return nil, os.ErrNotExist })
	shellStatProcPath = (func(string) (os.FileInfo, error) { return nil, os.ErrNotExist })
	if got := shellObserveValidationExecutionEnvironment(true); got.UnprivilegedUserNamespace != runtimecontract.RuntimeValidationUserNamespaceUnavailable {
		t.Fatalf("unavailable sysctl/ns environment = %+v", got)
	}
}
