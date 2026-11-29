# dungen

A seeded dungeon generator for tabletop games. It prints a map of numbered
rooms joined by corridors, as ASCII or SVG, with a key for the DM to fill in.
The same seed and options always give the same map.

```bash
go run ./cmd/dungen --seed 1977 --width 80 --height 36 --rooms 12
go run ./cmd/dungen --seed 1977 --format svg -o crypt.svg
go run ./cmd/dungen --seed 1977 --format json -o crypt.json   # save, add notes, then:
go run ./cmd/dungen render --format svg -o crypt.svg crypt.json
```

```
dungen · seed 13 · 40×20 · 4 rooms · 1 square = 10 ft

                           -----------
                           |.........|
                           |....1....|
 ---------                 |.........|
 |.......|     ------      -----+-----
 |...2...+#####+....|           #
 |.......|     |....+############
 ---------     |..3.|    -------+---
               ------    |....4....|
                         -----------

Key
1. 90×50 ft · S → 3, 4: ________________
2. 70×90 ft · E → 3: ________________
3. 40×100 ft · E → 1, 4 · W → 2: ________________
4. 90×50 ft · N → 1, 3: ________________
```

(Shortened, and from before the entrance was added. Rooms are walled with `-`
and `|`, floors are `.`, corridors `#`, doors `+`, and `E` is where the way in
meets the edge of the map.)

The key gives each room's size and, door by door (clockwise from the top
left), the rooms that door's corridors lead to, or `outside`. Corridors can
join, so one door can lead to several rooms. The entrance is marked, and
`--depth` adds how many rooms in each room is.

## Entrance

By default the entrance is the room nearest the bottom edge, with a corridor
straight down to the edge (`E`). `--entrance room:N` makes room N the entrance
instead, with no way out drawn.

## Saving and notes

`--format json` saves the map. Fill in each room's `"note"` and
`dungen render map.json` prints the key with your notes in place of the
blanks, as text or SVG. `render` takes `--format`, `--scale` (default: the
file's), `--depth` and `-o`. The file also records the options and the command
that made the map; doors and depths in it are worked out again on load.

## Flags

| Flag | Default | |
|---|---|---|
| `--seed N` | random | printed in the header; the last line of the output is the full command that makes the same map again |
| `--width`, `--height` | 60, 30 | map size in squares (12–200 by 12–100) |
| `--rooms N` | 8 | exactly this many rooms (1–99), or an error if they can't fit |
| `--loops N` | rooms/4 | extra corridors so there's more than one way round; `-1` for none |
| `--min`, `--max` | 3, 10 | smallest and largest room side in squares |
| `--entrance` | `edge` | `edge` or `room:N` |
| `--scale N` | 5 | feet per square in the key; `0` gives sizes in squares |
| `--depth` | off | show each room's depth from the entrance in the key |
| `--format` | `text` | `text`, `svg` or `json` |
| `-o FILE` | stdout | write to a file |

## How it works

- **Rooms.** Binary space partitioning: the largest area that can still hold
  two rooms is split across its longer side at a random point, until there are
  exactly as many areas as rooms. Each area gets one room, with a wall around
  it and at least one square of rock before the next room.
- **Corridors.** Each split's two halves are joined by their closest pair of
  rooms, which joins every room; `--loops` adds a few more between nearby rooms.
  A corridor follows the cheapest path between room centres, where digging rock
  costs more than walking an existing passage, bending costs extra, and going
  through a wall costs a lot. So corridors run straight, share routes, go
  through a wall once and head-on, and reuse doors. Corners can't be doors.
- **Numbers.** Rooms are numbered in reading order, top to bottom, then left to
  right.

Planned features (room sizing, winding halls, secret
loop-backs, shapes and symmetry, an editor) are in [docs/DESIGN.md](docs/DESIGN.md).

## Development

```bash
go test -cover ./...
go test ./internal/render -update   # after a deliberate change to the output
```

Standard library only. The tests check, across hundreds of seeds and sizes,
that every map has the asked-for rooms, that walls never touch, that every
square is reachable, and that doors are never on corners. Golden files pin the
text and SVG output for fixed seeds.
