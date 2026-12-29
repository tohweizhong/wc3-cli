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
- [ ] **`wc3 compare`**: side-by-side build-order comparison between two players in the same replay (or against a saved baseline replay) using `text/tabwriter`
- [ ] **APM calculation**: per-player overall and early-game (0–5m) actions per minute from parsed `0x1E`/`0x1F` command blocks
- [ ] **Chat log extraction (`--chat`)**: decode `0x20` chat blocks (all chat / allied chat) for match context
- [ ] **Idle worker / production gap metrics**: automatically flag early town-hall idle gaps and Barracks downtime in `--json` milestones

## v0.3 — Multi-Replay Trends (Concurrency Practice)
- [ ] **`wc3 stats --dir <path>`**: scan a folder of archived `.w3g` replays in parallel using Go goroutines + worker pools
- [ ] Aggregate average Hero 1 / Tier 2 / Tier 3 timings, most-played maps, and win/loss trends by hero opening and race
- [ ] Optional CSV / Markdown summary export for tracking progress over time

## v0.4 — Cross-Platform & Packaging
- [ ] Verify end-to-end on Ubuntu 26.04 LTS with Warcraft III under Proton / Lutris
- [ ] Tag release versions (`v0.1.0`, etc.) so `go install github.com/tohweizhong/wc3-cli@latest` installs cleanly on any machine
