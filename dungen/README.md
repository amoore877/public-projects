# dungen

A seeded dungeon generator for tabletop games. It prints a map of numbered
rooms joined by corridors, as ASCII or SVG, with a key for the DM to fill in.
The same seed and options always give the same map.

```bash
go run ./cmd/dungen --seed 1977 --width 80 --height 36 --rooms 12
go run ./cmd/dungen --seed 1977 -o crypt.svg            # the format follows the extension
go run ./cmd/dungen --seed 1977 -o crypt.json   # save, add notes, then:
# (-o won't replace a map that has notes or edits; add --force to)
go run ./cmd/dungen render -o crypt.svg crypt.json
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
meets the edge of the map. Secret passages are `:` with secret doors `S`, and
servants' passages are `;` with doors `s`. In SVG, secret passages are grey
with dashed doors and servants' passages are buff.)

The key gives each room's size and, door by door (clockwise from the top
left), the rooms that door's corridors lead to, or `outside`. Corridors can
join, so one door can lead to several rooms. The entrance is marked, and
`--depth` adds how many rooms in each room is.

## Ways in and out

By default the entrance is the room nearest the bottom edge, with a corridor
straight down to the edge (`E`). `--entrance` also takes:

- `room:N` to make room N the entrance with no way drawn;
- an in-room kind such as `shaft`, where the party drops in from above, into the
  room nearest the `--hub` point, or a random room;
- `room:N:KIND`, for example `room:4:stairs-down`.

`--ways` adds more, as comma-separated kinds with counts:
`--ways edge:2,stairs-down,ladder,teleport`.

| Kind | Map | Placed |
|---|---|---|
| `edge` | its letter where the corridor meets the edge | from the room nearest the top, then left, then right edge |
| `stairs-down`, `stairs-up` | `>>`, `<<` | two squares along a wall; down in the deepest rooms, up in the shallowest |
| `ladder` | `H` | any room |
| `shaft` | `O` | a deep room |
| `trapdoor` | `T` | a deep room; the key lists it as hidden |
| `teleport` | `*` | a linked pair: one in a deep room, one in a shallow one (never the entrance); counts as a route for depth |
| `teleport-out` | `*` | a single circle that leads off the map |

Every way gets a letter, with A for the main entrance. The key lists each room's
ways and a "Ways in and out" section; doors that lead outside say which way
(`S → outside (A)`). In-room ways never sit next to a door, under the room's
number, or next to another way.

## Styles

`--style NAME` sets a bundle of options for a kind of dungeon. Any flag you give
as well wins over the style's, wherever it is on the line.

```bash
go run ./cmd/dungen --style palace --seed 4
go run ./cmd/dungen --style crypt --rooms 6
```

| Style | What it makes |
|---|---|
| `crypt` | small square cells on straight halls, with few loops |
| `warren` | 20 small rooms on winding, densely joined halls with dead ends |
| `palace` | a mirrored plan with a great hall at the entrance and servants' passages |
| `keep` | an octagonal keep around a central hall, with a secret way back |
| `mine` | a few chambers on long winding tunnels with many dead ends |
| `temple` | four-fold symmetry around a central sanctum, with a secret way back |
| `sewer` | long wide chambers on straight, densely joined halls, with maintenance ducts |
| `labyrinth` | 24 small rooms on meandering halls, one route only, many dead ends |
| `tower` | one round floor turning about a central hall, with stairs up and down |
| `wizard` | a round sanctum of sealed rooms joined only by teleport pads, some one-way, some traps |
| `prison` | mirrored blocks of identical small cells, a guard hall at the gate, and a secret escape tunnel |

The command printed under the map lists the style's flags in full rather than
its name, so it makes the same map even if a style changes later.

## Shapes

`--shape` keeps the rooms inside an outline stretched to fill the map: `circle`,
`triangle` (point at the top), `diamond`, `hexagon`, `octagon`, `cross`, or
`poly:N` for a regular N-sided one (3–12). Use a square map for a round circle.

```bash
go run ./cmd/dungen --seed 7 --shape triangle --rooms 10 --width 70 --height 34
```

`--strict 0..1` (default 1) is how strictly the outline holds:

- **At 1**, every room, wall and corridor stays inside. The entrance's corridor
  still runs out to the edge of the map.
- **Lower**, rooms can hang over the outline by up to (1 − strict) × half the
  largest room side, and corridors may cut outside at a cost.

The header names the shape. In SVG, the rock outside it is darker. `--hub`
measures from the middle of the shape.

## Symmetry

`--symmetry` builds the map from one part and copies it: `mirror-x`
(left–right), `mirror-y` (top–bottom), `quad` (both), `rot2` (a half turn) or
`rot4` (quarter turns, on a square map).

```bash
go run ./cmd/dungen --seed 3 --symmetry mirror-x --rooms 9 --width 61 --height 34
```

- **Room count.** It must be a multiple of the copies (2 or 4), or one more.
  The odd room out sits in the middle and is symmetric itself. With `mirror-x`
  it's at the bottom of the axis, so the entrance comes out of it.
- **At `--strict 1`** (the default) the map is an exact mirror, corridors and
  doors included. Only the entrance's run to the edge, other ways, and secret
  passages are placed once.
- **Lower `--strict`** nudges each copy's rooms and digs its corridors
  separately, for a building that's only roughly symmetric.

It works with `--shape` and saffron-city.

## Saffron-city

`--layout saffron-city` makes a map with no corridors. Every room is sealed,
and the only way between rooms is by teleport pad:

```bash
go run ./cmd/dungen --layout saffron-city --seed 12 --rooms 12 --trap-pads 2
```

- **Links.** A random tree of pad links reaches every room. `--connect`
  (default 0.25) adds that share of the room count again as extra links
  between random rooms.
- **`--one-way 0..1`** (default 0.1) makes that share of links go one way only.
  A link is made one-way only if every room can still reach the entrance and
  be reached from it, so the party can't be stranded.
- **`--trap-pads N`** adds one-way pads from the deepest rooms back to the
  entrance. They all arrive on one square there, marked `!`.

Each link's two pads share a letter on the map (`a`–`z`, then `A`–`Z`). The key
lists each room's pads (`a ↔ 3`, `d → 5 (one-way)`, `d ← 2 (one-way)`), and a
"Teleport network" section lists every link. Depth counts pad hops in the
directions they go. The corridor options (`--winding`, `--merge`,
`--deadends`, `--loops`, `--shortcuts`, `--service`) are refused here. The
entrance and `--ways` work as usual.

## Saving and notes

`--format json` saves the map. Fill in each room's `"note"` and
`dungen render map.json` prints the key with your notes in place of the
blanks, as text or SVG. `render` takes `--format`, `--scale` (default: the
file's), `--depth` and `-o`. The file also records the options and the command
that made the map; doors and depths in it are worked out again on load.

## Editing

```bash
go run ./cmd/dungen serve palace.json --style palace --seed 4   # makes palace.json, then open http://127.0.0.1:8077/
go run ./cmd/dungen edit palace.json      # or edit it in the terminal
```

> **Careful:** an editor writes the whole file on every change and doesn't
> check whether it changed since it was opened. Don't edit the JSON by hand,
> or run `serve` and `edit` on the same file, while an editor has it open:
> the editor's next change overwrites the other one's.

Given a file that doesn't exist yet, `serve` and `edit` make it from the
same flags as generating (a random seed by default) and print its remake
line. Generate flags with a file that already exists are refused.

`dungen serve` opens a saved map in a local web editor. It answers only on
127.0.0.1, and every change is saved to the file at once.

- **Select** (V): click a room to write its note. Its entry in the key can
  re-roll its corridors (R) or delete it (X; the status line offers Undo).
- **Paint** (P): drag to paint floor, rock (a pillar on a room's floor),
  corridor, doors, walls, or secret and servants' passages; 1–9 pick the
  brush, in the same order as the terminal editor.
- **Room** (A): drag out a new room; corridors join it to its nearest room
  (unless a passage crossing its wall already does).
- **Re-roll area** (Shift+R): drag around rooms to replace them with new ones.
- **Way** (W): click floor to add stairs, a ladder, a shaft, a trapdoor or a
  one-way teleport out; a **teleport pair** takes two clicks, one per pad;
  an **edge exit** goes on a corridor at the map's edge (or the rock just
  outside one). Drag a way to move it; delete one from the list with ×.
- Undo and redo work as buttons or with ⌘Z and ⇧⌘Z. A paint stroke undoes in
  one step.
- Zoom with the −, Fit and + buttons, or `-`, `0` and `+`; the map scrolls
  when it's bigger than the window.
- Export the map as text or SVG.

`--port N` picks the port (default 8077).

`dungen edit` does the same in the terminal, with the map on the left and,
on the right, the square, room, door and way under the cursor. Every change
is saved at once; `?` lists the keys.

- Move with the arrows or `h j k l` (shift, or `H J K L`, for 8 squares);
  `tab` jumps from room to room.
- `enter` writes the note for the room under the cursor.
- `1`–`9` pick a brush, `space` paints one square, and `b` starts a stroke
  that paints as you move (`b` again to finish; it undoes in one step).
- `m` marks a corner; then `a` adds a room whose floor runs from the mark to
  the cursor (with corridors to its nearest room), or `R` re-rolls the rooms
  inside.
- `r` re-rolls the corridors of the room under the cursor; `x` deletes the
  way under it, or else the room, after asking.
- `w` adds a way (stairs, ladder, shaft, trapdoor, teleport out, a linked
  teleport pair, or an edge exit); for a pair, `w 7` puts the first pad
  under the cursor and `enter` puts the second. `g` picks a way up to move
  it.
- `u` and `U` (or `ctrl+r`) undo and redo; `e` exports text or SVG beside
  the map file.

Both editors share an editing core, `internal/edit`. Its operations:

- paint a square, including pillars of rock in a room;
- add or delete a room;
- set a room's note;
- re-roll a room's corridors, or every room in an area;
- add, move or delete in-room ways.

It has 100 steps of undo and saves atomically. A saved map keeps its list of
edits, so the remake command and the edits together make the map again.

## Flags

| Flag | Default | |
|---|---|---|
| `--style NAME` | | a preset (see Styles); other flags win |
| `--seed N` | random | printed in the header; the last line of the output is the full command that makes the same map again |
| `--width`, `--height` | 60, 30 | map size in squares (12–200 by 12–100) |
| `--rooms N` | 8 | exactly this many rooms (1–99), or an error if they can't fit |
| `--loops N` | rooms/4 | extra corridors so there's more than one way round; `-1` for none |
| `--min`, `--max` | 3, 10 | smallest and largest room side in squares |
| `--size` | | `small` (2–5), `medium` (3–10) or `large` (5–14): sets `--min`, `--max` and `--fill` unless you give them |
| `--fill 0..1` | random | how much of its area each room takes: 0.1 for cramped cells, 0.9 for rooms that fill their space |
| `--aspect` | `any` | room shape: `square`, `wide` (2:1), `tall` (1:2), or a width÷height ratio like `1.5` |
| `--hub -1..1` | 0 | where the big rooms go: toward the middle (1 gives a great hall), or out at the edges (−1) |
| `--winding 0..1` | 0.2 | 0 is straight shots with one bend at most; 1 meanders, with switchbacks above 0.6 |
| `--merge 0..1` | 0.8 | how much corridors share routes; lower gives each link its own passage (and shorter exit lists in the key) |
| `--connect 0..1` | unset | instead of `--loops`: 0 leaves one route between any two rooms, 1 joins every pair of neighbouring rooms (`--loops` wins if both are given) |
| `--shortcuts N` | 0 | secret passages from the deepest rooms back to a room 2–3 in from the entrance |
| `--service 0..1` | 0 | servants' passages between rooms that are close on the map but far apart by corridor |
| `--deadends N` | 0 | short corridors off the main ones that lead nowhere |
| `--hub-from` | `center` | what `--hub` measures from: `center`, or `back` (the top edge, away from the entrance), for a throne room at the far end |
| `--entrance` | `edge` | `edge`, `room:N`, an in-room kind, or `room:N:KIND` |
| `--ways LIST` | | more ways in and out, like `edge:2,stairs-down,teleport` |
| `--shape` | `rect` | an outline to keep inside: `circle`, `triangle`, `diamond`, `hexagon`, `octagon`, `cross`, `poly:N` |
| `--strict 0..1` | 1 | with `--shape`: 1 keeps everything inside; lower lets rooms and corridors spill over. With `--symmetry`: 1 is exact; lower is rough |
| `--symmetry` | `none` | `mirror-x`, `mirror-y`, `quad`, `rot2`, `rot4` |
| `--layout` | `rooms` | `rooms` (corridors) or `saffron-city` (teleport pads only) |
| `--one-way 0..1` | 0.1 | saffron-city: share of pad links that go one way |
| `--trap-pads N` | 0 | saffron-city: one-way pads back to the entrance |
| `--scale N` | 5 | feet per square in the key; `0` gives sizes in squares |
| `--depth` | off | show each room's depth from the entrance in the key |
| `--format` | from `-o`'s extension (`.svg`, `.json`, `.txt`), else `text` | `text`, `svg` or `json`; refused if it contradicts `-o`'s extension |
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
- **Sizing.** `--aspect` tilts how the map is split so wide rooms get wide
  areas, then draws each room's height from its width within ±20%. `--hub`
  sometimes moves split lines away from (or toward) the hub point, which makes
  the areas there bigger (or smaller), and raises (or lowers) how much of its
  area a room takes the nearer it is.
- **Hallways.** `--winding` lowers the cost of bending and adds a seeded random
  cost to each rock square so paths wander; above 0.6 each corridor also goes
  by a waypoint off to one side. `--merge` raises the cost of walking an
  existing corridor, so new ones dig their own way. Dead ends are straight
  spurs of 2–6 squares from a plain stretch of corridor that never touch
  anything else.
- **Hidden passages.** Secret and servants' passages are dug like corridors,
  but each keeps to itself. It never joins the main network or another hidden
  passage, never touches another room, and crosses a corridor only straight
  over one square. So a secret door's key entry names exactly where it goes,
  and depth (which follows the main network) is unchanged.
- **Numbers.** Rooms are numbered in reading order, top to bottom, then left to
  right.

Planned features (more styles, an editor) are in [docs/DESIGN.md](docs/DESIGN.md).

## Development

```bash
go test -cover ./...
go test ./internal/render -update   # after a deliberate change to the output
```

Standard library only. The tests check, across hundreds of seeds and sizes,
that every map has the asked-for rooms, that walls never touch, that every
square is reachable, and that doors are never on corners. Golden files pin the
text and SVG output for fixed seeds.
