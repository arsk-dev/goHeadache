package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

type model struct {
	weatherData WeatherData
	dayFilter   string
	areaCode    string
	appMode     bool   // started from a launcher: remember the place
	asking      bool   // typing a place
	input       string // what has been typed
	loading     bool
	err         error
	scrollPos   int
	currentDay  int // index in weatherData.Days: 0=Yesterday, 1=Today, 2=Tomorrow, ...
	width       int
	height      int
}

var (
	appStyle = lipgloss.NewStyle().
			Padding(0, 1).
			Border(lipgloss.DoubleBorder()).
			BorderForeground(lipgloss.Color("#0EA5E9"))

	dayHeaderStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#1E3A5F")).
			Background(lipgloss.Color("#93C5FD")).
			PaddingLeft(2).
			PaddingRight(2).
			MarginTop(1).
			MarginBottom(0).
			Align(lipgloss.Center)

	tableHeaderStyle = lipgloss.NewStyle().
				Bold(true).
				Foreground(lipgloss.Color("#0C2A4A")).
				Background(lipgloss.Color("#60A5FA")).
				PaddingLeft(1).
				PaddingRight(1).
				Align(lipgloss.Center)

	cellStyle = lipgloss.NewStyle().
			PaddingLeft(1).
			PaddingRight(1).
			Align(lipgloss.Center) // terminal's own text color: readable on dark and light backgrounds

	errorStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#EF4444")).
			Bold(true).
			Padding(1, 2).
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("#EF4444"))

	loadingStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#0EA5E9")).
			Bold(true).
			Padding(2).
			Align(lipgloss.Center)

	currentCellStyle = lipgloss.NewStyle().
				PaddingLeft(1).
				PaddingRight(1).
				Align(lipgloss.Center).
				Background(lipgloss.Color("#FEF08A")).
				Foreground(lipgloss.Color("#1E293B")).
				Bold(true)

	footerStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#64748B")).
			Padding(0, 0).
			MarginTop(1).
			Border(lipgloss.NormalBorder(), true, false, false, false).
			BorderForeground(lipgloss.Color("#1E3A5F")).
			Align(lipgloss.Center)
)

const numCols = 5

func formatHourlyData(entry HourlyData) (string, string, string, string) {
	return fmt.Sprintf("%02d:00", entry.Hour),
		translateWeatherCode(entry.WeatherCode),
		formatValue(entry.Temp),
		formatValue(entry.Pressure)
}

func formatValue(v *float64) string {
	if v == nil {
		return "N/A"
	}
	return fmt.Sprintf("%.1f", *v)
}

// wideTableWidth is the width inside appStyle's border (1 cell each side)
// and padding (1 cell each side), so the table fills the whole screen.
func (m model) wideTableWidth() int {
	return max(0, m.width-appStyle.GetHorizontalFrameSize())
}

// wideContentHeight is the number of lines inside appStyle's border.
func (m model) wideContentHeight() int {
	return max(0, m.height-appStyle.GetVerticalFrameSize())
}

// wideColWidths splits the table width over the columns; the cells left over
// by the division go to the last columns, so no strip is left unpainted.
func (m model) wideColWidths() [numCols]int {
	tw := m.wideTableWidth()
	var w [numCols]int
	for i := range w {
		w[i] = tw / numCols
		if i >= numCols-tw%numCols {
			w[i]++
		}
	}
	return w
}

// renderCells renders one table line with a cell per column.
func renderCells(s lipgloss.Style, w [numCols]int, cells ...string) string {
	var b strings.Builder
	for i, c := range cells {
		b.WriteString(s.Width(w[i]).Render(c))
	}
	return b.String()
}

func createTableHeaders(w [numCols]int) string {
	// "Pressure Level" needs 14 cells plus the 2 cells of cell padding; in
	// narrower columns it would wrap onto a second line, so shorten it.
	levelHeader := "Pressure Level"
	if lipgloss.Width(levelHeader) > w[4]-2 {
		levelHeader = "Level"
	}
	return renderCells(tableHeaderStyle, w, "Time", "Weather", "Temp", "Pressure", levelHeader) + "\n" +
		renderCells(tableHeaderStyle, w, "", "", "(°C)", "(hPa)", "")
}

// getDayData returns the day name and data for a given day index.
func (m model) getDayData(dayIndex int) (string, []HourlyData) {
	var data []HourlyData
	if dayIndex >= 0 && dayIndex < len(m.weatherData.Days) {
		data = m.weatherData.Days[dayIndex]
	}
	names := []string{"Yesterday", "Today", "Tomorrow", "Day After Tomorrow"}
	if dayIndex >= 0 && dayIndex < len(names) {
		return names[dayIndex], data
	}
	return m.date(dayIndex).Format("Monday, January 2"), data
}

// date returns the date of a given day index.
func (m model) date(dayIndex int) time.Time {
	return m.weatherData.FirstDate.AddDate(0, 0, dayIndex)
}

// lastDay is the index of the last day with data.
func (m model) lastDay() int {
	return len(m.weatherData.Days) - 1
}

// findCurrentRowIndex returns the index of the latest entry whose hour <= the
// current hour at the place.
func (m model) findCurrentRowIndex(data []HourlyData) int {
	now := time.Now().In(m.weatherData.Zone).Hour()
	best := 0
	for i, entry := range data {
		if entry.Hour <= now {
			best = i
		}
	}
	return best
}

// wideHeader renders the day title and the two-line column header of the
// wide layout.
func (m model) wideHeader(dayName string) string {
	return dayHeaderStyle.Width(m.wideTableWidth()).Render(fmt.Sprintf("%s - %s", m.weatherData.PlaceName, dayName)) +
		"\n" + createTableHeaders(m.wideColWidths())
}

func (m model) wideRows(data []HourlyData, highlightRow int) []string {
	w := m.wideColWidths()
	rows := make([]string, len(data))
	for i, entry := range data {
		hour, weather, temp, pressure := formatHourlyData(entry)
		s := cellStyle
		if i == highlightRow {
			s = currentCellStyle
		}
		level := colorLevel(entry.PressureLevel, entry.PressureLevel, i == highlightRow)
		rows[i] = renderCells(s, w, hour, weather, temp, pressure, level)
	}
	return rows
}

func (m model) wideFooter() string {
	var footerText string
	if m.dayFilter == "" {
		footerText = "←/→: Change day ↑/↓/Mouse wheel: Scroll  p: Place \n PgUp/PgDn: Scroll faster  Home/End: Top/bottom  q: Quit"
	} else {
		footerText = "↑/↓/Mouse wheel: Scroll PgUp/PgDn: Scroll faster \n Home/End: Top/bottom  p: Place  q: Quit"
	}
	return footerStyle.Width(m.wideTableWidth()).Render(footerText)
}

// wideChromeHeight is the number of lines the wide layout spends on
// everything but the table rows, measured from the rendered parts so it stays
// right when the place name or the footer wraps.
func (m model) wideChromeHeight() int {
	dayName, _ := m.getDayData(m.currentDay)
	return appStyle.GetVerticalFrameSize() +
		1 + // scroll indicator line (always reserved); the day header margin is the blank below it
		lipgloss.Height(m.wideHeader(dayName)) +
		lipgloss.Height(m.wideFooter())
}

func (m model) wideView(dayName string, data []HourlyData, highlightRow int) string {
	start, end := m.visibleRange(len(data))
	maxScroll := m.maxScroll()

	var indicatorParts []string
	if start > 0 && maxScroll > 0 {
		indicatorParts = append(indicatorParts, "↑ More above")
	}
	if start < maxScroll {
		indicatorParts = append(indicatorParts, "↓ More below")
	}

	var b strings.Builder
	if len(indicatorParts) > 0 {
		b.WriteString(strings.Join(indicatorParts, " | ") + "\n")
	}
	if len(data) > 0 {
		b.WriteString(m.wideHeader(dayName) + "\n")
		b.WriteString(strings.Join(m.wideRows(data, highlightRow)[start:end], "\n"))
	}
	// Pin the key help to the bottom when the table is shorter than the screen.
	footer := m.wideFooter()
	gap := m.wideContentHeight() - lipgloss.Height(b.String()) - lipgloss.Height(footer)
	b.WriteString(strings.Repeat("\n", max(0, gap)+1) + footer)
	return b.String()
}

// rowsPerPage returns how many table rows fit on the screen in the current
// layout.
func (m model) rowsPerPage() int {
	var chrome int
	switch m.layoutMode() {
	case layoutWide:
		chrome = m.wideChromeHeight()
	case layoutCompact, layoutTiny:
		chrome = m.compactChromeHeight()
	default:
		return 1
	}
	return max(1, m.height-chrome)
}

func (m model) maxScroll() int {
	_, data := m.getDayData(m.currentDay)
	return max(0, len(data)-m.rowsPerPage())
}

func (m model) clampScroll() model {
	m.scrollPos = min(max(m.scrollPos, 0), m.maxScroll())
	return m
}

// visibleRange returns the [start, end) slice of rows to draw.
func (m model) visibleRange(n int) (int, int) {
	start := min(max(m.scrollPos, 0), max(0, n-1))
	end := min(start+m.rowsPerPage(), n)
	return start, end
}

// newWideView draws content inside a border that fills the whole screen.
func (m model) newWideView(content string) tea.View {
	v := tea.NewView(appStyle.Width(m.width).Height(m.height).Render(content))
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	return v
}

// newPlainView is newWideView without the outer border, for small screens.
func newPlainView(content string) tea.View {
	v := tea.NewView(content)
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	return v
}

func (m model) View() tea.View {
	mode := m.layoutMode()
	if mode == layoutTooSmall {
		return newPlainView(m.tooSmallView())
	}

	if m.asking {
		return newPlainView(m.inputView())
	}

	var msg string
	switch {
	case m.err != nil:
		msg = fmt.Sprintf("Error: %v\np: another place  q: quit", m.err)
	case m.loading:
		msg = "Loading weather data...\nPlease wait"
	}
	switch strings.ToLower(m.dayFilter) {
	case "", "yesterday", "today", "tomorrow", "dayafter":
	default:
		if msg == "" {
			msg = "Invalid day specified. Please use: yesterday, today, tomorrow, or dayafter"
		}
	}
	if msg != "" {
		if mode == layoutWide {
			if m.loading && m.err == nil {
				// Fill the screen like the table does, with the text centered.
				return m.newWideView(loadingStyle.
					Width(m.wideTableWidth()).
					Height(m.wideContentHeight()).
					AlignVertical(lipgloss.Center).
					Render(msg))
			}
			return m.newWideView(errorStyle.Width(m.wideTableWidth()).Render(msg))
		}
		return newPlainView(m.compactMessage(msg, m.err != nil || !m.loading))
	}

	dayName, dayData := m.getDayData(m.currentDay)
	highlightRow := -1
	if m.currentDay == 1 {
		highlightRow = m.findCurrentRowIndex(dayData)
	}

	if mode == layoutWide {
		return m.newWideView(m.wideView(dayName, dayData, highlightRow))
	}
	return newPlainView(m.compactView(dayName, dayData, highlightRow, mode == layoutTiny))
}

func initialModel(areaCode, dayFilter string) model {
	currentDay := 1
	switch strings.ToLower(dayFilter) {
	case "yesterday":
		currentDay = 0
	case "today":
		currentDay = 1
	case "tomorrow":
		currentDay = 2
	case "dayafter":
		currentDay = 3
	}

	return model{
		dayFilter:  dayFilter,
		areaCode:   areaCode,
		loading:    true,
		currentDay: currentDay,
		width:      80,
		height:     24,
	}
}

// Init starts the model with a command to fetch weather data.
func (m model) Init() tea.Cmd {
	if m.asking {
		return nil
	}
	return m.fetch()
}

func (m model) fetch() tea.Cmd {
	return func() tea.Msg {
		weatherData, err := fetchWeatherData(m.areaCode)
		if err != nil {
			return fetchErrorMsg{err}
		}
		if m.appMode {
			savePlace(m.areaCode)
		}
		return fetchSuccessMsg{weatherData}
	}
}

type fetchSuccessMsg struct {
	weatherData WeatherData
}

type fetchErrorMsg struct {
	err error
}

// Update handles a message and keeps the scroll position in range, since
// resizing, switching days or the mouse wheel can push it past the end.
func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	m, cmd := m.update(msg)
	return m.clampScroll(), cmd
}

func (m model) update(msg tea.Msg) (model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil
	case tea.MouseWheelMsg:
		switch msg.Button {
		case tea.MouseWheelUp:
			if m.scrollPos > 0 {
				m.scrollPos--
			}
		case tea.MouseWheelDown:
			m.scrollPos++
		}
		return m, nil
	case tea.PasteMsg:
		if m.asking {
			m.input += strings.Join(strings.Fields(msg.Content), " ")
		}
		return m, nil
	case tea.KeyPressMsg:
		if m.asking {
			return m.updateInput(msg)
		}
		switch msg.String() {
		case "q", "ctrl+c":
			return m, tea.Quit
		case "p":
			if !m.loading {
				return m.askPlace(), nil
			}
		case "up", "k", "w":
			if m.scrollPos > 0 {
				m.scrollPos--
			}
		case "down", "j", "s":
			if m.scrollPos < m.maxScroll() {
				m.scrollPos++
			}
		case "left", "h", "a":
			if m.dayFilter == "" && m.currentDay > 0 {
				m.currentDay--
				m.scrollPos = 0
			}
		case "right", "l", "d":
			if m.dayFilter == "" && m.currentDay < m.lastDay() {
				m.currentDay++
				m.scrollPos = 0
			}
		case "home":
			m.scrollPos = 0
		case "end":
			m.scrollPos = m.maxScroll()
		case "pgup":
			m.scrollPos -= 10
			if m.scrollPos < 0 {
				m.scrollPos = 0
			}
		case "pgdown":
			m.scrollPos += 10
		}
		return m, nil
	case fetchSuccessMsg:
		m.weatherData = msg.weatherData
		m.loading = false
		// Another place can have a day less.
		m.currentDay = min(m.currentDay, max(1, m.lastDay()))
		if m.currentDay == 1 {
			_, today := m.getDayData(1)
			m.scrollPos = m.findCurrentRowIndex(today)
		}
		return m, nil
	case fetchErrorMsg:
		m.err = msg.err
		m.loading = false
		return m, nil
	}
	return m, nil
}

func main() {
	fs := flag.NewFlagSet("goHeadache", flag.ExitOnError)
	dayFlag := fs.String("day", "", "Filter output by day (yesterday, today, tomorrow, dayafter)")
	appFlag := fs.Bool("app", false, "Open the last place, or ask for one (used by launchers)")

	if len(os.Args) < 2 {
		// Kept within 45 columns and a few lines, so it fits one screen of the
		// Cardputer Zero's CLI (45x10).
		fmt.Print(`Usage: goHeadache <place> [-day <day>]
  place: Japan: area code (13101) or
         municipality (千代田区)
         Elsewhere: city ("New York")
         Same name? "San Jose, Costa Rica"
         Put names with spaces in quotes
  -day:  yesterday, today, tomorrow,
         dayafter (default: all days)
Codes: geoshape.ex.nii.ac.jp/ka/resource/
`)
		return
	}

	// The place may come before or after the flags and have several words.
	var words []string
	for rest := os.Args[1:]; len(rest) > 0; {
		_ = fs.Parse(rest) // exits on error
		if rest = fs.Args(); len(rest) > 0 {
			words, rest = append(words, rest[0]), rest[1:]
		}
	}

	areaCode := strings.Join(words, " ")
	if areaCode == "" && *appFlag {
		areaCode = loadSavedPlace()
	} else if areaCode == "" {
		fmt.Println("Error: Area code or place name is required")
		return
	}

	m := initialModel(areaCode, *dayFlag)
	m.appMode = *appFlag
	if areaCode == "" {
		m.loading = false
		m = m.askPlace()
	}
	p := tea.NewProgram(m, programOptions()...)
	if _, err := p.Run(); err != nil {
		fmt.Printf("Error running program: %v\n", err)
		os.Exit(1)
	}
}
