# Roadmap

`wc3` is a personal Go learning project and read-only Warcraft III (`.w3g`) replay CLI built with 100% Go standard library.

## v0.1 — Core CLI & Reforged 2.0 Parser (Done)
- [x] Read-only `.w3g` 68-byte little-endian header parser (`encoding/binary`)
- [x] 12-byte Reforged (1.32+ / 2.0) and 8-byte classic zlib block decompression (`compress/zlib`)
- [x] Full player/team/slot extraction and Reforged 2.0 `0x7A` command prefix handling
- [x] Build-order action decoding (buildings, units, heroes, skills, tech upgrades, researches, cancels) across all four races + Tavern heroes
- [x] `wc3 latest`, `wc3 build`, and `wc3 watch` subcommands via `flag.NewFlagSet` + `--json` output
- [x] Confirmed vs. inferred match outcome detection (`won` / `lost` / `likely_won` / `likely_lost` / `unknown`)
- [x] Offline unit tests (`go test ./...`) + bundled `agy` skill ([skills/wc3/SKILL.md](skills/wc3/SKILL.md))

## v0.2 — Deeper Match Analysis
- [x] **`wc3 compare`**: side-by-side build-order comparison between two players in the same replay, across two replays, or against a saved JSON benchmark baseline using `text/tabwriter`
- [x] **`wc3 benchmark`**: parallel `.w3g` worker-pool parser (`goroutines` + `sync.WaitGroup`) to build shareable P25 / median / P75 timing baselines from reference replay folders or `history.jsonl`
- [x] **APM calculation**: per-player overall and early-game (0–5m) actions per minute from parsed `0x1E`/`0x1F` command blocks
- [x] **Chat log extraction (`--chat`)**: decode `0x20` chat blocks (all chat / allied chat / observers / lobby) for match context on `wc3 latest --chat`
- [ ] **Idle worker / production gap metrics**: automatically flag early town-hall idle gaps and Barracks downtime in `--json` milestones

## v0.3 — Multi-Replay Trends & Match History (Concurrency Practice)
- [x] **Autosaved replay discovery (`wc3 history sync`)**: recursively scan `Replays/` and `Autosaved/Multiplayer/` subfolders (read-only) with SHA-256 deduplication so permanently saved WC3 replays are indexed alongside `LastReplay.w3g`
- [x] **Local match history (`~/.local/share/wc3/history.jsonl`)**: keep WC3's `Replays` folder strictly read-only; append-only JSONL log written automatically by `wc3 watch`, `wc3 history record`, and `wc3 history sync` (plus optional `--archive` copy to `~/.local/share/wc3/replays/`), designed to graduate cleanly to SQLite (`matches.db` via `database/sql`) if ad-hoc SQL queries across hundreds of matches are needed
- [x] **`wc3 stats`**: aggregate winrates (separating confirmed vs. inferred outcomes), APM, and average Hero 1 / Tier 2 / Tier 3 / Expo timings grouped by first hero, race, and map from `history.jsonl` or parallel `--dir` replay scans
- [x] **CSV & Markdown summary export**: `--md` and `--csv` flags on `wc3 stats` for tracking progress over time

## v0.4 — Cross-Platform & Packaging
- [x] GitHub Actions CI across Linux, macOS, and Windows (`.github/workflows/ci.yml`) + tag-triggered cross-platform release workflow (`.github/workflows/release.yml`)
- [ ] Verify end-to-end on Ubuntu 26.04 LTS with Warcraft III under Proton / Lutris
- [ ] Tag release versions (`v0.1.0`, etc.) so `go install github.com/tohweizhong/wc3-cli/cmd/wc3@latest` and prebuilt GitHub Releases binaries install cleanly on any machine
