# goHeadache

Command Line tool for checking Low Pressure Headache information in Japan and worldwide

## Environment

Go 1.23.3

## Installation

```bash
cd goHeadache
go build
```

## Development Guidelines

- Do not run or build after each edit. The maintainer will run/build the code themselves.

## Usage

You can run goHeadache in two ways:

```bash
goHeadache <area_code | place_name> [-day <day>]
```

### Options

- `-day`: Filter output by specific day
  - Valid values: `yesterday`, `today`, `tomorrow`, `dayafter`
  - Optional: if omitted, shows all days
- `-app`: open the last place, or ask for one the first time. This is how the Cardputer Zero's launcher starts it. The place is saved in your user config directory (`~/.config/goHeadache/place` on Linux); runs without `-app` don't change it.

### Keys

- Arrow keys, `hjkl` or `WASD`: scroll and switch days
- `PgUp`/`PgDn`, `Home`/`End`: scroll faster
- `p`: type another place (no quotes needed there)
- `q`: quit

### Places

In Japan, use either:

- a 5-digit municipality code (市区町村コード), e.g. `13101`. Find yours at: https://geoshape.ex.nii.ac.jp/ka/resource/
- a municipality name, e.g. `千代田区` or `札幌市中央区`. If several places share the name (e.g. `府中市`), add the prefecture: `東京都府中市`.

Elsewhere, use the name of a city, e.g. `London` or `"New York"`. The best-known match is used, and the title shows which one it is. To pick another, add the state or country: there are many cities called San Jose, and `"San Jose"` is the one in California, so use `"San Jose, Costa Rica"` for the capital of Costa Rica. Put names with spaces in quotes; it usually works without them too, but not for names with an apostrophe. Many names also work in Chinese, Japanese or Korean (`波哥大`); if one isn't found, use the English name.

The forecast runs from yesterday to 15 days after today, the most Open-Meteo offers; the last day usually has only its first hours. Days and hours are in the local time of the place.

The municipality list is downloaded from GSI on first use and cached for 30 days in your user cache directory (`~/Library/Caches/goHeadache/` on macOS).

### Small screens

The layout adapts to the terminal size. At 70×20 or larger you get the full bordered table. Narrower or shorter terminals (e.g. Cardputer Zero, 45×10) get a compact table with one-line headers, emoji and color-coded pressure levels; under 40 columns only emoji are shown. The minimum is 20×5.

| 80×24 | 50×15 |
|:---:|:---:|
| <img src="docs/wide.png" width="460" alt="Bordered table with all columns"> | <img src="docs/compact.png" width="330" alt="Compact table with emoji and colored levels"> |
| **30×10** | **Cardputer Zero (45×10)** |
| <img src="docs/tiny.png" width="200" alt="Narrow table with emoji only"> | <img src="packaging/screenshots/levels.png" width="320" alt="Compact table without emoji on the Cardputer Zero"> |

On the Cardputer Zero's CLI (the terminal built into its launcher) goHeadache uses 16 colors and plain-text labels instead of emoji, since that terminal has no emoji glyphs and draws other colors wrongly; under 40 columns weather is abbreviated (`Cldy`, `Rain`, …) and levels are shown as `N`/`S`/`C`/`W`. It shows Japanese and Chinese, so place names display normally.

### Pressure Level

The pressure level is a rough estimate of headache risk from falling air pressure. **It is not medical advice, and the thresholds are not a medical standard.**

Pressure rises and falls twice a day by itself; in Tokyo it drops about 2.5 hPa from 09:00 to 15:00 on an average day. So goHeadache takes the fall over the past 6 hours and subtracts the usual change for that place and time of day, averaged over the past year:

| Fall in 6h beyond the usual | Level |
|---|---|
| < 2 hPa | Normal |
| 2 to < 4 hPa | Slight |
| 4 to < 6 hPa | Caution |
| ≥ 6 hPa | Warning |

A fall of 5 hPa or more over 24 hours is at least Slight, so that slow falls are not missed. Rising pressure never raises the level.

For places at 800 m or higher, the pressure shown and used is the actual pressure at the surface (about 755 hPa in Bogotá), because converting it to sea level adds errors that change with the temperature.

The year of pressure history is downloaded the first time you look up a place and cached for 30 days next to the municipality list. If it can't be downloaded, the level is shown as `N/A`.

What this is based on:

- **6 hours:** in headache diaries from 4,375 app users in Japan, a pressure decrease 6 hours before was associated with more headaches ([Katsuki et al. 2023](https://pubmed.ncbi.nlm.nih.gov/36853848/)).
- **5 hPa in a day:** among 28 migraine patients, attacks were more frequent when the next day's pressure was more than 5 hPa lower ([Kimoto et al. 2011](https://pubmed.ncbi.nlm.nih.gov/21921370/)). That study compared daily averages; goHeadache compares hours 24 hours apart.
- **Subtracting the usual change:** [頭痛ーる](https://zutool.jp/about) also bases its alerts on yearly averages for each part of the day. Its exact formula is not public, so levels will differ.
- **2, 4 and 6 hPa:** no study gives such thresholds. They were chosen so that higher levels stay rare: over a year in Tokyo, the highest level of the day was Normal on 46% of days, Slight on 38%, Caution on 10% and Warning on 5%. They have not been checked against headache records. In the tropics the weather changes the pressure much less, so levels above Slight are very rare there.

The evidence is mixed: a [2025 systematic review](https://pmc.ncbi.nlm.nih.gov/articles/PMC12617017/) found that some studies link pressure falls to more frequent migraines while others find no link, and sensitivity varies from person to person.

## Cardputer Zero package

`packaging/build-deb.sh` builds `dist/goheadache_<version>_arm64.deb` for the CardputerZero AppStore; the listing is in `app-builder.json`. It needs Go and `dpkg-deb` (macOS: `brew install dpkg`).

`packaging/release.sh patch`, `minor` or `major` releases an update: it bumps the version, commits, builds the package and runs the store's checks, then asks before it publishes anything. If you stop there to try the package on a device, `packaging/release.sh publish` picks it up again.

The package only adds files named after itself and has no services or install scripts, so it doesn't touch other apps or their data.

## Examples

For `Chiyoda, Tokyo` (area code: 13101):

```bash
# Show all days
$ goHeadache 13101

# Show only tomorrow's forecast
$ goHeadache 13101 -day tomorrow

# Same place by name
$ goHeadache 千代田区

# Outside Japan
$ goHeadache "New York"
$ goHeadache "San Jose, Costa Rica"
```

Sample output:
```
東京都千代田区 - Today
Time    Weather    Temp (°C)    Pressure (hPa)    Pressure Level
09:00   Sunny      18.0         1012.0            Normal
12:00   Fair       22.0         1008.9            Slight
15:00   Cloudy     21.0         1005.3            Caution
...
```

## Data Source Credits

Weather data provided by:
- [Open-Meteo](https://open-meteo.com/) (CC BY 4.0)

Place lookup:
- Outside Japan: [Open-Meteo Geocoding API](https://open-meteo.com/en/docs/geocoding-api), based on [GeoNames](https://www.geonames.org/) (CC BY 4.0)
- Municipality list: GSI [muni.js](https://maps.gsi.go.jp/js/muni.js)
- Coordinates: [GSI address search](https://msearch.gsi.go.jp/address-search/AddressSearch)

Area code list:
- https://geoshape.ex.nii.ac.jp/ka/resource/
