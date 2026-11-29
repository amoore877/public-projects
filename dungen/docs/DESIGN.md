# Design

How dungen works today and the planned features, with the decisions behind
them. Decisions are numbered G1, G2, …; milestones are at the end.

## Built (v0.1)

| # | Decision | Why |
|---|---|---|
| G1 | **Seeded, deterministic, standard library only.** The seed is optional; without it one is picked at random. The header shows it, and the last line of the output is the full command that makes the same map again (`dungen --seed 42 --width 60 … --scale 5`). | A map can always be remade, shared, or tweaked one flag at a time. |
| G2 | **Rooms by BSP, split largest-first until exactly N areas.** One room per area, with a wall around it and at least one square of rock before the next room. | An exact room count is what a DM asks for; largest-first keeps rooms spread out. |
| G3 | **Corridors by a weighted shortest path** with costs for digging rock, turning, and going through a wall. Each BSP split's halves are joined by their closest rooms, plus `--loops` nearby extras. | Straight corridors that cross a wall once and reuse doors, with no special cases. |
| G4 | **Rooms numbered in reading order; the key lists each door clockwise with the rooms its corridors reach.** | Numbers are easy to find on the map; a door-by-door key is what the DM reads out. |

## Planned

Every new option works the same way. It has a default that gives today's
maps, it's printed in the reproduce command (G1), and a number from 0 to 1
sets how strongly it applies wherever "how much" makes sense.

### Entrance and depth (foundation)

- **G5. An entrance.** `--entrance` takes `edge` (the default: the room nearest the middle of the bottom edge, with a corridor out to the edge) or `room:N`. It's marked `E` on the map and listed first in the key.
- **G6. Depth.** Each room's depth is the fewest rooms to cross to reach it from the entrance. Shortcuts and "large rooms deep inside" are worked out from depth. The key shows it only with `--depth`.
- **G7. A JSON format.** `--format json` writes the dungeon with its options, rooms, doors, and empty key notes, and `dungen render map.json --format svg` draws it. The editor needs this too.

### Room sizing

- **G8. `--size small|medium|large`** sets `--min`/`--max` and how much of its area each room fills (`--fill 0..1`, default 0.5: a room takes a random share of its area; 1 makes it as large as fits).
- **G9. `--aspect`**: `any` (default), `square`, `wide`, `tall`, or a ratio like `2` (twice as wide as tall). Room sides are drawn to fit the ratio within ±20%. The BSP splits lean the same way so the areas can hold such rooms.
- **G10. `--hub -1..1`**, for how central the big rooms are. At 0, size doesn't depend on position (today's behaviour). Positive values push BSP split points away from the centre, so central areas, and their rooms, are bigger. With `--fill`, that scales by closeness to the centre, so `--hub 1` gives one great hall with small rooms around it. Negative values put the big rooms at the edges. "Centre" means the middle of the shape (G15), or the entrance's opposite end with `--hub-from entrance`, for a "throne room at the back" layout.

### Hallway style

- **G11. `--winding 0..1`** (default 0.2, close to today's corridors).
  - 0 means straight shots: a high cost for turning, one bend at most where possible.
  - Higher values lower the cost for turning and add seeded random cost to rock squares, so paths meander. Above 0.6, a corridor also routes through a random waypoint to the side of the straight line, which gives switchbacks.
- **G12. `--merge 0..1`**, for how much corridors share routes (default 0.8, about today's level). Lower values make walking an existing corridor cost almost as much as digging, so each link gets its own passage. That also shortens the key's busy exit lists. `--deadends N` adds short spurs that end in rock, for searching.

### Connectedness and loop-backs

- **G13. `--connect 0..1`** replaces counting `--loops` with a share: 0 is a pure tree (one way between any two rooms), and 1 joins every pair of neighbouring rooms. Neighbours are rooms whose areas border in the BSP. `--loops N` stays as an exact count and wins if both are given.
- **G14. Typed passages.** Every link is `main`, `secret` or `service`:
  - **`--shortcuts N`**: secret loop-backs. Rooms in the deepest quarter (G6) each get a passage straight back to the entrance or a room next to it. It's dug as a private tunnel, where existing corridors and rooms cost as much as wall, so it doesn't join the main network. Its doors are secret: `S` in text, a dashed door in SVG, "(secret)" in the key.
  - **`--service 0..1`**: servants' passages, narrow back routes between rooms that are next to each other but far apart along the main routes (high depth difference for low distance). They're drawn as dotted corridors, with doors listed as "service" in the key.
  - Passages that join the network can be any type. Exits in the key are worked out for each passage type, so a secret door says where it really leads.

### Shapes and symmetry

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

### Manual editor

- **G18. A terminal editor, `dungen edit map.json`**, using Bubble Tea like dm-combat-tracker, but as its own dependency (the repo's isolation rule). It edits the JSON from G7, and saving is atomic.
  - **Viewing:** scroll the map with a cursor; the side panel shows the room and door under it.
  - **Key notes:** `enter` on a room edits its key text, which is saved and printed in the key instead of the blank.
  - **Painting:** paint squares (floor, corridor, wall, door, secret door, rock). Draw or delete a room by marking two corners. Renumbering is in reading order, with notes following their rooms.
  - **Regenerating:** `r` on a room re-rolls its corridors only, `R` on a marked area re-rolls the rooms inside it, using a sub-seed that's recorded so the edit can be repeated.
  - **Undo** works like dmct's: whole-map snapshots, 100 steps.
  - **Export** to text or SVG from inside the editor.
  - Hand edits are stored as a list of operations on top of the generated map, so the file stays small and the original command still makes the original map.

## Build order

| Milestone | Covers | Notes |
|---|---|---|
| 1. ✅ Generator | G1–G4 | Text and SVG, key, reproduce command. |
| 2. Entrance, depth, JSON | G5–G7 | Everything after needs depth or the file format. |
| 3. Room sizing | G8–G10 | Pure placement changes; golden files for each preset. |
| 4. Hallway style | G11–G12 | Cost tuning; tests assert bend counts for `--winding 0` and growth with higher values. |
| 5. Connectedness | G13–G14 | Typed passages, secret and service doors in text, SVG, and key. |
| 6. Shapes | G15, G17 | Mask, strictness; invariant tests per shape (rooms inside at strict 1). |
| 7. Symmetry | G16, G17 | Tests: at strict 1 the map equals its own mirror. |
| 8. Editor: view and notes | G18 | Load, scroll, key notes, save, export. |
| 9. Editor: painting | G18 | Squares, rooms, renumbering, undo. |
| 10. Editor: regenerate | G18 | Re-roll a room's corridors or an area. |

## Open questions

1. **Presets.** Once there are a dozen dials, should named styles (`--style crypt|warren|palace|keep`) bundle them? Proposed: yes, after milestone 7, as plain option bundles that the reproduce command expands.
2. **Editor medium.** Should the editor be a terminal editor (proposed, consistent with dmct and works over SSH) or a local web page drawing the SVG, which is better for mouse painting? A web page would be served on localhost only, never published.
3. **Entrance default.** Should the entrance default be the bottom edge, or the room nearest any edge?
4. **Shortcut target.** Should a secret loop-back go to the entrance itself, or to a room next to it, so it's found later from the other side? Proposed: a random choice between the two, seeded.
