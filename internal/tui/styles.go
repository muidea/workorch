package tui

import "github.com/charmbracelet/lipgloss"

var (
	colorAccent   = lipgloss.AdaptiveColor{Light: "55", Dark: "63"}
	colorBorder   = lipgloss.AdaptiveColor{Light: "250", Dark: "238"}
	colorMuted    = lipgloss.AdaptiveColor{Light: "244", Dark: "243"}
	colorText     = lipgloss.AdaptiveColor{Light: "235", Dark: "252"}
	colorUserBar  = lipgloss.AdaptiveColor{Light: "31", Dark: "81"}
	colorBuild    = lipgloss.AdaptiveColor{Light: "28", Dark: "42"}
	colorPlan     = lipgloss.AdaptiveColor{Light: "130", Dark: "214"}
	colorWarn     = lipgloss.AdaptiveColor{Light: "166", Dark: "214"}
	colorError    = lipgloss.AdaptiveColor{Light: "160", Dark: "196"}
	colorSuccess  = lipgloss.AdaptiveColor{Light: "28", Dark: "42"}
	colorTodo     = lipgloss.AdaptiveColor{Light: "25", Dark: "110"}
	colorPopupBg  = lipgloss.AdaptiveColor{Light: "254", Dark: "236"}
	colorSelectBg = lipgloss.AdaptiveColor{Light: "153", Dark: "60"}
	colorBadgeBg  = lipgloss.AdaptiveColor{Light: "252", Dark: "237"}
)

var (
	headerBarStyle = lipgloss.NewStyle().
			Foreground(colorText).
			Background(colorBadgeBg).
			Padding(0, 1)

	brandStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.AdaptiveColor{Light: "15", Dark: "15"}).
			Background(colorAccent).
			Padding(0, 1)

	buildBadgeStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorBuild)

	planBadgeStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorPlan)

	permBadgeStyle = lipgloss.NewStyle().
			Foreground(colorMuted)

	userBlockStyle = lipgloss.NewStyle().
			Border(lipgloss.NormalBorder(), false, false, false, true).
			BorderForeground(colorUserBar).
			PaddingLeft(1).
			Foreground(colorText)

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

	popupBoxStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(colorBorder).
			Background(colorPopupBg).
			Padding(0, 1)

	popupSelectedStyle = lipgloss.NewStyle().
				Bold(true).
				Background(colorSelectBg).
				Foreground(lipgloss.AdaptiveColor{Light: "235", Dark: "255"})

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
)
