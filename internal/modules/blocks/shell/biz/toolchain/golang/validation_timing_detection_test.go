package golang

import "testing"

func TestShellGoSourcesMeasureLatencyDistribution(t *testing.T) {
	positive := map[string][]byte{
		"input_test.go": []byte(`package project
import (
	"testing"
	"time"
)
func TestLatency(t *testing.T) {
	samples := make([]time.Duration, 10)
	start := time.Now()
	samples[0] = time.Since(start)
	if samples[0] > 20*time.Millisecond { t.Fatal("slow") }
}
`),
	}
	if !shellGoSourcesMeasureLatencyDistribution(positive) {
		t.Fatal("expected latency distribution package to return true")
	}

	aliased := map[string][]byte{
		"helper.go": []byte(`package project
import t2 "time"
func delta(a, b t2.Time) []t2.Duration { return []t2.Duration{b.Sub(a)} }
`),
		"input_test.go": []byte(`package project
import ("testing"; clk "time")
func TestLatency(t *testing.T) { _ = clk.Microsecond }
`),
	}
	if !shellGoSourcesMeasureLatencyDistribution(aliased) {
		t.Fatal("expected aliased time import across package files to return true")
	}

	cases := map[string]map[string][]byte{
		"ordinary_functional": {
			"input_test.go": []byte("package project\nimport \"testing\"\nfunc TestOK(t *testing.T){}\n"),
		},
		"timeout_only_without_slice": {
			"input_test.go": []byte(`package project
import ("testing"; "time")
func TestTimeout(t *testing.T) {
	select { case <-time.After(10*time.Millisecond): }
}
`),
		},
		"duration_slice_without_elapsed_call": {
			"input_test.go": []byte(`package project
import ("testing"; "time")
func TestConfig(t *testing.T) {
	_ = []time.Duration{5 * time.Millisecond}
}
`),
		},
		"seconds_unit_only": {
			"input_test.go": []byte(`package project
import ("testing"; "time")
func TestCoarse(t *testing.T) {
	s := []time.Duration{time.Since(time.Now())}
	if s[0] > 2*time.Second { t.Fatal("slow") }
}
`),
		},
		"parse_error_fail_closed": {
			"input_test.go": []byte("package project\nfunc Broken(\n"),
		},
		"dot_import_fail_closed": {
			"input_test.go": []byte("package project\nimport . \"time\"\nvar _ = []Duration{Millisecond}\n"),
		},
	}
	for name, files := range cases {
		t.Run(name, func(t *testing.T) {
			if shellGoSourcesMeasureLatencyDistribution(files) {
				t.Fatalf("case %s unexpectedly matched latency distribution", name)
			}
		})
	}
}
