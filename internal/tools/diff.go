package tools

import (
	"fmt"
	"strings"
)

// UnifiedDiff produces a compact unified diff between oldText and newText for preview display.
func UnifiedDiff(path, oldText, newText string) string {
	if oldText == newText {
		return ""
	}
	oldLines := splitLines(oldText)
	newLines := splitLines(newText)

	// Trim common prefix and suffix for crisp hunks.
	prefix := 0
	for prefix < len(oldLines) && prefix < len(newLines) && oldLines[prefix] == newLines[prefix] {
		prefix++
	}
	oldEnd := len(oldLines)
	newEnd := len(newLines)
	for oldEnd > prefix && newEnd > prefix && oldLines[oldEnd-1] == newLines[newEnd-1] {
		oldEnd--
		newEnd--
	}

	const ctxLines = 3
	start := prefix - ctxLines
	if start < 0 {
		start = 0
	}
	oEndCtx := oldEnd + ctxLines
	if oEndCtx > len(oldLines) {
		oEndCtx = len(oldLines)
	}
	nEndCtx := newEnd + ctxLines
	if nEndCtx > len(newLines) {
		nEndCtx = len(newLines)
	}

	var b strings.Builder
	fmt.Fprintf(&b, "--- a/%s\n+++ b/%s\n", path, path)
	fmt.Fprintf(&b, "@@ -%d,%d +%d,%d @@\n", start+1, oEndCtx-start, start+1, nEndCtx-start)
	for i := start; i < prefix; i++ {
		b.WriteByte(' ')
		b.WriteString(oldLines[i])
		b.WriteByte('\n')
	}
	for i := prefix; i < oldEnd; i++ {
		b.WriteByte('-')
		b.WriteString(oldLines[i])
		b.WriteByte('\n')
	}
	for i := prefix; i < newEnd; i++ {
		b.WriteByte('+')
		b.WriteString(newLines[i])
		b.WriteByte('\n')
	}
	for i := oldEnd; i < oEndCtx; i++ {
		b.WriteByte(' ')
		b.WriteString(oldLines[i])
		b.WriteByte('\n')
	}
	return b.String()
}

func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.TrimSuffix(s, "\n")
	return strings.Split(s, "\n")
}
