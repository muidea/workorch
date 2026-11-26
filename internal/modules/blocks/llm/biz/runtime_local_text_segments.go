package llm

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	localTextSegmentMinBytes = 256
	localTextSegmentMaxDiff  = 2048
)

type runtimeLocalTextSegment struct {
	Start int    `json:"start,omitempty"`
	End   int    `json:"end,omitempty"`
	Text  string `json:"text,omitempty"`
}

func expandLocalTextSegments(source string, segments []runtimeLocalTextSegment) (string, error) {
	if source == "" || len(segments) == 0 {
		return "", fmt.Errorf("local text segments require non-empty source and segments")
	}
	var b strings.Builder
	estimated := 0
	for _, seg := range segments {
		if seg.Text != "" {
			estimated += len(seg.Text)
		} else if seg.End > seg.Start && seg.Start >= 0 {
			estimated += seg.End - seg.Start
		}
	}
	b.Grow(estimated)
	hasSlice := false
	for _, seg := range segments {
		if seg.Text != "" {
			if seg.Start != 0 || seg.End != 0 || !utf8.ValidString(seg.Text) {
				return "", fmt.Errorf("local text segment mixes literal text with slice bounds or invalid utf-8")
			}
			b.WriteString(seg.Text)
			continue
		}
		if seg.Start < 0 || seg.End <= seg.Start || seg.End > len(source) || !utf8.ValidString(source[seg.Start:seg.End]) {
			return "", fmt.Errorf("local text segment has invalid utf-8 slice bounds [%d:%d] for length %d", seg.Start, seg.End, len(source))
		}
		b.WriteString(source[seg.Start:seg.End])
		hasSlice = true
	}
	if !hasSlice {
		return "", fmt.Errorf("local text segments must reference at least one source slice")
	}
	return b.String(), nil
}

func buildLocalTextSegments(source, target string) ([]runtimeLocalTextSegment, bool) {
	if len(source) < localTextSegmentMinBytes || len(target) < localTextSegmentMinBytes ||
		source == target || !utf8.ValidString(source) || !utf8.ValidString(target) {
		return nil, false
	}
	srcLines, srcOffs := splitExactLines(source)
	dstLines, _ := splitExactLines(target)
	prefix := 0
	for prefix < len(srcLines) && prefix < len(dstLines) && srcLines[prefix] == dstLines[prefix] {
		prefix++
	}
	suffix := 0
	for len(srcLines)-suffix > prefix && len(dstLines)-suffix > prefix &&
		srcLines[len(srcLines)-1-suffix] == dstLines[len(dstLines)-1-suffix] {
		suffix++
	}
	if prefix == 0 && suffix == 0 && len(srcLines) > 0 && len(dstLines) > 0 {
		// Still run diff below in case middle lines match; self-check catches non-beneficial outputs.
	}

	var segs []runtimeLocalTextSegment
	appendSlice := func(start, end int) {
		if end <= start {
			return
		}
		if n := len(segs); n > 0 && segs[n-1].Text == "" && segs[n-1].End == start {
			segs[n-1].End = end
			return
		}
		segs = append(segs, runtimeLocalTextSegment{Start: start, End: end})
	}
	appendText := func(text string) {
		if text == "" {
			return
		}
		if n := len(segs); n > 0 && segs[n-1].Text != "" {
			segs[n-1].Text += text
			return
		}
		segs = append(segs, runtimeLocalTextSegment{Text: text})
	}

	if prefix > 0 {
		appendSlice(srcOffs[0], srcOffs[prefix])
	}
	srcMid := srcLines[prefix : len(srcLines)-suffix]
	dstMid := dstLines[prefix : len(dstLines)-suffix]
	srcMidOffs := srcOffs[prefix : len(srcLines)-suffix+1]
	if len(srcMid) == 0 {
		if len(dstMid) > 0 {
			appendText(strings.Join(dstMid, ""))
		}
	} else if len(dstMid) > 0 {
		ops, ok := myersLineDiffOps(srcMid, dstMid, localTextSegmentMaxDiff)
		if !ok {
			appendText(strings.Join(dstMid, ""))
		} else {
			for _, op := range ops {
				if op.equal {
					appendSlice(srcMidOffs[op.srcStart], srcMidOffs[op.srcEnd])
				} else {
					appendText(strings.Join(dstMid[op.dstStart:op.dstEnd], ""))
				}
			}
		}
	}
	if suffix > 0 {
		appendSlice(srcOffs[len(srcLines)-suffix], srcOffs[len(srcLines)])
	}

	if len(segs) == 0 {
		return nil, false
	}
	restored, err := expandLocalTextSegments(source, segs)
	if err != nil || restored != target {
		return nil, false
	}
	return segs, true
}

func splitExactLines(s string) ([]string, []int) {
	if s == "" {
		return nil, []int{0}
	}
	lines := make([]string, 0, strings.Count(s, "\n")+1)
	offs := make([]int, 1, strings.Count(s, "\n")+2)
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			lines = append(lines, s[start:i+1])
			start = i + 1
			offs = append(offs, start)
		}
	}
	if start < len(s) {
		lines = append(lines, s[start:])
		offs = append(offs, len(s))
	}
	return lines, offs
}

type myersDiffSpan struct {
	equal    bool
	srcStart int
	srcEnd   int
	dstStart int
	dstEnd   int
}

func myersLineDiffOps(src, dst []string, maxD int) ([]myersDiffSpan, bool) {
	n, m := len(src), len(dst)
	if n == 0 && m == 0 {
		return nil, true
	}
	limit := n + m
	if maxD > 0 && limit > maxD {
		limit = maxD
	}
	offset := limit
	v := make([]int, 2*limit+1)
	trace := make([][]int, 0, min(limit+1, 64))
	foundD := -1
	for d := 0; d <= limit; d++ {
		trace = append(trace, slices.Clone(v))
		for k := -d; k <= d; k += 2 {
			var x int
			if k == -d || (k != d && v[k-1+offset] < v[k+1+offset]) {
				x = v[k+1+offset]
			} else {
				x = v[k-1+offset] + 1
			}
			y := x - k
			for x < n && y < m && src[x] == dst[y] {
				x++
				y++
			}
			v[k+offset] = x
			if x >= n && y >= m {
				foundD = d
				break
			}
		}
		if foundD >= 0 {
			break
		}
	}
	if foundD < 0 {
		return nil, false
	}

	var spans []myersDiffSpan
	pushSpan := func(span myersDiffSpan) {
		if len(spans) > 0 {
			last := &spans[len(spans)-1]
			if span.equal && last.equal && span.srcEnd == last.srcStart {
				last.srcStart = span.srcStart
				return
			}
			if !span.equal && !last.equal && span.dstEnd == last.dstStart {
				last.dstStart = span.dstStart
				return
			}
		}
		spans = append(spans, span)
	}

	x, y := n, m
	for d := foundD; d > 0; d-- {
		prevV := trace[d]
		k := x - y
		var prevK int
		if k == -d || (k != d && prevV[k-1+offset] < prevV[k+1+offset]) {
			prevK = k + 1
		} else {
			prevK = k - 1
		}
		prevX := prevV[prevK+offset]
		prevY := prevX - prevK
		for x > prevX && y > prevY {
			pushSpan(myersDiffSpan{equal: true, srcStart: x - 1, srcEnd: x})
			x--
			y--
		}
		if prevX == x && prevY < y {
			pushSpan(myersDiffSpan{equal: false, dstStart: prevY, dstEnd: y})
		}
		x, y = prevX, prevY
	}
	if x > 0 && y > 0 {
		pushSpan(myersDiffSpan{equal: true, srcStart: 0, srcEnd: x})
	}
	slices.Reverse(spans)
	return spans, true
}
