package tui

import (
	glamouransi "github.com/charmbracelet/glamour/ansi"
	glamourstyles "github.com/charmbracelet/glamour/styles"
	"github.com/charmbracelet/lipgloss"
)

var (
	colorAccent  = lipgloss.AdaptiveColor{Light: "55", Dark: "63"}
	colorBorder  = lipgloss.AdaptiveColor{Light: "250", Dark: "238"}
	colorMuted   = lipgloss.AdaptiveColor{Light: "244", Dark: "243"}
	colorUserBar = lipgloss.AdaptiveColor{Light: "31", Dark: "81"}
	colorBuild   = lipgloss.AdaptiveColor{Light: "28", Dark: "42"}
	colorPlan    = lipgloss.AdaptiveColor{Light: "130", Dark: "214"}
	colorWarn    = lipgloss.AdaptiveColor{Light: "166", Dark: "214"}
	colorError   = lipgloss.AdaptiveColor{Light: "160", Dark: "196"}
	colorSuccess = lipgloss.AdaptiveColor{Light: "28", Dark: "42"}
	colorTodo    = lipgloss.AdaptiveColor{Light: "25", Dark: "110"}
)

var (
	headerBarStyle = lipgloss.NewStyle().
			Border(lipgloss.NormalBorder(), false, false, true, false).
			BorderForeground(colorBorder).
			Padding(0, 1)

	brandStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorAccent)

	buildBadgeStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorBuild)

	planBadgeStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorPlan)

	permROBadgeStyle = lipgloss.NewStyle().
				Bold(true).
				Foreground(colorTodo)

	permAskBadgeStyle = lipgloss.NewStyle().
				Foreground(colorMuted)

	permAutoBadgeStyle = lipgloss.NewStyle().
				Bold(true).
				Foreground(colorWarn)

	userBlockStyle = lipgloss.NewStyle().
			Border(lipgloss.NormalBorder(), false, false, false, true).
			BorderForeground(colorUserBar).
			PaddingLeft(1)

	userLabelStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorUserBar)

	thinkStyle = lipgloss.NewStyle().
			Foreground(colorMuted).
			Italic(true)

	toolRunningStyle = lipgloss.NewStyle().
				Foreground(colorWarn)

	toolDoneStyle = lipgloss.NewStyle().
			Foreground(colorSuccess)

	toolErrStyle = lipgloss.NewStyle().
			Foreground(colorError)

	toolBodyStyle = lipgloss.NewStyle().
			Foreground(colorMuted).
			PaddingLeft(2)

	errStyle = lipgloss.NewStyle().
			Foreground(colorError)

	okStyle = lipgloss.NewStyle().
		Foreground(colorSuccess)

	diffAddStyle = lipgloss.NewStyle().
			Foreground(colorSuccess)

	diffDelStyle = lipgloss.NewStyle().
			Foreground(colorError)

	diffMetaStyle = lipgloss.NewStyle().
			Foreground(colorMuted)

	approvalBoxStyle = lipgloss.NewStyle().
				Border(lipgloss.RoundedBorder()).
				BorderForeground(colorWarn).
				Padding(0, 1)

	todoBarStyle = lipgloss.NewStyle().
			Foreground(colorTodo).
			Padding(0, 1)

	statusLineStyle = lipgloss.NewStyle().
			Foreground(colorWarn).
			Padding(0, 1)

	queuedBarStyle = lipgloss.NewStyle().
			Foreground(colorUserBar).
			Padding(0, 1)

	popupBoxStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(colorBorder).
			Padding(0, 1)

	popupSelectedStyle = lipgloss.NewStyle().
				Bold(true).
				Foreground(colorAccent)

	hintStyle = lipgloss.NewStyle().
			Foreground(colorMuted)

	footerStyle = lipgloss.NewStyle().
			Foreground(colorMuted).
			Padding(0, 1)

	newOutputStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorUserBar)

	inputBoxStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(colorBorder).
			Padding(0, 1)

	// selStyle highlights cells selected with the mouse.
	selStyle = lipgloss.NewStyle().Reverse(true)
)

func strPtr(s string) *string { return &s }

// buildGlamourStyle returns a copy of Glamour's light/dark StyleConfig with all
// hardcoded background fills removed so rendered markdown inherits the terminal background.
func buildGlamourStyle(mode string) glamouransi.StyleConfig {
	var cfg glamouransi.StyleConfig
	if mode == "light" {
		cfg = glamourstyles.LightStyleConfig
		cfg.H1.Color = strPtr("55")
		cfg.Code.Color = strPtr("166")
	} else {
		cfg = glamourstyles.DarkStyleConfig
		cfg.H1.Color = strPtr("63")
		cfg.Code.Color = strPtr("203")
	}
	cfg.Document.Color = nil
	cfg.H1.BackgroundColor = nil
	cfg.H1.Prefix = "# "
	cfg.H1.Suffix = ""
	cfg.Code.BackgroundColor = nil
	cfg.Code.Prefix = ""
	cfg.Code.Suffix = ""
	if cfg.CodeBlock.Chroma != nil {
		c := *cfg.CodeBlock.Chroma
		c.Background.BackgroundColor = nil
		c.Error.BackgroundColor = nil
		if mode == "light" {
			c.Error.Color = strPtr("#D70000")
		} else {
			c.Error.Color = strPtr("#FF5F5F")
		}
		cfg.CodeBlock.Chroma = &c
	}
	return cfg
}
