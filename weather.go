package main

import (
	"encoding/json"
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
)

const (
	muniURL = "https://maps.gsi.go.jp/js/muni.js" // GSI's municipality list

	// Downloads kept in the user cache directory (~/Library/Caches/goHeadache
	// on macOS) are refreshed after this long.
	cacheMaxAge = 30 * 24 * time.Hour
)

// Matches lines like: GSI.MUNI_ARRAY["13101"] = '13,東京都,13101,千代田区';
var muniLine = regexp.MustCompile(`MUNI_ARRAY\["(\d+)"\]\s*=\s*'\d+,([^,']+),\d+,([^']+)'`)

var (
	jst        = time.FixedZone("JST", 9*60*60)
	httpClient = &http.Client{Timeout: 15 * time.Second}
)

type WeatherData struct {
	PlaceName                               string
	Yesterday, Today, Tomorrow, DayAfterTom []HourlyData
}

type HourlyData struct {
	Hour           int
	WeatherCode    *int
	Temp, Pressure *float64 // °C, hPa (sea level)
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

// resolveLocation accepts a 5-digit municipality code (13101) or a
// municipality name (千代田区, 東京都府中市) and returns its address and
// coordinates. A name shared by several places must include the prefecture.
func resolveLocation(query string) (string, float64, float64, error) {
	js, err := getCached("muni.js", muniURL, muniLine.Match)
	if err != nil {
		return "", 0, 0, fmt.Errorf("downloading municipality list: %w", err)
	}
	query = strings.TrimSpace(query)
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
		return "", 0, 0, fmt.Errorf("%q is not a known area code or municipality name", query)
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
		Hourly struct {
			Time        []string
			Temperature []*float64 `json:"temperature_2m"`
			Pressure    []*float64 `json:"pressure_msl"`
			WeatherCode []*int     `json:"weather_code"`
		}
	}
	u := fmt.Sprintf("https://api.open-meteo.com/v1/forecast?latitude=%.4f&longitude=%.4f"+
		"&hourly=temperature_2m,pressure_msl,weather_code&past_days=2&forecast_days=3&timezone=Asia%%2FTokyo", lat, lon)
	if err := getJSON(u, &resp); err != nil {
		return WeatherData{}, fmt.Errorf("fetching forecast: %w", err)
	}
	h := resp.Hourly
	if n := len(h.Time); len(h.Temperature) != n || len(h.Pressure) != n || len(h.WeatherCode) != n {
		return WeatherData{}, fmt.Errorf("fetching forecast: hourly arrays have different lengths")
	}

	usual := usualPressureChange(lat, lon)
	data := WeatherData{PlaceName: name}
	days := []*[]HourlyData{&data.Yesterday, &data.Today, &data.Tomorrow, &data.DayAfterTom}
	y, m, d := time.Now().In(jst).AddDate(0, 0, -1).Date()
	yesterday := time.Date(y, m, d, 0, 0, 0, 0, jst)
	for i, ts := range h.Time {
		t, err := time.ParseInLocation("2006-01-02T15:04", ts, jst)
		if err != nil {
			return WeatherData{}, fmt.Errorf("fetching forecast: bad time %q", ts)
		}
		if day := int(t.Sub(yesterday).Hours()) / 24; !t.Before(yesterday) && day < len(days) {
			*days[day] = append(*days[day], HourlyData{t.Hour(), h.WeatherCode[i], h.Temperature[i], h.Pressure[i], pressureLevel(h.Pressure, i, usual)})
		}
	}
	return data, nil
}

// usualPressureChange returns, for each hour of the day, the average 6-hour
// sea-level pressure change at a place over the past year. Pressure rises and
// falls twice a day by itself (in Tokyo it drops about 2.5 hPa from 09:00 to
// 15:00), so only the rest of a change says anything about the weather. It
// returns nil if the history is unavailable.
func usualPressureChange(lat, lon float64) *[24]float64 {
	parse := func(b []byte) *[24]float64 {
		var resp struct {
			Hourly struct {
				Pressure []*float64 `json:"pressure_msl"` // from 00:00 JST
			}
		}
		if json.Unmarshal(b, &resp) != nil {
			return nil
		}
		var sum, n [24]float64
		p := resp.Hourly.Pressure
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
	end := time.Now().In(jst).AddDate(0, 0, -7)
	u := fmt.Sprintf("https://archive-api.open-meteo.com/v1/archive?latitude=%.4f&longitude=%.4f"+
		"&hourly=pressure_msl&start_date=%s&end_date=%s&timezone=Asia%%2FTokyo",
		lat, lon, end.AddDate(-1, 0, 1).Format(time.DateOnly), end.Format(time.DateOnly))
	b, err := getCached(fmt.Sprintf("pressure_%.4f_%.4f.json", lat, lon), u,
		func(b []byte) bool { return parse(b) != nil })
	if err != nil {
		return nil
	}
	return parse(b)
}

// pressureLevel approximates headache risk at hour i (p starts at 00:00) from
// how much more the sea-level pressure fell over the past 6 hours than it
// usually does at that time of day: <2 hPa Normal, <4 Slight, <6 Caution, else
// Warning. A fall of 5 hPa or more over 24 hours is at least Slight. Rising
// pressure is Normal. See the README for the reasoning.
func pressureLevel(p []*float64, i int, usual *[24]float64) string {
	if usual == nil || i < 24 || p[i] == nil || p[i-6] == nil || p[i-24] == nil {
		return "N/A"
	}
	// Pressure has one decimal; rounding keeps float error off the thresholds.
	round := func(x float64) float64 { return math.Round(x*10) / 10 }
	excess := round(*p[i-6] - *p[i] + usual[i%24])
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
