package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// fitSingleLine flattens newlines and truncates s by terminal cell width
// (correctly accounting for CJK wide runes, emojis, and ANSI escape sequences).
func fitSingleLine(s string, maxCells int) string {
	if maxCells <= 0 {
		return ""
	}
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	if ansi.StringWidth(s) <= maxCells {
		return s
	}
	if maxCells == 1 {
		return "…"
	}
	return ansi.Truncate(s, maxCells, "…")
}

// wrapText wraps s cleanly to fit inside width terminal cells.
func wrapText(s string, width int) string {
	if width < 8 {
		width = 8
	}
	return lipgloss.NewStyle().Width(width).Render(s)
}

// responsiveInputHeight scales the textarea height for compact terminals.
func responsiveInputHeight(termHeight int) int {
	switch {
	case termHeight > 0 && termHeight < 18:
		return 1
	case termHeight > 0 && termHeight < 24:
		return 2
	default:
		return 3
	}
}

// responsiveOverlayRows limits popup/picker/approval diff rows so short terminals never overflow.
func responsiveOverlayRows(termHeight int) int {
	if termHeight <= 0 {
		return 8
	}
	switch {
	case termHeight < 14:
		return 2
	case termHeight < 18:
		return 3
	case termHeight < 24:
		return 5
	case termHeight < 32:
		return 8
	default:
		return 10
	}
}
