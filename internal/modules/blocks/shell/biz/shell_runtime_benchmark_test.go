package shell

import (
	"context"
	"github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain"
	"testing"
)

var runtimeShellBenchmarkResult toolchain.CommandResult

func BenchmarkRuntimeAdapterExecuteBoundedCommand(b *testing.B) {
	request := toolchain.CommandRequest{
		WorkspaceDeliverableDirectory: b.TempDir(),
		Command:                       "true",
	}
	adapter := NewRuntimeAdapter()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		result, err := adapter.ExecuteOperation(context.Background(), request)
		if err != nil || result.Status != "completed" || result.ExitCode != 0 {
			b.Fatalf("bounded command result = %+v err=%v", result, err)
		}
		runtimeShellBenchmarkResult = result
	}
}
