package llm

import (
	"fmt"
	"strings"
	"testing"
)

func TestLocalTextSegmentsRoundtripAndRejectTampering(t *testing.T) {
	baseLines := make([]string, 80)
	for i := range baseLines {
		baseLines[i] = fmt.Sprintf("func line%03d() string { return \"中文样本-%03d\" }", i, i)
	}
	source := strings.Join(baseLines, "\n") + "\n"

	t.Run("single_and_multi_hunk_utf8", func(t *testing.T) {
		targetLines := append([]string(nil), baseLines...)
		targetLines[5] = "func line005_edited() string { return \"更新一行\" }"
		targetLines[42] = "func line042_edited() string { return \"第二处修改\" }"
		targetLines = append(targetLines[:60], append([]string{"// 新增一段注释", "var added = true"}, targetLines[60:]...)...)
		target := strings.Join(targetLines, "\n") + "\n"

		segs, ok := buildLocalTextSegments(source, target)
		if !ok || len(segs) < 3 {
			t.Fatalf("expected multi-segment reconstruction, ok=%v len=%d", ok, len(segs))
		}
		restored, err := expandLocalTextSegments(source, segs)
		if err != nil || restored != target {
			t.Fatalf("roundtrip mismatch: err=%v equal=%v", err, restored == target)
		}
	})

	t.Run("crlf_and_no_trailing_newline", func(t *testing.T) {
		crlfSource := strings.Join(baseLines, "\r\n")
		crlfTargetLines := append([]string(nil), baseLines...)
		crlfTargetLines[10] = "changed crlf line without newline at eof"
		crlfTarget := strings.Join(crlfTargetLines, "\r\n")

		segs, ok := buildLocalTextSegments(crlfSource, crlfTarget)
		if !ok {
			t.Fatal("expected CRLF target without trailing newline to segment")
		}
		restored, err := expandLocalTextSegments(crlfSource, segs)
		if err != nil || restored != crlfTarget {
			t.Fatalf("CRLF roundtrip mismatch: err=%v equal=%v", err, restored == crlfTarget)
		}
	})

	t.Run("reject_invalid_segments", func(t *testing.T) {
		// Find a multi-byte CJK character byte offset inside source.
		idx := strings.Index(source, "中文")
		if idx < 0 {
			t.Fatal("missing CJK marker")
		}
		cases := []struct {
			name string
			segs []runtimeLocalTextSegment
		}{
			{"empty", nil},
			{"mixed", []runtimeLocalTextSegment{{Start: 0, End: 5, Text: "abc"}}},
			{"zero_slice", []runtimeLocalTextSegment{{Start: 0, End: 0}}},
			{"negative", []runtimeLocalTextSegment{{Start: -1, End: 5}}},
			{"inverted", []runtimeLocalTextSegment{{Start: 10, End: 5}}},
			{"oob", []runtimeLocalTextSegment{{Start: 0, End: len(source) + 1}}},
			{"mid_utf8_rune", []runtimeLocalTextSegment{{Start: 0, End: idx + 1}}},
			{"no_slice_literal_only", []runtimeLocalTextSegment{{Text: "pure literal"}}},
		}
		for _, tc := range cases {
			if _, err := expandLocalTextSegments(source, tc.segs); err == nil {
				t.Fatalf("case %s unexpectedly accepted invalid segments %+v", tc.name, tc.segs)
			}
		}
	})
}
