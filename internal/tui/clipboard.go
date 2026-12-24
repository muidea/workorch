package tui

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

const gtk3ClipboardReadScript = `import sys, gi
gi.require_version("Gtk", "3.0")
from gi.repository import Gtk, Gdk
if Gdk.Display.get_default() is None:
    sys.exit(1)
t = Gtk.Clipboard.get(Gdk.SELECTION_CLIPBOARD).wait_for_text()
if t:
    sys.stdout.write(t)`

// Native clipboard utilities, in preference order. An OSC 52 escape sequence is
// used as the portable fallback (for example over SSH or in containers) when no
// native tool is installed.
var (
	clipboardWriteCommands = [][]string{
		{"wl-copy"},
		{"xclip", "-selection", "clipboard"},
		{"xsel", "--clipboard", "--input"},
		{"pbcopy"},
		{"pwsh", "-NoProfile", "-Command", "[Console]::InputEncoding = [Text.Encoding]::UTF8; [Console]::In.ReadToEnd() | Set-Clipboard"},
		{"powershell", "-NoProfile", "-Command", "[Console]::InputEncoding = [Text.Encoding]::UTF8; [Console]::In.ReadToEnd() | Set-Clipboard"},
	}
	clipboardReadCommands = [][]string{
		{"wl-paste", "--no-newline"},
		{"xclip", "-selection", "clipboard", "-o"},
		{"xsel", "--clipboard", "--output"},
		{"pbpaste"},
		{"pwsh", "-NoProfile", "-Command", "[Console]::OutputEncoding = [Text.Encoding]::UTF8; Get-Clipboard -Raw"},
		{"powershell", "-NoProfile", "-Command", "[Console]::OutputEncoding = [Text.Encoding]::UTF8; Get-Clipboard -Raw"},
		{"/usr/bin/python3", "-c", gtk3ClipboardReadScript},
		{"python3", "-c", gtk3ClipboardReadScript},
	}
)

// osc52MaxBytes bounds the payload sent through OSC 52: terminals and tmux
// silently drop oversized writes, so larger copies must use a native tool.
const (
	osc52MaxBytes       = 64 * 1024
	clipboardCmdTimeout = 3 * time.Second
)

func clipboardCommandAvailable(cmd []string) bool {
	if len(cmd) == 0 {
		return false
	}
	switch filepath.Base(cmd[0]) {
	case "wl-copy", "wl-paste":
		return os.Getenv("WAYLAND_DISPLAY") != ""
	case "xclip", "xsel":
		return os.Getenv("DISPLAY") != ""
	case "python3":
		return os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != ""
	default:
		return true
	}
}

var (
	// clipboardMu serializes OSC 52 writes so frames never interleave.
	clipboardMu sync.Mutex
	// clipboardOutput receives OSC 52 sequences (swappable in tests).
	clipboardOutput io.Writer = os.Stdout
)

// copyToClipboard stores text in the system clipboard and reports how many
// Unicode characters were handed off. It prefers a native clipboard utility
// and falls back to an OSC 52 escape sequence.
func copyToClipboard(text string) (int, error) {
	if text == "" {
		return 0, errors.New("nothing to copy")
	}
	for _, c := range clipboardWriteCommands {
		if !clipboardCommandAvailable(c) {
			continue
		}
		path, err := exec.LookPath(c[0])
		if err != nil {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), clipboardCmdTimeout)
		cmd := exec.CommandContext(ctx, path, c[1:]...)
		cmd.Stdin = strings.NewReader(text)
		err = cmd.Run()
		cancel()
		if err == nil {
			return utf8.RuneCountInString(text), nil
		}
	}
	if err := writeOSC52(text); err != nil {
		return 0, err
	}
	return utf8.RuneCountInString(text), nil
}

// writeOSC52 emits the text as an OSC 52 clipboard escape sequence.
func writeOSC52(text string) error {
	if len(text) > osc52MaxBytes {
		return fmt.Errorf("selection too large for OSC 52 (%d bytes, limit %d): install wl-clipboard, xclip, or xsel", len(text), osc52MaxBytes)
	}
	seq := "\x1b]52;c;" + base64.StdEncoding.EncodeToString([]byte(text)) + "\a"
	switch {
	case os.Getenv("TMUX") != "":
		seq = "\x1bPtmux;" + strings.ReplaceAll(seq, "\x1b", "\x1b\x1b") + "\x1b\\"
	case strings.HasPrefix(os.Getenv("TERM"), "screen"):
		seq = "\x1bP" + seq + "\x1b\\"
	}
	clipboardMu.Lock()
	defer clipboardMu.Unlock()
	target := clipboardOutput
	var tty *os.File
	if target == os.Stdout {
		if f, err := os.OpenFile("/dev/tty", os.O_WRONLY, 0); err == nil {
			tty = f
			target = f
		}
	}
	if tty != nil {
		defer tty.Close()
	}
	if _, err := target.Write([]byte(seq)); err != nil {
		return fmt.Errorf("terminal clipboard write failed: %w", err)
	}
	return nil
}

// readClipboard returns the current clipboard contents using a native utility.
// OSC 52 reads need a terminal reply handshake and are deliberately not used.
func readClipboard() (string, error) {
	for _, c := range clipboardReadCommands {
		if !clipboardCommandAvailable(c) {
			continue
		}
		path, err := exec.LookPath(c[0])
		if err != nil {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), clipboardCmdTimeout)
		out, err := exec.CommandContext(ctx, path, c[1:]...).Output()
		cancel()
		if err == nil {
			return string(out), nil
		}
	}
	return "", errors.New("no clipboard tool found (install wl-clipboard, xclip, or xsel); use your terminal's own paste shortcut instead")
}

// Test seams for clipboard I/O.
var (
	writeClipboardText = copyToClipboard
	readClipboardText  = readClipboard
)

// plainTranscript converts rendered terminal output into clipboard-friendly
// text: ANSI styling removed, trailing padding trimmed, blank edges dropped.
func plainTranscript(rendered string) string {
	stripped := ansi.Strip(rendered)
	lines := strings.Split(stripped, "\n")
	for i, ln := range lines {
		lines[i] = strings.TrimRight(ln, " \t")
	}
	for len(lines) > 0 && strings.TrimSpace(lines[0]) == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	return strings.Join(lines, "\n")
}

// clipboardCopiedMsg reports the outcome of a clipboard write.
type clipboardCopiedMsg struct {
	label string
	chars int
	err   error
}

// clipboardPastedMsg carries clipboard contents read for pasting into the input.
type clipboardPastedMsg struct {
	text string
	err  error
}

// copyTextCmd copies text to the clipboard off the UI goroutine.
func copyTextCmd(label, text string) tea.Cmd {
	return func() tea.Msg {
		n, err := writeClipboardText(text)
		return clipboardCopiedMsg{label: label, chars: n, err: err}
	}
}

// readClipboardCmd reads the clipboard off the UI goroutine.
func readClipboardCmd() tea.Cmd {
	return func() tea.Msg {
		text, err := readClipboardText()
		return clipboardPastedMsg{text: text, err: err}
	}
}

// copyViewCmd copies the currently visible transcript (plain text).
func (m *Model) copyViewCmd() tea.Cmd {
	if !m.ready {
		return nil
	}
	return copyTextCmd("view", plainTranscript(m.viewport.View()))
}

// handleRightClickPaste turns a right-button click into a clipboard read so the
// contents land in the input (or the approval feedback field). The press starts
// the read; the matching release is swallowed so terminals reporting both do
// not paste twice. Shift/Alt right-click is left to the terminal.
func (m *Model) handleRightClickPaste(msg tea.MouseMsg) (tea.Cmd, bool) {
	if msg.Button != tea.MouseButtonRight || msg.Shift || msg.Alt {
		return nil, false
	}
	if msg.Action == tea.MouseActionPress {
		return readClipboardCmd(), true
	}
	return nil, true
}
