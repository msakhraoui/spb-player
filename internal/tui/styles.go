package tui

import "charm.land/lipgloss/v2"

var (
	accentColor = lipgloss.Color("#7D56F4")
	whiteColor  = lipgloss.Color("#FFFFFF")
	blackColor  = lipgloss.Color("#000000")
	dimColor    = lipgloss.Color("#6C6C6C")
	errorColor  = lipgloss.Color("#FF5F5F")

	titleStyle       = lipgloss.NewStyle().Bold(true).Foreground(accentColor)
	nowPlayingStyle  = lipgloss.NewStyle().Bold(true).Foreground(whiteColor)
	selectedStyle    = lipgloss.NewStyle().Bold(true).Background(accentColor).Foreground(blackColor)
	dimStyle         = lipgloss.NewStyle().Foreground(dimColor)
	errorStyle       = lipgloss.NewStyle().Foreground(errorColor)
	accentStyle      = lipgloss.NewStyle().Foreground(accentColor)
	inputBorderStyle = lipgloss.NewStyle().
				Border(lipgloss.RoundedBorder()).
				BorderForeground(accentColor).
				Padding(0, 1)
	progressFilledStyle    = lipgloss.NewStyle().Foreground(accentColor)
	progressEmptyStyle     = lipgloss.NewStyle().Foreground(dimColor)
	lyricsActiveStyle      = lipgloss.NewStyle().Bold(true).Foreground(accentColor)
	lyricsStyle            = lipgloss.NewStyle().Foreground(whiteColor)
	unfocusedSelectedStyle = lipgloss.NewStyle().Bold(true).Foreground(accentColor)
)
