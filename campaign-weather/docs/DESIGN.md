# Design

How campaign-weather works today and what might come next, with the
decisions behind it. Decisions are numbered W1, W2, …; milestones are at the
end.

## Built (v0.1.0)

### Data

| # | Decision | Why |
|---|---|---|
| W1 | **NOAA GHCN-Daily, per-station files.** `fetch` downloads `by_station/<ID>.csv.gz` from `https://www.ncei.noaa.gov/pub/data/ghcn/daily` (long format: one element per line) and `ghcnd-stations.txt` for names. | One small gzipped file per station, no API key, no paging. The NCEI access-data API covers the same records but needs more requests for long histories. |
| W2 | **Elements read:** TMAX, TMIN (tenths °C), PRCP (tenths mm), SNOW, SNWD (mm), WSF5 and WSF2 (tenths m/s), and weather types WT01/WT02 (fog), WT03 (thunder), WT05 (hail), WT07 (dust or sand), WT11 (high wind). Values with a quality flag are dropped. Everything is converted to °C, mm and m/s on load. | These are what a GM can use. Other WT types (smoke, glaze, drizzle) are rare or overlap with what the model already rolls. |
| W3 | **Cache under `os.UserCacheDir()/campaign-weather`.** Downloads go to a temp file and are renamed, so a failed download leaves nothing behind. Cached files are used until `--refresh`. `CAMPAIGN_WEATHER_CACHE` and `CAMPAIGN_WEATHER_BASE_URL` override the folder and the server (tests use both). | Keeps the repo free of data and lets tests run offline against a local server. |
| W4 | **Station search is substring-per-word over name, state and ID**, ranked: GSN, WMO-numbered, first-order US (`USW`) and HCN stations first; volunteer rain gauges (`US1…`, `CA1…`) last; CRN stations get no bonus (records start in the 2000s and most lack snowfall). A name passed to `fetch`, `fit` or `roll` uses the top match and says so on stderr. | "sitka" should find the airport with 80 years of data, not a rain gauge. |

### Model

Everything is fitted per calendar month over the most recent 30 complete
years (`--years`, `--end-year`).

| # | Decision | Why |
|---|---|---|
| W5 | **Wet day = at least 1.0 mm** (`--wet`). | The usual threshold in weather generators; trace and dew amounts would otherwise make every coastal day "wet". |
| W6 | **First-order wet/dry Markov chain per month**: P(wet after dry) and P(wet after wet), from consecutive pairs of reported days. A month with fewer than 5 wet-after-wet pairs uses the whole year's value. | Simple, reproduces wet-day fraction and mean spell lengths well (see W13). A second-order chain would help long desert dry spells but needs far more data per month. |
| W7 | **Empirical wet-day amounts**: 41 quantiles (0, 2.5, …, 100 %) per month, sampled with linear interpolation. Months with fewer than 20 wet days borrow neighbouring months' amounts for the shape, rescaled to the month's own mean when it has at least 3. | Keeps real skew and the real biggest days without choosing a distribution; quantiles keep the model file small. |
| W8 | **Temperatures: wet/dry conditional means, smoothed by day of year, plus AR(1) anomalies.** Monthly means of TMAX and TMIN on dry and wet days are turned into a daily curve by linear interpolation between month midpoints, with the knots adjusted so each month's average matches its target (plain interpolation flattens July and January). Residual spread is per month. Standardised anomalies follow an AR(1) each, with lag-1 autocorrelation and the same-day TMAX/TMIN correlation fitted from the record. A low above the high is pulled together. Months with too few wet (or dry) days use the year's average wet-day shift. | The classic Richardson-style generator, small enough to read: wet days are cooler in summer and milder in winter, and warm or cold spells persist for days. |
| W9 | **Snow: P(snow given wet) by 1 °C bin of the day's high**, from −10 to +9 °C, fitted from the station's **whole record** (needs 200 wet days with snowfall reported), shrunk toward a default rule (all snow at or below 0 °C, none from 3 °C) with 2 pseudo-days per bin and forced not to rise with temperature. New snow = precipitation × the median snow:liquid ratio (default 10). Snow with a high above 1 °C is sleet with half the snowfall. | Many stations stop reporting snowfall (Sitka airport since 1996), but the rain/snow split depends on temperature more than on the decade. |
| W10 | **Snow on the ground** starts at the median depth observed in the first week of the start month (scaled down by `--warmer`, 5 °C removes it), then gains new snow and loses 3 % a day to settling, 12 mm per °C of daily mean above freezing, and 2 mm per mm of rain. | Not fitted, but enough to make "deep snow" effects persist and melt plausibly. |
| W11 | **Weather types at empirical rates by month, split wet/dry.** WT elements are only written when they happen, so a year counts as reporting if it has any WT element; rates use only reporting years. High wind is WT11, or a 5-second gust of at least 20 m/s (~45 mph), or a 2-minute wind of at least 15 m/s. Flags are independent day to day. | Honest rates even at stations that stopped coding weather types; many stations outside the US have none, and then no flags are rolled. |
| W12 | **Seeded and deterministic.** PCG from `math/rand/v2`, a fixed number of draws per day (so offsets don't reshuffle the whole stream), and a separate seeded pick of the flavour line. | Same command, same month of weather; the log's last line is the command. |

### Validation

| # | Decision | Why |
|---|---|---|
| W13 | **`check` and the tests compare 100 generated years with the fitting window**: per month mean high and low (±1 °C), wet-day fraction (±0.04), precipitation per day (±15 %, at least 0.2 mm) and snow-day fraction (±0.04, only for months with 150+ snowfall reports); mean wet and dry spell lengths per season (±25 %, at least half a day, seasons with 10+ observed spells). Spells touching a gap in the record are dropped. Tests require 95 % of checks to pass on both fixtures. | Monthly spell means are too noisy (a Phoenix spring has a handful of dry spells a decade, and they run across month ends). Live: Sitka 56/56, Phoenix 68/68, Edinburgh 55/56, Reykjavik 54/56. |

### Fantasy layer

| # | Decision | Why |
|---|---|---|
| W14 | **Offsets.** `--warmer` adds to every temperature (accepts C or F). `--wetter p` changes total precipitation by exactly 1+p: the wet-day fraction is scaled by √(1+p) (capped at 95 %) keeping P(wet after wet), and amounts make up the rest. −100 % means no rain. | "Like Sitka but colder" and "like Phoenix but wetter" in one flag each, with a total that's exactly what was asked. |
| W15 | **Headlines by the most dramatic thing that day**: blizzard (≥10 cm snow with high wind), heavy snow, snow (≥2 cm), flurries, sleet, thunderstorm, downpour (≥30 mm), heavy rain (≥12 mm), rain (≥3 mm), drizzle, dust storm, dry thunder, fog, gale, dusty haze, broken cloud (dry after a wet day), fair. Temperature bands go by the high (scorching ≥40 °C … bitter), with "frosty dawn" when the low is at or below freezing. Dry days are "fair", not "clear": the model has no cloud. | One glance tells the GM what to describe. |
| W16 | **Effects are short, original and system-light**: obscurement, difficult terrain, disadvantage on the relevant Perception, flames, fords, lightning, heat and cold exhaustion risk, deep snow. **Travel pace** is the worst of the day's effects: normal, 3/4, half, or shelter (blizzard). Three flavour lines per headline, picked by seed and day. No SRD text is copied. | Useful at the table without tying the tool to one edition's wording. |
| W17 | **Calendar.** `--start-month` maps the first in-world day to a real month; `--months` renames the twelve months (month i = real month i); `--year` adds a year that ticks on 1 January. Real month lengths, no leap days. | Most fantasy calendars are twelve months; a GM can map a 10-day "week" calendar by ignoring the names. |
| W18 | **Outputs**: Markdown (table plus day-by-day notes) by default, plain text, JSON (metric, with the reports), and a sparkline strip (60 days a row) with one ASCII symbol per day; `--units imperial` for °F and inches. | Paste into session notes, read at the table, or feed another tool. |

## Milestones

1. **v0.1.0 (built).** Station search, fetch and cache, fit, roll with offsets and in-world calendar, four output formats, `check`, fixtures for Sitka and Phoenix, ≥90 % coverage per package.

## Possible next steps

- **W19. Second-order or mixed-order occurrence** for arid stations, where first-order chains run dry spells long in autumn (Phoenix Sep–Nov is the closest live miss on 10 years of fixture data).
- **W20. Persistent flags.** Fog and wind come in runs; a two-state chain per flag would make "three days of sea fog" happen as often as it does.
- **W21. Blend two stations** ("half Edinburgh, half Reykjavik") by mixing model parameters.
- **W22. Cloud cover** from GHCN's sunshine or cloud elements where present, to tell "fair" from "clear".
- **W23. A roll that continues**: save the last day's state so next session's weather follows on.
