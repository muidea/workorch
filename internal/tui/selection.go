package tui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// selPoint addresses a cell in the plain (ANSI-stripped) transcript.
type selPoint struct {
	line int
	col  int // terminal cells, 0-based
}

// selection holds an in-app mouse text selection over the transcript viewport.
type selection struct {
	active bool
	anchor selPoint
	cursor selPoint
}

// normalized returns the selection endpoints in reading order.
func (s selection) normalized() (selPoint, selPoint) {
	start, end := s.anchor, s.cursor
	if end.line < start.line || (end.line == start.line && end.col < start.col) {
		start, end = end, start
	}
	return start, end
}

// setTranscriptContent caches the rendered transcript, its styled lines, its
// plain-text view, and pushes the (possibly selection-highlighted) content into
// the viewport.
func (m *Model) setTranscriptContent(rendered string) {
	norm := strings.ReplaceAll(rendered, "\r\n", "\n")
	m.renderedContent = norm
	m.renderedLines = strings.Split(norm, "\n")
	m.plainLines = plainLinesOf(norm)
	m.viewport.SetContent(m.contentWithSelection())
}

// plainLinesOf splits rendered output into ANSI-stripped lines.
func plainLinesOf(rendered string) []string {
	stripped := ansi.Strip(strings.ReplaceAll(rendered, "\r\n", "\n"))
	lines := strings.Split(stripped, "\n")
	for i, ln := range lines {
		lines[i] = strings.TrimRight(ln, " \t")
	}
	return lines
}

// contentWithSelection returns the viewport content with only the selected
// cells reverse-video highlighted while keeping ANSI styling on unselected rows.
func (m *Model) contentWithSelection() string {
	if !m.sel.active || len(m.plainLines) == 0 || len(m.renderedLines) == 0 {
		return m.renderedContent
	}
	start, end := m.sel.normalized()
	lines := make([]string, len(m.renderedLines))
	copy(lines, m.renderedLines)
	for i := start.line; i <= end.line && i < len(lines) && i < len(m.plainLines); i++ {
		width := ansi.StringWidth(m.plainLines[i])
		from, to := 0, width
		if i == start.line {
			from = start.col
		}
		if i == end.line {
			to = end.col
		}
		lines[i] = highlightCells(m.plainLines[i], from, to)
	}
	return strings.Join(lines, "\n")
}

// highlightCells reverse-videos cells [from,to) of a plain-text line.
func highlightCells(line string, from, to int) string {
	if line == "" || to <= from {
		return line
	}
	prefix, mid, suffix := splitByCells(line, from, to)
	if mid == "" {
		return line
	}
	return prefix + selStyle.Render(mid) + suffix
}

// splitByCells splits a plain line into cells [0,from), [from,to), [to,end).
func splitByCells(line string, from, to int) (string, string, string) {
	if from < 0 {
		from = 0
	}
	if to < from {
		to = from
	}
	var pre, mid, suf strings.Builder
	col := 0
	lastBucket := 0 // 0=pre, 1=mid, 2=suf
	for _, r := range line {
		w := ansi.StringWidth(string(r))
		if w == 0 {
			switch lastBucket {
			case 0:
				pre.WriteRune(r)
			case 1:
				mid.WriteRune(r)
			default:
				suf.WriteRune(r)
			}
			continue
		}
		switch {
		case col+w <= from:
			pre.WriteRune(r)
			lastBucket = 0
		case col < to:
			mid.WriteRune(r)
			lastBucket = 1
		default:
			suf.WriteRune(r)
			lastBucket = 2
		}
		col += w
	}
	return pre.String(), mid.String(), suf.String()
}

// selectionText returns the plain text currently selected (trailing padding
// trimmed, blank edges dropped).
func (m *Model) selectionText() string {
	if !m.sel.active || len(m.plainLines) == 0 {
		return ""
	}
	start, end := m.sel.normalized()
	if start.line > end.line || start.line >= len(m.plainLines) {
		return ""
	}
	if end.line >= len(m.plainLines) {
		end.line = len(m.plainLines) - 1
		end.col = ansi.StringWidth(m.plainLines[end.line])
	}
	out := make([]string, 0, end.line-start.line+1)
	for i := start.line; i <= end.line; i++ {
		from, to := 0, ansi.StringWidth(m.plainLines[i])
		if i == start.line {
			from = start.col
		}
		if i == end.line {
			to = end.col
		}
		_, mid, _ := splitByCells(m.plainLines[i], from, to)
		out = append(out, strings.TrimRight(mid, " \t"))
	}
	for len(out) > 0 && out[0] == "" {
		out = out[1:]
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return strings.Join(out, "\n")
}

// selectionVisible reports whether any line of the active selection intersects
// the currently visible viewport window [YOffset, YOffset+Height).
func (m *Model) selectionVisible() bool {
	if !m.sel.active || !m.ready || len(m.plainLines) == 0 {
		return false
	}
	start, end := m.sel.normalized()
	if start.line >= len(m.plainLines) {
		return false
	}
	if end.line >= len(m.plainLines) {
		end.line = len(m.plainLines) - 1
	}
	top := m.viewport.YOffset
	bottom := top + max(1, m.viewport.Height) - 1
	return end.line >= top && start.line <= bottom
}

// clearSelection drops the active selection and restores the styled transcript.
func (m *Model) clearSelection() {
	if !m.sel.active && !m.selDragging {
		return
	}
	m.sel = selection{}
	m.selDragging = false
	m.viewport.SetContent(m.contentWithSelection())
}

// transcriptPoint maps a mouse event to a point in the plain transcript. When
// clamp is true points outside the viewport are clamped to its edges (used
// while dragging).
func (m *Model) transcriptPoint(msg tea.MouseMsg, clamp bool) (selPoint, bool) {
	if !m.ready || len(m.plainLines) == 0 {
		return selPoint{}, false
	}
	row := msg.Y - m.headerRows
	height := max(1, m.viewport.Height)
	if row < 0 || row >= height {
		if !clamp {
			return selPoint{}, false
		}
		row = min(max(row, 0), height-1)
	}
	line := min(max(m.viewport.YOffset+row, 0), len(m.plainLines)-1)
	width := ansi.StringWidth(m.plainLines[line])
	col := min(max(msg.X, 0), width)
	return selPoint{line: line, col: col}, true
}

// handleMouseSelection drives in-app drag selection. It returns a command when
// the selection was finalized and should be copied to the clipboard, plus
// handled=true when the event was consumed.
func (m *Model) handleMouseSelection(msg tea.MouseMsg) (tea.Cmd, bool) {
	// Shift/Alt-drag is reserved for the terminal's native selection.
	if msg.Shift || msg.Alt {
		return nil, false
	}
	// Right-clicking while a selection is active (or mid-drag) copies the
	// selection and clears the highlight instead of pasting into the prompt.
	// An off-screen stale selection is silently cleared so normal right-click
	// paste proceeds.
	if msg.Button == tea.MouseButtonRight && (m.sel.active || m.selDragging) {
		if !m.selDragging && !m.selectionVisible() {
			m.clearSelection()
			return nil, false
		}
		if msg.Action == tea.MouseActionPress {
			text := m.selectionText()
			m.clearSelection()
			if text != "" {
				return copyTextCmd("selection", text), true
			}
			return nil, true
		}
		return nil, true
	}
	switch {
	case msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft:
		pt, ok := m.transcriptPoint(msg, false)
		if !ok {
			// A click outside the transcript drops any existing selection.
			m.clearSelection()
			return nil, false
		}
		m.sel = selection{active: true, anchor: pt, cursor: pt}
		m.selDragging = true
		m.viewport.SetContent(m.contentWithSelection())
		return nil, true

	case msg.Action == tea.MouseActionMotion && m.selDragging:
		pt, ok := m.transcriptPoint(msg, true)
		if !ok {
			return nil, true
		}
		m.sel.active = true
		m.sel.cursor = pt
		m.viewport.SetContent(m.contentWithSelection())
		return nil, true

	case msg.Action == tea.MouseActionRelease && m.selDragging:
		m.selDragging = false
		if pt, ok := m.transcriptPoint(msg, true); ok && m.sel.active {
			m.sel.cursor = pt
			m.viewport.SetContent(m.contentWithSelection())
		}
		if text := m.selectionText(); text != "" {
			return copyTextCmd("selection", text), true
		}
		m.clearSelection()
		return nil, true
	}
	return nil, false
}
