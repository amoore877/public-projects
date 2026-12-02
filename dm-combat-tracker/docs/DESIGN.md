# Design

This doc covers how the requirements in [REQUIREMENTS.md](REQUIREMENTS.md) will be built, and why.

## Decision log

Each entry is a decision made during planning, with what it rules out.

| # | Decision | Rationale / rejected alternatives |
|---|---|---|
| D1 | **Go + Charm stack** ([Bubble Tea](https://github.com/charmbracelet/bubbletea), [Bubbles](https://github.com/charmbracelet/bubbles), [Lip Gloss](https://github.com/charmbracelet/lipgloss)). | The usual choice for Go TUIs: Elm-style update loop, table/textinput components, and a test harness (`teatest`). Rejected: tview (widget-heavy, harder to test), raw tcell (too low-level). |
| D2 | **Not tied to a game system**, with D&D 5e conditions as the default preset. | Keeps the tool usable for other games. No dice, no rules automation (R8). Dice revised by D45: a roller that only shows results. |
| D3 | **Initiative is a hand-entered decimal**; ties are broken by the DM entering decimals (`15.3 > 15.2 > 15.1`). | Simpler and clearer than an app-managed tie-break list. Rejected: app rolling, a tie-break-by-modifier rule. |
| D4 | **Initiative is stored as fixed-point** (`int64` thousandths), not `float64`. | Exact comparisons and round-tripping: `15.1` stays `15.1`, and exact-tie detection is reliable. Up to 3 decimal places are accepted. |
| D5 | **Effects are table rows *and* show up as linked conditions on their targets**, plus an explicit **end/dispel early** control. | The DM sees the effect come up in turn order, and each affected creature shows that it's affected. Linked conditions are *derived* from the effect (never copied), so ending the effect clears everything in one step. |
| D6 | **Autosave the full state file after every change**, written atomically (temp file + `fsync` + `rename`). | A crash or closed laptop never loses the fight. Rejected: manual save/load, in-memory only. |
| D7 | **Append-only Markdown log**, with manual one-line entries plus automatic entries for key events. | Readable with no tools when writing a recap. Rejected: JSON Lines (not as readable; it can be added later as a second sink if needed). |
| D8 | **Group adds create auto-numbered individual combatants**, sharing one initiative with auto-filled decimals by default. | Each goblin needs its own HP and conditions. Rejected: a single group row with pooled HP. |
| D9 | **Hotkeys plus a `:` command bar.** | Hotkeys for common actions on the selected row; the command bar for exact or bulk input. Rejected: modal-forms-only, command-only. |
| D10 | **DM-only view in v1.** | A player view is in [Future](REQUIREMENTS.md#future). Nothing in the domain model rules it out. |
| D11 | **Domain operations return events**; the app layer sends them to both the journal and autosave. | Keeps the domain package pure (no I/O) and fully unit-testable; the log is just one consumer of events. |
| D12 | **Durations count down only at the start of their anchor's turn**; an effect's anchor is its source (found through `SourceID`), or its own row when it has none. | Gives one rule that doesn't depend on any game system, and "N rounds" cast on the caster's turn lasts N full rounds. See [Durations](#durations). Rejected: setting start or end of turn for each item; counting down at the end of the turn; counting a sourced effect down on its own row's turn (the row comes right after the caster, so the first count fell in the round it was cast and a 1-round effect ended at once); nudging the effect's initiative to just above the caster's (a fake value, which the ordering rules exist to avoid). |
| D13 | **Ending combat archives the state file** as `dmct-state-<timestamp>.json`; the next combat starts with a new file. | Keeps the final state of a finished fight for reference. Rejected: resetting the file in place, asking each time. |
| D14 | **The condition list is built in** (the D&D 5e preset in v1, now one list per built-in [ruleset](#rulesets)); custom names can always be typed. | No config files until ruleset presets ([Future](REQUIREMENTS.md#future)). Rejected: an optional YAML/JSON condition file in v1. |
| D15 | **Durations don't tick on the opening turn** (`Start`). | Anything applied during Setup counts from its anchor's next turn, so a "1 round" condition set before combat isn't gone the instant the fight begins. |
| D16 | **An unsourced effect that expires at the start of its own turn hands the turn straight on** to the next row. | The effect row has nothing left to remind the DM of. One `Next` covers both, and `Previous` restores the effect. (A sourced effect expires as its caster's turn starts, so its row is simply gone.) |
| D17 | **Removing the row whose turn it is clears turn history.** | `Previous` can't point back at a row that no longer exists. Removing other rows keeps history; a rewind that would land on a removed row is refused. |
| D18 | **Group auto-fill needs a whole-number initiative**; a negative base fills downward (`-1 ×3` → `-1.1, -1.2, -1.3`). | Keeps decimals from spilling into the next whole number (`12.5 + 0.6`). The DM can still give separate initiatives. |
| D19 | **An `internal/session` package is the app layer** (D11): it runs an operation, saves, logs, and archives on end. | The TUI and command bar call one `Apply(op)` and never touch files, so milestones 3–6 don't each re-wire persistence. Save and log failures come back as warnings; the change is never rolled back. |
| D20 | **During Setup only manual notes are logged.** Adds, conditions and effects set up before the fight are summed up by the "Combat started" lineup. | Keeps prep noise out of the recap. Rejected: logging every setup action. |
| D21 | **The log file is bound when it's first needed** (the first note or the start of combat), not when the app opens. | The default name uses the date the combat starts, and an encounter that never logs anything doesn't create a file. |
| D22 | **Next / previous turn moves the selection to the new turn holder**; otherwise selection moves only with `↑↓`/`jk`. | The creature whose turn it is is usually the one the DM acts on next. The DM can still move away to act on another row. If the selected row disappears, selection lands on the row now in its place. |
| D23 | **Bubble Tea v2 / Lip Gloss v2** (`charm.land/...`), with `teatest/v2` for program-level tests. The table is drawn by hand rather than with `lipgloss/table`. | v2 is the current major version. A hand-drawn grid gives exact control over column dropping, truncation with `…`, and styling cells without styling the borders; view tests compare ANSI-stripped golden screens. |
| D24 | **Hotkey input happens in a prompt that takes over the two lines below the table** (status + key hints); the table never moves. Multi-part input (add, condition) is a short chain of prompts; questions (remove? keep or end effects?) are single-key choices. The line editor is hand-written rather than Bubbles' `textinput`. | Keeps the screen layout fixed at 80×24 and every flow testable by sending keys. The editor needs only insert, cursor moves, delete, `ctrl+u/k/w` and paste, so it isn't worth a dependency. Rejected: modal forms over the table (hide the rows the DM is looking at). |
| D25 | **`=N` in the damage or heal prompt sets HP directly** (R4); the add prompt takes `MAX` or `CURRENT/MAX`, each with an optional `+TEMP` (R3; `:add` also takes `-- NOTE`, the hotkey flow leaves the note to `N`), and a group's initiative is one whole number to share or one value per member, comma-separated. | Covers "set HP" and "add with current HP" without more hotkeys. Bad input is refused inside the prompt, which stays open with the reason, rather than closing and losing what was typed. |
| D26 | **Effect targets are picked on the table itself**: while the checklist is open the marker column shows `✓` / `·` on combatant rows, `↑↓`/`jk` move as usual, and `space` ticks the selected row and moves on. A new effect asks for its name, then its source (the selected combatant by default, or none, which needs an initiative), then its duration, then its targets. | The DM sees HP and conditions while choosing who is in the area, and the screen layout stays fixed (D24). The turn marker is hidden while picking; the title still names the turn holder. Rejected: a separate list overlay (hides the table). |
| D27 | **Command-bar names match in tiers**: an exact name (case and spaces ignored) wins; otherwise a name prefix (`band` → Bandit Captain) or a shortened base plus the number (`gob2`, `g2` → Goblin 2, never Goblin 20). More than one match at the winning tier is an error listing them. Where a target and a free-text part both follow the verb (`:cond goblin 2 hold person 3`), the longest leading run of words that resolves is the target. | Typing at the table needs to be short and forgiving, but never guess between two creatures. |
| D28 | **A refused command keeps the bar open** with the reason and the text, whether the parser or the domain refused it; only commands that ran go into the `↑↓` history. Multi-target commands check every target before changing anything. `:rm` of an effect's source asks keep-or-end like `x`; `:endcombat` doesn't ask for confirmation (typing it is the confirmation). | A typo costs one edit, not a retype, and a list command can't half-apply. |
| D29 | **Help is a scrollable screen drawn in place of the table**, built from the same key and command lists the code uses (a test checks every verb and hotkey is listed). Any key that isn't a scroll key closes it without acting. | One source of truth, so the help can't go stale. |
| D30 | **Narrow terminals degrade in tiers**: drop Note, then Kind, then narrow Init, HP, Name and Conditions; below 43×9 a "terminal too small" screen replaces the table and only `q`/`ctrl+c` work. Truncated names keep a trailing group number (`Gob… 2`), and when the selected row's name, conditions or note are cut off, the status line spells them out. | The DM can still tell goblins apart and read what's hidden by selecting the row. Keys are ignored on the too-small screen so nothing changes unseen. Rejected: wrapping rows onto two lines (breaks the fixed layout, D24). |
| D31 | **Save and log failures show a sticky red banner** under the title, which takes one table row. It stays up through prompts and other messages until a later change writes successfully; a recovered log reports how many changes it missed. While autosave is failing, `q` asks before quitting. | A transient status message was easy to miss and was cleared by the next prompt. The summary comes before the raw error, since narrow terminals cut the end off. |
| D32 | **In `3.5e` a sourced effect's row stays on the count it started on, and the effect counts down on that row** (RS7, G7), sorted just before its source on a tie so it ends just before that count comes up. In `5e` it still follows its source (D12). | Reuses the unsourced-effect path; the row already has its own `Initiative`. Rejected: an `AnchorInit` field ticked as `advance` passes the count, which needs crossing checks with wrap-around in both `Next` and `Previous`. |
| D33 | **In `3.5e`, changing the initiative of a creature that is the source of effects asks "move its effects too?"** Yes for a mistyped initiative, no for Delay or Ready. | One command and no new concept, and it only asks when the answer matters. Rejected: a separate `:delay` command alongside an initiative edit that always moves the effects. |
| D34 | **A condition can name a source; it then counts down at the start of the source's turn** (RS7, G8). The `c` flow asks only for a timed condition, only during combat, and only offers the turn holder (enter keeps the bearer); `:cond … by SOURCE` names anyone. When the source leaves, its conditions count down on their bearer's turn again. | The usual case is "until the start of your next turn", cast on the caster's turn. A condition has no row to hold the source's old count, so following the bearer is the only rule that needs no hidden anchor. Rejected: a source picker over every combatant in the `c` flow (more keys for the rare case). |
| D35 | **The state file stores only the ruleset's name** (RS9), as it has since milestone 8. | Simple, and the file stays small and readable. Accepted cost: if a ruleset file changes, an archived or resumed fight is read under the new definition. Rejected: copying the whole ruleset into each state file. |
| D36 | **Moving the turn holder past the row after it passes the turn on** (RS10, G10), as `n` would, recorded in turn history so `p` steps back over it. The mover goes into `Encounter.Delayed` until its turn comes again at its new count, which then skips the countdown; the list clears each round. The status line says "Mira steps aside · turn passes to Orc" and the selection follows the turn (D22). | Matches the table: the delayer steps aside and the next creature acts. `Delayed` is the only extra state, and it lasts at most a round. Rejected: keeping the turn on the mover and remembering the rows still owed one (hidden state across several `Next` calls). |
| D37 | **Ruleset files are JSON** (RS9), decoded with unknown fields refused, and the two built-ins are embedded JSON files read by the same parser. The file's fields mirror `combat.Ruleset`. | No new dependency, the same format as the state file, and a misspelt key fails at start-up instead of being silently ignored. Keeping the built-ins in the file form means the parser is exercised on every run and the built-ins serve as examples. Rejected: YAML or TOML (a dependency for a few fields), Go-only built-ins beside a separate file format. |
| D38 | **Every `*.json` in one folder is loaded at every start-up**: `dmct/rulesets` under the user's config folder, or `--rulesets DIR`. A missing default folder is fine; a missing `--rulesets` folder, a bad file, or a name that matches a built-in or another file (by the `--ruleset` matching rules) stops start-up with the file and the reason. | D35 stores only the name, so the definition must be found again on resume without the DM naming a file each time. Refusing a built-in's name keeps `5e` and `3.5e` meaning the same thing in every saved fight. Rejected: `--ruleset FILE` (resume would need the path again), files beside the state file (one set per campaign folder is rarely what's wanted, and `--rulesets .` gives it anyway), overriding built-ins. |
| D39 | **Snapshot undo.** Before each change, the session keeps a copy of the whole encounter, serialized as the state file is. Undo puts the copy back. | The encounter is already a plain, JSON-serializable value that `store` round-trips exactly, and it's small: a fight's state file is a few KB, plus its turn history. Every operation, present and future, is undoable for free. Rejected: an inverse for every operation (dozens of ops, and `Previous` already shows how much work reversing only durations is); extending `History` to cover every change (mixes turn rewind with general undo, and grows the state file). |
| D40 | **The stack lives in `session`, one entry per `Apply`.** Each entry holds the snapshots from before and after the change, its events and the log lines it wrote. A change with no events (a refused or no-op operation) adds nothing. A new change clears the redo side. Capped at 100 entries, oldest dropped. | `Apply` is already the single door for changes, and the TUI calls it exactly once per DM action (a group add, a multi-target command, a Delay with its effects), so "one step" matches what the DM did. `combat` stays free of undo. Two copies per step for 100 steps is a few MB at worst; to be measured on a long E2E fight in 13a. |
| D41 | **`p` stays.** It keeps meaning "step the turn back, keep what was done since". Undo of an `n` is plain undo of that step, and it also restores the durations because they are in the snapshot. | The two answer different mistakes: `p` is "I passed the turn too early, but the damage I entered since was right"; undo is "take back what I just did". Rejected: making `p` an alias for undo (it would discard edits made after the turn passed). |
| D42 | **The log stays append-only.** Undoing a step that wrote log lines appends `Undone: <its first line>` (and `+N more` if it wrote several); redoing it appends its lines again, marked `(redone)`. Steps that wrote nothing (Setup changes, HP arithmetic) log nothing either way. | The recap must not show things that didn't happen, and it can't be edited in place (D7). Logging only for logged steps keeps HP fixes as quiet as before. |
| D43 | **Ending combat is a barrier.** It clears the stack; so does starting `dmct`. | Ending already asks for confirmation, writes an archive and starts a new fight; undoing it would mean renaming the archive back and joining two logs. Restarts are rare mid-fight; persisting the stack would add a second file or bloat the state file (see open questions). |
| D44 | **Keys `u` (undo) and `U` (redo), plus `:undo` and `:redo`.** Both are free today. The status line says `Undid: Orc took 7 damage · U redoes` or `Nothing to undo`. `ctrl+r` also redoes, for vim habits. | `u`/`ctrl+r` is the vim pair the hotkeys already lean on (`jk`, `gG`). |
| D45 | **The dice roller is a tool beside the fight, not an operation.** A roll never goes through `session.Apply`: no state change, no autosave, no undo step, no log line. Revises D2's "no dice". | Typing `2d6+2+1d4` is faster than picking dice, and keeping it out of the encounter keeps R8's "no rules automation". Rejected: logging rolls (clutters the recap; the DM logs what matters with `l`); rolling straight into HP for now (needs resistance grammar, DR5). |
| D46 | **Grammar: a sum of `NdS` terms and whole numbers, with `+` and `-`.** A bare `d` means `1d`; spaces and case are ignored, but a space inside a term or between two unsigned terms (`2d6 3`) is refused. At most 100 dice in a term, 1000 sides, and 20 terms; a die has at least 2 sides. Parsed by hand in a pure `internal/dice` package. | Covers what's printed in stat blocks and spell text. The limits catch typos (`20d`, `1d2000`) and keep the breakdown short enough to read. Rejected: keep/drop, advantage, `d%` and multiplication (later grammar; see "Not in the roller" in REQUIREMENTS); a third-party dice library (a dependency for a 30-line parser). |
| D47 | **`r` opens a `Roll:` prompt; Enter on an empty prompt rolls the last expression again; `:roll EXPR` in the command bar.** The last expression lives in the TUI model only. | `r` is free and reads as "roll"; repeating an attack is the common case, and `r` Enter is two keys. Rejected: keeping the prompt open after a roll (the DM usually acts next); saving the last expression in the state file (it isn't fight state). |
| D48 | **The result is `EXPR = TOTAL · BREAKDOWN` on the status line**, the breakdown in set order: terms as typed, each term's faces in roll order (`[5 3] +2 [4]`), a subtracted dice term as `-[3]`. The breakdown is cut with `…` before the total is. | Set order lets the DM match each bracket to the term that made it. Total first means a narrow terminal never loses the number that matters. Rejected: sorted faces (hides which die was which). |
| D49 | **Amount prompts and commands take dice** (`d`, `h`, `t`, `D`; `:dmg`, `:heal`, `:temp`, `:nl`); `=N` and max HP stay numbers. A multi-target command rolls once. Revises D45: a roll can now change HP, but only when typed as an amount. | One step per hit instead of `r` then `d`. Rolling once for an area matches how 5e rolls area damage. Rejected: a roll per target (rarely wanted; separate commands do it); dice in `=N` (setting HP to a roll has no use). |
| D50 | **`*N` and `/N` (rounding down) with the usual precedence and brackets** (DD1). Revises D46, which had only `+` and `-`. | The DM's own reading: `2d6+1d4/2` halves only the 1d4. Accepted cost: halving a whole hit needs brackets, `(2d6+3)/2`. Rejected: applying modifiers left to right to the running total (can't say "half the fire, double the poison"); a modifier ending a part so dice after it start a new one (reads `2d6+1d4/2` as the whole thing halved). |
| D51 | **Named parts** (DD2): a word names everything since the previous name, and a modifier after the name applies to the part. Names are matched, never interpreted. | Damage of two types needs each type halved, doubled or zeroed on its own, and per target (D53) needs a way to say which part. A name reads better than a position. No damage types are stored or known, so R8 holds. Rejected: numbered parts (`g3[2*0]`). |
| D52 | **In an amount, bracket groups and parts stop at 0**; the `r` roller doesn't clamp. | Resistance by subtraction (3.5) must not spill from one type into another, and damage can't heal. The roller is plain arithmetic, so `r 1d4-3` can show -2. |
| D53 | **Per-target modifiers in brackets after the name** (DD4): `g2/2`, `g3[fire*0]`, `mira[/2 poison*2]`. A modifier without a name applies to each part, rounding each part separately; they run left to right after the amount's own. | One command covers a whole area spell with saves and resistances. Per part rounding keeps one rule however resistance and saves are mixed; it can come out one lower per extra part than halving the total, which the DM accepted. Rejected: halving the total for unnamed modifiers (then modifiers can't run in the order typed). |
| D54 | **The amount prompts keep their own `↑` history, apart from `r`'s last roll; an empty amount is still refused** (DD6). | The usual turn is attack with `r`, damage with `d`; sharing one memory would make the next `r` enter roll damage. An empty enter that dealt damage would be too easy to hit. |
| D55 | **Carry-over keeps persistent PC state only** (CP1): HP, max HP, nonlethal, temp HP, indefinite conditions (with `SourceID` cleared) and notes. Timed conditions, area effects, and NPCs are dropped. | Lingering conditions (Exhaustion, Cursed, Poisoned), temp HP, and notes often span fights; round-based conditions and area spells almost never do. All PCs carry over, including downed/dead ones, in their previous `AddedSeq` order. |
| D56 | **Carried-over PCs start with initiative 0** (CP2). | Keeps `Initiative` simple with no new "unset" sentinel. Two or more PCs at 0 immediately trigger the existing `!` tie warning, reminding the DM to enter new initiatives (and pairing directly with Quick initiative pass). Rejected: an explicit `—` unset state that blocks `Start`. |
| D57 | **`E` offers keep-PCs or clear-all when PCs exist; `:endcombat` keeps PCs by default** (CP3). | With PCs present, `E` shows `[k] keep PCs · [c] clear all · esc cancel`; with no PCs, it stays `[y]/[n]`. `:endcombat` keeps PCs (matching the common multi-fight flow) and `:endcombat clear` starts an empty Setup. |
| D58 | **A carried-over Setup is saved immediately after archiving** (CP4). | Ending with clear leaves no state file until the first Setup edit (as before). Ending with keep-PCs writes the new Setup right after archiving the finished fight, so quitting immediately afterward keeps the party. Undo still resets at End (D43). |
| D59 | **Quick initiative pass (`I` / `:initall`) snapshots the combatant ID list in table order, applies each Enter live, and merges the whole pass into one undo step** (QI1–QI4). | Live sorting lets the DM watch the order take shape and spot ties immediately; a fixed ID snapshot ensures sorting never skips or repeats a row. Merging into one undo step via `Session.ApplyMerged` keeps crash-safe autosave on every Enter while letting one `u` revert the whole pass. |
| D60 | **Empty Enter skips; `esc` stops and keeps edits made so far** (QI2, QI3). | Skipping unchanged rows takes one key, and backing out after entering 3 of 5 PCs doesn't throw away work (and `u` reverts all 3 at once if desired). |
| D61 | **The pass sets initiative directly without triggering Delay or move-effects prompts** (QI3). | Bulk re-rolling or fixing initiatives in Active combat isn't a single-creature Delay; single-row `i` / `:init` keeps Delay and `FixedAnchor` prompts. |
| D62 | **Fuzzy jump (`/`) is a TUI-only overlay that moves selection live as you type and restores the prior selection on `esc`** (FJ1–FJ3). | Navigation shouldn't touch combat state, autosave, or undo. Live jumping lets the DM see the row's HP and conditions before pressing `enter` to act on it. |
| D63 | **Three-tier case-insensitive matching: prefix, substring, subsequence (fuzzy)**, preserving table order within each tier (FJ1). | Predictable for plain prefixes (`gob`), forgiving for middle words (`cap`), and fast for initials/numbers (`g3`, `sg`), with zero external dependencies. |
| D64 | **Rename (`R` / `:rename`) works on both combatants and effects, and logs during Active combat** (RN1–RN3). | Effects and conditions link by `RowID`, so renaming updates every reference automatically. Logging active renames keeps the Markdown recap readable when a hidden enemy is revealed; Setup stays quiet (D20). |
| D65 | **Cloning is skipped.** | Per user preference; adding another creature with `a` or `:add` already covers extra combatants without extra UI surface. |
| D66 | **Counters (`Combatant.Resources`) are generic named values — bounded (`cur/max`, optional `resetOnTurn`) or unbounded (`cur`) — rendered inline in the Conditions column as `[LA 2/3↻]` / `[Arrows 14]`** (RP1, RP2). | Covers Legendary Actions, Reactions, Legendary Resistances, death saves, slots, and ammo with zero system-specific rules (R8). Rendering inline avoids adding another column to 80×24 and reuses existing status-line truncation overflow. |
| D67 | **Turn-start resets hook into `tick` and `TurnRecord`** (RP1). | Rewinding a turn with `p` restores pre-reset values, Delay won't reset twice in one round, and opening-turn `Start` doesn't reset (matching D15). |
| D68 | **Carried-over PCs keep their counters, resetting `resetOnTurn` counters to max** (RP4). | Spell slots, arrows, and charges naturally persist across fights while per-turn resources (Reaction, etc.) start fresh in the next Setup. Counter changes stay out of the combat log like HP arithmetic. |
| D69 | **Standalone countdowns (`Encounter.Timers`) tick at round start rather than living as initiative rows** (RC1, RC2). | Keeps reinforcements, hazards, and ritual clocks out of the turn order while still firing reliably at the top of the target round. Rewind (`p`) restores ticked and expired timers via `TurnRecord`. |
| D70 | **Active countdowns render in a single banner line under the title, taking 0 rows when none exist** (RC3). | Reuses `Model.bannerLines()`, preserving the 80×24 table layout and leaving existing screens untouched when no timers are active. |
| D71 | **Firing timers alert on the status line and log as `⏱ <Name>`** (RC2, RC4). | Hard to miss during play and easy to spot when writing the session recap. |
| D72 | **Optional `EndOfTurn` flag on `Condition` and `Effect`, entered with a trailing `e` (`1e`, `2e`)** (ET1, ET4). | Revises D12's start-of-turn-only rule without changing plain numbers (`1`, `2`). One suffix handles both prompts (`c`, `e`) and commands (`:cond`, `:fx`) with no extra prompt step. |
| D73 | **End-of-turn durations tick in `Next()` when leaving `Current`, before advancing** (ET2). | Expiry events naturally carry the leaving turn holder's `[R·Name]` stamp in the log; `1e` on the active row means "end of this turn" and `2e` means "end of next turn". Delay doesn't call `tickEnd`, so a delayer's end-of-turn items wait until their delayed turn actually finishes. |
| D74 | **End-of-turn ticks share `TurnRecord.Ticked`, `ExpiredConditions`, and `ExpiredEffects`** (ET3). | Because start-of-turn and end-of-turn items are disjoint sets, `Previous()` restores both with zero new rewind state. |
| D75 | **"Ticked this round" is tracked per row and replaces `Encounter.Delayed`** (milestone 23). | Settled 2026-11-28. The rule holds however a row got where it is, so Delay, `MoveEffects`, removing a source and moving the turn holder earlier can't double-tick. Rejected: keeping `Delayed` as a backup (two rules for one question). |
| D76 | **A pinned effect keeps its source's slot until it ends**, even after the source moves or leaves (3.5e). | Settled 2026-11-28. Effects don't jump in the order mid-spell. Rejected: rejoining the effects group from the next round. Effects that can't outlive their source are D79's job, not the slot's. |
| D77 | **The Delay check runs whenever the current row moves**, not only when the edited row is the turn holder. | Covers `MoveEffects` moving a pinned effect that holds the turn (T2) and moving the turn holder earlier (T5). |
| D78 | **`p` straight after a Delay undoes the Delay**, putting each moved row's initiative back. | Settled 2026-11-28. That's what a DM means by `p` after stepping aside. Rejected: rewinding only the turn, which leaves the order broken (T6). |
| D79 | **An effect can be tied to its source: `lasts` (default), `source` (ends if the source leaves) or `conc` (concentration).** A tied effect never ends on its own: the tracker asks `End Spirit Guardians? [y/n]` when the tie breaks. | The DM still decides (R5, R8), but the question comes at the moment it matters. Rejected: ending automatically (house rules and readied counterspells vary); a separate `Concentrating` condition the DM must keep in sync. |
| D80 | **An initiative may be a dice expression (`d20+2`), rolled in `internal/command` before `Apply`.** A group shares one roll (D8); `each` rolls per member. | The op that reaches the domain holds plain numbers, so undo, redo and the log stay deterministic. Shared by default keeps D8's group behaviour. |
| D81 | **Rolled initiatives show on the status line, and the log records only the resulting initiative.** | Rolls aren't logged (D45); the initiative is fight state and already logged on add. |
| D82 | **After-turn cues are `Encounter.Cues`, shown on the status line when `n` leaves a matching turn.** They aren't rows. Cues at a fixed count stay what they are today: an unsourced, open-ended effect (`:fx Lair action at 20`). | Legendary actions come after other creatures' turns, which no row in the order can express. Reusing effects for fixed counts avoids two ways to do one thing. |
| D83 | **Cues share the timer banner line** (`⏱ Reinforcements (2 rds) · ⟳ Legendary action`). | No new screen rows at 80×24 (D70). |
| D84 | **A ruleset file can list damage reminders: a condition name and a text template.** Damage to a combatant with that condition shows the text on the status line. Templates take `{name}`, `{dmg}`, `{half}` and `max(a,b)`/`min(a,b)` only. The built-ins ship the concentration save reminder. | Rules stay data (RS9), and nothing is applied. The template language is capped so it can't grow into a rules engine. |
| D85 | **`:pick` changes nothing: no autosave, no undo step, no log line.** It shows the picks on the status line and selects the first. | Like the roller (D45), it's a tool beside the fight. |
| D86 | **A readied action is a `Readied` condition on the readier with a `TriggerID`.** It lasts until the start of the readier's next turn (duration 1), and the trigger's turn start shows a cue. | Reuses conditions, durations, display and rewind; only the cue is new. |
| D87 | **The morale cue fires once per group per fight**, when half or more of a group (rows sharing a base name, 2 or more members) are down, dead or removed (removed after Start; a removal during Setup is a prep fix and drops the member from the group). It's logged. `:morale off` turns it off for the fight. | It marks a moment the DM wants in the recap. Rejected: a ruleset field (built-in names can't be overridden, D38). |
| D88 | **Bookmarks are labelled entries on the undo stack; `:back` undoes to the latest bookmark as one batch.** They live in memory (D43) but the log keeps a heading. | Rewinding to "before the fireball" becomes one command, and redo still steps forward one change at a time. |
| D89 | **Value prompts (`i`, `M`, `R`) open empty, with the current value in the label; ⏎ alone keeps it.** Settled 2026-12-01 after a usability scan. | A prefilled field with the cursor at the end turned `i 15` on an 18 into 1815, at the table, on every Delay. Rejected: the first key replacing a selected prefill (a mode the line editor doesn't have elsewhere). |
| D90 | **A combatant-only hotkey (`d h t D M P c C`) on an effect row asks "… who?" with the `/` matcher, then opens its usual prompt for the chosen row.** Settled 2026-12-01. | On a lair turn the selection sits on the effect, and the old warning let the typed amount run as hotkeys (`u` undid, `n` passed turns). Rejected: a blocking notice (still needs cancel, move, retry); keeping selection off effects. |
| D91 | **Condition names match presets by unique prefix; several matches are refused with the list; a name matching none is a custom condition, confirmed with `y` in `c` (no ⏎ default) and noted after `:cond`.** Settled 2026-12-01. | `stun` silently became a custom "stun" that didn't end concentration or match `:uncond … stunned`. Confirming catches typos (`stunnd`) without blocking real custom names. The command bar notes rather than asks, since a typed command is deliberate and `u` undoes. |
| D92 | **`q` asks before quitting when there is undo history; `ctrl+c` cancels prompts and never quits.** Settled 2026-12-01. | The fight is autosaved, but undo history is in memory only (D43), and one stray key lost it; a second `ctrl+c` after cancelling a prompt quit at once. Rejected: always confirming (needless with nothing to lose), a double-press `q`. |
| D93 | **The `c` prompt reads `:cond`'s tail in one line: `NAME [ROUNDS|Ne] [by WHO] [-- NOTE]`.** It asks only whose turn a timed condition counts on, and only with no `by` and the turn holder not the bearer. Settled 2026-12-01. | Plain Prone took three ⏎; the separate duration and note prompts were the slowest common action at the table. One grammar for the key and the command. Rejected: keeping the steps and letting a blank duration skip the note. |
| D94 | **In a multi-step flow (`a`, `e`), `esc` steps back one prompt with its text kept; on the first prompt, or with `ctrl+c` anywhere, the flow closes and the status line says it was cancelled.** Settled 2026-12-01. | A slip on the last step of `a Orc x2 ⏎ 10 ⏎ 15 ⏎` threw everything away with no message. Rejected: only adding the message. |
| D95 | **`space` no longer passes the turn; only `n` does. On the table `space` says "n passes the turn".** Settled 2026-12-01. | `space` toggles targets in the picker, so one press too many after closing it passed the turn. Rejected: ignoring keys for a moment after a picker closes. |
| D96 | **In the command bar, an HP command (`:dmg :heal :temp :nl :hp :maxhp`) with only an amount acts on the selected row; `:d :h :c :t` alias `:dmg :heal :cond :temp`; usage messages use the help's words.** Settled 2026-12-01. | `:dmg 7` was refused although a row was selected, `:d` was unknown though `:n` worked, and the usage said N where the help said AMOUNT. A lone target name (`:dmg g1`) still gets the usage. |

## Layout

```
dm-combat-tracker/
├── go.mod                     module github.com/amoore877/public-projects/dm-combat-tracker
├── cmd/dmct/main.go           flags, wiring, program start
├── internal/combat/           domain model + operations (pure, no I/O)
├── internal/command/          ":" command-bar parser → combat operations
├── internal/journal/          Markdown log writer (consumes combat events)
├── internal/session/          app layer: apply op → autosave → log → archive on end
├── internal/store/            state file load / atomic save / archive
├── internal/tui/              Bubble Tea model, table view, keymap, overlays
└── docs/
```

The project has its own `go.mod`, as `AGENTS.md` asks; it doesn't depend on sibling projects.

## Domain model (`internal/combat`)

```go
type Initiative int64 // thousandths: 15.3 → 15300

type Encounter struct {
    SchemaVersion int
    Status        Status        // Setup | Active | Ended
    Ruleset       string        // "5e", "3.5e" or a file's name; see Rulesets
    Round         int           // 0 during Setup
    Current       RowID         // whose turn; zero during Setup
    Combatants    []*Combatant
    Effects       []*Effect
    History       []TurnRecord  // for "previous turn" (see below)
    LogPath       string        // log file bound to this encounter
    NextID        int           // ID counter (shared by combatants, effects, conditions)
    NextSeq       int           // AddedSeq counter
}

type Combatant struct {
    ID         RowID
    Name       string
    Kind       Kind          // PC | NPC
    Initiative Initiative
    HP, MaxHP  int
    TempHP     int
    Conditions []*Condition  // own conditions only; effect-linked ones are derived
    Note       string
    AddedSeq   int           // insertion order, used for the tie fallback
}

type Condition struct {
    ID        RowID
    Name      string
    Remaining *int           // nil = indefinite
    Note      string
}

type Effect struct {
    ID         RowID
    Name       string
    SourceID   RowID          // zero for environmental/lair effects
    Initiative Initiative     // defaults to the source's initiative
    Remaining  *int
    Targets    []RowID
    Note       string
    AddedSeq   int
}
```

### Ordering

Rows (combatants and effects together) are sorted by:

1. `Initiative` descending
2. combatants before effects (so an effect at its source's initiative comes up **right after** the source, without a fake `14.999` value)
3. `AddedSeq` ascending

If two **combatants** have exactly the same initiative, the UI shows a warning marker asking the DM to enter a decimal (R2); the order still works using rule 3.

### Group initiative fill (D8)

`Goblin x6 @ 12` → `12.6, 12.5, …, 12.1`. The number of decimal places used is the fewest that fit the count (`n ≤ 9` → 1 place, `n ≤ 99` → 2 places: `12.12 … 12.01`). If an auto-filled value collides with an existing combatant, the DM is warned rather than having values silently shifted.

### Turn advance

`Next()`:

1. Move `Current` to the next row in order; wrapping around increments `Round` and emits `RoundStarted`.
2. When the new current row's turn starts, count down durations anchored to it (see below), emitting `ConditionExpired` / `EffectExpired` and removing expired items.
3. Push a `TurnRecord` with the previous pointer and round, plus every duration change and removal from step 2.

`Previous()` pops the latest `TurnRecord`. It restores the pointer and round, and **reverses the duration changes from that advance** (restoring decremented counters and expired items). It does **not** undo HP or other edits made during the turn, and doesn't remove log lines (the log is append-only); it writes a "Turn rewound to X" entry. `History` is capped at the last ~50 advances.

### Durations

<a id="durations"></a>A duration is a count of rounds tied to an **anchor**:

- a combatant's own condition → that combatant, or the creature that caused it when one is named (D34)
- an effect (and so all its linked conditions) → its source; with no source (lair and environment effects, or a source that left and whose effects were kept) → the effect's own row

At the **start of the anchor's turn**, `Remaining` drops by 1; at 0 the item expires. So a "1 round" condition on a creature lasts until the start of that creature's next turn, and a 10-round effect cast on Mira's turn lasts until the start of her 10th following turn. The effect's own row still comes up right after its source as a reminder, without counting down. It's simple and predictable for any system. If a DM needs "until end of turn", they can remove the item by hand.

### Removing combatants

- If the removed combatant was `Current`, the turn passes to the next row **without** counting down that row's durations twice; it's treated like a normal advance.
- The combatant is taken off every effect's `Targets`.
- If they were the source of any effects, the operation returns a `NeedsDecision` result, and the TUI asks "keep or end these effects?" (R5). Kept effects keep their initiative position; `SourceID` is cleared.

### HP rules

- `Damage(n)`: take from `TempHP` first, then `HP`; clamp at 0. Crossing to 0 emits `Downed`.
- `Heal(n)`: `HP = min(HP+n, MaxHP)`; going from 0 to above 0 emits `Revived`. Temp HP is unchanged.
- `SetTempHP(n)` replaces the value (temp HP doesn't stack).
- `SetHP(n)` is a direct override, clamped to `[0, MaxHP]`, and emits `Downed`/`Revived` when it crosses 0.
- "Bloodied" (`HP ≤ MaxHP/2`) is only a display state.

### Events (D11)

Every mutating operation returns `[]Event`, for example:

`CombatStarted`, `CombatEnded`, `RoundStarted`, `TurnStarted`, `TurnRewound`, `CombatantAdded`, `CombatantRemoved`, `Damaged`, `Healed`, `Downed`, `Revived`, `ConditionApplied`, `ConditionRemoved`, `ConditionExpired`, `EffectStarted`, `EffectTargetsChanged`, `EffectEnded` (early), `EffectExpired`, `NoteLogged`.

Each event carries the round, the turn-holder's name, and a timestamp (the clock is injected, so tests are deterministic).

## Persistence (`internal/store`)

- JSON, indented, with `schemaVersion` so the format can change later. Version 2 added `ruleset` and `nonlethal`; a version 1 file loads as `5e` and is written back as version 2.
- After every operation that changes state: marshal → write `<path>.tmp` → `fsync` → `rename` onto `<path>`.
- On startup, if the state file exists and `Status != Ended`, the app resumes. Otherwise it starts in Setup.
- **End combat** (D13) saves the final state, then renames the file to `dmct-state-<YYYYMMDD-HHMMSS>.json` next to it. The next combat starts in Setup with a new state file.
- The state stores `LogPath`, so a resumed encounter keeps writing to the same log even if the date has changed.
- A state file that can't be parsed, has a newer `schemaVersion`, or names a ruleset this build doesn't know, is refused and left untouched for the DM to look at.
- A state file found in `Ended` (a crash between ending and archiving) is archived on startup, and a new combat begins.
- Archive names that collide (two fights ended in the same second) get a `-2`, `-3`, … suffix.

### CLI

```
dmct [--state FILE] [--log FILE]
```

| Flag | Default |
|---|---|
| `--state` | `./dmct-state.json` |
| `--log` | `./dmct-log-YYYY-MM-DD.md` (the date the combat starts) |

## Combat log (`internal/journal`)

Append-only. The file is opened with `O_APPEND|O_CREATE|O_WRONLY` and never read back by the app.

```markdown
# Combat — 2026-11-14 19:42

## Round 1

- `19:42` **[R1 · Thorin]** Combat started: Thorin (18), Goblin 1–4 (12.4–12.1), Mira (9)
- `19:43` **[R1 · Thorin]** Goblin 2 dropped to 0 HP
- `19:44` **[R1 · Goblin 1]** 📝 Goblin 1 tried to flee toward the bridge
- `19:45` **[R1 · Mira]** Effect started: Spirit Guardians (Mira, 10 rounds) on Goblin 1, Goblin 3

## Round 2

- `19:47` **[R2 · Mira]** Effect ended early: Spirit Guardians (concentration broken)
- `19:52` **[R2 · Mira]** Combat ended after 2 rounds
```

- Manual notes are marked with 📝 so they stand out when skimming for the recap.
- Logged: combat started/ended, round headings, turn rewound, combatant added/removed, down/revived, conditions applied/removed/expired, effects started/retargeted/ended/expired, notes. Not logged: plain turn changes (the turn holder is on every line), HP arithmetic, initiative and side-note edits.
- During Setup only notes are logged, stamped `[Setup]` (D20).
- A resumed fight doesn't repeat its `# Combat` or `## Round` headings. Rewinding over a round boundary doesn't repeat the heading either; each entry's own `[R…]` stamp is the source of truth.
- Several combats in one session add more `# Combat — …` sections to the same file.
- Writing to the log is best-effort: if it fails, the TUI shows an error banner but combat state is never rolled back.

## TUI (`internal/tui`)

### Screen

```
 Round 3 ─ Turn: Goblin 1                                   [?] help
 ┌───┬────────┬──────────────────┬──────┬────────────┬──────────────────────────┬──────────────┐
 │   │ Init   │ Name             │ Kind │ HP         │ Conditions               │ Note         │
 ├───┼────────┼──────────────────┼──────┼────────────┼──────────────────────────┼──────────────┤
 │   │ 18     │ Thorin           │ PC   │ 31/44      │ Blessed (2)              │              │
 │ ▶ │ 12.4   │ Goblin 1         │ NPC  │ 7/7        │ ◆ Spirit Guardians       │ fleeing      │
 │   │ 12.3   │ Goblin 2         │ NPC  │ DOWN 0/7   │                          │              │
 │   │ 12.2   │ Goblin 3         │ NPC  │ 3/7 ▼      │ Prone, ◆ Spirit Guard…   │              │
 │   │ 9      │ Mira             │ PC   │ 22/27 +5   │ Concentrating            │              │
 │   │ 9      │ ◆ Spirit Guard…  │ FX   │            │ 8 rds · 2 targets        │ 3d8 radiant  │
 └───┴────────┴──────────────────┴──────┴────────────┴──────────────────────────┴──────────────┘
 :dmg gob3 4_
```

- `▶` marks the current turn; a cursor highlight marks the **selected** row (which hotkeys act on), and the two can differ.
- `◆` marks effect rows and effect-linked conditions; `▼` = bloodied; `+5` = temp HP; `DOWN` rows are dimmed.
- At narrow widths the Note column is dropped first, then the Kind column, then the rest narrow; below 43×9 the screen asks for a bigger window (D30).
- While a prompt is open (D24) it replaces the status line, and its hint line shows completions, input help, or why the input was refused.
- Below the table, a status line shows the latest warning or error (a failed autosave, "no earlier turn"), else a tied-initiative warning, else the scroll position; the bottom line lists the keys that apply, dropping the least-used ones to fit the width (the full list is the `?` overlay).
- When there are more rows than fit, the table scrolls to keep the selection visible.
- Below the title, a red banner shows while autosave or the log is failing (D31).
- At narrow widths names keep their group number (`Gob… 2`), and the status line spells out the selected row's cut-off name, conditions and note (D30).

### Hotkeys (act on the selected row)

| Key | Action |
|---|---|
| `n` / `space` | Next turn |
| `p` | Previous turn |
| `↑↓` / `j k` | Move selection |
| `g` / `G` | Select the first / last row |
| `d` / `h` | Damage / heal (prompts for amount; `=N` sets HP) |
| `t` | Set temp HP |
| `c` / `C` | Add condition (preset picker + custom) / remove condition |
| `e` | New effect (source defaults to the selected combatant; pick targets from a checklist) |
| `x` | On an effect row: end/dispel early. On a combatant: remove (with confirmation) |
| `T` | Edit an effect's targets |
| `a` | Add combatant / group |
| `i` | Edit initiative |
| `N` | Edit the row's side note |
| `l` | Write a log entry |
| `:` | Command bar |
| `?` | Help overlay |
| `S` / `E` | Start combat (from Setup) / end combat (with confirmation) |
| `r` | Roll dice (D47) |
| `q` | Quit (state is already saved) |

### Command bar (D9)

Targets are matched case-insensitively against names, with spaces optional (`goblin 2`, `gob2`, `g2`); an ambiguous match gives an error that lists the candidates. A comma-separated list targets several rows.

| Command | Example |
|---|---|
| `:add NAME [xN] INIT HP [pc\|npc] [-- NOTE]` | `:add Goblin x4 12 7` · `:add Thorin 18 31/44+5 pc -- cursed` |
| `:rm TARGET` | `:rm goblin 2` |
| `:dmg TARGETS N` | `:dmg g1,g3 9` |
| `:heal TARGETS N` | `:heal thorin 8` |
| `:hp TARGET N` | `:hp g2 3` (set HP directly) |
| `:temp TARGETS N` | `:temp mira 5` |
| `:cond TARGETS NAME [ROUNDS] [-- NOTE]` | `:cond g3 prone` · `:cond thorin blessed 10` |
| `:uncond TARGET NAME` | `:uncond g3 prone` |
| `:fx NAME [ROUNDS] [from SOURCE] [at INIT] [on TARGETS]` | `:fx Spirit Guardians 10 from mira on g1,g3` · `:fx Lair rumble at 20` |
| `:fxadd FX TARGETS` / `:fxrm FX TARGETS` | `:fxrm spirit g1` |
| `:end FX [-- REASON]` | `:end spirit -- concentration broken` |
| `:init TARGET VALUE` | `:init g2 12.35` |
| `:note TARGET TEXT` | `:note g1 fleeing` |
| `:log TEXT` | `:log Thorin shoves the goblin off the bridge` |
| `:next` / `:prev` / `:start` / `:endcombat` | |
| `:roll [DICE]` | `:roll 2d6+2+1d4` · `:roll` repeats the last |

The parser in `internal/command` only turns text into combat operations; the hotkeys call those same operations, so both input paths behave the same.

## Testing

- **`internal/combat`:** table-driven tests for ordering, tie fallback, group fill, advance/rewind (including duration reversal), removal edge cases (removing the current turn, removing an effect's source), and HP rules.
- **`internal/command`:** parser tests, including name matching and ambiguity errors.
- **`internal/journal`:** golden-file tests for Markdown output, using a fake clock.
- **`internal/store`:** round-trip and atomic-write tests (no `.tmp` left behind; the previous file survives an interrupted write).
- **`internal/session`:** resume after restart, archive on end, rejected operations save nothing, log failures don't block saves.
- **`internal/tui`:** `teatest` smoke tests for the main flows.
- **`cmd/dmct` (end to end):** the built binary runs in a pseudo-terminal (`creack/pty`) and a terminal emulator (`charmbracelet/x/vt`) turns its output back into the screen, so each test types a story from the requirements and checks what the DM would see plus the state, archive and log files left behind: a full fight, quit and resume, step-by-step rewind (and where it is refused), removing an effect's source, ties and expiry, help and terminal sizes, a failing autosave, and refusals at startup. Unix only; both libraries are test-only dependencies.

```bash
go test ./...                 # unit + end-to-end
go test -cover ./...          # target: 90% or more in every package
```

## Milestones

1. ✅ **Domain core:** `internal/combat` model, ordering, turns, HP, conditions, effects, events, with tests.
2. ✅ **Persistence + journal:** autosave, resume, Markdown log.
3. ✅ **Read-only TUI:** table rendering, selection, next/previous turn.
4. ✅ **Editing via hotkeys:** add/remove, damage/heal/temp HP, conditions, initiative, notes, log entries, end combat. Removing an effect's source asks keep-or-end here already, since removal needs it.
5. ✅ **Effects:** new effect (`e`), edit targets (`T`), end/dispel early (`x` on an effect row), on top of the effect rows and linked conditions drawn since milestone 3.
6. ✅ **Command bar + help overlay.**
7. ✅ **Polish:** narrow-terminal layout, error banners, README usage docs.

Milestones 8–12 are the [Rulesets](#rulesets) work; 13a–13b are [Undo and redo](#undo-and-redo); 14a–14b are the [Dice roller](#dice-roller); 15a–15c are [Dice in damage and healing](#dice-in-damage-and-healing); 16 is [Carry over PCs between fights](#carry-over-pcs-between-fights); 17 is [Quick initiative pass](#quick-initiative-pass); 18 is [Fuzzy jump](#fuzzy-jump); 19 is [Rename](#rename); 20 is [Counters and resources](#counters-and-resources); 21 is [Round countdowns](#round-countdowns); 22 is [End-of-turn durations](#end-of-turn-durations); 23a–23d are [Turn-order integrity](#turn-order-integrity) (built); 24–30 are the [Table-side features](#table-side-features) (24 [Rolled initiative](#rolled-initiative), 25 [After-turn cues](#after-turn-cues), 26 [Damage reminders](#damage-reminders), 27 [Random pick](#random-pick), 28 [Readied actions](#readied-actions), 29 [Morale cue](#morale-cue), 30 [Bookmarks](#bookmarks)) (built).

## Rulesets

Milestones 8–12 are built. The requirements are [Rulesets](REQUIREMENTS.md#rulesets) (gaps G1–G10, sub-features RS1–RS10). v1 hard-coded the 5e answers in three places: `health.go` (clamp at 0), `Combatant.Down()` (one state at HP ≤ 0) and the condition list. Milestone 8 moved the condition list into the ruleset, and milestone 9 the other two.

### Built so far (milestone 8)

- `combat.Ruleset` has a `Name` and a `Conditions` list, with two built-ins, `5e` and `3.5e`. `LookupRuleset` ignores case and the trailing "e".
- `Encounter.Ruleset` holds the **name**; `Encounter.Rules()` resolves it. `SetRuleset` is refused outside Setup and emits `RulesetChanged`, which isn't logged (nothing in Setup is, apart from notes).
- The state file's `schemaVersion` went to 2. Load fills in `5e` for a file without the field and refuses a name it doesn't know.
- `--ruleset` applies to a new fight or one still in Setup. Against a fight in progress with a different ruleset, start-up is refused with `session.ErrRulesetInUse`, and the message doesn't tell the DM to fix the state file. With no flag, a new fight takes the ruleset of the fight that just ended.
- The title line shows the ruleset on the right, and drops it when the turn holder's name needs the room.
- The condition picker and `:cond` take their presets and spelling from `Rules()`.

### Built so far (milestone 9)

```go
type Ruleset struct {
    Name       string        // "5e", "3.5e"
    HPFloor    int           // 5e: 0; 3.5e: -10
    States     []HealthState // ordered; first whose range holds HP wins
    Conditions []string
}

type HealthState struct {
    Name     string // "down", "disabled", "dying", "dead"; used in the log and status line
    Tag      string // short form for the HP column ("dsbld"); defaults to Name
    Min, Max *int   // inclusive HP range; nil = open
    Acts     bool   // still takes turns normally (3.5 disabled)
    Remind   bool   // status line points it out when its turn starts (3.5 dying)
}
```

- Damage and set-HP stop at `HPFloor`; heal counts up from the real value. The add form, `:add`, `:hp` and `=N` accept a current HP down to the floor.
- `Combatant.Down()` is gone. `Encounter.HealthState(c)` returns the state or nil, and the `Downed`/`Revived` events became one `HealthStateChanged{From, To, HP}`, emitted whenever the state's name changes.
- The log keeps the v1 wording for 5e ("dropped to 0 HP", "is back above 0 HP") and writes "Orc is dying (-7 HP)" for any other state.
- In the table, a state with `Acts` highlights only the HP cell; any other dims the row as `DOWN` always has. Dying also colors the HP cell and dead strikes the name through.
- The HP column is 11 wide at 80 columns and `DISABLED 0/22` doesn't fit, which is why that state has the tag `DSBLD`. Widening the column would have changed the 5e screens.
- The turn reminder is plain ("Orc is dying (-7 HP)") and names no rule, since a stable creature is dying by HP too.

### Built so far (milestone 10)

- `Ruleset.Nonlethal` (true for `3.5e`) and `Combatant.Nonlethal`, the running total. `NonlethalDamage` and `SetNonlethal` are refused with `ErrNoNonlethal` in a ruleset without it. Temp HP doesn't absorb nonlethal damage.
- Staggered and unconscious are `HealthState` values outside `Ruleset.States`, returned by `HealthState(c)` only when HP itself gives no state. So a dying creature with nonlethal damage shows as dying, and a move between an HP state and a nonlethal one is a single `HealthStateChanged`.
- `Heal` removes up to `n` nonlethal damage, even when HP is already full; `Healed.NonlethalHealed` says how much.
- `SetMaxHP` works in every ruleset and brings HP down to a lower max. `AddTempHP` is the `+N` form; it emits `TempHPSet` with `Added` set.
- The log gains "Orc max HP 10 → 6", "Orc is staggered (10 HP, 10 nonlethal)" and "Orc is no longer staggered". Nonlethal arithmetic and temp HP aren't logged, like other HP arithmetic.
- The HP cell appends `nl6`. In `3.5e` the cell is often cut off (`STAGR 10/1…`), so the status line now spells out the selected row's HP whenever its cell is cut, as it already did for the name, conditions and note.
- Hotkeys `D` (nonlethal; `=N` sets the total) and `M` (max HP; empty, with the current max in the label since D89). The `t` prompt no longer prefills the current temp HP, since `+N` typed after it would read as `5+3`; the label shows it instead.

### Built so far (milestone 11a)

- `Condition.SourceID` (D34). `AddConditionFrom` takes a source; a source that is the bearer is stored as none, and an unknown one is refused. `ConditionApplied` carries the source's name.
- `tick` on a combatant's turn now walks every combatant's conditions and counts down those anchored to it: its own unsourced ones, and any whose source it is. Expired ones are recorded under their bearer, so `Previous` puts them back in place. A restored condition whose source has left is restored unsourced, as effects are.
- `Remove` clears the source of the conditions the leaver caused.
- The log writes "Dazed applied to Goblin by Mira (1 round)"; the table shows `Dazed (1 by Mira)`.
- After the duration, `c` asks "counts down on whose turn?": `s` for the turn holder, `n` or enter for the bearer. `:cond TARGETS NAME [ROUNDS] by SOURCE [-- NOTE]` names any combatant.

### Built so far (milestone 11b)

- `Ruleset.FixedAnchor` (true for `3.5e`). With it, `tick` counts every effect down on its own row (D32), and a combatant's turn no longer touches the effects it is the source of. A sourced condition still follows its source's turn: it has no row to pin.
- `Order` sorts by a key (initiative, group, slot, lane, insertion). A sourced effect tied with its live source takes the source's slot in the combatant group, in the lane ahead of it, so it sits between any earlier-added tied combatant and its source. Every other row gets the v1 key, so `5e` order is unchanged. An effect whose source has left falls back to sorting after the combatants at its count.
- `SetInitiative(id, v, SourceMove)`. With `FixedAnchor`, on a combatant that is the source of effects and a new value, `AskToMoveEffects` returns `*MoveEffectsError` and changes nothing (D33). `MoveEffects` shifts each of its effects by the same amount and emits an `InitiativeChanged` for each; `LeaveEffects` changes the combatant alone. In `5e` the choice is ignored.
- The `i` prompt and `:init` both ask "Mialee is the source of Fog Cloud: move them too?", `y` move or `n` leave; esc changes nothing.
- The turn stays with its row on an initiative edit, as before. So moving the turn holder later in the order and then pressing `n` starts the next round; for Delay, the DM passes the turn first and sets the new count when the creature steps in (README).


### Built so far (milestone 11c)

- `SetInitiative` on the turn holder during combat compares the order before and after. If the row now sorts after the row that followed it, the edit is a Delay (D36): the mover joins `Encounter.Delayed` and `advance` starts the next row's turn, with a `TurnRecord` pushed so `p` can undo it. Moving earlier, moving later without passing anyone, editing another row, and edits in Setup keep the turn where it is.
- `advance` skips `tick` for a row in `Delayed` and takes it off the list; a new round clears the list. `TurnRecord.PrevDelayed` lets `Previous` restore it.
- The TUI reports the pass and selects the new turn holder, for both `i` and `:init`. The E2E 3.5e story delays on the caster's own turn.

### Built so far (milestone 12)

- `rulesets/5e.json` and `rulesets/3.5e.json` are embedded in `internal/combat` and parsed by `ParseRuleset` at package init (a bad built-in panics, which a test covers). `Ruleset` and `HealthState` gained JSON tags (D37).
- `ParseRuleset` refuses unknown fields and trailing data, and checks: a name of 1–10 characters with no spaces, `hpFloor` ≤ 0, each state named, not `staggered`/`unconscious`, a label of at most 5 characters (the HP column), `min ≤ max`, not wholly below the floor, no repeated names and no overlapping ranges; conditions trimmed, not blank and not repeated. Names and conditions compare without case.
- `UseRulesets` replaces the file rulesets, refusing a clash with a built-in or another file; `LookupRuleset` and `RulesetNames` cover both, built-ins first. `UnknownRulesetError` wraps `ErrUnknownRuleset` and lists the choices; `store.Load` and `SetRuleset` use it.
- `store.LoadRulesets(dir)` reads `*.json` in name order, ignoring other files and folders, registers them, and on any error names the file and leaves only the built-ins loaded.
- `main` loads the folder before checking `--ruleset` (D38). A state file in a ruleset that isn't loaded is refused as before, with a hint naming the folder.
- The log no longer assumes a state ends at 0 HP: leaving a state for none at or below 0 HP writes "Orc is no longer down", and "dropped to 0 HP" is kept for a `down` state at exactly 0. Both built-ins log as before.
- The E2E harness points `HOME` at a temp folder after the build, so no test reads the real config folder.

### Build order

Each step keeps `5e` behavior identical to v1, checked by the existing unit, golden-screen and E2E suites.

| Milestone | Sub-features | Notes |
|---|---|---|
| 8. ✅ Ruleset core | RS1, RS8 | Adds the `Ruleset` type with the two built-ins, the Setup flag and command, the header label, and per-ruleset condition lists. No behavior change yet beyond the picker. |
| 9. ✅ HP model | RS2, RS3 | Floor and health states, the event change, table styling, log wording. This is the part that makes 3.5 usable (G1–G3). |
| 10. ✅ HP extras | RS4, RS5, RS6 | Nonlethal, max HP edit, `+N` temp HP. Independent of each other; can be split. |
| 11a. ✅ Condition sources | RS7 (G8) | `Condition.SourceID`, ticking on the source's turn, rewind and removal. Affects 5e too. |
| 11b. ✅ Fixed-count effects | RS7 (G7) | `FixedAnchor`, pinned effect rows, the move-effects question on initiative edits. The riskiest step: it touches `tick` and ordering. |
| 11c. ✅ Delay without lost turns | RS10 (G10) | Action item from 11b: an initiative edit that moves the turn holder later must not skip the rows in between. Touches `SetInitiative`, `Next` and rewind; affects 5e too (D36). |
| 12. ✅ Ruleset files | RS9 | File format, validation, built-ins moved to the same form. The state file keeps only the ruleset's name (D35). |

Milestones 8 and 9 alone are enough to run a 3.5 fight; 10–12 remove workarounds.

## Undo and redo

Built as milestones 13a–13b, for [Undo and redo](REQUIREMENTS.md#undo-and-redo) (UR1–UR5). The decisions are D39–D44: snapshots (D39), one step per `Apply` in `session` (D40), `p` kept (D41), the log (D42), End and restart as barriers (D43), and the keys (D44).

### How it works

```go
// internal/session
type step struct {
    before, after []byte         // encounter JSON either side of the change
    events        []combat.Event // what it emitted; the UI names the step and picks the row from these
    logged        []string       // journal.Texts of what it wrote to the log; nil if nothing
}

func (s *Session) Undo() (Outcome, error) // ErrNothingToUndo when empty; Outcome.Undid
func (s *Session) Redo() (Outcome, error) // ErrNothingToRedo when empty; Outcome.Redid
func (s *Session) UndoDepth() (undo, redo int)
```

- **Apply** marshals the encounter before running the op. If the op fails or emits nothing, the copy is dropped. Otherwise the step is pushed after the save and log, with `after` marshalled then.
- **Undo** writes the undo line at the current turn, then unmarshals `before`, sets the clock, keeps the current `LogPath` (once a log is bound it stays bound, so the undo line and later entries land in the same file), saves, and writes the undo line. The journal writer is re-synced to `ResumeFor` the restored encounter, so undoing back into an earlier round and passing the turn again writes that round's heading again, under the undo line. That's accurate: it's where the fight picks up.
- **Redo** re-appends the step's events through the journal with each entry marked `(redone)` and stamped with the time of the redo, then restores `after`. Writing first, with the writer still where the undo left it, writes any round heading the step started again.
- **Undo line.** `Undone: <first logged line>`, plus `(+N more)` when the step wrote several. A step that only started a round counts as writing `Round N started`.
- **Summaries.** Most changes write no log line (HP arithmetic, temp HP, notes on rows), so the summary can't come from the log. A new `journal.Summary(evs []combat.Event) string` phrases the first event of any kind in the log's wording, adding "and N more" for groups and multi-target changes. That needs a phrase for each event type that the log skips today; it's most of the milestone's work and is tested event by event.
- **TUI.** `u`/`U` call `Undo`/`Redo` like any other op, go through `track` for the save and log banners, and move the selection to the first row named in the step's events if it still exists (D22 otherwise). The help overlay lists both keys; the hint line doesn't, since it's full at 80 columns.
- **Ruleset files.** A snapshot carries only the ruleset's name (D35), and files load once at start-up, so restoring one can't name a ruleset that isn't loaded.

### Built so far (milestone 13a)

- `session.Apply` snapshots the encounter before every op and records a step when it emits events; a change that ends combat clears both stacks instead. `Undo`, `Redo` and `UndoDepth` as above, `UndoLimit = 100`.
- `journal.Texts`, `Writer.Entry`, `Writer.WriteRedone` and `Writer.Resync`; `combat.Encounter.Meta` stamps the undo line.
- Tested by applying 31 kinds of change in a 3.5e fight (Setup changes, HP, nonlethal, conditions with and without sources, effects and targets, a Delay, `n`, `p`, a new round, ending an effect, removal) and checking after each that undo gives back the state before byte for byte and redo the state after; then undoing all the way to an empty Setup and redoing it all.

### Built so far (milestone 13b)

- `journal.Summary(evs)`: a change of turn reads "Turn passed to Orc" or "Round 2 started: Mira's turn"; anything else is its first event's wording plus "(and N more)" for later events of the same kind (`Goblin x4`, `:dmg 1-4 7`). Logged events reuse the log's wording through `logText`, pulled out of the renderer; HP arithmetic, initiative, notes on rows and the ruleset have words of their own. A test checks every event type.
- `u`, `U`, `ctrl+r`, `:undo`, `:redo` (command kinds `Undo`/`Redo`). The status line reads "Undid: … · U redoes" or "Redid: … · u undoes", unless a save or log recovery has something to report. A change of turn selects the turn holder; anything else selects the first row its events name that still exists.
- The help overlay has the keys and commands; the hint line doesn't (D44). The `:ruleset` help now mentions ruleset files.
- E2E story: undo a group add, a Delay that moved its effects, an ended effect; redo and undo again; a new change drops the redo; the log lines; a restart has nothing to undo.

### Build order

| Milestone | Covers | Notes |
|---|---|---|
| 13a. ✅ Undo stack | UR1, UR2, UR4, UR5 | `session` stack, `Undo`/`Redo`, log lines and journal re-sync, the barrier at End. Tested in `session` with every kind of operation: apply, undo, redo, compare the encounter JSON byte for byte. |
| 13b. ✅ Undo in the TUI | UR3 | `journal.Summary`, keys and commands, status line, selection, help overlay, golden screens and an E2E story (undo a group add, a Delay that moved effects, and an ended effect; redo one; a new change drops the redo). |

## Dice roller

Milestones 14a–14b, for [Dice roller](REQUIREMENTS.md#dice-roller) (DR1–DR4). The decisions are D45–D48: a tool beside the fight (D45), the grammar (D46), the keys (D47) and the output (D48). Both are built.

### How it works

```go
// internal/dice (pure: no I/O, no global random source)
type Term struct {
    Sign  int  // +1 or -1
    Count int  // 0 for a whole-number term
    Sides int
    Value int  // the number, for a whole-number term
}
type Expr struct{ Terms []Term }

type Rolled struct {
    Term  Term
    Faces []int // in roll order; nil for a whole-number term
}
type Result struct {
    Expr  Expr
    Total int
    Terms []Rolled // in the order typed
}

func Parse(s string) (Expr, error)
func (e Expr) String() string            // normalised: "d20 + 5" → "1d20+5"
func (e Expr) Roll(r *rand.Rand) Result  // math/rand/v2
func (r Result) Breakdown() string       // "[5 3] +2 [4]"
```

- **Parsing.** Lower-case and strip spaces, except that a space between two digits or `d`s (`2d6 3`, `2 d6`) is refused rather than read as `2d63`; then read terms left to right: an optional sign (required after the first term), then digits, then optionally `d` and digits. A missing count before `d` is 1. Errors name what was wrong and where (`missing sides after "4d"`, `100 dice at most in a term`). A plain number with no dice (`7`) is accepted and rolls to itself; it's harmless. A whole-number term is at most 10000.
- **Randomness.** The TUI model makes one `*rand.Rand` (PCG) seeded from the clock; tests swap in a seeded source and check exact results. Faces come from `r.IntN(sides)+1`.
- **TUI.** `r` opens a `Roll:` prompt (D24). Enter parses and rolls; a parse error keeps the prompt open with the reason in the hint line (D25). An empty Enter rolls the last expression, or says "Nothing to roll yet". `:roll EXPR` builds a command kind `Roll` that the TUI handles itself, like `Undo`, without calling `Apply`. The result is a normal status message, so a save or log banner (D31) is unaffected.
- **Width.** The status line keeps `EXPR = TOTAL` whole and trims the breakdown from the right with `…` (D48). The 100-dice cap keeps the full text under a few hundred characters.

### Built so far (milestone 14a)

- `internal/dice`: `Parse`, `Expr.String`, `Expr.Roll`, `Result.String`, with the faces kept for 14b. Tested for every refusal, the limits, signs, a bare `d`, split terms, and seeded rolls.
- `r` prompt (its hint names the expression enter alone repeats), `:roll [DICE]` (command kind `Roll`), help overlay and README. Like `u`, `r` isn't in the hint line, which is full at 80 columns.
- Golden screens for the prompt and the result; an E2E story: roll, fix a typo in place, repeat with enter, `:roll`, then check that undo skips the rolls and the log has none.

### Built so far (milestone 14b)

- `dice.Result.Breakdown`: `[5 3] +2 [4]`, `-[3]` for a subtracted dice term, a whole number with its sign except a positive first one.
- The model keeps the last roll and fits it to the width when drawing, so a resize redraws it: the whole line if it fits, else the breakdown cut with `…`, else `EXPR = TOTAL`, else the expression cut and ` = TOTAL` kept.
- Tests at every cut point; golden screens for `2d6+2+1d4` and for `20d6+3` at 80 and 43 columns; the E2E story checks that the dice add up to the total.

### Build order

| Milestone | Covers | Notes |
|---|---|---|
| 14a. ✅ Dice roller | DR1, DR2, DR3 | `internal/dice` with `Parse`, `Roll`, `String` and table-driven tests (every refusal, `d` without a count, signs, limits, seeded rolls); `r` prompt, empty-Enter repeat, `:roll`, help overlay and README; golden screen and an E2E story (roll, a refused expression fixed in place, repeat). Status line shows `EXPR = TOTAL`. |
| 14b. ✅ Breakdown | DR4 | `Result.Breakdown`, the `· [5 3] +2 [4]` suffix and its truncation at 80 columns and below; golden screens for a long roll (`20d6`) and a narrow terminal. |

Later, not designed: dice in the `d`/`h` prompts with resistance, vulnerability and immunity grammar (DR5).

## Dice in damage and healing

Built as milestones 15a–15c, for [Dice in damage and healing](REQUIREMENTS.md#dice-in-damage-and-healing) (DD1–DD6). The decisions are D49–D54.

### How it works

`internal/dice` moves from a flat list of terms to a small tree, still parsed by hand:

```go
// amount := part (('+' | '-') part)*           parts are split by names
// part   := sum [NAME mods]
// sum    := product (('+' | '-') product)*
// product:= atom mods
// atom   := NdS | N | '(' sum ')'
// mods   := (('*' | '/') N)*
type Node interface{ ... }   // Dice, Number, Group, Scaled, Sum
type Part struct {
    Name string  // "" when unnamed
    Expr Node
    Mods []Mod   // after the name
}
type Expr struct{ Parts []Part }

func (e Expr) Roll(r *rand.Rand) Result        // faces in roll order, as now
func (r Result) Amount(m []TargetMod) (int, []int, error) // total and per-part, clamped (D52); error for an unknown name
```

- **Limits.** As D46, plus brackets nested at most 4 deep, `*N` and `/N` with N from 0 to 100 (`/0` refused), and 8 named parts.
- **Names.** A word of letters after a term, bracket or the previous name ends a part. `d` then a digit is a die; any other word starting with `d` (`dark`) is a name. Names compare ignoring case; the same name twice is refused.
- **Clamping.** `Result.Amount` clamps every group and part at 0 (D52); `Result.Total` stays plain arithmetic for `r`.
- **Breakdown.** The expression with each dice term replaced by its faces, keeping brackets, modifiers and names: `[5 3] +[3]/2`, `([4] +3) fire/2 +[5] poison*2`. With names, the part totals come before the faces: `= 13 · fire 3, poison 10 · …`.
- **Prompts.** `promptHP` parses the text as an amount unless it starts with `=` (set) or `+` on `t` (add). It rolls, then applies the clamped amount through one `session.Apply`. Each prompt kind keeps a `↑` history of amounts typed, in memory, separate from `lastRoll` (D54).
- **Commands.** `:dmg`, `:heal`, `:temp` and `:nl` take everything after the targets as the amount. In 15c a target may end in `/N`, `*N` or `[...]`; the bracket is read before name matching (D27), so `goblin 2[fire*0]` still finds Goblin 2. The roll happens once in the TUI and each target's amount is worked out from it before anything changes, so a bad name refuses the whole command (D28).
- **Undo summary.** Already phrased per event; a multi-target amount reads "Goblin 1 took 29 damage (and 3 more)".

### Build order

| Milestone | Covers | Notes |
|---|---|---|
| 15a. ✅ Grammar | DD1, DD2 | The tree parser, `*`, `/`, brackets, names, the new breakdown, `Amount` with clamping. `r` and `:roll` show it. Tests: precedence (`2d6+1d4/2`, `(2d6+3)/2`, `2d6+3/2`), rounding, names, every refusal, the D48 output unchanged for plain sums. |
| 15b. ✅ Dice in amounts | DD3, DD5, DD6 | `d`/`h`/`t`/`D` and `:dmg`/`:heal`/`:temp`/`:nl`; the same amount for every target; the status line; `↑` history. E2E: a hit by key, an area by command, undo and redo keep the roll. |
| 15c. ✅ Per-target modifiers | DD4 | Brackets on targets, per-part rounding, per-target splits on the status line. E2E: a two-type area with a save, an immunity and a vulnerability. |

Later: the target picker with saved / resistant / vulnerable / immune keys.

## Carry over PCs between fights

Built as milestone 16, for [Carry over PCs between fights](REQUIREMENTS.md#carry-over-pcs-between-fights) (CP1–CP4). The decisions are D55–D58.

### How it works

- **Domain (`internal/combat`).** Add `func (e *Encounter) NextEncounter(keepPCs bool) *Encounter` (pure, no I/O). It returns a new `Setup` encounter using `e.clock` with the same `Ruleset`. When `keepPCs` is true, it copies every `Combatant` with `Kind == PC` in ascending `AddedSeq` order, assigning fresh IDs and `AddedSeq`, setting `Initiative` to `0`, keeping `Name`, `Kind`, `HP`, `MaxHP`, `TempHP`, `Nonlethal`, `Note`, and copying each `Condition` with `Remaining == nil` (with a fresh ID and `SourceID: 0`). Also add `func (e *Encounter) HasPCs() bool` for the UI prompt.
- **Event.** `CombatEnded` gains a `KeepPCs bool` field (or `EndWith(keepPCs bool)` alongside `End()`, which defaults to `KeepPCs: false` so existing direct callers stay unchanged). The combat log ignores `KeepPCs` — ending combat still logs `Combat ended after N rounds`.
- **Session (`internal/session`).** When `Apply` sees `CombatEnded`:
  1. Save and archive the ended encounter as before (D13).
  2. Build `next := s.enc.NextEncounter(keepPCs)` and set `s.enc = next`.
  3. If `len(next.Combatants) > 0` and archiving succeeded, call `store.Save(s.cfg.StatePath, s.enc)` immediately so quitting right away keeps the carried-over party (D58). If that save fails, report it in `Outcome.SaveErr` so the sticky red banner appears.
  4. Undo/redo stacks remain cleared at End (D43).
- **Command bar (`internal/command`).** `:endcombat` accepts an optional `clear` argument (case-insensitive; any other argument is refused). `Command` carries `Clear bool` (false by default, so `:endcombat` keeps PCs and `:endcombat clear` starts empty, D57).
- **TUI (`internal/tui`).**
  - `E`: when `enc.HasPCs()` is true, opens a `choicePrompt` with `[k] keep PCs` and `[c] clear all` (plus `esc` cancels). When no PCs are present, keeps the existing `[y]/[n]` confirmation.
  - `:endcombat` / `:endcombat clear`: calls `m.endCombat(!cmd.Clear)`.
  - Status line after ending with carried-over PCs: `Combat ended · N PCs carried over · archived as <file>` (or `1 PC carried over`). Selection lands on the first carried-over PC (row 0) when any remain.
  - Help overlay and README updated for `:endcombat [clear]` and `E`.

### Build order

| Milestone | Covers | Notes |
|---|---|---|
| 16. ✅ Carry over PCs | CP1–CP4 | `Encounter.NextEncounter`, `EndWith` / `CombatEnded.KeepPCs`, `session.Apply` immediate save after archive, `:endcombat [clear]`, `E` choice prompt, help/README, unit tests across `combat`/`session`/`command`/`tui`, and E2E story (end combat keeping PCs, verify state persists across restart, and `:endcombat clear`). |

## Quick initiative pass

Built as milestone 17, for [Quick initiative pass](REQUIREMENTS.md#quick-initiative-pass) (QI1–QI4). The decisions are D59–D61.

### How it works

- **Domain (`internal/combat`).** Add `func (e *Encounter) SetInitiativeDirect(id RowID, v Initiative) ([]Event, error)` for combatants: if `v == c.Initiative`, returns `nil, nil` (no-op); otherwise updates `c.Initiative` and emits `InitiativeChanged` without triggering Delay turn-passing or `FixedAnchor` move-effects errors (D61).
- **Session (`internal/session`).** Add `func (s *Session) ApplyMerged(op Op) (Outcome, error)` (or a `merge bool` helper shared with `Apply`). It runs `op`, saves, logs, and if `s.undo` is non-empty, updates the top step's `after` snapshot and appends `events`/`logged` instead of pushing a new step; if `s.undo` is empty it pushes a step normally. This keeps every Enter autosaved while collapsing the entire pass into one undoable step (D59).
- **Command bar (`internal/command`).** Add command kind `InitAll` and verb `:initall` (no arguments), wired in `internal/tui/commandbar.go` to open the same initiative-pass overlay as `I`.
- **TUI (`internal/tui`).**
  - Hotkey `I` (and `:initall`) collects all combatant `RowID`s from `enc.Order()` in display order. If none exist, warns `"No combatants to set initiative for"`.
  - Uses a small recursive `inputPrompt` step builder tracking `ids`, `idx`, and `changed` (count of rows actually updated). Before showing step `idx`, selects `ids[idx]` and calls `syncSelection()` so the row is highlighted and scrolled into view.
  - Label: `Initiative (1/4) Thorin (now 0):`; hint: `enter alone keeps 0 · decimals break ties`.
  - Empty Enter or entering the same value advances to `idx+1` with no session call.
  - A new valid initiative calls `m.runMerged(op, changed > 0)` (first change pushes a new undo step, subsequent changes merge into it), increments `changed`, and advances to `idx+1`.
  - Finishing or pressing `esc` closes the overlay, leaves the table sorted, and reports `"Updated N initiatives"` (when `changed > 0`) on the status line.

### Build order

| Milestone | Covers | Notes |
|---|---|---|
| 17. ✅ Quick initiative pass | QI1–QI4 | `SetInitiativeDirect`, `Session.ApplyMerged`, `:initall` verb/kind, `I` pass overlay, help/README, unit tests across `combat`/`session`/`command`/`tui`, and E2E story (carry over PCs → `I` pass with skip and edit → live sort → single `u` undo reverts the whole pass). |

## Fuzzy jump

Built as milestone 18, for [Fuzzy jump](REQUIREMENTS.md#fuzzy-jump) (FJ1–FJ3). The decisions are D62–D63.

### How it works

- **Purely in `internal/tui` (`jump.go`).** Implements `overlay` (`jumpPrompt`) using `lineEdit`, keeping the 2-line bottom layout (D24).
- **Matcher (`matchRows(rows, query)`).** Lowercases `query` (ignoring spaces) and ranks rows into 3 buckets, keeping table order inside each bucket:
  1. Prefix match against the row's lowercased name (or space-stripped name).
  2. Substring match against the row's lowercased name (or space-stripped name).
  3. Subsequence match (every rune of `query` appears in order in the lowercased name).
  Empty query yields no matches and keeps the original selection.
- **Keys.** Typing edits the query, recomputes matches, resets match index to 0, and sets `m.selected = matches[0]` + `m.syncSelection()`. `tab`/`down`/`ctrl+n` and `shift+tab`/`up`/`ctrl+p` cycle `idx` modulo `len(matches)` and jump live. `enter` closes keeping `m.selected`. `esc`/`ctrl+c` restores the saved `origSelected` and `origOffset` and closes.
- **Help & README.** Hotkey `/` added to `keyHelp` and README.

### Build order

| Milestone | Covers | Notes |
|---|---|---|
| 18. ✅ Fuzzy jump | FJ1–FJ3 | `internal/tui/jump.go` (`jumpPrompt`, `matchRows`), `/` hotkey in `model.go`, help/README, unit tests (`jump_test.go`), golden help update, and E2E story (jump to a goblin, cycle matches, cancel restores selection, jump to an effect row). |

## Rename

Built as milestone 19, for [Rename](REQUIREMENTS.md#rename) (RN1–RN3). The decisions are D64–D65.

### How it works

- **Domain (`internal/combat`).**
  - Event: `RowRenamed{EventMeta, ID RowID, From, To string}`.
  - Method: `func (e *Encounter) Rename(id RowID, name string) ([]Event, error)` in `combatants.go`. Validates `checkEditable()`, finds row via `e.row(id)`, trims `name` (refusing empty with `ErrInvalid`), returns `nil, nil` when `name == old`, updates `c.Name` or `fx.Name`, and emits `RowRenamed`.
- **Journal (`internal/journal`).** `logText` formats `RowRenamed` as `"<From> renamed to <To>"` (so Active renames are logged and `Summary` automatically reuses the same wording).
- **Undo (`internal/tui/undo.go`).** `eventRowID` returns `e.ID` for `RowRenamed`.
- **Command bar (`internal/command`).** Verb `:rename TARGET NEWNAME` uses `splitTarget(enc, words, anyRow, 1)` (requiring 1 target and at least 1 word for the new name), returning `Command{Focus: id, Op: ...}`.
- **TUI (`internal/tui`).** Hotkey `R` opens `promptRename()`, empty since D89 (⏎ alone keeps the name). Help overlay (`keyHelp`), `command.Specs`, and README updated.

### Build order

| Milestone | Covers | Notes |
|---|---|---|
| 19. ✅ Rename | RN1–RN3 | `Encounter.Rename`, `RowRenamed`, journal logging & summary, `undo.go` focus, `:rename`, `R` prompt, help/README, unit tests across `combat`/`journal`/`command`/`tui`, and E2E story (rename combatant and effect mid-fight, check linked condition updates, log line, undo/redo). |

## Counters and resources

Built as milestone 20, for [Counters and resources](REQUIREMENTS.md#counters-and-resources) (RP1–RP4). The decisions are D66–D68.

### How it works

- **Domain (`internal/combat`).**
  - `Resource{Name string, Current int, Max *int, ResetOnTurn bool}` stored on `Combatant.Resources []*Resource` (`json:"resources,omitempty"` — backward-compatible with schema v2).
  - Events: `ResourceChanged{EventMeta, ID, Target, Name, Current, Max *int, ResetOnTurn bool}` and `ResourceRemoved{EventMeta, ID, Target, Name}`.
  - Methods in `internal/combat/resources.go`:
    - `SetResource(id, name, cur, maxVal, resetOnTurn)`: creates or updates (case-insensitive by name); if `maxVal == nil` and `resetOnTurn` is true, refuses with `ErrInvalid`; clamps `cur` to `[0, *maxVal]` (or `≥ 0` when unbounded).
    - `SetResourceCurrent(id, name, cur)`: if an existing resource matches, keeps its `Max`/`ResetOnTurn` and clamps `cur`; otherwise creates an unbounded resource at `cur`.
    - `AdjustResource(id, name, delta)`: finds existing resource, adds `delta` clamped to `[0, *Max]` (or `≥ 0`), no-op if unchanged.
    - `RemoveResource(id, name)`: removes matching resource or returns `ErrNotFound`.
  - `tick` in `turns.go`: resets `res.ResetOnTurn && res.Max != nil` counters on the turn-starting combatant back to `*res.Max`, saving `ResetResource{OwnerID, Name, Prev}` in `TurnRecord.ResetResources` so `Previous()` restores them (D67).
  - `NextEncounter(true)` in `encounter.go`: copies each PC's `Resources`, resetting `ResetOnTurn` ones to `*Max` and preserving current values on the rest (D68).
- **Journal & Undo.** `ResourceChanged` and `ResourceRemoved` are skipped by `logText` (not logged) and formatted in `journal.Summary` (`"Strahd LA 2/3"`, `"Thorin Arrows 14"`, `"LA removed from Strahd"`). `tui/undo.go`'s `eventRow` returns `e.ID`.
- **Shared spec parser (`internal/command`).** Parse resource actions (`NAME CUR/MAX [reset|r]`, `NAME /MAX [reset|r]`, `NAME N`, `NAME +N|-N`, `NAME rm`) in one helper used by both `:res TARGET …` and the TUI `P` prompt.
- **TUI (`internal/tui`).**
  - `conditionsText` in `table.go` appends `[Name Cur/Max↻]`, `[Name Cur/Max]`, or `[Name Cur]` after linked effects (D66).
  - Hotkey `P` opens `promptResource()` on the selected combatant with tab completion of existing resource names.
  - Help overlay, `command.Specs`, and README updated.

### Build order

| Milestone | Covers | Notes |
|---|---|---|
| 20. ✅ Counters and resources | RP1–RP4 | `Resource` model, `resources.go` ops, `tick`/`Previous` turn-reset & rewind, PC carry-over, `journal.Summary`, `undo.go`, `:res`, `P` prompt, `table.go` inline display, help/README, unit tests across `combat`/`journal`/`command`/`tui`, and E2E story (bounded turn-reset LA, unbounded arrows, spend, turn-start reset, `p` rewind, carry-over on End). |

## Round countdowns

Built as milestone 21, for [Round countdowns](REQUIREMENTS.md#round-countdowns) (RC1–RC4). The decisions are D69–D71.

### How it works

- **Domain (`internal/combat`).**
  - `Timer{ID RowID, Name string, Remaining int}` stored on `Encounter.Timers []*Timer` (`json:"timers,omitempty"` — backward-compatible with schema v2).
  - Events: `TimerAdded{EventMeta, ID, Name, Remaining}`, `TimerRemoved{EventMeta, ID, Name}`, `TimerExpired{EventMeta, ID, Name}`.
  - Methods in `internal/combat/timers.go`:
    - `AddTimer(name string, rounds int)`: validates editable, non-empty name, `rounds >= 1`.
    - `AddTimerAtRound(name string, round int)`: in Setup (`Round == 0`), requires `round >= 2` and sets `Remaining = round - 1`; in Active, requires `round > Round` and sets `Remaining = round - Round`.
    - `RemoveTimer(id RowID)`: removes timer by ID and emits `TimerRemoved`.
  - Ticking in `turns.go`:
    - In `advance`, right after `e.Round++` and `RoundStarted`, decrements every timer in `e.Timers`. Timers at `<= 1` are saved into `rec.ExpiredTimers` (`ExpiredTimer{Index, Timer}`), dropped, and emit `TimerExpired`; others decrement and record their ID in `rec.TickedTimers`.
    - `Previous` increments `rec.TickedTimers` and re-inserts `rec.ExpiredTimers` at their original indices.
- **Journal (`internal/journal`).** `logText` formats `TimerAdded` (`"Timer set: <Name> (<N> rounds)"`), `TimerRemoved` (`"Timer cancelled: <Name>"`), and `TimerExpired` (`"⏱ <Name>"`). `Summary` reuses `logText`.
- **Shared parser (`internal/command`).** `ParseTimerOp(enc, words)` handles `N TEXT`, `rN TEXT` / `@N TEXT`, and `rm NAME` (exact or unique prefix match on `enc.Timers`), shared by `:timer` and the TUI `A` prompt.
- **TUI (`internal/tui`).**
  - `bannerLines()` includes `+1` when `len(enc.Timers) > 0`; `render()` draws a styled timer banner (` ⏱ Name (2 rds) · Other (1 rd)`) right below the title (and below any error banner).
  - `turnOp` (and `:next`) checks `out.Events` for `TimerExpired` and displays `⏱ <Name>` on the status line (D71).
  - Hotkey `A` opens `promptTimer()` with tab completion of active timer names after `rm `.
  - Help overlay, `command.Specs`, and README updated.

### Build order

| Milestone | Covers | Notes |
|---|---|---|
| 21. ✅ Round countdowns | RC1–RC4 | `Timer` model, `timers.go` ops, round-start tick & `Previous` rewind, journal logging & summary, `:timer` + `ParseTimerOp`, `A` prompt, timer banner & expiry alert, help/README, unit tests across `combat`/`journal`/`command`/`tui`, and E2E story (add relative & at-round timers, see banner, advance rounds until expiry alert + log line, rewind `p` restores timer, cancel with `rm`). |

## End-of-turn durations

Built as milestone 22, for [End-of-turn durations](REQUIREMENTS.md#end-of-turn-durations) (ET1–ET4). The decisions are D72–D74.

### How it works

- **Domain (`internal/combat`).**
  - Add `EndOfTurn bool `json:"endOfTurn,omitempty"`` to `Condition`, `Effect`, `EffectSpec`, `ConditionApplied`, and `EffectStarted` (backward-compatible with schema v2).
  - Add `ParseDuration(s string) (rounds int, endOfTurn bool, err error)` accepting `N` or `Ne`/`NE` (`N >= 1`).
  - Add `AddConditionSpec` (or `AddConditionEnd` / `ConditionSpec`) alongside existing `AddCondition` and `AddConditionFrom` (keeping existing callers unchanged). `AddEffect` reads `spec.EndOfTurn` (only when `spec.Rounds != nil`).
  - In `turns.go`:
    - Factor `tickAnchored(id RowID, endOfTurn bool, rec *TurnRecord) []Event`: `tick` calls `tickAnchored(id, false, rec)` (plus resource resets), and `tickEnd` calls `tickAnchored(id, true, rec)`.
    - In `Next()`: before calling `advance`, run `tickEnd(e.Current, &rec)`. If `e.Current` itself expired (an unsourced end-of-turn effect), compute the next surviving row in `order` after `idx` (mirroring `passTurn`'s index adjustment) so `advance` lands on the exact next row or wraps cleanly into the next round.
    - `Previous()` needs no new fields (D74): `rec.Ticked`, `rec.ExpiredConditions`, and `rec.ExpiredEffects` already restore `EndOfTurn` items faithfully.
- **Journal (`internal/journal`).** `logText` appends `, end of turn` inside the duration parens for `ConditionApplied` and `EffectStarted` when `e.EndOfTurn` is true.
- **Command bar (`internal/command`).** `parseCond` and `parseFX` use `combat.ParseDuration` (handling `1e`, `2e`, and plain integers), passing `endOfTurn` to `AddConditionEnd` and `EffectSpec.EndOfTurn`.
- **TUI (`internal/tui`).**
  - `table.go`: `conditionsText` formats `1e` / `1e by Mira`; `effectSummary` formats `1e rd` / `2e rds` when `fx.EndOfTurn` is true.
  - `edit.go` (`promptAddCondition`) and `fx.go` (`promptNewEffect`): use `combat.ParseDuration` on the duration prompt, updating the hint to mention `e.g. 2 or 1e for end of turn`.
  - Help (`command.Specs`) and README updated.

### Build order

| Milestone | Covers | Notes |
|---|---|---|
| 22. ✅ End-of-turn durations | ET1–ET4 | `EndOfTurn` on `Condition`/`Effect`/`EffectSpec`/events, `ParseDuration`, `tickEnd` in `Next` (including unsourced effect self-expiry & Delay non-ticking), `Previous` rewind, journal wording, `:cond`/`:fx`, `c`/`e` prompts, `table.go` rendering, README, unit tests across `combat`/`journal`/`command`/`tui`, and E2E story (end-of-turn condition & effect, expiry on leaving turn, log stamp, `p` rewind). |

## Turn-order integrity

Built as milestone 23, from the 2026-11-28 bug sweep. The decisions are D75–D79, settled 2026-11-28; the requirements are [Tied effects](REQUIREMENTS.md#tied-effects) (TE1–TE4).

Six confirmed bugs share one root cause: whether a row has already had its countdown this round is inferred from where it sits in the order, and Delay, `MoveEffects`, removing a source, or moving the turn holder earlier all change where rows sit. Each needs a repro test turned into a regression test before its fix.

| # | Ruleset | What goes wrong | Where |
|---|---|---|---|
| T1 | 3.5e | Delay with `LeaveEffects` (or removing the source with `KeepEffects`) breaks the effect's pin to its source (`src.Initiative == fx.Initiative`). The effect re-sorts after everyone tied at that count, gets a second turn this round, and ticks twice. | `orderKey` (encounter.go), `Remove` (combatants.go) |
| T2 | 3.5e | `MoveEffects` while the pinned *effect* holds the turn moves the current row later without the Delay handling, so every row in between is skipped. | `SetInitiative` (combatants.go): the Delay check only runs when `id == e.Current` |
| T3 | 3.5e | `MoveEffects` Delay of a pinned end-of-turn effect that already ran: `Delayed` skips only the start-of-turn tick, so `tickEnd` runs a second time when its shifted row ends. | `SetInitiative`, `tickEnd` (turns.go) |
| T4 | 5e | Removing a source on its own turn with `KeepEffects`: the effect already ticked at the source's turn start, becomes unsourced, and ticks again on its own row the same round. | `Remove`, `passTurn` |
| T5 | both | Moving the turn holder earlier keeps the turn (RS10), but the next `n` goes to the row after the new slot, which has already acted, and ticks its durations and resources again. | `SetInitiative` |
| T6 | both | `p` after a Delay restores the turn but not the delayer's initiative, so the delayer stays at its later count and the next `n` wraps the round, skipping everyone between (the G10 problem again). | `Previous` (turns.go) |

### How it would work

- **D75. Track "ticked this round" explicitly, and drop `Delayed`.** Each `Combatant` and `Effect` gets `TickedRound int` (and `EndTickedRound int` for end-of-turn items), set by `tick` and `tickEnd` and saved in `TurnRecord` for rewind. A tick is skipped when it already happened this round. This replaces `Encounter.Delayed` (D36) outright with a rule that holds however the row got where it is, so T1, T3, T4 and T5 can't double-tick. Conditions anchored to a removed source get the source's value, which also settles the re-anchoring gap in ET2.
- **D76. Give a pinned effect a stable slot.** `Effect.Slot` holds the source's `AddedSeq` when the effect is pinned (3.5e, FixedAnchor), and `orderKey` uses it even after the source moves or leaves. That fixes T1's order change on its own, not just the double tick. The slot holds until the effect ends; an effect that shouldn't outlive its source is tied to it instead (D79), so the slot never keeps a spell alive by accident.
- **D77. Run the Delay check whenever the current row moves.** In `SetInitiative`, use "the current row's position changed past the row after it", not "the edited row is the current row", and work out the next unmoved row from the current row's *old* index (T2). Moving earlier (T5) records the old next row in `TurnRecord`, and the next `Next` resumes from it.
- **D78. Rewinding a Delay undoes the Delay.** The Delay's `TurnRecord` stores each moved row's `From` initiative, and `Previous` puts them back (T6). That's what a DM means by `p` straight after stepping aside. `u` already covers it, but `p` shouldn't leave the order broken.
- **D79. Tied effects.** `Effect.Tie` is `""` (lasts, today's behaviour), `"source"` or `"conc"`. It's typed as a trailing word on the duration (`10 conc`, `10 src`, also `:fx Spirit Guardians 10 conc from mira on g1,g3`) and needs a source.
  - **What breaks a tie.** For `source` and `conc`: the source is removed. For `conc` also: the source's health state becomes Down or Dead; the source gains a condition in the ruleset's new `breaksConcentration` list (5e: Incapacitated, Paralyzed, Petrified, Stunned, Unconscious; 3.5e: Dazed, Helpless, Paralyzed, Petrified, Stunned, Unconscious); or the source starts another `conc` effect (the older one is asked about).
  - **Domain.** The op that breaks a tie returns its events as now. `combat.BrokenTies(enc, events)` reads them, and `session` puts the result in `Outcome.TieBroken []RowID`. Nothing is ended. Removing the source keeps today's keep-or-end `NeedsDecisionError`, with End as the default for tied effects.
  - **TUI.** After any `Apply` whose `Outcome` has `TieBroken`, the status line asks `Mira is down · end Spirit Guardians? [y/n]`, one effect at a time. `y` applies `EndEffect` with reason `concentration broken` (or `source gone`) as its own undo step; `n` or `esc` keeps it and says so. The command bar shows the same question after the command runs.
  - **Display.** The source's Conditions column shows `Conc: Spirit Guardians`, derived from the effect like linked conditions, so ending the effect clears it.
  - **Kept tied effects** count down in their slot (D76) like any other.

### As built

- `Combatant.StartedRound` / `Effect.StartedRound` mark the round a row's turn last started; `advance` starts the first later row that hasn't started this round, and wraps when none is left. Conditions, effects and turn-reset resources carry `TickedRound` / `ResetRound`, so each counts down (or resets) at most once a round. `TurnRecord` gains `Started`, `TickedPrev` and `Moved` for rewind.
- A Delay (`delayIfPassed`) sets a moved row that already started back so it acts again, records each moved row's old initiative, and `Previous` puts those back with `InitiativeChanged` events in the log.
- Schema v3. `store.Load` calls `Encounter.Upgrade` on a v2 file: rows up to the turn holder are marked as started, with their countdowns marked as counted; v2's `delayed` rows are marked as owed their turn; turn history is dropped, so `p` can't step back past the upgrade.
- Tied effects: `Effect.Tie`, `Ruleset.BreaksConcentration`, `combat.BrokenTies` → `session.Outcome.TieBroken` → `askEndTied` in the TUI. A change made from a hotkey, a prompt or the command bar asks the same way.

### Build order

| Milestone | Covers | Notes |
|---|---|---|
| 23a. ✅ Ticked-this-round | D75, T3, T4, T5 | Schema v3, which still loads v2 files with zeros meaning "not yet". Remove `Delayed` only once every Delay test passes on the new field. |
| 23b. ✅ Stable effect slot | D76, T1 | Includes an E2E 3.5e story: Delay with a tie, effect stays put. |
| 23c. ✅ Delay edges | D77, D78, T2, T6 | Rewind tests for every row in the T table. |
| 23d. ✅ Tied effects | D79, TE1–TE4 | `Tie` field, `breaksConcentration` in ruleset files, `Outcome.TieBroken`, `y/n` question, `Conc:` display, E2E 5e story: Mira drops, `y` ends Spirit Guardians. |

### Other gaps from the sweep (not yet planned)

- **Line editing by grapheme.** The prompt editor moves and deletes by rune, so a decomposed accent (`Zoé` as `e` + U+0301, common in names pasted on macOS) splits from its letter. Step by grapheme cluster (`rivo/uniseg`, already in the module graph through `x/ansi`) or normalise to NFC on input. Fuzzy jump should also fold accents (`zoe` finds `Zoë`).
- **No lock on the state file.** Two `dmct` processes on one `--state` share the fixed `<path>.tmp` name and can interleave writes. Take an advisory `flock` at Open and use `os.CreateTemp` in the same directory.
- **The default log path is relative to the working directory**, and is stored relative, so resuming from another folder writes the log elsewhere. Resolve it against the state file's directory and store it absolute.
- **Startup doesn't check that the state folder is writable.** A mistyped `--state` folder only shows up as a red banner on the first change.
- **Grammar words in names.** `by`, `from`, `on`, `at`, `--`, `xN` and trailing numbers in names can collide with command syntax. `:fx` now retries the keyword split and exact comma names resolve, but a quoting form (`"Protection from Energy"`) would cover all of them.
- **Command history drops the draft.** `↑` then `↓` back to the end clears what was being typed; shells keep it.
- **Errors only half reported.** `Session.Close` ignores the log's close error, and a short write in `journal.Writer.flush` could leave a partial line while the writer thinks nothing changed.
- **`E` on an empty Setup** archives an empty fight.

## Table-side features

Seven small features from the 2026-11-28 brainstorm, each a milestone of its own and each kept inside R8: the tracker reminds and rolls when asked, the DM rules. The requirements are in [REQUIREMENTS.md](REQUIREMENTS.md#table-side-features). Built as milestones 24–30.

### Rolled initiative

Milestone 24, for RI1–RI3. Decisions D80–D81.

- **Parsing (`internal/command`).** The INIT field of `:add`, the `a` prompt, `:init`, and the quick initiative pass (`i`) accepts a dice expression when it contains `d` (`d20+2`, `1d20-1`), parsed by `dice.Parse`. A trailing `each` after it rolls per member of an `xN` group. The roll happens in the parser, with a `*rand.Rand` passed in (the TUI's `rng`, seeded in tests), so the op carries plain `Initiative` values.
- **Groups.** One shared roll gives every member the same count with D8's decimal fill. `each` gives each member its own roll, and ties among them use the usual `AddedSeq` order.
- **Domain.** No change: `AddGroup` gains an optional `[]Initiative` for per-member values.
- **TUI.** The status line shows `Goblin ×4 rolled 14 (d20+2: 12)` or `Goblin 1 14 · Goblin 2 9 · Goblin 3 21 · Goblin 4 9`. Hints mention `d20+2`.
- **Undo, log.** One `Apply`, one undo step; redo replays the same numbers. The log line is today's add line with the initiative.

### After-turn cues

Milestone 25, for CU1–CU4. Decisions D82–D83.

- **Domain.** `Cue{ID RowID, Name string, After string}` on `Encounter.Cues` (`omitempty`, no schema bump). `After` is `each` (every turn), `pcs`, `npcs`, or a combatant's ID as text (`id:7`, after that creature's turn). Events `CueAdded`, `CueRemoved`. `combat.CuesFor(enc, events)` finds the cues matching the turn `Next` just left, and `session` returns them in `Outcome.Cues []RowID`; cues change nothing.
- **Commands.** `:cue after pcs Legendary action (Dragon)`, `:cue after each Lair check`, `:cue after thorin Bless reminder`, `:cue rm NAME`. Hotkey: `A`'s prompt also takes `after …`, so timers and cues share one key.
- **TUI.** Cues show in the timer banner as `⟳ Legendary action`. When `n` leaves a matching turn the status line shows `⟳ Legendary action (Dragon)`, ahead of other turn messages; `⏱` alerts still win.
- **Removal.** A cue tied to a creature goes when that creature is removed (a `CueRemoved` in the same `Apply`). Cues don't carry over to the next fight.

### Damage reminders

Milestone 26, for RM1–RM3. Decision D84.

- **Ruleset files.** A new optional array: `"reminders": [{"condition": "Concentrating", "text": "{name}: concentration save DC {max(10, half)}"}]`. 3.5e ships `"{name}: Concentration check DC {10 + dmg}"`. Templates are checked at load (D38 refuses a bad file): only `{name}`, `{dmg}`, `{half}` (rounded down), whole numbers, `+`, `-`, and `max`/`min` of two terms.
- **Matching.** Case-insensitive on the condition name, own or effect-linked, and `Conc:` from D79 counts as `Concentrating`. Fires on damage that reaches HP or temp HP (not 0 after resistances, not healing, not nonlethal-only in 3.5e).
- **Domain.** `combat.Reminders(enc, events)` returns the filled texts; called by `session` after `Apply`, not stored.
- **TUI.** The status line shows the texts joined by ` · `, after the damage message. Multi-target damage lists each target that matched. The log doesn't record reminders.

### Random pick

Milestone 27, for PK1–PK2. Decision D85.

- **Command.** `:pick [WHO] [N]`. WHO is `pcs`, `npcs`, `all` (the default), a target list (`g1,g2,thorin`), or once the backlog's selectors exist, `@spirit`. N defaults to 1. Effect rows and dead combatants are never picked; down ones are, since a confused monster might swing at anyone.
- **TUI.** Handled in the TUI like `:roll`, with the same `rng`. The status line shows `🎲 Picked Thorin, Goblin 3 (of 6)` and the selection moves to the first pick. N larger than the pool picks everyone, in random order.

### Readied actions

Milestone 28, for RA1–RA3. Decision D86.

- **Domain.** `Condition.TriggerID RowID` (`omitempty`). `Ready(id, trigger RowID, note string)` adds `Readied` with duration 1 anchored to the readier (it ends when the readier's next turn starts) and `TriggerID` set. When the trigger's turn starts, `CuesFor` also returns the condition's ID in `Outcome.Cues`. Removing the trigger clears `TriggerID` (the condition stays).
- **Commands.** `:ready thorin when goblin 2 -- axe when it moves`, `:ready thorin -- spell when anyone comes close` (no trigger, just the condition), `:ready used thorin` removes it and logs `Readied action used: Thorin`. In 3.5e `used` asks `move Thorin to just before Goblin 2? [y/n]`, which is the 3.5 rule for a readied action; `y` is an `:init` edit.
- **TUI.** The condition shows as `Readied → Goblin 2`. At the start of Goblin 2's turn: `⚑ Thorin readied: axe when it moves`.

### Morale cue

Milestone 29, for MO1–MO2. Decision D87.

- **Groups.** Rows whose names differ only in a trailing number (`Goblin 1`…`Goblin 4`), counted from every combatant added this fight, removed ones included (`Encounter.Groups map[string]int`, the base name to how many were ever added, kept on add).
- **Domain.** After damage, a condition change or removal, `combat.Morale(enc)` finds groups of 2 or more where down, dead and removed members reach at least half, and not yet in `Encounter.MoraleNoted []string`. It appends the name and emits `MoraleNoted{Group, Down, Total}`, so undo puts it back.
- **TUI and log.** Status line and log: `⚑ Goblins: 2 of 4 down`. `:morale off` sets `Encounter.MoraleOff`; `:morale on` clears it.

### Bookmarks

Milestone 30, for BM1–BM3. Decision D88.

- **Session.** `step` gains `Mark string`. `:mark TEXT` pushes a step with no change and that label, an exception to D40's "no events, no entry". `:back [TEXT]` undoes every step down to the latest bookmark (or the latest one matching TEXT by prefix), as one batch; the bookmark itself stays so `:back` again goes to the one before. `U` redoes one step at a time as now. A bookmark dropped off the 100-step cap is gone, and `:back` says so.
- **Log.** `:mark` writes `### 🔖 Ambush sprung` under the round heading; `:back` writes `↶ Back to 🔖 Ambush sprung (7 changes)`.
- **TUI.** `:marks` lists them on the status line, newest first. No hotkey: it's rare enough for the command bar.

### Build order

| Milestone | Covers | Notes |
|---|---|---|
| 24. ✅ Rolled initiative | RI1–RI3, D80–D81 | Parser + `AddGroup` per-member values, seeded-rng tests, E2E: `:add Goblin x4 d20+2 each 7`. |
| 25. ✅ After-turn cues | CU1–CU4, D82–D83 | `Cue` model, `Outcome.Cues`, banner, `A` prompt, removal with creature. |
| 26. ✅ Damage reminders | RM1–RM3, D84 | Ruleset field + template checker, built-ins, status line. After 23d so `Conc:` counts. |
| 27. ✅ Random pick | PK1–PK2, D85 | TUI-only command. |
| 28. ✅ Readied actions | RA1–RA3, D86 | Uses 25's `Outcome.Cues`. |
| 29. ✅ Morale cue | MO1–MO2, D87 | `Groups`, `MoraleNoted`, `:morale`. |
| 30. ✅ Bookmarks | BM1–BM3, D88 | Session-only; journal heading. |

## Open questions

The end-combat, duration, and condition-list questions were settled as D13, D12, and D14. Open for the ruleset work:

1. ~~**Fixed-count ticking (RS7).**~~ Settled as D32.
2. ~~**Correcting an initiative versus Delay/Ready.**~~ Settled as D33.
3. ~~**State-file format.**~~ Settled as D35: only the name.
4. ~~**HP floor in 3.5.**~~ Settled: HP stops at -10, since anything lower is equally dead.
5. ~~**Delay mechanism (RS10).**~~ Settled as D36.

For undo and redo, all settled 2026-11-18: no undo history across a restart and no undo past End (D43); undo and redo are marked in the log (D42); the history keeps 100 steps (D40).

For the dice roller, settled 2026-11-19: rolls are not logged (D45); the breakdown is in set order (D48); rolling in the damage prompt waits for resistance grammar (DR5).

For dice in damage, settled 2026-11-19: usual precedence, so `2d6+1d4/2` halves the 1d4 (D50); unnamed per-target modifiers round each part on its own (D53); per-target brackets are worth building before the picker (15c).

For carrying over PCs, settled 2026-11-22: carry over HP, max HP, nonlethal, temp HP, indefinite conditions and notes, dropping timed conditions and effects (D55); reset carried-over initiative to 0 (D56); `E` offers `[k]` keep / `[c]` clear when PCs exist and `:endcombat` keeps PCs by default with `:endcombat clear` to start empty (D57).

For quick initiative pass, settled 2026-11-22: works in Setup and Active (combatants only), applies & sorts live on each Enter, empty Enter skips, `esc` stops keeping edits so far, and the whole pass merges into one undo step (D59–D61).

For fuzzy jump, settled 2026-11-22: live jump as you type across all rows including effects, `tab`/`↓`/`↑` cycle matches, `enter` keeps selection, `esc` restores prior selection (D62–D63).

For rename, settled 2026-11-22: skip cloning and ship rename only (`R` / `:rename`) across combatants and effects, logged in Active combat (D64–D65).

For counters and resources, settled 2026-11-22: display inline in the Conditions column (`[LA 2/3↻]`), support both bounded (with optional turn-start reset) and unbounded counters, and carry PC counters over on End resetting turn-reset ones to max (D66–D68).

For round countdowns, settled 2026-11-22: tick at start of each new round (`N TEXT` or `rN TEXT`), show in a compact banner line when active, alert on the status line and log on expiry, restored by `p` rewind and `u` undo (`A` / `:timer`, D69–D71).

For end-of-turn durations, settled 2026-11-22: applies to both conditions and area effects via trailing `e` (`1e`, `2e`), ticks when `n` leaves the anchor's turn, displays as `(1e)` / `1e rd`, and rewinds cleanly with `p` (D72–D74).

For turn-order integrity, settled 2026-11-28: "ticked this round" replaces `Delayed` (D75); a pinned effect keeps its slot until it ends, and effects that depend on their source or on concentration are tied to it and asked about when the tie breaks (D76, D79); `p` straight after a Delay undoes the Delay (D78).

For the table-side features (24–30), settled with the defaults in brackets: shared roll for an `xN` group by default with `each` for per member (D80); concentration reminders shipped in the built-in 5e and 3.5e rulesets (D84); morale threshold fixed at half (D87); and 3.5e `:ready used` offering the move-before-trigger question (D86).

## Future features

Candidate features that fit the tracker's scope (keyboard-first 80×24 TUI, single static binary, zero rules automation, atomic state + append-only Markdown log).

### Planned next (in order)

1. ✅ **Carry over PCs between fights.** On ending combat, optionally carry the PCs into the next fight's Setup (preserving HP, temp HP, and any chosen ongoing state, while clearing initiative for the new fight).
2. ✅ **Quick initiative pass.** Step through every combatant row in sequence prompting only for initiative, avoiding repeated navigation between fights.
3. ✅ **Fuzzy jump (`/`).** Jump table selection by typing a name prefix or substring in large fights.
4. ✅ **Rename (`R`, `:rename`).** Rename a combatant mid-fight (cloning skipped by choice).
5. ✅ **Counters / pips ("Resources").** Generic per-combatant named counters (e.g. `LA 2/3`, `LR 1/3`, `Rxn 1/1`, death saves, ammo) with optional auto-reset at the start of that creature's turn.
6. ✅ **Round / turn countdowns.** Standalone deferred reminders not tied to targets (e.g. reinforcements arriving in 3 rounds or a hazard on round 5) with a header/table countdown and an alert + log entry when due.
7. ✅ **End-of-turn duration option.** Optional end-of-turn duration anchor (e.g. `1e`, ticking when `n` leaves the anchor's turn) alongside the default start-of-turn countdown (D12).
8. ✅ **Turn-order integrity and tied effects** (milestone 23).
9. ✅ **Table-side features** (milestones 24–30): rolled initiative, after-turn cues, damage reminders, random pick, readied actions, morale cue, bookmarks.

### Backlog

- **Effect- and range-based command targets.** Target ranges (`g1-4`), active effects (`@spirit` for every current target of *Spirit Guardians*), and kind selectors (`@pcs`, `@npcs`) in `:` commands.
- **Staged / hidden combatants.** Pre-entered ambush or reinforcement rows kept off the active initiative order until toggled in with one key.
- **In-place condition editing.** Adjust a condition's remaining rounds (`+1`/`-1`) or note without removing and re-adding it.
- **Row detail / inspect view (`enter`).** Swap the table area (like `?` help) for a full card showing the selected row's HP breakdown, all conditions with sources/durations/notes, linked effects, and full side note.
- **Watch-mode player display (`dmct --watch`).** A read-only second terminal following the atomic state file with masked NPC HP descriptors, no DM notes or hidden rows, and clear current / on-deck turn highlighting.
- **Encounter and party files (`:load`).** Reusable JSON files for the party (`party.json`) and prepared encounters or reinforcement waves, mirroring the `rulesets` folder convention.
- **In-table multi-target picker beyond effects.** Reuse the D26 checklist pattern for AoE damage (with saved/resistant/vulnerable/immune keys), multi-target healing, and multi-target conditions.
- **Named dice macros.** Reusable aliases (`:macro fb 8d6 fire` or via config) accepted by `r` and amount prompts.
- **Post-combat Markdown summary.** Append a compact recap block on End: elapsed wall-clock time, final survivor/down/dead/removed roster, and a grouped list of the fight's 📝 manual notes.
- **In-app log tail (`L`).** Read-only scrollable overlay showing the current fight's log lines inside `dmct`.
- **Optional pacing timer.** Toggleable elapsed combat clock and/or current-turn clock in the header.
- **Archive CLI subcommands (`dmct list` / `dmct show`).** Inspect archived `dmct-state-*.json` fights or seed a new Setup from a previous archive.

