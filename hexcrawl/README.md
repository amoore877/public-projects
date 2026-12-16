# hexcrawl

A hex-crawl region generator and journey tracker for tabletop GMs, in Go
(standard library only).

- **Generate** a seeded region of flat-topped hexes: terrain from noise with a
  coastline, climate and biomes, rivers that always run downhill to the sea or
  a lake, settlements where people would live, roads between them, and points
  of interest for you to fill in. You get an SVG map, a Markdown hex key and a
  JSON save file.
- **Travel** across it: the party's hex, the day and watch, travel time by
  pace, terrain, roads and weather, rations and water for each PC, encounter
  checks, weather day by day (rolled, or read from a
  [campaign-weather](../campaign-weather/) log), and an append-only Markdown
  log for writing up the session.

![An example region](docs/example.svg)

## Run it

```bash
go run ./cmd/hexcrawl gen --seed 42                      # region-42.json, .svg and .md
go run ./cmd/hexcrawl gen --seed 7 --size 30x20 --hex-miles 3 --coast island --climate cold --out frostmere
go run ./cmd/hexcrawl render region-42.json              # redraw after editing names or notes in the JSON
go run ./cmd/hexcrawl serve region-42.json               # http://127.0.0.1:8078/, hover a hex for details
go run ./cmd/hexcrawl serve                              # no file: shows the seed-1 region
```

Or `go build ./cmd/hexcrawl` and use the `hexcrawl` binary.

### `gen` flags

| Flag | Default | Meaning |
|---|---|---|
| `--seed N` | random | The same seed and flags always make the same region. A random seed is printed. |
| `--size CxR` | `24x18` | Columns × rows, up to 99×99. Hexes are numbered column then row: `0312`. |
| `--hex-miles M` | `6` | Miles across one hex. |
| `--coast` | `random` | `west`, `east`, `north`, `south`, `island`, `none` or `random` (picked by seed). |
| `--sea F` | by coast | Share of the map that's sea: 0.3 for an edge coast, 0.45 for an island. |
| `--climate` | `temperate` | `cold`, `temperate` or `warm`. |
| `--wetter F` | `0` | −1 (arid) to 1 (soaking). |
| `--rivers N`, `--settlements N`, `--pois N` | by size | 0 picks by land area; −1 for none. |
| `--blank-pois` | off | Mark points of interest without suggesting what they are. |
| `--out BASE` | `region-SEED` | Writes BASE.json, BASE.svg and BASE.md. |

The JSON is the source of truth. Rename a town, add a `note` to any hex,
settlement or point of interest, then `hexcrawl render FILE.json` (or reload
the `serve` page). `render --only svg|md` and `--svg -`/`--md -` (stdout) are
there for scripts.

### The map

Terrain colours with small hand-drawn marks (trees, conifers, hills, peaks
with snow when cold, marsh, dunes, grass), a dark coastline, rivers that
widen below each tributary, dashed roads, cities/towns/villages, numbered
points of interest, hex numbers, lake and river names, a legend, a compass and
a scale bar. `serve` shows the same map with hover info (terrain, height,
river, road, settlement, point of interest, note, and hours to cross); click a
hex to pin it. It listens on 127.0.0.1 only and changes nothing.

## Journeys

```bash
hexcrawl journey start region-42.json --at Torohurst --pcs "Mira,Thorin,Ash" --rations 7 --water 2
hexcrawl journey move n ne ne                 # by direction: n ne se s sw nw
hexcrawl journey move 0613 0614               # or by adjacent hex number
hexcrawl journey move --to Kilmark --pace fast  # quickest overland route; camps and carries on
hexcrawl journey status                       # where, when, weather, supplies, hours to each neighbour
hexcrawl journey camp                         # stop for the day; set out at 08:00
hexcrawl journey rest --hours 4
hexcrawl journey supply --rations 5 --water 2 Mira   # everyone if no names; negative to remove
hexcrawl journey note "Thorin swears the hermit was lying"
hexcrawl serve region-42.json --journey journey.json # the party and its trail on the map
```

State lives in `journey.json` (`--state FILE` on every command); the log is
appended to `journey-log.md` beside it (`start --log FILE`).

How time works:

- **Speed.** 3 mph on open ground at normal pace (`--mph`); slow is ×2/3 and
  fast ×4/3, so 18, 24 or 30 miles in an 8-hour travel day (`--travel-hours`).
  A hex takes `hex miles ÷ speed × terrain`: plains and scrub ×1, tundra ×1.25,
  forest, taiga, hills and desert ×1.5, jungle and swamp ×2, mountains ×3.
  Along a road it's ×1 whatever the terrain. Entering a river hex off-road
  adds an hour to ford it. The day's weather divides the speed: ×3/4 slows,
  half pace, and shelter (no travel at all).
- **Days.** The party sets out at 08:00 (`--start-hour`). When the day's
  travel hours run out it camps, mid-hex if need be, and finishes the hex next
  morning. Watches are four hours: small hours, dawn, morning, afternoon,
  evening, night.
- **Supplies.** At midnight each PC eats a ration and drinks a day's water (two
  on a hot day or in desert). Waterskins refill to the starting amount on
  entering a hex with a river, a settlement, or a lake next to it, and a party
  camped at water drinks from it. Days without food or water are counted and
  logged.
- **Encounters.** A check every 4 hours of game time (`--encounter-every`), day
  and night, on a d6 (`--encounter-die`): an encounter on 1, or 2 in forest,
  jungle, swamp and mountains, and none in settlements. Change any of it with
  `--encounter-chance "default=1,forest=3,settlement=1"`. Rolls come from the
  journey's seed and the check's time, so a replayed journey rolls the same.
- **Weather.** Rolled each day from a small table by the party's temperature
  band, or read from a campaign-weather log with `--weather FILE`
  (`--weather-day N` picks which of its days is journey day 1). When the log
  runs out, rolled weather takes over and the log says so.

### Using campaign-weather

Roll the weather with [campaign-weather](../campaign-weather/) and pass the
file. hexcrawl reads its Markdown (the default), `--format text` and
`--format json` output, in metric or imperial; it uses each day's headline,
temperature band, travel pace, flavour line and effects. The spark format has
no travel column, so it's refused.

```bash
campaign-weather roll sitka --days 30 --seed 42 --start-month 11 > weather.md
hexcrawl journey start region-42.json --at 0312 --pcs "Mira,Thorin" --weather weather.md
```

### The log

```markdown
# Journey — The Ros Shire

- Started 2026-12-15 20:54 from Torohurst (1517) with Mira, Thorin · normal pace · 6-mile hexes
- Encounter checks: d6 every 4 h, encounter on 1 or less (forest 2, jungle 2, mountains 2, settlement 0, swamp 2)
- Weather rolled each day
- Region: `hexcrawl gen --seed 1 --size 24x18`

## Day 1 — Rain, mild · normal pace

> Steady rain soaks through everything by noon.

- `08:00` **[D1 · Morning · 1517]** Set out from Torohurst (1517) · rations/water: Mira 5/2, Thorin 5/2
- `10:00` **[D1 · Morning · 1516]** Entered 1516 (forest), by road
- `16:00` **[D1 · Evening · 1314]** Made camp in 1314 (forest) after 8h00 of travel
- `24:00` **[D1 · end of day · 1314]** 24 miles, 4 hexes, 3 encounter checks, 0 encounters
  - Ate a ration and drank a day's water each · rations/water: Mira 4/1, Thorin 4/1

## Day 2 — Gale, mild · slowed (3/4 pace)

- `08:00` **[D2 · Morning · 1314]** ⚔️ **Encounter** in 1314 (forest): d6 rolled 2, needed 2 or less
```

Every line is stamped with the game time, day, watch and hex. Notes are marked
📝 and encounters ⚔️. The file is only ever appended to; a second journey in the
same file gets its own `# Journey` heading.

## Develop and test

```bash
go vet ./...
go test -race ./...
go test ./internal/render -update   # accept a changed golden SVG and key
```

Tests check: the same seed makes the same region, byte for byte; every land
hex drains strictly downhill to water; every river descends at every step and
ends in the sea, a lake, or an earlier river; roads are unbroken, run between
their settlements, and connect every settlement on a landmass; the JSON save
round-trips exactly and bad files are refused; a golden SVG and key for a
small seed; journey arithmetic (hex times by terrain, road, ford, pace and
weather; multi-day travel; finishing a hex next morning; rations and water;
encounter rates and determinism); and parsing real campaign-weather output in
all three formats. The `serve` page and the CLI have their own tests.

Layout: `internal/hexgrid` (coordinates), `internal/region` (generation and
the save file), `internal/render` (SVG and key), `internal/web` (the view),
`internal/journey` (travel, weather, log), `cmd/hexcrawl`.

## Design decisions

- **Flat-topped hexes, odd-q columns, axial maths.** Hexes are stored row by
  row and numbered `CCRR` like most published hex maps; the save file carries
  both the number and the axial `q`, `r` of each hex.
- **Seeded streams per stage.** Terrain, climate, rivers, settlements, names
  and points of interest each draw from their own PCG stream, so asking for
  more settlements doesn't move the coast.
- **Elevation is depression-filled** (priority flood from the sea with a small
  slope), so every land hex has a strictly lower neighbour. Basins deeper than
  a threshold become lakes, a few hexes each at most; with `--coast none` the
  lowest hex is a lake that everything drains to. Rivers follow the lowest
  neighbour, so they can't run uphill or dead-end, and a river that meets
  another joins it.
- **Sea is low ground connected to the map edge.** Inland hollows below sea
  level stay land (and may become lakes), so there are no landlocked seas.
- **Biomes**: the top 9 % of land is mountains and the next 15 % hills; the
  rest goes by temperature (latitude, which matters more on bigger maps, minus
  height) and moisture (noise plus nearness to water) on a small Whittaker-style
  table.
- **Settlements** go greedily to the best sites (good ground, river, coast,
  lake shore, flat, mild), kept 3–4 hexes apart; the best tenth are cities and
  the next 30 % towns. Names are made from syllables, with endings that suit the
  site (-ford, -port, -crag).
- **Roads** are a minimum spanning tree over the settlements on each landmass,
  plus a link from each city and town to its nearest peer, routed by A* over
  travel cost with existing road cheap, so later roads join earlier ones.
- **Points of interest** are suggested from a short biome-flavoured list, or
  left blank for the GM with `--blank-pois`.
- **Save schema v1.** `schema` is checked on load; newer files are refused.
  The file records the options and the command that makes it again.
- **Journeys are CLI subcommands, not a TUI**, so they script and keep the
  project dependency-free. All randomness is keyed on the journey seed and the
  game time or day, never on how commands were batched.
- **campaign-weather is read, not imported**: hexcrawl parses the files it
  writes, so the two projects stay independent.
- Generation uses floating point; the same seed gives the same region on the
  same CPU architecture. A save file is the way to share a region exactly.

## Later

- Edit in the browser (rename, notes, move a settlement) instead of in the JSON.
- Rivers along hex edges as an option, and deltas and lake outflows.
- Roads that bridge rather than ford; trails and sea lanes between ports.
- Per-biome encounter tables (what you meet, not just whether), and forage and
  hunt rolls to stretch rations.
- Navigation checks and getting lost in forest and fog.
- Mark explored hexes and a player-facing map with unexplored hexes hidden.
- Mounts and vehicles with their own speeds; boats on rivers and the coast.
- PNG export, and print layouts across several pages for big maps.
- Undo for the journey's last move.
