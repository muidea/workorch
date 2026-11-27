package llm

import (
	"encoding/json"
	"fmt"
	rc "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
	"reflect"
	"strings"
	"testing"
)

func TestChangeReviewValueReferencesPreserveEveryOriginalParameter(t *testing.T) {
	current, baseline, intermediate := strings.Repeat("当前原文\r\n", 100), strings.Repeat("前像\r\n", 100), strings.Repeat("中间版本\r\n", 100)
	original := &rc.RuntimeChangeReviewContext{Current: []rc.RuntimeValidationInputReviewFile{{TargetRef: "a", Content: current, ContentHash: rc.RuntimeValidationInputContentHash(current)}, {TargetRef: "b", Content: current, ContentHash: rc.RuntimeValidationInputContentHash(current)}}, Changes: []rc.RuntimeChangeReviewOperation{
		{TargetRef: "a", Baseline: &rc.RuntimeValidationInputReviewFile{TargetRef: "a", Content: baseline, ContentHash: rc.RuntimeValidationInputContentHash(baseline)}, Operation: rc.RuntimeOperation{Parameters: []rc.OperationParameter{{Name: "opaque-left", String: &baseline}, {Name: "opaque-right", String: &intermediate}}}},
		{TargetRef: "a", Baseline: &rc.RuntimeValidationInputReviewFile{TargetRef: "a", Content: intermediate, ContentHash: rc.RuntimeValidationInputContentHash(intermediate)}, Operation: rc.RuntimeOperation{Parameters: []rc.OperationParameter{{Name: "old", String: &intermediate}, {Name: "new", String: &current}}}},
	}}
	c := original.Clone()
	baselineRefs, refs := compactChangeReviewBaselinesAndValues(c, nil)
	if len(baselineRefs) != 1 || baselineRefs[0].Change != 1 || baselineRefs[0].SourceKind != "parameter" || baselineRefs[0].SourceIndex != 0 || baselineRefs[0].SourceParameter != 1 || c.Changes[1].Baseline.Content != "" {
		t.Fatal("did not compact duplicate baseline against earlier parameter", baselineRefs)
	}
	if len(refs) != 3 || refs[0].SourceKind != "baseline" || refs[1].SourceKind != "parameter" || refs[2].SourceKind != "current" {
		t.Fatal("did not share exact typed bodies", refs)
	}
	before, _ := json.Marshal(original)
	compressed, _ := json.Marshal(struct {
		Context      any
		BaselineRefs any
		Refs         any
	}{c, baselineRefs, refs})
	if len(compressed) >= len(before) {
		t.Fatal("reference overhead defeated large-value reuse")
	}
	if err := expandChangeReviewBaselinesAndValues(c, baselineRefs, refs, nil); err != nil || !reflect.DeepEqual(c, original) {
		t.Fatal("lossy roundtrip", err)
	}
	for _, name := range []string{"duplicate", "unordered", "foreign-target", "cycle", "baseline-cycle", "baseline-foreign-source", "baseline-lost-content", "missing-source", "mixed-value", "changed-source", "unknown-kind"} {
		t.Run(name, func(t *testing.T) {
			v := original.Clone()
			b, r := compactChangeReviewBaselinesAndValues(v, nil)
			switch name {
			case "duplicate":
				r = append(r, r[len(r)-1])
			case "unordered":
				r[0], r[1] = r[1], r[0]
			case "foreign-target":
				r[2].SourceIndex = 1
			case "cycle":
				r[1].SourceIndex = r[1].Change
			case "baseline-cycle":
				b[0].SourceIndex = b[0].Change
			case "baseline-foreign-source":
				b[0].SourceKind = "path"
				b[0].Source = "C3.workContext.content.snapshots[0].Content"
				b[0].SourceIndex = 0
				b[0].SourceParameter = 0
			case "baseline-lost-content":
				b = nil
			case "missing-source":
				v.Changes[0].Baseline = nil
			case "mixed-value":
				v.Changes[r[0].Change].Operation.Parameters[r[0].Parameter].String = &current
			case "changed-source":
				v.Changes[0].Baseline.Content += "altered"
			case "unknown-kind":
				r[0].SourceKind = "external"
			}
			err := expandChangeReviewBaselinesAndValues(v, b, r, nil)
			if name == "baseline-lost-content" {
				if reflect.DeepEqual(v, original) {
					t.Fatal("baseline stayed inline without ref")
				}
				return
			}
			if err == nil {
				t.Fatal("invalid local reference accepted")
			}
		})
	}
	after, _ := json.Marshal(original)
	if string(after) != string(before) {
		t.Fatal("original corpus mutated")
	}
}

func TestChangeReviewBaselineAndParameterPathSources(t *testing.T) {
	corpus := strings.Repeat("历史基线与提交参数原文\r\n", 100)
	hash := rc.RuntimeValidationInputContentHash(corpus)
	original := &rc.RuntimeChangeReviewContext{
		Changes: []rc.RuntimeChangeReviewOperation{
			{
				TargetRef: "pkg/a.go",
				Baseline:  &rc.RuntimeValidationInputReviewFile{TargetRef: "pkg/a.go", Content: corpus, ContentHash: hash},
				Operation: rc.RuntimeOperation{Parameters: []rc.OperationParameter{{Name: "oldText", String: &corpus}}},
			},
		},
	}
	sources := []runtimeChangeReviewBodySource{{
		ref:  "C3.manifest.validationGenerationContexts[0].context.Files[0].content",
		file: rc.RuntimeValidationInputReviewFile{TargetRef: "pkg/a.go", ContentHash: hash, Content: corpus},
	}}
	c := original.Clone()
	bRefs, vRefs := compactChangeReviewBaselinesAndValues(c, sources)
	if len(bRefs) != 1 || bRefs[0].SourceKind != "path" || len(vRefs) != 1 || vRefs[0].SourceKind != "path" {
		t.Fatalf("expected path compaction for baseline and parameter, got b=%+v v=%+v", bRefs, vRefs)
	}
	if c.Changes[0].Baseline.Content != "" || c.Changes[0].Operation.Parameters[0].String != nil {
		t.Fatal("baseline or parameter not compacted")
	}
	if err := expandChangeReviewBaselinesAndValues(c, bRefs, vRefs, sources); err != nil || !reflect.DeepEqual(c, original) {
		t.Fatalf("path expansion failed: %v", err)
	}
}

func TestChangeReviewValueReferencesUTF8SubslicesAndBoundaries(t *testing.T) {
	prefix := "头部说明：前置上下文内容。\n"
	suffix := "\n尾部注记：后置约束文本。"
	curSub := "当前目标片段：" + strings.Repeat("多字节字符αβγ。", 32)
	curFull := prefix + curSub + suffix

	baseSub := "基线核心段落：" + strings.Repeat("历史对照文本。", 32)
	baseFull := prefix + "唯一基线前缀\n" + baseSub + suffix

	pathSub := "生成来源片段：" + strings.Repeat("契约原文内容。", 32)
	pathFull := prefix + "唯一生成前缀\n" + pathSub + suffix
	pathHash := rc.RuntimeValidationInputContentHash(pathFull)

	paramSub1 := "早期参数片段一：" + strings.Repeat("同轮防自引用片段。", 32)
	paramSub2 := "早期参数片段二：" + strings.Repeat("跨轮增量引用片段。", 32)
	paramFull := "参数头部边界\n" + paramSub1 + "\n分隔\n" + paramSub2 + "\n参数尾部边界"

	op0 := rc.RuntimeOperation{
		ID:         "op-0",
		Kind:       rc.StepKindFileEdit,
		TargetRefs: []string{"doc.txt"},
		Parameters: []rc.OperationParameter{
			{Name: "fromCurrent", String: &curSub},
			{Name: "fromPath", String: &pathSub},
		},
	}
	op1 := rc.RuntimeOperation{
		ID:         "op-1",
		Kind:       rc.StepKindFileEdit,
		TargetRefs: []string{"doc.txt"},
		Parameters: []rc.OperationParameter{
			{Name: "fromOwnBaseline", String: &baseSub},
		},
	}
	op2 := rc.RuntimeOperation{
		ID:         "op-2",
		Kind:       rc.StepKindFileEdit,
		TargetRefs: []string{"doc.txt"},
		Parameters: []rc.OperationParameter{
			{Name: "keptInline", String: &paramFull},
			{Name: "sameChangeSub", String: &paramSub1},
		},
	}
	op3 := rc.RuntimeOperation{
		ID:         "op-3",
		Kind:       rc.StepKindFileEdit,
		TargetRefs: []string{"doc.txt"},
		Parameters: []rc.OperationParameter{
			{Name: "fromEarlierParam", String: &paramSub2},
		},
	}

	original := &rc.RuntimeChangeReviewContext{
		Current: []rc.RuntimeValidationInputReviewFile{{
			TargetRef:   "doc.txt",
			Content:     curFull,
			ContentHash: rc.RuntimeValidationInputContentHash(curFull),
		}},
		Changes: []rc.RuntimeChangeReviewOperation{
			{TargetRef: "doc.txt", OperationID: op0.ID, Operation: op0, OperationHash: rc.StableRuntimeOperationHash(op0)},
			{
				TargetRef: "doc.txt", OperationID: op1.ID, Operation: op1, OperationHash: rc.StableRuntimeOperationHash(op1),
				Baseline: &rc.RuntimeValidationInputReviewFile{TargetRef: "doc.txt", Content: baseFull, ContentHash: rc.RuntimeValidationInputContentHash(baseFull)},
			},
			{TargetRef: "doc.txt", OperationID: op2.ID, Operation: op2, OperationHash: rc.StableRuntimeOperationHash(op2)},
			{TargetRef: "doc.txt", OperationID: op3.ID, Operation: op3, OperationHash: rc.StableRuntimeOperationHash(op3)},
		},
	}

	sources := []runtimeChangeReviewBodySource{{
		ref:  "C3.manifest.validationGenerationContexts[0].context.Files[0].content",
		file: rc.RuntimeValidationInputReviewFile{TargetRef: "doc.txt", Content: pathFull, ContentHash: pathHash},
	}}

	c := original.Clone()
	bRefs, vRefs := compactChangeReviewBaselinesAndValues(c, sources)
	if len(bRefs) != 0 {
		t.Fatalf("unexpected baselineRefs: %+v", bRefs)
	}
	// op0[0]=current subslice, op0[1]=path subslice, op1[0]=baseline subslice,
	// op2[1] must NOT self-reference op2[0], op3[0]=parameter(2,0) subslice.
	if len(vRefs) != 4 {
		t.Fatalf("expected 4 UTF-8 subslice refs, got %+v", vRefs)
	}
	wantKinds := []string{"current", "path", "baseline", "parameter"}
	for i, wantKind := range wantKinds {
		if vRefs[i].SourceKind != wantKind || vRefs[i].Start <= 0 || vRefs[i].End <= vRefs[i].Start {
			t.Fatalf("ref[%d] = %+v, want SourceKind=%s with positive slice bounds", i, vRefs[i], wantKind)
		}
	}
	if vRefs[3].Change != 3 || vRefs[3].SourceIndex != 2 || vRefs[3].SourceParameter != 0 {
		t.Fatalf("earlier parameter slice ref = %+v, want change=3 sourceIndex=2 sourceParameter=0", vRefs[3])
	}
	if c.Changes[2].Operation.Parameters[1].String == nil || *c.Changes[2].Operation.Parameters[1].String != paramSub1 {
		t.Fatalf("same-change parameter was unexpectedly self-referenced: %+v", vRefs)
	}

	before, _ := json.Marshal(original)
	compacted, _ := json.Marshal(struct {
		Context any
		Refs    any
	}{c, vRefs})
	if len(compacted) >= len(before) {
		t.Fatalf("subslice compaction did not reduce payload bytes: compacted=%d before=%d", len(compacted), len(before))
	}

	if err := expandChangeReviewBaselinesAndValues(c, bRefs, vRefs, sources); err != nil || !reflect.DeepEqual(c, original) {
		t.Fatalf("subslice roundtrip failed: err=%v equal=%v", err, reflect.DeepEqual(c, original))
	}
	for i, ch := range c.Changes {
		if rc.StableRuntimeOperationHash(ch.Operation) != ch.OperationHash {
			t.Fatalf("change[%d] OperationHash mismatch after UTF-8 subslice expand", i)
		}
	}

	midRuneStart := len("头部说明") + 1 // splits multi-byte rune '：'
	midRuneEnd := len(curFull) - 1  // splits trailing '。'
	for _, tc := range []struct {
		name   string
		mutate func([]runtimeChangeReviewValueRef)
	}{
		{"negative start", func(refs []runtimeChangeReviewValueRef) { refs[0].Start = -1 }},
		{"negative end", func(refs []runtimeChangeReviewValueRef) { refs[0].End = -1 }},
		{"start without end", func(refs []runtimeChangeReviewValueRef) { refs[0].Start = 5; refs[0].End = 0 }},
		{"start equals end", func(refs []runtimeChangeReviewValueRef) { refs[0].Start = 10; refs[0].End = 10 }},
		{"start greater than end", func(refs []runtimeChangeReviewValueRef) { refs[0].Start = 20; refs[0].End = 10 }},
		{"end beyond length", func(refs []runtimeChangeReviewValueRef) { refs[0].End = len(curFull) + 1 }},
		{"full range explicit", func(refs []runtimeChangeReviewValueRef) { refs[0].Start = 0; refs[0].End = len(curFull) }},
		{"mid-rune start", func(refs []runtimeChangeReviewValueRef) { refs[0].Start = midRuneStart }},
		{"mid-rune end", func(refs []runtimeChangeReviewValueRef) { refs[0].End = midRuneEnd }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			badCtx := original.Clone()
			badB, badV := compactChangeReviewBaselinesAndValues(badCtx, sources)
			tc.mutate(badV)
			if err := expandChangeReviewBaselinesAndValues(badCtx, badB, badV, sources); err == nil {
				t.Fatalf("invalid UTF-8 subslice case %q accepted", tc.name)
			}
		})
	}
}

func TestChangeReviewValueRefMultiSegmentRoundtripAndChainedEdits(t *testing.T) {
	baseLines := make([]string, 80)
	for i := range baseLines {
		baseLines[i] = fmt.Sprintf("func modLine%03d() string { return \"原始多字节文本-%03d\" }", i, i)
	}
	curBody := strings.Join(baseLines, "\n") + "\n"
	edit1Lines := append([]string(nil), baseLines...)
	edit1Lines[35] = "func modLine035() string { return \"第一轮中间行修改\" }"
	op0Val := strings.Join(edit1Lines, "\n") + "\n"

	edit2Lines := append([]string(nil), edit1Lines...)
	edit2Lines[60] = "func modLine060() string { return \"第二轮链式中间行修改\" }"
	op1Val := strings.Join(edit2Lines, "\n") + "\n"

	op0 := rc.RuntimeOperation{
		ID:         "op-0",
		Kind:       rc.StepKindFileWrite,
		Parameters: []rc.OperationParameter{{Name: "content", String: &op0Val}},
	}
	op1 := rc.RuntimeOperation{
		ID:         "op-1",
		Kind:       rc.StepKindFileWrite,
		Parameters: []rc.OperationParameter{{Name: "content", String: &op1Val}},
	}
	original := &rc.RuntimeChangeReviewContext{
		Current: []rc.RuntimeValidationInputReviewFile{{
			TargetRef:   "pkg/mod.go",
			Content:     curBody,
			ContentHash: rc.RuntimeValidationInputContentHash(curBody),
		}},
		Changes: []rc.RuntimeChangeReviewOperation{
			{TargetRef: "pkg/mod.go", Operation: op0, OperationHash: rc.StableRuntimeOperationHash(op0)},
			{TargetRef: "pkg/mod.go", Operation: op1, OperationHash: rc.StableRuntimeOperationHash(op1)},
		},
	}

	c := original.Clone()
	bRefs, vRefs := compactChangeReviewBaselinesAndValues(c, nil)
	if len(bRefs) != 0 || len(vRefs) != 2 {
		t.Fatalf("expected 2 compacted valueRefs, got b=%d v=%+v", len(bRefs), vRefs)
	}
	for i, r := range vRefs {
		if len(r.Segments) == 0 || r.Start != 0 || r.End != 0 || c.Changes[i].Operation.Parameters[0].String != nil {
			t.Fatalf("change[%d] did not use multi-segment compaction: ref=%+v param=%+v", i, r, c.Changes[i].Operation.Parameters[0])
		}
	}
	if vRefs[1].SourceKind != "parameter" || vRefs[1].SourceIndex != 0 {
		t.Fatalf("expected second middle-line edit to delta-chain from change[0] parameter, got %+v", vRefs[1])
	}

	before, _ := json.Marshal(original)
	afterCompact, _ := json.Marshal(struct {
		Context any
		Refs    any
	}{c, vRefs})
	if len(afterCompact)*3 >= len(before)*2 {
		t.Fatalf("multi-segment compaction did not substantially shrink payload: compacted=%d before=%d", len(afterCompact), len(before))
	}

	if err := expandChangeReviewBaselinesAndValues(c, bRefs, vRefs, nil); err != nil || !reflect.DeepEqual(c, original) {
		t.Fatalf("multi-segment chained expand mismatch: err=%v equal=%v", err, reflect.DeepEqual(c, original))
	}
	for i, ch := range c.Changes {
		if rc.StableRuntimeOperationHash(ch.Operation) != ch.OperationHash {
			t.Fatalf("change[%d] OperationHash mismatch after segment expand", i)
		}
	}

	midRuneOffset := strings.Index(curBody, "原始多字节文本") + 1
	for _, tc := range []struct {
		name   string
		mutate func(*[]runtimeChangeReviewValueRef)
	}{
		{"segments plus start", func(refs *[]runtimeChangeReviewValueRef) { (*refs)[0].Start = 1 }},
		{"segments plus end", func(refs *[]runtimeChangeReviewValueRef) { (*refs)[0].End = 5 }},
		{"oob segment", func(refs *[]runtimeChangeReviewValueRef) {
			(*refs)[0].Segments = []runtimeLocalTextSegment{{Start: 0, End: len(curBody) + 1}}
		}},
		{"mid utf8 rune segment", func(refs *[]runtimeChangeReviewValueRef) {
			(*refs)[0].Segments = []runtimeLocalTextSegment{{Start: 0, End: midRuneOffset}}
		}},
		{"duplicate parameter ref", func(refs *[]runtimeChangeReviewValueRef) {
			*refs = append([]runtimeChangeReviewValueRef{(*refs)[0], (*refs)[0]}, (*refs)[1])
		}},
		{"unordered parameter", func(refs *[]runtimeChangeReviewValueRef) {
			(*refs)[0].Parameter = 1
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			badCtx := original.Clone()
			badB, badV := compactChangeReviewBaselinesAndValues(badCtx, nil)
			tc.mutate(&badV)
			if err := expandChangeReviewBaselinesAndValues(badCtx, badB, badV, nil); err == nil {
				t.Fatalf("tampered multi-segment valueRef case %q was accepted", tc.name)
			}
		})
	}
}
