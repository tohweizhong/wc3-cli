---
name: wc3
description: >-
  Inspect Warcraft III (.w3g) replays and evaluate build orders across any
  format (1v1, 2v2, 3v3, 4v4) and race using the read-only `wc3` CLI. Use when
  reviewing a recent match, checking player build timings, syncing local match
  history, or comparing builds against other players or benchmark baselines.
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

### 4. Sync, query, and aggregate local match history (`~/.local/share/wc3/history.jsonl`)
```sh
wc3 history sync --json
wc3 history --player "<name>" --limit 20 --json
wc3 stats --player "<name>" --json
wc3 stats --dir <replay-dir> --json
```
`wc3 history sync` recursively scans `Replays/` and `Autosaved/Multiplayer/` read-only and deduplicates by SHA-256 hash. `wc3 stats` computes winrates, APM, and average timings grouped by hero, race, and map (`--md` and `--csv` exports supported).

### 5. Compare against another player or a benchmark baseline
```sh
wc3 compare --a "<you>" --b "<other-player>" --json
wc3 compare LastReplay.w3g <ref.w3g> --a "<you>" --b "<ref-player>" --json
wc3 compare --a "<you>" --baseline <benchmark.json> --json
wc3 benchmark build <replay-dir> --format 4v4 --race Orc --unit "Headhunter,Berserker" --out benchmarks/4v4-orc-hh.json
```

## Evaluating a Build Order

When asked to review a match or opening:

1. Run `wc3 latest --json` first if the player name or matchup isn't already known.
2. Run `wc3 build --player "<name>" --until 5m --json` (and `--until 0 --json` if checking Tier 2/3, expansions, late upgrades, or 2nd/3rd heroes).
3. Respect `player.outcome` honestly:
   - `won` / `lost` = confirmed by WC3 leave codes.
   - `likely_won` / `likely_lost` = inferred from early leaves vs. remaining teams (state that it's inferred).
   - `unknown` = do not guess the winner.
4. Evaluate concrete macro fundamentals directly from `milestones` and `actions`:
   - **Worker continuity:** Look for idle town-hall gaps in early worker production (Peon, Peasant, Acolyte, Wisp) before 2:00.
   - **Opening structure & supply:** Check Altar, supply buildings (Burrow/Farm/Ziggurat/Moon Well), tech buildings, and production ordering plus supply-block or over-supply risk.
   - **Hero & tech timings:** Evaluate whatever hero order the player chose (do not assume a fixed first hero — include Tavern heroes). Note `first_hero` / `first_hero_at`, 2nd/3rd hero timings, `tier2_at`, `tier3_at`, expansion timing, and key race upgrades.
   - **Production & cancels:** Check `unit_counts`, `building_counts`, and any `category: "cancel"` entries.
5. **Same-lobby & baseline comparison (optional):**
   - Run `wc3 compare --a "<player>" --b "<other-player>" --json` to compare timings side-by-side against an ally or opponent playing the same race in the same lobby.
   - If a matching benchmark JSON exists in `benchmarks/` (or a user-provided path), run `wc3 compare --a "<player>" --baseline "<file.json>" --json` to check deltas against reference P25–P75 timings and key power-spike windows (Hero 1, Tier 2/3, core unit/upgrade timings, and expansion timing).
6. Give 2–4 specific, actionable timing improvements tied to exact timestamps from the replay.
