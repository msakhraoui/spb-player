package tui

import "charm.land/lipgloss/v2"

var (
	bgColor        = lipgloss.Color("#1c1c1c")
	bgHighlight    = lipgloss.Color("#2c313a")
	fgColor        = lipgloss.Color("#e0e0e0")
	secondaryColor = lipgloss.Color("#9da5b4")
	dimColor       = lipgloss.Color("#5c6370")
	accentColor    = lipgloss.Color("#e95662")
	blueColor      = lipgloss.Color("#61afef")
	greenColor     = lipgloss.Color("#98c379")
	yellowColor    = lipgloss.Color("#e5c07b")
	errorColor     = lipgloss.Color("#e95662")

	baseLineStyle = lipgloss.NewStyle().Background(bgColor).Foreground(fgColor)

	titleStyle             = lipgloss.NewStyle().Bold(true).Foreground(accentColor).Background(bgColor)
	nowPlayingStyle        = lipgloss.NewStyle().Bold(true).Foreground(fgColor).Background(bgColor)
	selectedStyle          = lipgloss.NewStyle().Bold(true).Background(bgHighlight).Foreground(lipgloss.Color("#ffffff"))
	unfocusedSelectedStyle = lipgloss.NewStyle().Bold(true).Foreground(accentColor).Background(bgColor)
	dimStyle               = lipgloss.NewStyle().Foreground(dimColor).Background(bgColor)
	secondaryStyle         = lipgloss.NewStyle().Foreground(secondaryColor).Background(bgColor)
	errorStyle             = lipgloss.NewStyle().Foreground(errorColor).Background(bgColor)
	accentStyle            = lipgloss.NewStyle().Foreground(accentColor).Background(bgColor)
	blueStyle              = lipgloss.NewStyle().Foreground(blueColor).Background(bgColor)
	greenStyle             = lipgloss.NewStyle().Foreground(greenColor).Background(bgColor)
	yellowStyle            = lipgloss.NewStyle().Foreground(yellowColor).Background(bgColor)

	inputBorderStyle = lipgloss.NewStyle().
				Border(lipgloss.RoundedBorder()).
				BorderForeground(accentColor).
				Background(bgColor).
				Foreground(fgColor).
				Padding(0, 1)

	searchBarStyle      = lipgloss.NewStyle().Foreground(fgColor).Background(bgHighlight).Padding(0, 1)
	progressFilledStyle = lipgloss.NewStyle().Foreground(accentColor).Background(bgColor)
	progressEmptyStyle  = lipgloss.NewStyle().Foreground(dimColor).Background(bgColor)
	lyricsActiveStyle   = lipgloss.NewStyle().Bold(true).Foreground(accentColor).Background(bgColor)
	lyricsStyle         = lipgloss.NewStyle().Foreground(fgColor).Background(bgColor)

	popupBoxStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(accentColor).
			Background(bgColor).
			Foreground(fgColor).
			Padding(1, 2)
)
