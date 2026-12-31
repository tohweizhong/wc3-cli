---
name: wc3
description: >-
  Inspect Warcraft III (.w3g) replays and evaluate 4v4 build orders using the
  read-only `wc3` CLI. Use when reviewing a recent match, checking player build
  timings (e.g. Orc Headhunter/Berserker openings with any hero order), or
  comparing builds against allies or opponents in the same replay.
---

# Warcraft III Replay & Build-Order Coach (`wc3`)

Uses the strictly read-only `wc3` binary (`~/.local/bin/wc3`) to parse Reforged 2.0 and classic `.w3g` replays without modifying any game files.

## Prerequisites

- `wc3` must be on `PATH` (`~/.local/bin/wc3`).
- Replay folders are auto-detected on macOS, Windows (including OneDrive), and Linux (Lutris/Wine/Proton). Only set `WC3_REPLAY_DIR` or pass `--dir "<path>"` when overriding a custom location. Never hardcode user-specific replay paths in scripts.

## Commands

### 1. Inspect the latest match (map, players, teams, races, duration)
```sh
wc3 latest --json
```
Pass `--dir "<path>"` only if auto-detection doesn't find a custom replay folder (or `WC3_REPLAY_DIR` is not set).

### 2. Extract a player's build order
```sh
wc3 build LastReplay.w3g --player "<name-or-battletag-prefix>" --until 5m --json
```
- Omit the replay filename to automatically use the newest `.w3g` in `--dir` / `WC3_REPLAY_DIR`.
- `--player` accepts exact BattleTag (`Name#1234`), prefix before `#` (`Name`), or unique substring (case-insensitive).
- `--until` accepts any Go duration (`5m`, `8m30s`, or `0` for the full match).
- `--raw` disables rapid double-click deduplication on hero/tier/research clicks.

### 3. Watch for finished games (interactive terminal use)
```sh
wc3 watch --player "<name>" --until 5m
```
Read-only 2-second polling (`--interval`, `--once`, `--json`, `--archive`, `--no-history` supported). Automatically appends each finished game to `~/.local/share/wc3/history.jsonl`.

### 4. Sync and query local match history (`~/.local/share/wc3/history.jsonl`)
```sh
wc3 history sync --json
wc3 history --player "<name>" --limit 20 --json
wc3 history record --json
```
`wc3 history sync` recursively scans `Replays/` and `Autosaved/Multiplayer/` read-only and deduplicates by SHA-256 hash.

### 5. Compare against another player or a GM benchmark baseline
```sh
wc3 compare --a "<you>" --b "<other-player>" --json
wc3 compare LastReplay.w3g <ref.w3g> --a "<you>" --b "<pro>" --json
wc3 compare --a "<you>" --baseline benchmarks/4v4-orc-hh.json --json
wc3 benchmark build benchmarks/replays/4v4-orc-hh --format 4v4 --race Orc --unit "Headhunter,Berserker" --out benchmarks/4v4-orc-hh.json
```

## Evaluating a Build Order

When asked to review a match or opening:

1. Run `wc3 latest --json` first if the player name or matchup isn't already known.
2. Run `wc3 build --player "<name>" --until 5m --json` (and `--until 0 --json` if checking Tier 3 / late upgrades like Berserker Upgrade `Robk` or a 2nd hero).
3. Respect `player.outcome` honestly:
   - `won` / `lost` = confirmed by WC3 leave codes.
   - `likely_won` / `likely_lost` = inferred from early leaves vs. remaining teams (state that it's inferred).
   - `unknown` = do not guess the winner.
4. Evaluate concrete macro fundamentals directly from `milestones` and `actions`:
   - **Worker continuity:** Look for idle town-hall gaps in early worker production (e.g. `Peon` gaps before 2:00).
   - **Opening structure & supply:** Check Altar, Burrow/Farm/Ziggurat/Moon Well, War Mill, and Barracks ordering plus supply-block risk.
   - **Hero & tech timings:** Evaluate whatever hero order the player chose (do not assume a fixed first hero — e.g. Far Seer, Tauren Chieftain, Blademaster, Shadow Hunter, or Tavern heroes). Note `first_hero` / `first_hero_at`, 2nd hero timing, `tier2_at` (`Stronghold`), `tier3_at` (`Fortress`), and key upgrades (`Robk` Berserker Upgrade, `Robs` Berserker Strength, `Rotr` Troll Regeneration, `Rorb` Reinforced Defenses).
   - **Production & cancels:** Check `unit_counts`, `building_counts`, and any `category: "cancel"` entries.
5. **Same-lobby comparison (optional):** Because `.w3g` logs every player in the 4v4 match, run `wc3 build --player "<other-player>" --until 5m --json` to compare timings side-by-side against an ally or opponent playing the same race.
6. Give 2–4 specific, actionable timing improvements tied to exact timestamps from the replay.
