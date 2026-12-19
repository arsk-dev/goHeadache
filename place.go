package main

import (
	"os"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// savedPlacePath is the file that holds the place the app (-app) opens with.
func savedPlacePath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "goHeadache", "place"), nil
}

func loadSavedPlace() string {
	path, err := savedPlacePath()
	if err != nil {
		return ""
	}
	b, _ := os.ReadFile(path) // no file yet: ask for a place
	return strings.TrimSpace(string(b))
}

func savePlace(place string) { // best effort
	path, err := savedPlacePath()
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	_ = os.WriteFile(path, []byte(place+"\n"), 0o644)
}

func (m model) hasData() bool { return m.weatherData.Zone != nil }

// askPlace opens the screen for typing a place.
func (m model) askPlace() model {
	m.asking, m.input = true, ""
	return m
}

// updateInput handles a key on that screen, where letters are text.
func (m model) updateInput(msg tea.KeyPressMsg) (model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "esc":
		if !m.hasData() {
			return m, tea.Quit
		}
		m.asking, m.err = false, nil
	case "enter":
		place := strings.TrimSpace(m.input)
		if place == "" {
			return m, nil
		}
		m.asking, m.err, m.loading = false, nil, true
		m.areaCode = place
		m.scrollPos = 0
		return m, m.fetch()
	case "backspace", "ctrl+h":
		if r := []rune(m.input); len(r) > 0 {
			m.input = string(r[:len(r)-1])
		}
	default:
		m.input += msg.Text
	}
	return m, nil
}

func (m model) inputView() string {
	w := m.width
	line := func(s string) string { return fit(s, w, false) }

	// Keep the end of a long input, and the cursor, in view.
	input := m.input
	if over := lipgloss.Width(input) - (w - 4); over > 0 {
		input = ansi.TruncateLeft(input, over, "")
	}
	lines := []string{
		compactTitleStyle.Render(line(" goHeadache: type a place")),
		line("> " + input + "_"),
	}
	footer := "Enter ok  Esc quit"
	if m.hasData() {
		footer = "Enter ok  Esc back"
	}
	hints := []string{
		"",
		"Japan: 13101 or 千代田区",
		"Elsewhere: New York",
		"Same name? San Jose, Costa Rica",
		"",
		"Weather data: Open-Meteo.com (CC BY 4.0)",
	}
	hints = hints[:min(len(hints), max(0, m.height-len(lines)-1))]
	for _, h := range hints {
		lines = append(lines, line(h))
	}
	return strings.Join(append(lines, compactFooterStyle.Render(line(footer))), "\n")
}
