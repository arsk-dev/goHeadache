package main

import (
	"bytes"
	"io"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
)

// The Cardputer Zero's CLI is a terminal built into its APPLaunch launcher.
// It calls itself st-256color with truecolor, but it maps every color onto
// its own 16-color palette, brightens bold text (so dark text on a light
// background disappears), has no emoji glyphs, and ignores REP, HPA, CBT and
// CHT, which Bubble Tea uses for terminals named st-*. It is recognized by the
// variable APPLaunch sets for its framebuffer; over SSH the terminal is the
// SSH client instead.
func isAPPLaunchTerminal() bool {
	_, ok := os.LookupEnv("APPLAUNCH_LINUX_FBDEV_DEVICE")
	return ok
}

// applaunchOutput is the output to the APPLaunch terminal, which also moves to
// the first column on a line feed. Bubble Tea expects the cursor to stay in its
// column and would draw in the wrong place, so line feeds are sent as IND
// (ESC D), which only moves down.
type applaunchOutput struct {
	terminalFile
}

// plainCloud is the cloud as laid out: a one-cell text symbol and a space.
const plainCloud = "\u2601 "

// emojiOutput draws plainCloud as the color emoji, which needs a variation
// selector (U+FE0F). Terminals disagree on whether that makes it one or two
// cells wide, so it is drawn over two blank cells and the cursor is then put
// where the layout expects it.
type emojiOutput struct {
	terminalFile
}

var colorCloud = []byte("\x1b7  \x1b8\u2601\ufe0f\x1b8\x1b[2C")

func (o emojiOutput) Write(p []byte) (int, error) {
	if _, err := o.terminalFile.Write(bytes.ReplaceAll(p, []byte(plainCloud), colorCloud)); err != nil {
		return 0, err
	}
	return len(p), nil
}

// terminalFile is what Bubble Tea needs to treat an output as a terminal.
type terminalFile interface {
	io.ReadWriteCloser
	Fd() uintptr
}

func (o applaunchOutput) Write(p []byte) (int, error) {
	if _, err := o.terminalFile.Write(bytes.ReplaceAll(p, []byte("\n"), []byte("\x1bD"))); err != nil {
		return 0, err
	}
	return len(p), nil
}

// programOptions adapts Bubble Tea to the terminal it runs in.
func programOptions() []tea.ProgramOption {
	if !isAPPLaunchTerminal() {
		return []tea.ProgramOption{tea.WithOutput(emojiOutput{os.Stdout})}
	}
	useBasicColors()
	useEmoji = false
	// A TERM the renderer does not know turns off its optional control
	// sequences, so it draws with plain cursor moves, spaces and erases.
	env := make([]string, 0, len(os.Environ()))
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "TERM=") && !strings.HasPrefix(kv, "COLORTERM=") {
			env = append(env, kv)
		}
	}
	env = append(env, "TERM=cardputer-applaunch")
	return []tea.ProgramOption{
		tea.WithEnvironment(env),
		tea.WithOutput(applaunchOutput{os.Stdout}),
		tea.WithColorProfile(colorprofile.ANSI),
	}
}

// useBasicColors switches the styles to the 16 ANSI colors, picking pairs
// that stay readable on the APPLaunch terminal: no bold on dark text, and no
// colors that map onto the same palette entry as their background.
func useBasicColors() {
	var (
		black      = lipgloss.Color("0")
		red        = lipgloss.Color("1")
		green      = lipgloss.Color("2")
		yellow     = lipgloss.Color("3")
		blue       = lipgloss.Color("4")
		magenta    = lipgloss.Color("5")
		cyan       = lipgloss.Color("6")
		grey       = lipgloss.Color("8")
		brightRed  = lipgloss.Color("9")
		brightBlue = lipgloss.Color("12")
		white      = lipgloss.Color("15")
	)

	appStyle = appStyle.BorderForeground(cyan)
	dayHeaderStyle = dayHeaderStyle.Foreground(white).Background(blue)
	tableHeaderStyle = tableHeaderStyle.Bold(false).Foreground(black).Background(brightBlue)
	currentCellStyle = currentCellStyle.Bold(false).Foreground(black).Background(yellow)
	footerStyle = footerStyle.Foreground(grey).BorderForeground(blue)
	errorStyle = errorStyle.Foreground(brightRed).BorderForeground(red)
	loadingStyle = loadingStyle.Foreground(cyan)

	compactTitleStyle = compactTitleStyle.Foreground(white).Background(blue)
	compactHeaderStyle = compactHeaderStyle.Bold(false).Foreground(black).Background(brightBlue)
	compactCurrentRowStyle = compactCurrentRowStyle.Bold(false).Foreground(black).Background(yellow)
	compactFooterStyle = compactFooterStyle.Foreground(grey)
	compactErrorStyle = compactErrorStyle.Foreground(brightRed)
	compactLoadingStyle = compactLoadingStyle.Foreground(cyan)

	levelStyles = map[string]lipgloss.Style{
		"Normal":  lipgloss.NewStyle().Foreground(green),
		"Slight":  lipgloss.NewStyle().Foreground(yellow),
		"Caution": lipgloss.NewStyle().Foreground(magenta),
		"Warning": lipgloss.NewStyle().Foreground(brightRed).Bold(true),
	}
}
