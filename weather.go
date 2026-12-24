package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
)

const (
	muniURL = "https://maps.gsi.go.jp/js/muni.js" // GSI's municipality list

	// Downloads kept in the user cache directory (~/Library/Caches/goHeadache
	// on macOS) are refreshed after this long.
	cacheMaxAge = 30 * 24 * time.Hour
)

// Matches lines like: GSI.MUNI_ARRAY["13101"] = '13,東京都,13101,千代田区';
var muniLine = regexp.MustCompile(`MUNI_ARRAY\["(\d+)"\]\s*=\s*'\d+,([^,']+),\d+,([^']+)'`)

var httpClient = &http.Client{Timeout: 15 * time.Second}

// Above this elevation (m) the pressure at the surface is used: reducing it to
// sea level adds errors that change with the temperature.
const highElevation = 800

type WeatherData struct {
	PlaceName string
	Zone      *time.Location // local time there
	FirstDate time.Time      // the date of Days[0], at 00:00 UTC
	Days      [][]HourlyData // from yesterday to the last day with data
}

// forecastDays is the most days Open-Meteo forecasts, today included. The last
// one usually has data for its first hours only.
const forecastDays = 16

type HourlyData struct {
	Hour           int
	WeatherCode    *int
	Temp, Pressure *float64 // °C, hPa (sea level, or surface above highElevation)
	PressureLevel  string
}

// getCached returns the cached file name while it is fresh, otherwise downloads
// u again; a stale copy is used if the download fails. Content that valid
// rejects is neither used nor cached.
func getCached(name, u string, valid func([]byte) bool) ([]byte, error) {
	var path string
	var cached []byte
	if dir, err := os.UserCacheDir(); err == nil {
		path = filepath.Join(dir, "goHeadache", name)
		if b, err := os.ReadFile(path); err == nil && valid(b) {
			cached = b
			if info, err := os.Stat(path); err == nil && time.Since(info.ModTime()) < cacheMaxAge {
				return cached, nil
			}
		}
	}

	body, err := getBody(u)
	if err == nil && !valid(body) {
		err = fmt.Errorf("unexpected content from %s", u)
	}
	if err != nil {
		if cached != nil {
			return cached, nil
		}
		return nil, err
	}
	if path != "" { // caching is best effort
		_ = os.MkdirAll(filepath.Dir(path), 0o755)
		_ = os.WriteFile(path, body, 0o644)
	}
	return body, nil
}

// resolveLocation returns the name and coordinates of a place: a Japanese
// municipality if the query is one, otherwise a place anywhere in the world.
func resolveLocation(query string) (string, float64, float64, error) {
	query = strings.TrimSpace(query)
	isCode := query != "" && strings.Trim(query, "0123456789") == ""
	if isCode || strings.ContainsFunc(query, isJapaneseScript) {
		name, lat, lon, err := resolveMunicipality(query)
		if isCode || !errors.Is(err, errNotMunicipality) {
			return name, lat, lon, err
		}
	}
	return resolveWorldwide(query)
}

func isJapaneseScript(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana)
}

// resolveWorldwide looks a place up in Open-Meteo's geocoder, which puts the
// best-known match first and accepts "Cartagena, Spain" to pick another one.
func resolveWorldwide(query string) (string, float64, float64, error) {
	// Names are only matched in the requested language. Japanese goes before
	// Chinese, so that 東京 is the one in Japan.
	langs := []string{"en"}
	if strings.ContainsFunc(query, isJapaneseScript) {
		langs = []string{"ja", "zh"}
	} else if strings.ContainsFunc(query, func(r rune) bool { return unicode.Is(unicode.Hangul, r) }) {
		langs = []string{"ko"}
	}
	for _, lang := range langs {
		var resp struct {
			Results []struct {
				Name, Admin1        string
				CountryCode         string `json:"country_code"`
				Latitude, Longitude float64
				Population          int
			}
		}
		u := "https://geocoding-api.open-meteo.com/v1/search?count=10&language=" + lang +
			"&name=" + url.QueryEscape(strings.ReplaceAll(query, "，", ", "))
		if err := getJSON(u, &resp); err != nil {
			return "", 0, 0, fmt.Errorf("looking up %q: %w", query, err)
		}
		// Other languages lack some big cities (Tokyo as 东京, Busan as 부산)
		// but have hamlets of the same name, so take only places with a known
		// population there.
		i := 0
		for lang != "en" && i < len(resp.Results) && resp.Results[i].Population == 0 {
			i++
		}
		if i == len(resp.Results) {
			continue
		}
		r := resp.Results[i]
		name := r.Name
		if r.Admin1 != "" && r.Admin1 != r.Name {
			name += ", " + r.Admin1
		}
		if r.CountryCode != "" {
			name += ", " + r.CountryCode
		}
		return name, r.Latitude, r.Longitude, nil
	}
	return "", 0, 0, fmt.Errorf("no place called %q found; try its English name", query)
}

var errNotMunicipality = errors.New("not a known area code or municipality name")

// resolveMunicipality accepts a 5-digit municipality code (13101) or a
// municipality name (千代田区, 東京都府中市) and returns its address and
// coordinates. A name shared by several places must include the prefecture.
func resolveMunicipality(query string) (string, float64, float64, error) {
	js, err := getCached("muni.js", muniURL, muniLine.Match)
	if err != nil {
		return "", 0, 0, fmt.Errorf("downloading municipality list: %w", err)
	}
	var addresses, labels []string
	for _, m := range muniLine.FindAllStringSubmatch(string(js), -1) {
		code := fmt.Sprintf("%05s", m[1])
		name := strings.NewReplacer(" ", "", "　", "").Replace(m[3])
		if query == code || query == name || query == m[2]+name {
			addresses = append(addresses, m[2]+name)
			labels = append(labels, fmt.Sprintf("%s%s (%s)", m[2], name, code))
		}
	}
	switch {
	case len(addresses) == 0:
		return "", 0, 0, fmt.Errorf("%q is %w", query, errNotMunicipality)
	case len(addresses) > 1:
		return "", 0, 0, fmt.Errorf("%q matches %s; add the prefecture or use the area code", query, strings.Join(labels, ", "))
	}
	address := addresses[0]

	var results []struct {
		Geometry   struct{ Coordinates []float64 } // [lon, lat]
		Properties struct{ Title string }
	}
	if err := getJSON("https://msearch.gsi.go.jp/address-search/AddressSearch?q="+url.QueryEscape(address), &results); err != nil {
		return "", 0, 0, fmt.Errorf("finding coordinates for %s: %w", address, err)
	}
	var coords []float64
	for _, r := range results { // prefer the exact match, else the first result
		if len(r.Geometry.Coordinates) >= 2 && (coords == nil || r.Properties.Title == address) {
			coords = r.Geometry.Coordinates
			if r.Properties.Title == address {
				break
			}
		}
	}
	if coords == nil {
		return "", 0, 0, fmt.Errorf("finding coordinates for %s: no results", address)
	}
	return address, coords[1], coords[0], nil
}

func fetchWeatherData(place string) (WeatherData, error) {
	name, lat, lon, err := resolveLocation(place)
	if err != nil {
		return WeatherData{}, err
	}

	// past_days=2: the day before yesterday gives yesterday's first hours a
	// 24-hour pressure history.
	var resp struct {
		Elevation float64
		UTCOffset int    `json:"utc_offset_seconds"`
		Zone      string `json:"timezone_abbreviation"`
		ZoneName  string `json:"timezone"` // such as Europe/London
		Hourly    struct {
			Time        []int64    // Unix time, from 00:00 local time
			Temperature []*float64 `json:"temperature_2m"`
			SeaLevel    []*float64 `json:"pressure_msl"`
			Surface     []*float64 `json:"surface_pressure"`
			WeatherCode []*int     `json:"weather_code"`
		}
	}
	u := fmt.Sprintf("https://api.open-meteo.com/v1/forecast?latitude=%.4f&longitude=%.4f"+
		"&hourly=temperature_2m,pressure_msl,surface_pressure,weather_code"+
		"&past_days=2&forecast_days=%d&timezone=auto&timeformat=unixtime", lat, lon, forecastDays)
	if err := getJSON(u, &resp); err != nil {
		return WeatherData{}, fmt.Errorf("fetching forecast: %w", err)
	}
	h := resp.Hourly
	pressure, variable := h.SeaLevel, "pressure_msl"
	if resp.Elevation >= highElevation {
		pressure, variable = h.Surface, "surface_pressure"
	}
	if n := len(h.Time); len(h.Temperature) != n || len(pressure) != n || len(h.WeatherCode) != n {
		return WeatherData{}, fmt.Errorf("fetching forecast: hourly arrays have different lengths")
	}

	usual := usualPressureChange(lat, lon, variable)
	// The named zone gets daylight saving changes during the forecast right;
	// the current offset is for systems without a time zone database.
	zone, err := time.LoadLocation(resp.ZoneName)
	if err != nil || resp.ZoneName == "" {
		zone = time.FixedZone(resp.Zone, resp.UTCOffset)
	}
	// Dates are compared at 00:00 UTC, where every day has 24 hours.
	date := func(t time.Time) time.Time {
		y, m, d := t.In(zone).Date()
		return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	}
	data := WeatherData{PlaceName: name, Zone: zone, FirstDate: date(time.Now()).AddDate(0, 0, -1)}

	// Leave out the hours after the end of the forecast.
	end := len(h.Time)
	for end > 0 && h.Temperature[end-1] == nil && pressure[end-1] == nil && h.WeatherCode[end-1] == nil {
		end--
	}
	for i, unix := range h.Time[:end] {
		t := time.Unix(unix, 0).In(zone)
		day := int(date(t).Sub(data.FirstDate).Hours()) / 24
		if day < 0 {
			continue
		}
		for len(data.Days) <= day {
			data.Days = append(data.Days, nil)
		}
		level := "N/A"
		if usual != nil {
			level = pressureLevel(pressure, i, usual[t.UTC().Hour()])
		}
		data.Days[day] = append(data.Days[day], HourlyData{t.Hour(), h.WeatherCode[i], h.Temperature[i], pressure[i], level})
	}
	return data, nil
}

// usualPressureChange returns, for each hour of the day in UTC, the average
// 6-hour change of a pressure variable at a place over the past year. Pressure
// rises and falls twice a day by itself (in Tokyo it drops about 2.5 hPa from
// 09:00 to 15:00), so only the rest of a change says anything about the
// weather. It returns nil if the history is unavailable.
func usualPressureChange(lat, lon float64, variable string) *[24]float64 {
	parse := func(b []byte) *[24]float64 {
		var resp struct {
			Hourly map[string]json.RawMessage // from 00:00 UTC
		}
		var p []*float64
		if json.Unmarshal(b, &resp) != nil || json.Unmarshal(resp.Hourly[variable], &p) != nil {
			return nil
		}
		var sum, n [24]float64
		for i := 6; i < len(p); i++ {
			if p[i] != nil && p[i-6] != nil {
				sum[i%24] += *p[i] - *p[i-6]
				n[i%24]++
			}
		}
		for h := range sum {
			if n[h] < 300 { // not a full year
				return nil
			}
			sum[h] /= n[h]
		}
		return &sum
	}

	// The archive runs a few days behind.
	end := time.Now().UTC().AddDate(0, 0, -7)
	u := fmt.Sprintf("https://archive-api.open-meteo.com/v1/archive?latitude=%.4f&longitude=%.4f"+
		"&hourly=%s&start_date=%s&end_date=%s",
		lat, lon, variable, end.AddDate(-1, 0, 1).Format(time.DateOnly), end.Format(time.DateOnly))
	b, err := getCached(fmt.Sprintf("%s_%.4f_%.4f.json", variable, lat, lon), u,
		func(b []byte) bool { return parse(b) != nil })
	if err != nil {
		return nil
	}
	return parse(b)
}

// pressureLevel approximates headache risk at hour i from how much more the
// pressure fell over the past 6 hours than usual, the average change at that
// time of day: <2 hPa Normal, <4 Slight, <6 Caution, else
// Warning. A fall of 5 hPa or more over 24 hours is at least Slight. Rising
// pressure is Normal. See the README for the reasoning.
func pressureLevel(p []*float64, i int, usual float64) string {
	if i < 24 || p[i] == nil || p[i-6] == nil || p[i-24] == nil {
		return "N/A"
	}
	// Pressure has one decimal; rounding keeps float error off the thresholds.
	round := func(x float64) float64 { return math.Round(x*10) / 10 }
	excess := round(*p[i-6] - *p[i] + usual)
	level := min(max(int(excess/2), 0), 3)
	if round(*p[i-24]-*p[i]) >= 5 {
		level = max(level, 1)
	}
	return []string{"Normal", "Slight", "Caution", "Warning"}[level]
}

func getBody(u string) ([]byte, error) {
	resp, err := httpClient.Get(u)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s returned %s", resp.Request.URL.Host, resp.Status)
	}
	return io.ReadAll(resp.Body)
}

func getJSON(u string, v any) error {
	body, err := getBody(u)
	if err != nil {
		return err
	}
	return json.Unmarshal(body, v)
}

// translateWeatherCode turns a WMO weather code into a short label.
func translateWeatherCode(code *int) string {
	if code == nil {
		return "N/A"
	}
	switch c := *code; {
	case c == 0:
		return "Sunny"
	case c == 1 || c == 2:
		return "Fair"
	case c == 3:
		return "Cloudy"
	case c == 45 || c == 48:
		return "Foggy"
	case c >= 51 && c <= 57:
		return "Drizzle"
	case c >= 61 && c <= 67, c >= 80 && c <= 82:
		return "Rainy"
	case c >= 71 && c <= 77, c == 85 || c == 86:
		return "Snowy"
	case c >= 95 && c <= 99:
		return "Stormy"
	default:
		return "Unknown"
	}
}
