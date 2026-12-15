# campaign-weather

Real climate for fantasy places. Pick a real weather station ("my north coast
weathers like Sitka"), fit a small statistical model to its daily history, and
roll believable, seeded, day-by-day weather for your campaign, with short
flavour text and table-ready effects.

Data comes from NOAA's [GHCN-Daily](https://www.ncei.noaa.gov/products/land-based-station/global-historical-climatology-network-daily)
archive. Standard library only; nothing is called at run time except NOAA's
file server, and only when you fetch.

```bash
go run ./cmd/campaign-weather stations --search sitka
go run ./cmd/campaign-weather fetch USW00025333        # or: fetch sitka
go run ./cmd/campaign-weather fit USW00025333          # optional; roll fits on demand
go run ./cmd/campaign-weather roll USW00025333 --days 30 --seed 1977 --start-month 11
go run ./cmd/campaign-weather check USW00025333        # rolled vs observed climate
```

```
Day 10 · 10 November · 8°C/1°C · 39.1 mm
  Downpour, cool · half pace
  Rain hammers so hard it bounces knee-high off the road.
  - Downpour: lightly obscured; disadvantage on Perception that relies on sight or hearing; unprotected flames go out.
  - Streams flood: fords may be impassable and low roads wash out.
  - Patches of fog in the hollows: sight-based Perception is harder at dawn.

Day 11 · 11 November · 6°C/0°C
  Broken cloud, cool · normal pace
  A patchwork sky of sun and shadow moves across the fields.
```

(From `--format text`; the default is a Markdown table followed by the same
day-by-day notes.)

## Commands

| Command | What it does |
|---|---|
| `stations --search WORDS` | Searches NOAA's station list by name (every word must match). Long-running reference stations (GSN, airports with WMO numbers) come first; rain-gauge-only volunteer stations last. |
| `fetch STATION` | Downloads the station's daily file. `--refresh` downloads again. |
| `fit STATION` | Fits the model and prints a monthly summary. `--years 30` (default), `--end-year`, `--wet 1.0` (mm for a wet day), `-o model.json`. |
| `roll STATION` | Rolls weather. See below. |
| `check STATION` | Generates 100 years (`--years`) and compares them with the observed record month by month, plus spell lengths by season. `--all` lists every check, `--json` writes them all. |

A station is an 11-character GHCN ID (`USW00025333`) or a name (`sitka`), which
uses the best match and says which. Some well-known ones:

| Place | ID | Notes |
|---|---|---|
| Sitka, Alaska | `USW00025333` | wet, mild, foggy, windy winters; occasional snow |
| Phoenix, Arizona | `USW00023183` | scorching summers, monsoon storms, dust |
| Reykjavik, Iceland | `IC000004030` | no snowfall or weather-type data in GHCN |
| Edinburgh, Scotland | `UKE00105888` | Royal Botanic Garden; no snowfall or weather-type data |

### Rolling

```bash
campaign-weather roll sitka --days 30 --seed 42 --start-month 11 --start-day 1
campaign-weather roll USW00023183 --days 14 --warmer 3C --wetter -50% --format spark --units imperial
campaign-weather roll sitka --days 60 --start-month 12 --year 1492 \
  --months "Hammer,Alturiak,Ches,Tarsakh,Mirtul,Kythorn,Flamerule,Eleasis,Eleint,Marpenoth,Uktar,Nightal"
```

- `--start-month` is the **real** month the first in-world day falls in. With
  `--months`, in-world month 1 is January's climate, month 2 February's, and
  so on; months keep real lengths (no leap days). `--year` adds a year that
  ticks over on 1 January.
- `--warmer 5C` (or `-3C`, `9F`) shifts every temperature. Snow follows the
  shifted temperatures, so a warmer Sitka rains more and snows less.
- `--wetter 20%` (or `-40%`) changes total precipitation by exactly that much:
  part through more wet days, part through heavier ones.
- `--format md|text|json|spark`. JSON is always metric. `spark` is a strip of
  sparklines (highs, lows, precipitation) and one weather symbol per day;
  `--ascii` swaps the block characters for plain ASCII.
- `--seed` makes a roll repeatable; without it a random seed is picked and
  printed. The last line of every log is the command that rolls it again.

### What a day carries

High and low, precipitation (rain, snow or sleet, with new snow depth), snow on
the ground, and fog, thunder, hail, high wind and dust flags where the station
records them. Each day gets a headline (Fair, Drizzle, Downpour, Blizzard, Dust
storm…), a temperature band, one line of flavour to read out, effects for the
table, and a travel pace (normal, 3/4, half, or shelter).

Effects are suggestions in the loose language of d20 games (obscured areas,
difficult terrain, disadvantage on Perception), not rules text. Use what fits
your table.

## Cache

Downloads and fitted models live in your user cache directory
(`~/Library/Caches/campaign-weather` on macOS, `~/.cache/campaign-weather` on
Linux), never in the repo. The station list is about 11 MB; a station's daily
file is usually 0.5–2 MB. Set `CAMPAIGN_WEATHER_CACHE` to use another folder,
and `CAMPAIGN_WEATHER_BASE_URL` to use a GHCN-Daily mirror.

## Development

```bash
go test ./... -cover
go vet ./...
```

Tests are offline. They use trimmed ten-year records for Sitka and Phoenix
(2015–2024: temperature, precipitation, snow, wind and the weather types used)
in `internal/ghcn/testdata`, served from a local test server.

How it works, and why: [docs/DESIGN.md](docs/DESIGN.md).

Weather data: NOAA National Centers for Environmental Information, GHCN-Daily.
