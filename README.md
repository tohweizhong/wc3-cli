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

Set `WC3_REPLAY_DIR` (or pass `--dir` to any command):

```sh
# macOS example
export WC3_REPLAY_DIR="$HOME/Library/Application Support/Warcraft III/BattleNet/<id>/Replays"

# Linux (Proton/Lutris) example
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

# Watch replay folder for finished games (read-only polling)
wc3 watch --player YourName --until 5m
```

## Agent Skill (`agy`)

The bundled skill lives in [skills/wc3/SKILL.md](skills/wc3/SKILL.md). Register `~/Documents/coding/wc3-cli/skills` in `~/.gemini/config/skills.json` so `agy` can invoke `wc3` automatically.

## Roadmap

See [ROADMAP.md](ROADMAP.md) for planned features (`compare`, APM, `--chat`, and multi-replay `stats`).
