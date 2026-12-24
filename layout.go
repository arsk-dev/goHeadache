package main

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// layoutMode picks how much of the screen goes to decoration. Small
// terminals, such as the Cardputer Zero's 45×10, drop the border, margins and
// two-line headers so the table rows still get most of the lines.
type layoutMode int

const (
	layoutWide     layoutMode = iota // original bordered 5-column table
	layoutCompact                    // single-line headers, emoji + labels, no border
	layoutTiny                       // emoji-only columns
	layoutTooSmall                   // nothing useful fits
)

const (
	wideMinWidth    = 70
	wideMinHeight   = 20
	compactMinWidth = 40
	tinyMinWidth    = 20
	tinyMinHeight   = 5
	// Below this height the one-line key help is dropped to make room for rows.
	footerMinHeight = 8
)

func (m model) layoutMode() layoutMode {
	switch {
	case m.width >= wideMinWidth && m.height >= wideMinHeight:
		return layoutWide
	case m.width < tinyMinWidth || m.height < tinyMinHeight:
		return layoutTooSmall
	case m.width >= compactMinWidth:
		return layoutCompact
	default:
		return layoutTiny
	}
}

var (
	compactTitleStyle = lipgloss.NewStyle().
				Bold(true).
				Foreground(lipgloss.Color("#1E3A5F")).
				Background(lipgloss.Color("#93C5FD"))

	compactHeaderStyle = lipgloss.NewStyle().
				Bold(true).
				Foreground(lipgloss.Color("#0C2A4A")).
				Background(lipgloss.Color("#60A5FA"))

	// Rows use the terminal's own text color, readable on dark and light
	// backgrounds alike.
	compactRowStyle = lipgloss.NewStyle()

	compactCurrentRowStyle = lipgloss.NewStyle().
				Background(lipgloss.Color("#FEF08A")).
				Foreground(lipgloss.Color("#1E293B")).
				Bold(true)

	compactFooterStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Color("#64748B"))

	compactErrorStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Color("#EF4444")).
				Bold(true)

	compactLoadingStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Color("#0EA5E9")).
				Bold(true)

	levelStyles = map[string]lipgloss.Style{
		"Normal":  lipgloss.NewStyle().Foreground(lipgloss.Color("#22C55E")),
		"Slight":  lipgloss.NewStyle().Foreground(lipgloss.Color("#EAB308")),
		"Caution": lipgloss.NewStyle().Foreground(lipgloss.Color("#F97316")),
		"Warning": lipgloss.NewStyle().Foreground(lipgloss.Color("#EF4444")).Bold(true),
	}
)

// useEmoji adds weather and level emoji to the small layouts. It is turned
// off for terminals without emoji, such as the Cardputer Zero's CLI.
var useEmoji = true

const ellipsis = "~"

// Fixed column widths of the compact table; Weather and Level share the rest.
const (
	compactTimeW  = 5                                               // "09:00"
	compactTempW  = 5                                               // "-10.5"
	compactPressW = 6                                               // "1012.0"
	compactFixedW = compactTimeW + compactTempW + compactPressW + 4 // + 4 separators
)

func weatherEmoji(label string) string {
	switch label {
	case "Sunny":
		return "🌞"
	case "Fair":
		return "⛅"
	case "Cloudy":
		// Alone it is one cell wide; emojiOutput turns both cells into the
		// color emoji.
		return plainCloud
	case "Foggy":
		return "🌁"
	case "Drizzle":
		return "💧"
	case "Rainy":
		return "☔"
	case "Snowy":
		return "⛄"
	case "Stormy":
		return "⚡"
	default:
		return "🤔"
	}
}

// levelEmoji uses the faces of zheDashboard's headache levels, shifted to
// these four levels.
func levelEmoji(level string) string {
	switch level {
	case "Normal":
		return "😄"
	case "Slight":
		return "😮"
	case "Caution":
		return "🤯"
	case "Warning":
		return "😇"
	default:
		return "🤔"
	}
}

// tinyWeatherW is the width of the weather column of the tiny layout: an
// emoji, or a 4-letter abbreviation.
func tinyWeatherW() int {
	if useEmoji {
		return 2
	}
	return 4
}

// shortWeather abbreviates a weather label to at most 4 cells.
func shortWeather(label string) string {
	switch label {
	case "Sunny":
		return "Sun"
	case "Cloudy":
		return "Cldy"
	case "Foggy":
		return "Fog"
	case "Drizzle":
		return "Drzl"
	case "Rainy":
		return "Rain"
	case "Snowy":
		return "Snow"
	case "Stormy":
		return "Strm"
	case "Unknown":
		return "?"
	default: // Fair, N/A
		return label
	}
}

// levelInitial is the one-cell form of a pressure level: N, S, C, W or -.
func levelInitial(level string) string {
	if _, ok := levelStyles[level]; ok {
		return level[:1]
	}
	return "-"
}

// colorLevel colors a pressure level text by its level, unless the row is
// highlighted: an inner color would end the highlight's background.
func colorLevel(level, text string, highlighted bool) string {
	if st, ok := levelStyles[level]; ok && !highlighted {
		return st.Render(text)
	}
	return text
}

func (m model) shortDayName(dayIndex int, tiny bool) string {
	names := []string{"Yesterday", "Today", "Tomorrow", "Day After"}
	if tiny {
		names = []string{"Yest", "Today", "Tmrw"}
	}
	if dayIndex >= 0 && dayIndex < len(names) {
		return names[dayIndex]
	}
	if tiny {
		return fmt.Sprintf("+%dd", dayIndex-1)
	}
	return m.date(dayIndex).Format("Mon Jan 2")
}

// fit truncates s to w cells (with ellipsis) and pads it with spaces to exactly w.
func fit(s string, w int, alignRight bool) string {
	if w <= 0 {
		return ""
	}
	s = ansi.Truncate(s, w, ellipsis)
	gap := strings.Repeat(" ", w-lipgloss.Width(s))
	if alignRight {
		return gap + s
	}
	return s + gap
}

func (m model) showCompactFooter() bool {
	return m.height >= footerMinHeight
}

// compactChromeHeight is the title bar, the column header and, when there is
// room, the key help line.
func (m model) compactChromeHeight() int {
	h := 2
	if m.showCompactFooter() {
		h++
	}
	return h
}

func (m model) compactTitle(dayIndex, start, end, n int, tiny bool) string {
	w := m.width
	var right string
	if n > 0 && (start > 0 || end < n) {
		arrows := ""
		if start > 0 {
			arrows += "↑"
		}
		if end < n {
			arrows += "↓"
		}
		right = fmt.Sprintf("%s%d-%d/%d", arrows, start+1, end, n)
	}
	day := m.shortDayName(dayIndex, tiny)
	if m.dayFilter == "" {
		// Hint that ←/→ switch days, without spending a line on it.
		if dayIndex > 0 {
			day = "<" + day
		}
		if dayIndex < m.lastDay() {
			day += ">"
		}
	}

	// Keep the day name and the position; shorten the place name first.
	rightW := lipgloss.Width(right)
	dayW := lipgloss.Width(day)
	placeW := w - 2 - dayW - 1 - rightW // 1-cell margins on both ends
	if rightW > 0 {
		placeW-- // space before the position
	}
	var left string
	if placeW >= 2 {
		left = ansi.Truncate(m.weatherData.PlaceName, placeW, ellipsis) + " " + day
	} else {
		left = day
	}
	inner := w - 2
	line := left
	if right != "" {
		line = fit(left, max(0, inner-rightW-1), false) + " " + right
	}
	return compactTitleStyle.Render(" " + fit(line, inner, false) + " ")
}

func (m model) compactColumnHeader(tiny bool) string {
	var line string
	if tiny {
		level := "L"
		if useEmoji {
			level = "Lv"
		}
		line = strings.Join([]string{
			fit("Hr", 2, false),
			fit("Wx", tinyWeatherW(), false),
			fit("°C", 5, true),
			fit("hPa", 4, true),
			level,
		}, " ")
	} else {
		ww, lw := compactFlexWidths(m.width)
		line = strings.Join([]string{
			fit("Time", compactTimeW, false),
			fit("Weather", ww, false),
			fit("°C", compactTempW, true),
			fit("hPa", compactPressW, true),
			fit("Level", lw, false),
		}, " ")
	}
	return compactHeaderStyle.Render(fit(line, m.width, false))
}

// compactFlexWidths splits the width left after the fixed columns between
// Weather and Level.
func compactFlexWidths(width int) (weatherW, levelW int) {
	rest := max(0, width-compactFixedW)
	weatherW = rest / 2
	return weatherW, rest - weatherW
}

func (m model) compactRow(entry HourlyData, tiny, highlighted bool) string {
	hour, weather, temp, pressure := formatHourlyData(entry)
	if tiny {
		p := "N/A"
		if entry.Pressure != nil {
			p = fmt.Sprintf("%.0f", *entry.Pressure)
		}
		wx, lv := shortWeather(weather), colorLevel(entry.PressureLevel, levelInitial(entry.PressureLevel), highlighted)
		if useEmoji {
			wx, lv = weatherEmoji(weather), levelEmoji(entry.PressureLevel)
		}
		return strings.Join([]string{
			fit(fmt.Sprintf("%02d", entry.Hour), 2, false),
			fit(wx, tinyWeatherW(), false),
			fit(temp, 5, true),
			fit(p, 4, true),
			lv,
		}, " ")
	}
	ww, lw := compactFlexWidths(m.width)
	wx, lvPrefix := weather, ""
	if useEmoji {
		wx, lvPrefix = weatherEmoji(weather)+" "+weather, levelEmoji(entry.PressureLevel)+" "
	}
	lvW := max(0, lw-lipgloss.Width(lvPrefix))
	return strings.Join([]string{
		fit(hour, compactTimeW, false),
		fit(wx, ww, false),
		fit(temp, compactTempW, true),
		fit(pressure, compactPressW, true),
		fit(lvPrefix, lw-lvW, false) + colorLevel(entry.PressureLevel, fit(entry.PressureLevel, lvW, false), highlighted),
	}, " ")
}

func (m model) compactFooter(tiny bool) string {
	var text string
	switch {
	case m.dayFilter != "" && tiny:
		text = "↑↓ p place q quit"
	case m.dayFilter != "":
		text = "↑↓ scroll  Home/End  p place  q quit"
	case tiny:
		text = "←→ day ↑↓ p place q quit"
	default:
		text = "←→ day  ↑↓ scroll  p place  q quit"
	}
	return compactFooterStyle.Render(fit(text, m.width, false))
}

func (m model) compactView(_ string, data []HourlyData, highlightRow int, tiny bool) string {
	start, end := m.visibleRange(len(data))

	lines := []string{
		m.compactTitle(m.currentDay, start, end, len(data), tiny),
		m.compactColumnHeader(tiny),
	}
	if len(data) == 0 {
		lines = append(lines, fit("No data", m.width, false))
	}
	for i := start; i < end; i++ {
		s := compactRowStyle
		if i == highlightRow {
			s = compactCurrentRowStyle
		}
		lines = append(lines, s.Render(fit(m.compactRow(data[i], tiny, i == highlightRow), m.width, false)))
	}
	if m.showCompactFooter() {
		// Pin the key help to the bottom line.
		for len(lines) < m.height-1 {
			lines = append(lines, "")
		}
		lines = append(lines, m.compactFooter(tiny))
	}
	return strings.Join(lines, "\n")
}

// compactMessage shows loading and error text wrapped to the screen, without
// the bordered boxes of the wide layout.
func (m model) compactMessage(msg string, isError bool) string {
	style := compactLoadingStyle
	if isError {
		style = compactErrorStyle
	}
	out := style.Width(m.width).Render(msg)
	// Never draw more lines than the screen has.
	lines := strings.Split(out, "\n")
	if len(lines) > m.height {
		lines = lines[:m.height]
	}
	return strings.Join(lines, "\n")
}

func (m model) tooSmallView() string {
	msg := fmt.Sprintf("Too small\nneed %dx%d", tinyMinWidth, tinyMinHeight)
	lines := strings.Split(msg, "\n")
	for i := range lines {
		lines[i] = ansi.Truncate(lines[i], max(m.width, 0), "")
	}
	if len(lines) > m.height {
		lines = lines[:max(m.height, 0)]
	}
	return strings.Join(lines, "\n")
}
