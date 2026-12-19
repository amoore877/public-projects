# tables

A random-table roller for tabletop GMs. Tables are YAML or JSON files in a
folder: d100-style ranges, weighted entries, plain lists, nested references,
inline dice and "roll twice" entries. A strict loader points at the line of
every problem. Rolls are seedable and repeatable. It runs on the command line
and in a terminal UI.

Version 0.1.0.

```bash
go run ./cmd/tables check examples
go run ./cmd/tables roll tavern --dir examples --times 3
go run ./cmd/tables roll treasure --dir examples --seed 42 --tree
go run ./cmd/tables --dir examples        # terminal UI
```

```
$ tables roll treasure --dir examples --seed 5 --tree
treasure 1d100=10 → 01-30: 90 silver pieces
└─ {2d6*10} 2d6*10 = 90 ([5,4]*10)
```

The `examples/` folder has 18 small tables (taverns, townsfolk, treasure,
weather, road encounters, rumours). They were written for this project.

## Commands

| Command | What it does |
|---|---|
| `tables [--dir DIR] [--seed N]` | Opens the terminal UI. |
| `tables roll NAME [--seed N] [--times K] [--tree]` | Rolls on a table and prints each result on its own line. `--tree` shows how each result was built. Flags can go before or after the name. |
| `tables check [DIR]` | Loads every table strictly and prints every problem as `file:line:col: message`. Exits 1 if it finds any. |
| `tables list` | Lists the tables with their kind (`1d100`, `2d6`, `weighted`, `list`), entry count and title. |
| `tables version` | Prints the version. |

Every command takes `--dir DIR`. Without it, `tables` uses `$TABLES_DIR`,
then `./tables` if that folder exists, then the current folder.

Exit codes: 0 means OK, 1 means the tables have problems or a roll failed,
and 2 means a usage error.

## Terminal UI

```
 tables ─ 18 tables in examples                                         seed 3
┌ Tables 3/18 ──────────────────┐┌ Result ─ Treasure ─────────────────────────┐
│ / treasure                    ││ 5 gold pieces                              │
│ treasure                1d100 │└────────────────────────────────────────────┘
│ treasure-gem         weighted │┌ History 1 ─────────────────────────────────┐
│ treasure-object          list ││ 1 treasure: 5 gold pieces                  │
│                               │└────────────────────────────────────────────┘
│                               │┌ Tree ──────────────────────────────────────┐
│                               ││ treasure 1d100=31 → 31-50: 5 gold pieces   │
│                               ││ └─ {1d6*5} 1d6*5 = 5 ([1]*5)               │
└───────────────────────────────┘└────────────────────────────────────────────┘
 Re-rolled treasure
 r re-roll part · ↑↓ move · C copy part · c copy all · tab panes · ? help · q quit
```

- **Tables:** `/` searches names and titles. Enter, `r` or space rolls. Esc clears the search.
- **History:** newest first. Enter opens the result's tree. `r` rolls that table again, and `x` removes the result.
- **Tree:** the expansion of the selected result. `r` re-rolls only the selected part, and the text above it updates. Re-rolling the top line re-rolls everything.
- **Anywhere:** tab and shift+tab switch panes. `c` copies the selected result, and `C` (or `y`) in the tree copies just one part. `?` opens the help, and `q` quits.

Copying sends OSC 52, which works over SSH in most modern terminals. It also
pipes the text to `pbcopy`, `wl-copy`, `xclip` or `xsel` when one is
installed.

The look matches the sibling `dm-combat-tracker`: Bubble Tea v2 and Lip
Gloss v2, box-drawn panes, reversed selection and a faint key-hint line.

## File format

Every `.yaml`, `.yml` and `.json` file under the folder is loaded. Hidden
files and folders are skipped. A file holds one table, or several under
`tables:`. JSON files go through the same parser, so they get line numbers
too.

```yaml
# treasure.yaml — the table's name is the file name: "treasure"
title: Treasure            # optional, for display
entries:
  - 01-30: "{2d6*10} silver pieces"
  - 31-50: "{1d6*5} gold pieces"
  - 51-75: "{1d4 unique treasure-gem}"
  - 76-95: "a {treasure-object}"
  - 96-00: "roll twice: {2 again}"
```

```yaml
# npc.yaml — several tables in one file; each needs a name
tables:
  - name: npc
    entries: ["a {npc-trait} {npc-job}"]
  - name: npc-trait
    entries: [nervous, cheerful, grim]
  - name: npc-job
    entries:
      - text: farmer
        weight: 3
      - guard
```

```json
{"name": "gem", "entries": [{"text": "quartz", "weight": 6}, "sapphire"]}
```

### Table keys

| Key | |
|---|---|
| `entries` | Required. A list of entries (below). |
| `name` | The table's name. Defaults to the file's path under the folder, without its extension (e.g. `town/rumor.yaml` → `town/rumor`). Required under `tables:`. Names are letters, digits, `-`, `_` and `/`, start with a letter, and ignore case. A name that reads as dice (`d6`) or is reserved (`again`, `unique`) is refused. |
| `title` | A display title. Defaults to the name. |
| `dice` | The die for a ranged table, such as `1d100`, `2d6` or `1d6+1d4`. If you leave it out, it's `1dN`, where N is the top of the highest range (and the ranges must start at 1). Only ranged tables can have it. |

Unknown keys are errors, so a typo like `entires:` is caught.

### Entries

| Form | Meaning |
|---|---|
| `- some text` | A plain entry with weight 1. A list of these is an equal-chance list. |
| `- {text: some text, weight: 3}` | A weighted entry. Weights are whole numbers from 1 to 1,000,000. |
| `- 01-05: some text` | A ranged entry. Also written as `- {range: "01-05", text: ...}`, as a single value (`- 7: ...`), or with an en dash. `00` means 100, so `96-00` is 96–100. |

A table is either ranged or weighted, never both. In a ranged table, the
ranges must cover every value the die can roll exactly once. Gaps, overlaps
and ranges the die can't reach are all errors.

YAML quirk: in `- Note: text`, YAML reads the colon as a key, so that
entry fails as "not a range". Quote the whole entry to fix it.

### Inside entry text

| Syntax | Result |
|---|---|
| `{npc-trait}` | Rolls once on `npc-trait` and inserts the result. |
| `{2 gem}` | Rolls twice and joins the results with `, `. The count can be dice: `{1d4 gem}`. |
| `{3 unique gem}` | Rolls three different entries, with no repeats. |
| `{2 again}` | Rolls twice more on this table and skips entries that contain `again`. This is the classic "roll twice, ignoring this result". `{2 unique again}` also works. |
| `{1d6+1}` | Inline dice, replaced by the number rolled. Supports `NdM`, `dM`, whole numbers, `+`, `-`, `*N`, `/N` (rounds down) and brackets. |
| `{{` `}}` | Literal braces. |

Counts run from 0 to 100. `again` is a reserved name.

### What `check` catches

Each problem is reported with its file, line and (where it can be known)
column. All problems are reported in one pass, not just the first.

- YAML/JSON syntax errors, unknown keys, keys given twice, wrong shapes.
- Bad ranges (`5-1`, `a-3`), and gaps, overlaps or out-of-reach ranges against the table's die.
- A table that mixes ranged and weighted entries, or has `dice:` without ranges.
- Bad dice in `dice:`, counts or `{...}`. Unclosed or stray braces.
- References to tables that don't exist, with a "did you mean" hint.
- `{N unique name}` where N could be more than the table has entries.
- Two tables with the same name.
- Reference cycles (`a → b → c → a`) and tables that refer to themselves by name. These are found statically, before anything is rolled.

At roll time, references can nest at most 32 deep and a result can hold at
most 10,000 rolls. Both limits apply even to tables that pass the check.

## Development

```bash
go vet ./...
go test -race ./...           # includes a run of the real binary in a pseudo-terminal
go test -short ./...          # skips that one
go build -o tables ./cmd/tables
```

Layout:

- `internal/dice` parses and rolls dice expressions. It is pure, and the random source is passed in.
- `internal/table` holds the loader, the strict checks, the roller, the expansion tree and re-roll.
- `internal/tui` is the Bubble Tea model.
- `cmd/tables` is the CLI. Its `e2e_unix_test.go` drives the UI in a pty through a terminal emulator.

The tests cover loader errors with their exact line and column, range
parsing, a chi-square test of weighted picks with a fixed seed, the 2d6
curve, nested expansion, `unique` and `again`, cycle detection, the depth
and size caps, determinism per seed (including across reloads), re-rolling
one part, and the TUI's search, roll, re-roll, copy and small-terminal
layout.

## Design decisions

- **Dice code is copied, not imported.** `internal/dice` follows the recursive-descent grammar of `dm-combat-tracker/internal/dice` (same repo). It keeps only the arithmetic core and drops named damage parts and per-target modifiers. Each term carries its own sign, so `10-1d4-5` means what it says. This avoids that package's known `-` bugs (B1–B3 in the 2026-12-01 review). Bounds are checked at parse time, so chained `*N` can't overflow.
- **One kind per table.** A table is ranged or weighted. Mixing them has no clear meaning, so it's an error rather than a guess.
- **Ranges must tile the die exactly.** A gap would give "no result" on some rolls, and an overlap would make the table ambiguous. Both are errors, and so is a range the die can never reach.
- **A table can't refer to itself by name.** `{again}` is the only way, and it skips entries that say `again`, so it always ends. Any loop through names is reported statically, and the depth cap backs that up at roll time.
- **`unique` means distinct entries, not distinct text.** For ranged tables, the die is re-rolled up to 1,000 times to find a fresh entry, so the odds stay true to the die.
- **Determinism.** A seed fixes a PCG source. Tables are loaded in sorted file order, and rolling never iterates a map. The same seed and the same files always give the same results. Without `--seed`, the seed comes from the OS. The UI shows its seed in the title bar, so a session can be repeated with `--seed`.
- **Names ignore case.** References and lookups are case-insensitive, and names that look like dice are refused, so `{d6}` is never ambiguous.
- **Groups join with `, `.** It's the most common need, and a custom joiner is on the Later list.
- **JSON goes through the YAML parser.** JSON is (nearly) a subset of YAML, and this way JSON files get the same line-pointing errors.
- **Default folder:** `$TABLES_DIR`, then `./tables`, then the current folder.
- **Copy uses OSC 52 plus a native tool.** OSC 52 needs no dependency and works over SSH. `pbcopy`, `wl-copy`, `xclip` or `xsel` covers terminals that ignore OSC 52, such as macOS Terminal.app.
- **Dependencies:** `go.yaml.in/yaml/v3` (the maintained fork of `gopkg.in/yaml.v3`, MIT/Apache-2.0) for line-aware parsing, and the Charm libraries (MIT) at the versions `dm-combat-tracker` uses. `creack/pty` (MIT) and `charmbracelet/x/vt` (MIT) are used in tests only.

## Later

- A custom joiner for groups: `{3 gem | and}` → "a, b and c".
- Variables, so the same roll can be reused in one result (`{$name=npc-name}` … `{$name}`).
- Modifiers on a table roll (`{treasure+10}`), clamped to the die.
- Dice extras: keep/drop highest (`4d6kh3`) and exploding dice.
- Show a table's entries in the UI, with odds per entry for ranged and weighted tables.
- Save and load the UI history. Pin results.
- `tables check --watch`, and file reload in the UI.
- Import from CSV or Markdown tables.
- Warn about ranges that are in reach but can never be rolled (odd values on a `2d6*2` table).
- Exact odds for `unique` on ranged tables, without rejection sampling.
