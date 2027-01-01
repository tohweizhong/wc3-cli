# wc3

[![CI](https://github.com/tohweizhong/wc3-cli/actions/workflows/ci.yml/badge.svg)](https://github.com/tohweizhong/wc3-cli/actions/workflows/ci.yml)

Read-only Warcraft III (`.w3g`) replay CLI written in 100% Go standard library (zero external dependencies). Works across all formats (1v1, 2v2, 3v3, 4v4, FFA) and races (Human, Orc, Undead, Night Elf), supporting Reforged 2.0 (`v10200` / 12-byte block headers / `0x7A` command prefixes) and classic pre-1.32 `.w3g` replays.

## Key Use Cases

1. **Instant Post-Game Build Review (`wc3 latest`, `wc3 build`)** — Inspect any player's opening, hero/tech timings, upgrades, and cancels in under a second without opening Warcraft III's replay viewer. Auto-detects replay folders on macOS, Windows, and Linux.
2. **Side-by-Side Comparison (`wc3 compare`)** — Compare your match against another player in the same lobby, against a downloaded pro/W3Champions replay, or against a saved benchmark JSON (`--baseline`) with exact timing and unit-count deltas.
3. **Timing Baselines from Any Replay Set (`wc3 benchmark`)** — Parse a folder of reference `.w3g` replays in parallel (filtered by format, race, hero, or unit archetype) into a shareable P25 / median / P75 baseline JSON, or build a personal baseline from your own match history (`--from-history`).
4. **Automatic Match History & Stats (`wc3 watch`, `wc3 history`, `wc3 stats`)** — Keep a permanent, SHA-256-deduplicated local log (`~/.local/share/wc3/history.jsonl`) of finished matches as you play (`wc3 watch`) or recursively synced from `Replays/Autosaved/` (`wc3 history sync`), and aggregate winrates, APM, and average timings by hero, race, and map (`wc3 stats`) without ever modifying Warcraft III's `Replays` folder.
5. **AI Replay Coaching & Scripting (`--json` + Agent Skill)** — Every command supports structured `--json` output, paired with a bundled agent skill ([skills/wc3/SKILL.md](skills/wc3/SKILL.md)) for automated match reviews and custom tooling.

### Sample Output

**Side-by-side match comparison (`wc3 compare`)** — compares two players' opening timings, early worker/army counts, upgrades, and APM on an included 2228 MMR 1v1 replay (`Orc vs. Undead`). Negative timing deltas (`-6s`, `-14s`) mean Player A reached that milestone earlier; positive count deltas (`+3`, `+5`) mean Player A had more.

```text
$ wc3 compare benchmarks/replays/1v1/w3c_1v1_2228_OrcvUD_6b36508529a47ff1bf58962f.w3g --a Andyyc --b AngryAcolyte
Compare: Andyyc#3211 (Orc, w3c_1v1_2228_OrcvUD_6b36508529a47ff1bf58962f.w3g) vs. AngryAcolyte#1835 (Undead, w3c_1v1_2228_OrcvUD_6b36508529a47ff1bf58962f.w3g)
METRIC                Andyyc#3211               AngryAcolyte#1835     DELTA (A-B)
Altar                 00:05                     00:08                 -2s
First Production      00:32                     00:03                 +28s
Hero 1                Far Seer (01:06)          Death Knight (01:13)  -6s
Hero 2                Shadow Hunter (05:05)     Lich (05:21)          -15s
Hero 3                Tauren Chieftain (08:11)  Dark Ranger (08:40)   -29s
Tier 2                02:43                     02:57                 -14s
Tier 3                05:36                     05:43                 -7s
Workers @ 5:00        6                         3                     +3
Combat Units @ 5:00   7                         10                    -3
Upgrades              7                         2                     +5
APM                   231                       275                   -44
APM (0-5m)            257                       253                   +4
```

**Multi-replay performance dashboard (`wc3 stats`)** — parses the 4 included high-MMR 1v1 replays in parallel (or reads your local `history.jsonl`) and summarizes record, confirmed vs. inferred outcomes, average APM, timings, and breakdowns by first hero, race, and map.

```text
$ wc3 stats --dir benchmarks/replays/1v1
Stats for All Players (4 matches, 8 samples)
Record:  4W - 4L - 0? (50.0% decided; 8 confirmed, 0 inferred)
Avg:     Duration 18:51 | APM 231 (0-5m: 226) | W5m 10.3 | U5m 5.5 | Upgrades 5.8
Timings: Altar 00:04 | Hero1 01:08 | T2 03:43 | T3 07:42 | Expo 03:49

BY FIRST HERO
HERO          GAMES  W-L  WIN%    AVG H1  AVG T2  AVG T3  APM
Demon Hunter  3      1-2  33.3%   01:07   03:27   09:14   233
Death Knight  2      1-1  50.0%   01:13   04:21   07:02   257
Archmage      1      1-0  100.0%  01:04   05:16   08:05   231
Far Seer      1      1-0  100.0%  01:06   02:43   05:36   231
Blademaster   1      0-1  0.0%    01:04   02:38   -       174
```

## Build & Install

Download a prebuilt binary for **macOS**, **Windows**, or **Linux** from [GitHub Releases](https://github.com/tohweizhong/wc3-cli/releases), or install with Go:

```sh
# Install directly with Go 1.22+ (installs the `wc3` binary)
go install github.com/tohweizhong/wc3-cli/cmd/wc3@latest

# Or build from source
go test -race ./...
go vet ./...
mkdir -p ~/.local/bin
go build -o ~/.local/bin/wc3 ./cmd/wc3
```

Make sure `$(go env GOPATH)/bin` (or `~/.local/bin`) is on your `PATH`.

## Configuration

`wc3` works out of the box with zero configuration — it automatically detects standard Warcraft III replay folders on **macOS**, **Windows** (including OneDrive Documents), and **Linux** (native, Lutris, Wine, and Steam Proton). If multiple Battle.net account folders exist, it picks the one containing the most recent `.w3g` replay.

Optional environment variables:

```sh
# Avoid repeating --player / --a on every command
export WC3_PLAYER="YourName"

# Override auto-detected replay folder (or pass --dir)
export WC3_REPLAY_DIR="$HOME/Library/Application Support/Warcraft III/BattleNet/<id>/Replays"

# Override local history directory (default: ~/.local/share/wc3 on macOS/Linux, %LOCALAPPDATA%\wc3 on Windows)
export WC3_DATA_DIR="$HOME/.local/share/wc3"
```

**Local storage:** `wc3` never modifies Warcraft III's `Replays/` folder, and inspection commands (`latest`, `build`, `compare`, `benchmark`, `stats`) write nothing to disk unless you pass `--out`. Only `wc3 history sync`, `wc3 history record`, and `wc3 watch` (unless `--no-history` is passed) create or append to `history.jsonl` under `~/.local/share/wc3/` (macOS/Linux, or `$XDG_DATA_HOME/wc3/`) or `%LOCALAPPDATA%\wc3\` (Windows).

## Usage

```sh
# Newest replay summary (map, teams, races, APM, duration, optional chat log)
wc3 latest
wc3 latest --chat
wc3 latest --json

# Build order for a player (exact BattleTag or prefix before '#')
wc3 build LastReplay.w3g --player YourName --until 5m
wc3 build LastReplay.w3g --player YourName --until 5m --json
wc3 build --player YourName --until 0 --json   # full match, newest replay

# Compare two players in the same replay, across two replays, or vs. a benchmark JSON
wc3 compare --a YourName --b OtherPlayer
wc3 compare LastReplay.w3g ref_replay.w3g --a YourName --b RefPlayer
wc3 compare --a YourName --baseline benchmarks/4v4-orc-hh.json

# Build and inspect timing baselines (P25 / median / P75) in parallel
wc3 benchmark build benchmarks/replays/4v4-orc-hh --format 4v4 --race Orc --unit "Headhunter,Berserker" --out benchmarks/4v4-orc-hh.json
wc3 benchmark build --from-history --player YourName --out my-baseline.json
wc3 benchmark show benchmarks/4v4-orc-hh.json

# Aggregate winrates, APM, and average timings by hero, race, and map
wc3 stats --player YourName                    # from ~/.local/share/wc3/history.jsonl
wc3 stats --player YourName --last 20 --md     # recent 20 games as Markdown report
wc3 stats --dir benchmarks/replays/1v1         # scan any replay folder in parallel
wc3 stats --player YourName --csv > stats.csv  # export per-match stats to CSV

# Watch replay folder for finished games (read-only polling + auto-logs to history.jsonl)
wc3 watch --player YourName --until 5m
wc3 watch --player YourName --archive          # also copy each .w3g to ~/.local/share/wc3/replays/

# Local match history (~/.local/share/wc3/history.jsonl)
wc3 history sync                               # recursively import Replays/ + Autosaved/ (deduplicated)
wc3 history sync --refresh                     # re-parse replays on disk to backfill new fields (e.g. APM)
wc3 history --player YourName --limit 20       # list recorded matches with hero/tech/worker timings
wc3 history record                             # record just the newest replay
wc3 history path                               # print history.jsonl location
```

> **Tip:** Enable **Automatically Save Replays** in Warcraft III (*Options → Gameplay*) so WC3 keeps every match in `Replays/Autosaved/Multiplayer/`. Running `wc3 watch` logs games live as they finish, and `wc3 history sync` backfills any games played while `watch` wasn't running — both deduplicate by SHA-256 hash.

## Examples (`benchmarks/`)

The [benchmarks/](benchmarks/README.md) directory includes two worked examples built from public high-MMR W3Champions replays to demonstrate what you can do with `wc3 build`, `wc3 compare`, and `wc3 benchmark`:

- **1v1 (All Races):** [replays/1v1/](benchmarks/replays/1v1/) (4 games at 2170–2230 MMR covering Human, Orc, Undead, and Night Elf) + [1v1-high-mmr.json](benchmarks/1v1-high-mmr.json)
- **4v4 (Orc HH/Berserker):** [replays/4v4-orc-hh/](benchmarks/replays/4v4-orc-hh/) (6 games at 1900–2100 MMR) + [4v4-orc-hh.json](benchmarks/4v4-orc-hh.json) + [4v4-orc-hh.md](benchmarks/4v4-orc-hh.md)

Try them immediately without even having Warcraft III installed:
```sh
wc3 latest --dir benchmarks/replays/1v1
wc3 compare benchmarks/replays/1v1/w3c_1v1_2228_OrcvUD_6b36508529a47ff1bf58962f.w3g --a Andyyc --b AngryAcolyte
wc3 benchmark show benchmarks/1v1-high-mmr.json
```

## Agent Skill (`agy`)

The bundled skill lives in [skills/wc3/SKILL.md](skills/wc3/SKILL.md). Register `<path-to-wc3-cli>/skills` in `~/.gemini/config/skills.json` so your agent can invoke `wc3` automatically.

## Roadmap

See [ROADMAP.md](ROADMAP.md) for planned features (idle worker metrics, Ubuntu Proton/Lutris verification, and `v0.1.0`+ releases).
