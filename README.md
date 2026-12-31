# wc3

Read-only Warcraft III (`.w3g`) replay CLI written in 100% Go standard library (zero external dependencies). Supports Warcraft III: Reforged 2.0 (`v10200` / 12-byte block headers / `0x7A` command prefixes) and classic pre-1.32 `.w3g` replays.

## Build & Install

```sh
go test ./...
go vet ./...
mkdir -p ~/.local/bin
go build -o ~/.local/bin/wc3 .
```

Make sure `~/.local/bin` is on your `PATH`.

## Configuration

`wc3` works out of the box with zero configuration — it automatically detects standard Warcraft III replay folders on **macOS**, **Windows** (including OneDrive Documents), and **Linux** (native, Lutris, Wine, and Steam Proton). If multiple Battle.net account folders exist, it picks the one containing the most recent `.w3g` replay.

To override the detected folder, set `WC3_REPLAY_DIR` or pass `--dir`:

```sh
# macOS override example
export WC3_REPLAY_DIR="$HOME/Library/Application Support/Warcraft III/BattleNet/<id>/Replays"

# Linux (custom Proton/Lutris prefix) override example
export WC3_REPLAY_DIR="/path/to/prefix/drive_c/users/$USER/Documents/Warcraft III/BattleNet/<id>/Replays"
```

## Usage

```sh
# Newest replay summary (map, 4v4 teams, races, duration)
wc3 latest
wc3 latest --json

# Build order for a player (exact BattleTag or prefix before '#')
wc3 build LastReplay.w3g --player YourName --until 5m
wc3 build LastReplay.w3g --player YourName --until 5m --json
wc3 build --player YourName --until 0 --json   # full match, newest replay

# Compare two players in the same replay, across two replays, or vs. a benchmark JSON
wc3 compare --a YourName --b OtherPlayer
wc3 compare LastReplay.w3g gm_4v4.w3g --a YourName --b GMPlayer
wc3 compare --a YourName --baseline benchmarks/4v4-orc-hh.json

# Build and inspect timing baselines (P25 / median / P75) in parallel
wc3 benchmark build benchmarks/replays/4v4-orc-hh --format 4v4 --race Orc --unit "Headhunter,Berserker" --out benchmarks/4v4-orc-hh.json
wc3 benchmark build --from-history --player YourName --format 4v4 --out my-4v4.json
wc3 benchmark show benchmarks/4v4-orc-hh.json

# Watch replay folder for finished games (read-only polling + auto-logs to history.jsonl)
wc3 watch --player YourName --until 5m
wc3 watch --player YourName --archive          # also copy each .w3g to ~/.local/share/wc3/replays/

# Local match history (~/.local/share/wc3/history.jsonl)
wc3 history sync                               # recursively import Replays/ + Autosaved/ (deduplicated)
wc3 history --player YourName --limit 20       # list recorded matches with hero/tech/worker timings
wc3 history record                             # record just the newest replay
wc3 history path                               # print history.jsonl location
```

> **Tip:** Enable **Automatically Save Replays** in Warcraft III (*Options → Gameplay*) so WC3 keeps every match in `Replays/Autosaved/Multiplayer/`. Running `wc3 watch` logs games live as they finish, and `wc3 history sync` backfills any games played while `watch` wasn't running — both deduplicate by SHA-256 hash.

## Agent Skill (`agy`)

The bundled skill lives in [skills/wc3/SKILL.md](skills/wc3/SKILL.md). Register `~/Documents/coding/wc3-cli/skills` in `~/.gemini/config/skills.json` so `agy` can invoke `wc3` automatically.

## Roadmap

See [ROADMAP.md](ROADMAP.md) for planned features (`compare`, APM, `--chat`, and multi-replay `stats`).
