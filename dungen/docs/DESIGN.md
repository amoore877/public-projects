# Design

How dungen works today and the planned features, with the decisions behind
them. Decisions are numbered G1, G2, …; milestones are at the end.

## Built (v0.1)

| # | Decision | Why |
|---|---|---|
| G1 | **Seeded, deterministic, standard library only** (all but the terminal editor, G18, which uses Bubble Tea). The seed is optional; without it one is picked at random. The header shows it, and the last line of the output is the full command that makes the same map again (`dungen --seed 42 --width 60 … --scale 5`). | A map can always be remade, shared, or tweaked one flag at a time. |
| G2 | **Rooms by BSP, split largest-first until exactly N areas.** One room per area, with a wall around it and at least one square of rock before the next room. | An exact room count is what a DM asks for; largest-first keeps rooms spread out. |
| G3 | **Corridors by a weighted shortest path** with costs for digging rock, turning, and going through a wall. Each BSP split's halves are joined by their closest rooms, plus `--loops` nearby extras. | Straight corridors that cross a wall once and reuse doors, with no special cases. |
| G4 | **Rooms numbered in reading order; the key lists each door clockwise with the rooms its corridors reach.** | Numbers are easy to find on the map; a door-by-door key is what the DM reads out. |

## Planned

Every new option works the same way. It has a default that gives today's
maps, it's printed in the reproduce command (G1), and a number from 0 to 1
sets how strongly it applies wherever "how much" makes sense.

### Entrance and depth (foundation), built as milestone 2

- **G5. An entrance.** `--entrance` takes `edge` (the default: the room nearest the bottom edge, ties to the one nearest the middle, with a door in the middle of its bottom wall and a corridor straight down to the edge; settled as the simplest to build) or `room:N` (no corridor out). The corridor's end on the edge is drawn `E`. The key marks the room "entrance" and its door "→ outside", and numbering stays in reading order.
- **G6. Depth.** Each room's depth is the fewest rooms to cross to reach it from the entrance. Shortcuts and "large rooms deep inside" are worked out from depth. The key shows it only with `--depth`.
- **G7. A JSON format.** `--format json` writes the dungeon with its options, rooms, doors, and empty key notes, and `dungen render map.json --format svg` draws it. The editor needs this too.
  - **As built.** The map is stored as rows of characters (`' '` rock, `.` floor, `#` corridor, `+` door, `W` wall) with each room's rectangle and note. Load trusts those and works out doors and depths again, so a map renders the same even if the generator changes later.
  - Unknown fields are refused, and every refusal says what's wrong ("room 3 has '#' on its floor at 12,7").

### Room sizing, built as milestone 3

- **G8. `--size small|medium|large`** sets `--min`/`--max` and how much of its area each room fills (`--fill 0..1`, default 0.5: a room takes a random share of its area; 1 makes it as large as fits).
- **G9. `--aspect`**: `any` (default), `square`, `wide`, `tall`, or a ratio like `2` (twice as wide as tall). Room sides are drawn to fit the ratio within ±20%. The BSP splits lean the same way so the areas can hold such rooms.
- **G10. `--hub -1..1`**, for how central the big rooms are. At 0, size doesn't depend on position (today's behaviour). Positive values push BSP split points away from the centre, so central areas, and their rooms, are bigger. With `--fill`, that scales by closeness to the centre, so `--hub 1` gives one great hall with small rooms around it. Negative values put the big rooms at the edges. "Centre" means the middle of the shape (G15), or the entrance's opposite end with `--hub-from entrance`, for a "throne room at the back" layout.

- **As built.**
  - `--fill 0` (the default) keeps v0.1's uniformly random sides, and so do `--aspect any` and `--hub 0`. Default maps are unchanged square for square.
  - Presets: `small` is 2–5 squares with fill 0.4, `medium` is today's 3–10, and `large` is 5–14 with fill 0.75. Flags given alongside a preset win.
  - Fill draws each side near its target, give or take 15%.
  - Hub works two ways at once. With chance |hub| a split takes the farthest (or nearest) of three random positions from the hub point. Each room's fill target also shifts by up to ±0.75 × hub with closeness to the hub point.
  - `--hub-from back` measures from the middle of the top edge, the far end from the bottom-edge entrance.
  - The remake line lists the resolved `--min`, `--max` and `--fill` instead of `--size`.

### Hallway style, built as milestone 4

- **G11. `--winding 0..1`** (default 0.2, close to today's corridors).
  - 0 means straight shots: a high cost for turning, one bend at most where possible.
  - Higher values lower the cost for turning and add seeded random cost to rock squares, so paths meander. Above 0.6, a corridor also routes through a random waypoint to the side of the straight line, which gives switchbacks.
- **G12. `--merge 0..1`**, for how much corridors share routes (default 0.8, about today's level). Lower values make walking an existing corridor cost almost as much as digging, so each link gets its own passage. That also shortens the key's busy exit lists. `--deadends N` adds short spurs that end in rock, for searching.

- **As built.** All costs are whole numbers. The defaults (0.2 and 0.8) are v0.1's costs exactly, and draw no random numbers, so default maps are unchanged.
  - **Winding.** Below 0.2, turning costs up to 30 at winding 0. Above 0.2, turning drops toward 0 and each rock square gets a seeded random extra cost of up to 12. Above 0.6, the waypoint sits off the straight line by up to half its length, on a random side; if it lands on anything but rock, the corridor goes direct.
  - **Merge.** Walking an existing corridor costs from 1 (at 0.8 and above) up to 7 (at 0), above digging rock, so corridors avoid each other but still cross.
  - **Dead ends.** A spur starts only from a square with exactly two open neighbours, never a junction. A spur that can't fit after 30 tries is skipped.

### Connectedness and loop-backs, built as milestone 5

- **G13. `--connect 0..1`** replaces counting `--loops` with a share: 0 is a pure tree (one way between any two rooms), and 1 joins every pair of neighbouring rooms. Neighbours are rooms whose areas border in the BSP. `--loops N` stays as an exact count and wins if both are given.
- **G14. Typed passages.** Every link is `main`, `secret` or `service`:
  - **`--shortcuts N`**: secret loop-backs. Rooms in the deepest quarter (G6) each get a passage back to a room at depth 2 or 3 from the entrance (never the entrance itself), picked at random with the seed. If no room is that shallow, it goes to the shallowest room that isn't the entrance. It's dug as a private tunnel, where existing corridors and rooms cost as much as wall, so it doesn't join the main network. Its doors are secret: `S` in text, a dashed door in SVG, "(secret)" in the key.
  - **`--service 0..1`**: servants' passages, narrow back routes between rooms that are next to each other but far apart along the main routes (high depth difference for low distance). They're drawn as dotted corridors, with doors listed as "service" in the key.
  - Passages that join the network can be any type. Exits in the key are worked out for each passage type, so a secret door says where it really leads.

- **As built.**
  - **Connect.** `--connect` adds a random share of the neighbouring pairs not already joined. Neighbours are rooms whose BSP areas share a stretch of border. Unset, `--loops` works as before.
  - **Separate squares.** Hidden passages have their own square types (secret passage `:` and door `S`, servants' passage `;` and door `s`), and each exit carries its kind.
  - **Where they can go.** A hidden passage is dug by the same search with different rules. It may cross rock, the two rooms' own walls and floors, and a main corridor straight over one square (cost 20). Rock beside the main network costs 20 more, and rock beside another hidden passage is off limits. Hidden passages never share squares or doors, so each joins exactly the pair it was dug for.
  - **Shortcuts.** Sources are rooms at depth 3 or more in the deepest quarter, deepest first. The target is a random room at depth 2–3 at least two shallower than the source, or failing that the shallowest room that saves two rooms of walking. A source that can't be reached is skipped.
  - **Servants' passages.** Candidate pairs have walls at most 8 squares apart and are at least 3 links apart on the main network. They're tried farthest-apart first, and `--service` takes that share of them.
  - **Depth** ignores hidden passages, and default maps are unchanged.

### Ways in and out, built as milestone 6

Today a map has one way in: the entrance (G5). Real dungeons have back doors, stairs to the level below, a shaft from the surface, or a teleport circle. These are **ways**, and a map can have any number of them.

- **G22. Ways and their kinds.** A way is either at the **edge** (a corridor from a room's wall out to the map's edge, like today's entrance) or **in a room** (a square on its floor). The kinds and their map marks:

  | Kind | Text | SVG | Where |
  |---|---|---|---|
  | `edge` | `E` (main entrance), letters for the rest | an arrow off the map | a corridor to the map's edge |
  | `stairs-down`, `stairs-up` | `>`, `<` | stair treads | a 2-square run of floor next to a wall |
  | `ladder` (up or down) | `H` | rungs | any floor square |
  | `shaft` (a hole, climbing down or dropping in) | `O` | a dark circle | any floor square |
  | `trapdoor` | `T` | a hatched square | any floor square, also listed as hidden |
  | `teleport` | `*` | a circle with a rune | any floor square |

  Ways in a room sit on a floor square that isn't next to a door and isn't under the room's number.
- **G23. Asking for ways.** `--ways LIST` takes comma-separated kinds with counts, for example `--ways edge:2,stairs-down,shaft`.
  - **Edge ways** go to the room nearest each edge that isn't used yet (top, then left, then right), so back doors come out on different sides.
  - **Down ways** (`stairs-down`, `shaft`, `trapdoor`) go to deep rooms (the deepest third, G6). **Up ways** go to shallow ones. That matches how levels usually stack.
  - **Teleport circles** come in pairs: `teleport:N` is N linked pairs, each with one circle in a deep room and one in a shallow room (never the entrance). `teleport-out:N` is N single circles that lead off the map.
- **G24. The main entrance can be any way.** `--entrance` gains in-room kinds: `--entrance shaft` drops the party into a room from above, with no edge corridor, in the room nearest the hub point (G10) or a random room. `--entrance room:N:stairs-down` picks the room. Depth (G6) and secret loop-backs (G14) measure from the main entrance.
- **G25. Labels and the key.** Every way gets a letter (A, B, C, …), with A as the main entrance; the text map shows the kind's mark and the key lists them:

  ```
  Ways in and out
  A. entrance · edge, south, into room 7
  B. stairs down · room 12 (depth 4)
  C. teleport · room 3 ↔ room 11
  ```

  Each room's key line also names its ways ("· stairs down (B)").
  - A linked teleport pair counts as a link for depth, so the far circle's room can be shallow.
  - Exits to the edge still show "→ outside" on their door, with the way's letter.
- **G26. Saved maps.** The JSON format (G7) gains a `ways` list: label, kind, room (or none), square, edge side, linked label, and whether it's the main entrance. This is file version 2; version 1 files load as a single edge entrance. The editor (G20) can add, move and delete ways.

- **As built.**
  - **Order.** Ways are placed in this order: the main entrance and edge ways (so exits can name them), then teleport pairs (so depth counts them), then hidden passages (G14), then the other in-room ways (so they see final depths and doors).
  - **Edge ways** go from the middle of the chosen room's wall straight to the edge. A room whose straight run would hit another room or a hidden passage is skipped for the next nearest.
  - **Room choice** for in-room ways prefers rooms with no way yet, then goes by depth. Square choice is random among the free squares.
  - **No space** for a way gives an error, not fewer ways.
  - **Plain maps** (one edge entrance) print exactly as before. The "Ways in and out" section and the `(A)` labels appear only when there's more to say.
  - **File version 2** stores the ways. Version 1 files load with the entrance as way A, found from the corridor on the map's edge.

### Layout: saffron-city, built as milestone 7

- **G27. `--layout`** picks how rooms are joined. `rooms` (the default) is everything above. `saffron-city` has no corridors at all: every room is a sealed chamber, and the only way between rooms is by teleport pad. It builds on the teleport circles from G22–G25.
  - **Rooms** are placed as usual (BSP, sizing G8–G10, shapes and symmetry later), but nothing is dug between them, so they can sit closer: one square of rock between walls is enough.
  - **Links.** A random tree of pad links joins every room, so all of them can be reached from the entrance. `--connect` (G13) adds more links on top, between rooms near each other on the map or at random. Each link is a pair of pads, one in each room.
  - **One-way pads.** `--one-way 0..1` sets the share of links that only go one way, the classic teleport-maze puzzle. Links are picked so that every room can still be reached from the entrance, and the entrance can be reached from every room, so the party can never be stranded.
  - **Trap pads.** `--trap-pads N` adds one-way pads that send the party back to the entrance room.
  - **The entrance** is unchanged: an edge corridor into one room by default, or any in-room way from G24, such as arriving on a pad.
  - **Depth** (G6) counts pad hops from the entrance. Ways down (G23) still go to the deepest rooms, so the stairs are as many hops away as possible.
- **G28. Drawing pads.** Each linked pair shares a label, `a` to `z` then `A` to `Z`, at most 52 links per map. In text, a pad shows as its letter on the floor. In SVG it's a circle with the letter in it, with an arrow for one-way pads and a red circle for trap pads. The key lists each room's pads, and a "Teleport network" section lists every link:

  ```
  3. 30×20 ft · depth 2 · pads: c → 7 · f → 1 (one-way) · k → entrance (trap): ________
  ```

  Pads sit on floor squares that aren't under the room's number, at least one square apart.
- **G29. Options that don't apply.** With `saffron-city`, the corridor options `--winding`, `--merge`, `--deadends`, `--loops`, `--shortcuts` and `--service` are refused with a message saying so; they're for `--layout rooms`. The JSON file (G26) stores pads as ways of kind `teleport`, with a `oneWay` flag.

- **As built.**
  - **Spacing.** BSP leaves already leave exactly one square of rock between walls, so saffron-city rooms are placed exactly as corridor maps' are. The same seed and sizing give the same rooms in both layouts.
  - **The tree** takes the rooms in a random order, and links each one to a random earlier room that still has space for a pad. Rooms of 4 squares or fewer hold only one pad, so they go last and end up as leaves.
  - **Extra links.** `--connect` defaults to 0.25 here and means round(connect × rooms) extra links between random pairs, capped to fit 52 labels. Without extra links there's no loop, so no link can be one-way.
  - **One-way** defaults to 0.1 ("only a small amount"). It's a target: round(share × links) links are tried in random order, each in both directions, and kept only if every room can still reach the entrance and be reached from it. So a pure tree stays two-way.
  - **Trap pads** come from the deepest rooms first. They all arrive on one shared square in the entrance room, kept before the tree is built so a small entrance room still fits. It shows as `!` on the map, and the entrance's key line says "o ← 9 (trap), arriving at !".
  - **Key wording.** Two-way pads read `a ↔ 3`. The sending end of a one-way pad reads `d → 5 (one-way)`, and the arriving end reads `d ← 2 (one-way)`. In SVG, the arriving end is a dashed circle and the sending end has a small arrow.
  - **Labels** run in room order, so the network reads down the key, with traps last. The header says `saffron-city`.
  - **The remake line** for saffron-city starts `dungen --layout saffron-city` and leaves out the corridor options.
  - **File version 3.** Links are stored in their own `pads` list (label, from, to, both squares, one-way, trap), not as ways as first planned, because pads have their own labels. Versions 1 and 2 still load.
  - **Other ways.** Edge ways and in-room ways work as before. Teleport ways (G22) are placed after the pads, so they go by pad depth.

### Shapes (built as milestone 8) and symmetry (milestone 9)

- **G15. `--shape`**: `rect` (default), `circle`, `triangle`, `diamond`, `hexagon`, `octagon`, `cross`, or `poly:N` (a regular N-sided outline). The shape is a mask over the map:
  - BSP areas are cut back to the largest rectangle inside the mask.
  - Areas with no room for a room are dropped, and splitting continues until N usable areas exist (or ErrNoRoom).
  - Corridors outside the mask cost more.
- **G16. `--symmetry`**: `none` (default), `mirror-x`, `mirror-y`, `quad`, `rot2`, `rot4`.
  - One part of the map (a half or quarter) is generated with N/k rooms, then reflected or rotated, with the corridors reflected too.
  - Rooms that sit on an axis are symmetric themselves: with an odd room count, one sits on the axis, and the entrance (G5) goes there by default.
  - The two halves are joined by corridors that are themselves mirrored.
- **G17. `--strict 0..1`**, one strictness setting for both options (default 1 when either is set):
  - **Shape:** 1 keeps rooms entirely inside and corridors can't leave. Lower values let a room hang over the outline by up to (1 − strict) of its area, and make leaving cheaper.
  - **Symmetry:** 1 is an exact mirror. Lower values nudge each mirrored room's size and position by up to (1 − strict) × 3 squares and dig each side's corridors separately, so the result is only roughly symmetric, like a real building.

- **As built (shapes, milestone 8).**
  - **The outline** is stretched to fill the map, so a circle on a wide map is an oval; use a square map for a round one. Polygons have a corner at the top, and the hexagon and octagon have flat tops. `cross` is a plus sign with arms 0.4 of the map's width and height. `poly:N` takes N from 3 to 12. The header names the shape, and SVG shades the rock outside it darker.
  - **BSP** splits whichever leaf has the largest area for its room, as before. That area is the largest rectangle inside the leaf that a room and its walls fit in, found with the histogram method. Leaves with no room for a room are left empty. Corridors join the halves of each split through the rooms that exist.
  - **Strictness** below 1 lets rooms hang over the outline by up to (1 − strict) × half the largest room side, in squares, rather than by a share of the room's area. It also lets corridors dig outside the outline, at an extra cost of strict × 30 a square. At strict 1, corridors, dead ends, waypoints and hidden passages all stay inside.
  - **Exceptions.** Edge ways still run straight out to the map's edge, even across the outside, because that's where they lead.
  - **The hub** (G10) measures from the middle of the shape's squares, so a triangle's great hall sits low.
  - **Saffron-city** keeps its rooms inside the shape too.
  - **No shape** (`rect`) draws no extra random numbers, so earlier maps are unchanged. `--strict` needs `--shape` or `--symmetry`.

- **As built (symmetry, milestone 9).**
  - **The part.** `mirror-x` is left–right, with the left half generated. `mirror-y` is top–bottom, from the top half. `quad` is both, from the top-left quarter. `rot2` is a half turn, from the left half. `rot4` is quarter turns, from the top-left quarter, and needs a square map.
  - **Room counts.** The room count must be a multiple of the number of copies (2 or 4), or one more. The extra room is in the middle: centred, with sides odd or even like the map's so it maps onto itself, and square for `rot4`. For `mirror-x` it sits at the bottom of the axis, as low as the shape allows, so the default entrance comes out of it straight down the axis. For the others it's in the middle of the map.
  - **Splitting.** BSP splits only the part, keeping clear of the middle room. With a `--shape`, a room fits only where all its copies fit the shape too.
  - **Strict 1.** The part's corridors are dug inside the part, along with the axis between it and its copies, the middle squares, and the middle room. Then every corridor and door is copied, so the map is square-for-square its own mirror; the tests check this.
  - **Joining the copies.** The part joins the rest from its room nearest the middle: to the middle room if there is one; else for a mirror, to the axis level with that room; else to the middle squares, which are opened up so all the copies meet there.
  - **Loops and dead ends** are per part, so their counts round up to a multiple of the copies.
  - **Below strict 1,** each copy is nudged by up to round((1 − strict) × 3) squares in position and size, where it still fits, and every copy's corridors are dug separately, so the map is only roughly symmetric.
  - **Not mirrored.** The entrance's run to the edge, other ways, secret and servants' passages, and saffron-city pads are placed once, on the finished map, since an exit or a secret is one of a kind. `--strict` is shared with `--shape`.

### Presets, built as milestone 10

- **G19. `--style NAME`** bundles the dials into named layouts. The first set, after milestone 9:
  - `crypt`: small rooms, straight halls, few loops.
  - `warren`: many small rooms, winding halls, dense connections, dead ends.
  - `palace`: mirror symmetry, a central great hall (`--hub`), service passages.
  - `keep`: a square or octagon shape, a central hall, a secret loop-back.

  Flags given alongside a style override it. The reproduce command (G1) expands the style into its flags, so changing a preset later doesn't change old maps. More presets are planned after these four.

- **As built.**
  - **How a style works.** A style is a list of flags put in front of the ones given, so a flag given anywhere on the line wins, before or after `--style`. Styles live in the command, `cmd/dungen/styles.go`, not the generator.
  - **The remake line** never names the style; it already prints every option the style sets (`--size` as its `--min`, `--max` and `--fill`). The header doesn't name the style either.
  - **The four styles:**

    | Style | Flags |
    |---|---|
    | `crypt` | `--size small --aspect square --winding 0 --merge 0.9 --loops 1 --rooms 10`, 60×30 |
    | `warren` | `--size small --rooms 20 --winding 0.8 --merge 0.4 --connect 0.6 --deadends 6`, 80×40 |
    | `palace` | `--symmetry mirror-x --rooms 11 --hub 1 --fill 0.6 --winding 0 --service 0.5`, 71×40; the great hall is the room on the axis, at the entrance |
    | `keep` | `--shape octagon --rooms 9 --hub 1 --fill 0.7 --winding 0.1 --shortcuts 1`, 50×50 |
    | `mine` | `--rooms 6 --size medium --winding 0.9 --merge 0.2 --loops 1 --deadends 10`, 80×40 |
    | `temple` | `--symmetry quad --rooms 9 --hub 1 --fill 0.7 --winding 0 --shortcuts 1`, 61×61 |
    | `sewer` | `--aspect wide --rooms 10 --winding 0 --merge 1 --connect 0.8 --service 0.6`, 80×36 |
    | `labyrinth` | `--size small --rooms 24 --winding 1 --merge 0.3 --connect 0 --deadends 12`, 80×40 |
    | `tower` | `--shape circle --symmetry rot4 --rooms 9 --hub 1 --fill 0.6 --winding 0 --ways stairs-up,stairs-down`, 45×45 |
    | `wizard` | `--layout saffron-city --shape circle --rooms 12 --one-way 0.3 --trap-pads 2`, 50×50 |
    | `prison` | `--symmetry mirror-x --rooms 17 --min 3 --max 9 --fill 0.05 --hub 1 --aspect square --winding 0 --merge 1 --loops -1 --shortcuts 1`, 71×36: small identical cells, with `--hub` growing the guard hall at the gate |

    The last seven were added 2026-11-28 at the user's request, from the candidates below, plus `prison`.

  - **Checks.** Each style makes a sound map for 100 seeds, and its remake line makes the same map.

### Manual editor

The editor comes in two forms over one shared core (G20): a local web page first, then a terminal editor.

- **G20. Shared core.** An `internal/edit` package holds the operations: paint a square, add or delete a room, set a key note, re-roll a room's corridors or an area. Each is stored as a list on top of the generated map from G7, with undo as whole-map snapshots (100 steps, like dmct). Both editors call this package and nothing else changes the map.
  - **As built (milestone 11).**
    - **Where the code lives.** The operations live in the dungeon package (`Dungeon.Apply(Edit)`), because they need the generator's internals: digging, carving and numbering. `internal/edit` holds the session: the map being edited, undo and redo (whole-map snapshots, 100 steps), and an atomic save (a temporary file in the same folder, set to 0644, then renamed).
    - **The operations:**
      - `paint`: rock, floor, corridor, door, wall, tunnel, secret-door, service or service-door, with rules by place. A room's floor takes floor or rock, so a pillar is rock on a floor. A room's wall takes wall or any door, but not on a corner. Anywhere else takes rock or a passage. A square with a way on it is refused.
      - `add-room`: carves the room. Passages crossing its wall become doors of their kind; one through a corner of the wall is refused, since a door there wouldn't open onto the floor. It needs a square of rock to every other room.
      - `delete-room`: the room, its ways and its pads go. Corridors stay, as dead ends. The entrance can't be deleted.
      - `note`: sets a room's key text.
      - `reroll-room`: walls up the room's doors (but not a door to the edge) and fills in the corridors that led only to them, back to the first junction. Then it digs new corridors to the same rooms with the edit's seed and the map's hall options.
      - `reroll-area`: replaces the rooms lying wholly inside a rectangle with as many new ones. The new rooms come from BSP over the area, keeping a square of rock from the other rooms. They're joined to each other, and each room the old ones reached gets a corridor from the nearest new room.
      - `add-way`, `move-way`, `delete-way` (G26): add-way takes the in-room kinds other than linked teleports, and takes the first free letter. Stairs take the square to the right, or below. Moving the main entrance's way moves the entrance. Deleting a teleport deletes its pair, and deleting an edge way keeps its corridor.
    - **Refused edits** change nothing; each edit runs on a copy that replaces the map only on success. Rooms are renumbered in reading order after adding or deleting, and notes, ways, pads and the entrance follow their rooms. Way letters don't change.
    - **File version 4** stores the edit list. The saved map is still the source of truth, so it renders the same even if the generator changes. The options plus the edit list rebuild it (`dungeon.Replay`), and a test checks this. Rock on a room's floor now loads, as a pillar.
    - **Re-rolls** of a saffron-city map are refused, since it has no corridors.
- **G21. Web editor first: `dungen serve map.json`.** It serves one embedded HTML page on `127.0.0.1` only, using the standard library's `net/http` and `go:embed`. It's never published. The page draws the SVG renderer's output, painting with the mouse, and a key panel for notes. Changes go to a small JSON API that applies them through G20 and saves atomically.
  - **As built (milestone 12: view and notes).**
    - **Starting it.** `dungen serve [--port N] FILE.json` (default port 8077, 0 for any free one) listens on 127.0.0.1 only. The page and the API are in `internal/web`, with the page embedded by `go:embed`, and the standard library only.
    - **Safety.** A request whose `Host` isn't 127.0.0.1, localhost or ::1 is refused, so a page elsewhere can't reach the editor by DNS rebinding. Changes must be POSTed as JSON (so a plain form can't send one), and from the page's own origin when the browser sends an `Origin` header. Bodies are capped at 64 KB, and the page sends a content security policy that allows only its own scripts.
    - **The API.**
      - `GET /api/map` returns the map-only SVG, each room's key line and note, the ways and teleport network, the remake command, and whether undo and redo are possible.
      - `POST /api/edit` takes any G20 edit. `POST /api/undo` and `POST /api/redo` step through history.
      - Every change is saved atomically at once. A refused edit returns 400 with the reason and the unchanged map.
      - `GET /export.txt` and `GET /export.svg` download the map with its key.
    - **The page.**
      - The map is on the left and the key on the right; on a narrow screen they stack.
      - Clicking a room on the map highlights it and puts the cursor in its note.
      - A note is saved on Enter or when you leave the box. Shift+Enter starts a new line.
      - Undo and redo are buttons, ⌘Z and ⇧⌘Z (Ctrl on other systems) outside a text box.
      - The page follows the system's light or dark theme.
  - **As built (milestone 13: painting and regenerating).**
    - **The toolbar** has five tools, with keys:
      - Select (V): click a room to write its note.
      - Paint (P): click or drag to paint with a palette of the nine square kinds.
      - Room (R): drag out a new room's floor, shown with its walls while you drag.
      - Re-roll area (A): drag a box around rooms to replace them.
      - Way (W): click floor to add a way of the kind picked, or drag an existing way to move it.
    - **Room actions.** A selected room's key entry has "Re-roll corridors" and "Delete room". Delete is off for the entrance, and re-roll is off for saffron-city. Each way in the list (except the entrance) has a × to delete it.
    - **Seeds.** Re-rolls use a fresh random seed each time, recorded in the edit list so the file can be rebuilt.
    - **Strokes.** A paint stroke is sent as one batch (`POST /api/edits`) and undoes in one step (`Session.ApplyAll`). Squares the rules refuse are skipped, and the status line says how many and why. A fast drag fills the gaps between squares.
    - **Status.** The toolbar shows the square and room under the pointer. Escape cancels a drag.
    - **A bug the browser check found.** Main corridors could be dug along secret and servants' passages, as if they were open floor. Generation never hit this, since it digs hidden passages last, but a re-roll digs after them. Re-rolling a room joined to another only through a servants' passage left that room unreachable. Main corridors now can't enter hidden passages or their doors. A re-roll or area re-roll that can't dig a corridor it needs is refused, and the map is left unchanged. A test re-rolls every room of 30 maps with hidden passages and checks that every room stays reachable; it fails without the fix.
    - **Ways in replaced rooms.** Deleting a room, or re-rolling an area, removes the ways in those rooms, as `delete-room` does.
- **G18. Terminal editor second, `dungen edit map.json`**, using Bubble Tea like dm-combat-tracker, but as its own dependency (the repo's isolation rule). It edits the same JSON through G20, and saving is atomic.
  - **Viewing:** scroll the map with a cursor; the side panel shows the room and door under it.
  - **Key notes:** `enter` on a room edits its key text, which is saved and printed in the key instead of the blank.
  - **Painting:** paint squares (floor, corridor, wall, door, secret door, rock). Draw or delete a room by marking two corners. Renumbering is in reading order, with notes following their rooms.
  - **Regenerating:** `r` on a room re-rolls its corridors only, `R` on a marked area re-rolls the rooms inside it, using a sub-seed that's recorded so the edit can be repeated.
  - **Undo** works like dmct's: whole-map snapshots, 100 steps.
  - **Export** to text or SVG from inside the editor.
  - Hand edits are stored as a list of operations on top of the generated map, so the file stays small and the original command still makes the original map.
  - **As built (milestone 14).**
    - **Where the code lives.** `internal/tui`, with Bubble Tea v2 and lipgloss v2 as dungen's own dependencies, at the versions dm-combat-tracker uses. It changes the map only through the edit session (G20), and saves atomically after every change, as `serve` does.
    - **The screen.** The title line names the file and the map. The map scrolls to keep the cursor two squares from the edge. The side panel shows the square's kind, and the room's key line (one part a line), note, door and way under the cursor. It also shows the brush, the stroke and mark sizes, the edit count, undo and redo, and the palette. The bottom two lines are the status (red for a refusal) and the keys. A terminal under 60×14 says so.
    - **Keys.**
      - Moving: arrows or `h j k l`; shift or `H J K L` for 8 squares; `tab` and `shift+tab` for rooms.
      - Notes: `enter` opens a one-line prompt holding the note. `enter` saves it, `esc` leaves it, `ctrl+u` clears it, and pasting works.
      - Painting: `1`–`9` pick from the nine square kinds, and `space` paints one. `b` starts a stroke, shown highlighted as the cursor moves; `b` or `enter` makes it as one batch (`Session.ApplyAll`), and `esc` drops it. The status says how many squares were skipped, and why.
      - Rooms: `m` marks a corner, shown as a highlighted box to the cursor. `a` adds a room with that floor, and `R` re-rolls the area. `r` re-rolls the room under the cursor.
      - Deleting: `x` deletes the way under the cursor, or else its room, after a y/n question.
      - Ways: `w` then `1`–`6` adds one. `g` picks one up (shown as `@`), and `g` or `enter` puts it down.
      - History and output: `u`, `U`/`ctrl+r` and `ctrl+z` undo and redo. `e` then `t` or `s` writes `FILE.txt` or `FILE.svg` beside the map.
      - `?` shows the keys. `q` quits outside a prompt, and `ctrl+c` quits from anywhere.
    - **Seeds.** Re-rolls take a fresh random seed, recorded in the edit list, as in the web editor.
    - **Checks.** Model tests send keys and read the screen with colours stripped (99% coverage). A run in a real pseudo-terminal drew a room, gave it a door and a corridor, then added stairs and a note. It also re-rolled and undid, and exported an SVG. `dungen render` of the file then showed the new room at depth 2.

### Usability pass, settled and built 2026-12-02

From a usability review of the CLI and both editors; each was the DM's choice.

- **G30. `-o` protects edited maps.** `-o` refuses to replace an existing dungen map that has notes or edits ("m.json has 2 notes and 1 edit; --force replaces it"); `--force` replaces it. Other files, and maps with neither, are replaced as before. Re-running a remake line was the natural way to "save" and silently threw editor work away.
- **G31. The format follows `-o`.** Without `--format`, `-o` ending in `.svg`, `.json` or `.txt` picks that format; otherwise text. A `--format` that contradicts a known extension is refused. `-o a.svg` used to write text into it, and `-o a.json` wrote text that `serve` couldn't open.
- **G32. Flags go before or after the file.** `render`, `serve` and `edit` read flags on either side of `FILE.json` (`dungen serve palace.json --port 9000`); Go's flag package alone stops at the file and the command failed with "give one map file".
- **G33. One set of keys in both editors.** The terminal editor's letters: `a` adds a room, `R` re-rolls an area, `r` re-rolls a room's corridors, `x` deletes, `w` adds a way, `1`–`9` pick a brush, in one palette order (floor first). The web editor's Delete acts at once and offers Undo on the status line; the terminal still asks y/n, since it has no clickable undo.
- **G34. Editors add teleport pairs and edge exits.** `add-way` takes `teleport` with a second square (`x2`, `y2`): two linked pads in different rooms, deleted together. It takes `edge` on a corridor square at the map's edge, or rock just outside a corridor (which becomes corridor); the exit's room is the first whose door the corridor reaches. The web Way tool places a pair with two clicks; the terminal's `w 7` marks the first pad and `enter` the second.
- **G35. A new room gets corridors.** `add-room` with a `seed` digs a corridor from the new room to its nearest room, as `reroll-room` does, unless a passage crossing its wall already gave it a door; both editors send one. Without a seed (files saved before this) it digs nothing, so old edit lists replay the same. A drawn room used to say "unreachable · no exits" until its corridors were re-rolled by hand.
- **G36. `edit` and `serve` make a missing file.** They take the generate flags (and `--style`); with a file that doesn't exist they generate a map from them, save it, print "Made FILE: <remake line>" and open it. With a file that exists, generate flags are refused. `dungen edit new.json` used to fail, and getting from a roll to an editable file meant re-typing it with `-o`. Re-rolling the whole map from inside the editors was left out.
- **G37. A roll says how to keep it.** Printing a map (text or SVG) to a terminal, with no `-o`, ends with a dim line on stderr: `keep it: <remake line> -o map.json`. Never on stdout, for JSON, with `-o`, or when stderr isn't a terminal, so pipes and scripts see nothing new.
- **G38. The web map zooms.** −, Fit and + (or `-`, `0`, `+`) scale the map from fitting the width up to 8×, keeping the middle of the view in place; it scrolls when bigger. At 200×100 a square was about 5 px, too small to paint one door.

## Build order

| Milestone | Covers | Notes |
|---|---|---|
| 1. ✅ Generator | G1–G4 | Text and SVG, key, reproduce command. |
| 2. ✅ Entrance, depth, JSON | G5–G7 | Everything after needs depth or the file format. |
| 3. ✅ Room sizing | G8–G10 | Pure placement changes; golden files for each preset. |
| 4. ✅ Hallway style | G11–G12 | Cost tuning; tests assert bend counts for `--winding 0` and growth with higher values. |
| 5. ✅ Connectedness | G13–G14 | Typed passages, secret and service doors in text, SVG, and key. |
| 6. ✅ Ways in and out | G22–G26 | Edge and in-room ways, kinds and marks, labels and key section, file version 2. |
| 7. ✅ Layout: saffron-city | G27–G29 | Needs teleports from 6. Tests: every room is reachable from the entrance, and the entrance from every room, at any `--one-way`; no corridors on the map. |
| 8. ✅ Shapes | G15, G17 | Mask, strictness; invariant tests per shape (rooms inside at strict 1). |
| 9. ✅ Symmetry | G16, G17 | Tests: at strict 1 the map equals its own mirror. |
| 10. ✅ Presets | G19 | `crypt`, `warren`, `palace`, `keep`; then plan more. |
| 11. ✅ Edit core | G20 | Operations, undo, saved edit list; no UI. |
| 12. ✅ Web editor: view and notes | G21 | `dungen serve`, localhost only; key notes, export. |
| 13. ✅ Web editor: painting and regenerating | G21 | Mouse painting, rooms, re-roll. |
| 14. ✅ Terminal editor | G18 | Same operations from the terminal. |

## Settled questions

Settled 2026-11-28:
- **Presets:** yes, as G19, with more planned after the first four.
- **Editor:** both, web first (G20–G21, G18).
- **Entrance:** the bottom edge, as the simplest to build (G5).
- **Secret loop-backs:** a seeded random room at depth 2–3 from the entrance (G14).
- **Way labels:** letters A, B, C…, with the main entrance as A (G25).
- **Teleports and depth:** a linked teleport pair counts as a route for depth (G25).
- **Placement by depth:** down ways go to deep rooms and up ways to shallow ones automatically (G23).
- **Saffron-city one-way default:** a small share, `--one-way 0.1` (G27).
- **Pad partners:** random rooms, not neighbours on the map (G27).

## Open questions

- **Saving over outside changes (2026-12-02).** The editors don't notice a file changed on disk since they opened it, so their next save overwrites it. The README warns about it; the DM judged checking for it over-engineering for now.

1. **More presets.** Which styles come after the eleven built so far?
