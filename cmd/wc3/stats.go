package main

import (
	"encoding/csv"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
)

// StatsRecord captures W/L/Unknown counts and winrate over decided games.
type StatsRecord struct {
	Games     int     `json:"games"`
	Wins      int     `json:"wins"`
	Losses    int     `json:"losses"`
	Unknown   int     `json:"unknown"`
	Confirmed int     `json:"confirmed"`
	Inferred  int     `json:"inferred"`
	WinRate   float64 `json:"win_rate,omitempty"`
}

// StatsAverages holds mean macro, APM, and timing metrics across matched samples.
type StatsAverages struct {
	DurationMS       uint32  `json:"duration_ms,omitempty"`
	APM              float64 `json:"apm,omitempty"`
	APM5m            float64 `json:"apm_5m,omitempty"`
	AltarMS          uint32  `json:"altar_ms,omitempty"`
	FirstProdMS      uint32  `json:"first_prod_ms,omitempty"`
	Hero1MS          uint32  `json:"hero1_ms,omitempty"`
	Tier2MS          uint32  `json:"tier2_ms,omitempty"`
	Tier3MS          uint32  `json:"tier3_ms,omitempty"`
	FirstExpoMS      uint32  `json:"first_expo_ms,omitempty"`
	Workers5m        float64 `json:"workers_5m"`
	CombatUnits5m    float64 `json:"combat_units_5m"`
	CombatUnitsTotal float64 `json:"combat_units_total"`
	Upgrades         float64 `json:"upgrades"`
}

// StatsGroup summarizes record and key averages for a hero, race, or map bucket.
type StatsGroup struct {
	Key        string  `json:"key"`
	Games      int     `json:"games"`
	Wins       int     `json:"wins"`
	Losses     int     `json:"losses"`
	Unknown    int     `json:"unknown"`
	WinRate    float64 `json:"win_rate,omitempty"`
	AvgHero1MS uint32  `json:"avg_hero1_ms,omitempty"`
	AvgTier2MS uint32  `json:"avg_tier2_ms,omitempty"`
	AvgTier3MS uint32  `json:"avg_tier3_ms,omitempty"`
	AvgAPM     float64 `json:"avg_apm,omitempty"`
}

// StatsOutput is the full JSON/table/Markdown representation of `wc3 stats`.
type StatsOutput struct {
	Source      string        `json:"source"`
	Player      string        `json:"player,omitempty"`
	Format      string        `json:"format,omitempty"`
	Race        string        `json:"race,omitempty"`
	MinDuration string        `json:"min_duration,omitempty"`
	Matches     int           `json:"matches"`
	Samples     int           `json:"samples"`
	Record      StatsRecord   `json:"record"`
	Averages    StatsAverages `json:"averages"`
	ByHero      []StatsGroup  `json:"by_hero,omitempty"`
	ByRace      []StatsGroup  `json:"by_race,omitempty"`
	ByMap       []StatsGroup  `json:"by_map,omitempty"`
}

type statsSample struct {
	match  HistoryMatch
	player HistoryPlayer
}

func runStats(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("wc3 stats", flag.ContinueOnError)
	flags.SetOutput(stderr)

	dirFlag := flags.String("dir", "", "optional directory of .w3g replays to scan recursively in parallel (default: use history.jsonl)")
	dataDirFlag := flags.String("data-dir", "", "data directory for history.jsonl (default: WC3_DATA_DIR or ~/.local/share/wc3)")
	playerQuery := flags.String("player", os.Getenv("WC3_PLAYER"), "player name or BattleTag prefix (default: WC3_PLAYER; empty aggregates all players)")
	formatFilter := flags.String("format", "", "filter matches by format (e.g. 1v1, 2v2, 4v4)")
	raceFilter := flags.String("race", "", "filter player samples by race (Human, Orc, Undead, Night Elf)")
	minDuration := flags.Duration("min-duration", 5*time.Minute, "skip matches shorter than this duration (0 to include all)")
	lastN := flags.Int("last", 0, "limit to the N most recent matching matches (0 for all)")
	workers := flags.Int("workers", runtime.NumCPU(), "parallel parser workers when --dir is set")
	jsonOut := flags.Bool("json", false, "output as JSON")
	mdOut := flags.Bool("md", false, "output as Markdown summary tables")
	csvOut := flags.Bool("csv", false, "output per-sample stats as CSV")

	reordered := reorderFlags(args, map[string]bool{
		"dir":          true,
		"data-dir":     true,
		"player":       true,
		"format":       true,
		"race":         true,
		"min-duration": true,
		"last":         true,
		"workers":      true,
	})
	if err := flags.Parse(reordered); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	outModes := 0
	if *jsonOut {
		outModes++
	}
	if *mdOut {
		outModes++
	}
	if *csvOut {
		outModes++
	}
	if outModes > 1 {
		return fmt.Errorf("use at most one of --json, --md, or --csv")
	}
	if *workers <= 0 {
		*workers = 1
	}

	scanDir := *dirFlag
	if scanDir == "" && len(flags.Args()) > 0 {
		scanDir = flags.Args()[0]
	}

	var matches []HistoryMatch
	var source string

	if scanDir != "" {
		scanDir = expandHome(scanDir)
		var parseErrs []string
		var err error
		matches, parseErrs, err = parseReplayDirParallel(scanDir, *workers)
		if err != nil {
			return err
		}
		for _, e := range parseErrs {
			fmt.Fprintf(stderr, "warning: %s\n", e)
		}
		if len(matches) == 0 {
			return fmt.Errorf("no valid .w3g replays found in %s", scanDir)
		}
		source = scanDir
	} else {
		dataDir, err := resolveDataDir(*dataDirFlag)
		if err != nil {
			return err
		}
		hPath := historyFilePath(dataDir)
		matches, err = loadHistory(hPath)
		if err != nil {
			return err
		}
		if len(matches) == 0 {
			return fmt.Errorf("no recorded matches in %s (run \"wc3 history sync\" or pass --dir <path>)", hPath)
		}
		source = hPath
	}

	samples, matchedMatches := selectStatsSamples(matches, strings.TrimSpace(*playerQuery), strings.TrimSpace(*formatFilter), strings.TrimSpace(*raceFilter), *minDuration, *lastN)
	if len(samples) == 0 {
		return fmt.Errorf("no matching samples found across %d matches (check --player, --format, --race, --min-duration)", len(matches))
	}

	out := computeStatsOutput(source, strings.TrimSpace(*playerQuery), strings.TrimSpace(*formatFilter), strings.TrimSpace(*raceFilter), *minDuration, matchedMatches, samples)

	switch {
	case *jsonOut:
		return writeJSON(stdout, out)
	case *mdOut:
		return formatStatsMarkdown(stdout, out)
	case *csvOut:
		return formatStatsCSV(stdout, samples)
	default:
		return formatStatsTable(stdout, out)
	}
}

func selectStatsSamples(matches []HistoryMatch, playerQuery, formatFilter, raceFilter string, minDuration time.Duration, lastN int) ([]statsSample, int) {
	sorted := make([]HistoryMatch, len(matches))
	copy(sorted, matches)
	sort.SliceStable(sorted, func(i, j int) bool {
		return sorted[i].PlayedAt > sorted[j].PlayedAt
	})

	minDurationMS := uint32(0)
	if minDuration > 0 {
		minDurationMS = uint32(minDuration.Milliseconds())
	}

	var samples []statsSample
	matchedMatches := 0

	for _, m := range sorted {
		if minDurationMS > 0 && m.DurationMS < minDurationMS {
			continue
		}
		if formatFilter != "" && !strings.EqualFold(m.Format, formatFilter) {
			continue
		}

		var matchSamples []statsSample
		if playerQuery != "" {
			p, ok := matchHistoryPlayer(m.Players, playerQuery)
			if !ok || p.Computer {
				continue
			}
			if raceFilter != "" && !strings.EqualFold(effectiveRaceOf(p), raceFilter) {
				continue
			}
			matchSamples = append(matchSamples, statsSample{match: m, player: p})
		} else {
			for _, p := range m.Players {
				if p.Computer {
					continue
				}
				if raceFilter != "" && !strings.EqualFold(effectiveRaceOf(p), raceFilter) {
					continue
				}
				matchSamples = append(matchSamples, statsSample{match: m, player: p})
			}
		}

		if len(matchSamples) == 0 {
			continue
		}
		matchedMatches++
		samples = append(samples, matchSamples...)
		if lastN > 0 && matchedMatches >= lastN {
			break
		}
	}

	return samples, matchedMatches
}

func effectiveRaceOf(p HistoryPlayer) string {
	if p.EffectiveRace != "" {
		return p.EffectiveRace
	}
	return p.Race
}

type groupAccum struct {
	key        string
	games      int
	wins       int
	losses     int
	unknown    int
	hero1Sum   uint64
	hero1Cnt   uint64
	tier2Sum   uint64
	tier2Cnt   uint64
	tier3Sum   uint64
	tier3Cnt   uint64
	apmSum     float64
	apmCnt     int
}

func (g *groupAccum) add(p HistoryPlayer) {
	g.games++
	switch p.Outcome {
	case "won", "likely_won":
		g.wins++
	case "lost", "likely_lost":
		g.losses++
	default:
		g.unknown++
	}
	if len(p.Heroes) > 0 && p.Heroes[0].TimeMS > 0 {
		g.hero1Sum += uint64(p.Heroes[0].TimeMS)
		g.hero1Cnt++
	}
	if p.Tier2MS > 0 {
		g.tier2Sum += uint64(p.Tier2MS)
		g.tier2Cnt++
	}
	if p.Tier3MS > 0 {
		g.tier3Sum += uint64(p.Tier3MS)
		g.tier3Cnt++
	}
	if p.APM > 0 {
		g.apmSum += float64(p.APM)
		g.apmCnt++
	}
}

func (g *groupAccum) finalize() StatsGroup {
	sg := StatsGroup{
		Key:     g.key,
		Games:   g.games,
		Wins:    g.wins,
		Losses:  g.losses,
		Unknown: g.unknown,
	}
	if decided := g.wins + g.losses; decided > 0 {
		sg.WinRate = round1(float64(g.wins) * 100.0 / float64(decided))
	}
	if g.hero1Cnt > 0 {
		sg.AvgHero1MS = uint32(g.hero1Sum / g.hero1Cnt)
	}
	if g.tier2Cnt > 0 {
		sg.AvgTier2MS = uint32(g.tier2Sum / g.tier2Cnt)
	}
	if g.tier3Cnt > 0 {
		sg.AvgTier3MS = uint32(g.tier3Sum / g.tier3Cnt)
	}
	if g.apmCnt > 0 {
		sg.AvgAPM = round1(g.apmSum / float64(g.apmCnt))
	}
	return sg
}

func computeStatsOutput(source, playerQuery, formatFilter, raceFilter string, minDuration time.Duration, matchedMatches int, samples []statsSample) StatsOutput {
	var rec StatsRecord
	var (
		durSum, durCnt         uint64
		altarSum, altarCnt     uint64
		prodSum, prodCnt       uint64
		hero1Sum, hero1Cnt     uint64
		tier2Sum, tier2Cnt     uint64
		tier3Sum, tier3Cnt     uint64
		expoSum, expoCnt       uint64
		apmSum, apm5mSum       float64
		apmCnt, apm5mCnt       int
		w5mSum, u5mSum         float64
		uTotalSum, upgSum      float64
	)

	heroGroups := map[string]*groupAccum{}
	raceGroups := map[string]*groupAccum{}
	mapGroups := map[string]*groupAccum{}

	getGroup := func(m map[string]*groupAccum, key string) *groupAccum {
		if g, ok := m[key]; ok {
			return g
		}
		g := &groupAccum{key: key}
		m[key] = g
		return g
	}

	resolvedPlayer := playerQuery
	if playerQuery != "" && len(samples) > 0 {
		resolvedPlayer = samples[0].player.Name
	}

	for _, s := range samples {
		p := s.player
		rec.Games++
		switch p.Outcome {
		case "won":
			rec.Wins++
			rec.Confirmed++
		case "lost":
			rec.Losses++
			rec.Confirmed++
		case "likely_won":
			rec.Wins++
			rec.Inferred++
		case "likely_lost":
			rec.Losses++
			rec.Inferred++
		default:
			rec.Unknown++
		}

		if s.match.DurationMS > 0 {
			durSum += uint64(s.match.DurationMS)
			durCnt++
		}
		if p.AltarMS > 0 {
			altarSum += uint64(p.AltarMS)
			altarCnt++
		}
		if p.FirstProdMS > 0 {
			prodSum += uint64(p.FirstProdMS)
			prodCnt++
		}
		if len(p.Heroes) > 0 && p.Heroes[0].TimeMS > 0 {
			hero1Sum += uint64(p.Heroes[0].TimeMS)
			hero1Cnt++
		}
		if p.Tier2MS > 0 {
			tier2Sum += uint64(p.Tier2MS)
			tier2Cnt++
		}
		if p.Tier3MS > 0 {
			tier3Sum += uint64(p.Tier3MS)
			tier3Cnt++
		}
		if p.FirstExpoMS > 0 {
			expoSum += uint64(p.FirstExpoMS)
			expoCnt++
		}
		if p.APM > 0 {
			apmSum += float64(p.APM)
			apmCnt++
		}
		if p.APM5m > 0 {
			apm5mSum += float64(p.APM5m)
			apm5mCnt++
		}
		w5mSum += float64(p.Workers5m)
		u5mSum += float64(p.CombatUnits5m)
		uTotalSum += float64(p.CombatUnitsTotal)
		upgSum += float64(len(p.Upgrades))

		heroKey := "(No Hero)"
		if len(p.Heroes) > 0 {
			heroKey = p.Heroes[0].Name
		}
		getGroup(heroGroups, heroKey).add(p)
		getGroup(raceGroups, effectiveRaceOf(p)).add(p)
		mapKey := s.match.Map
		if mapKey == "" {
			mapKey = "(Unknown Map)"
		}
		getGroup(mapGroups, mapKey).add(p)
	}

	if decided := rec.Wins + rec.Losses; decided > 0 {
		rec.WinRate = round1(float64(rec.Wins) * 100.0 / float64(decided))
	}

	n := float64(len(samples))
	avg := StatsAverages{
		Workers5m:        round1(w5mSum / n),
		CombatUnits5m:    round1(u5mSum / n),
		CombatUnitsTotal: round1(uTotalSum / n),
		Upgrades:         round1(upgSum / n),
	}
	if durCnt > 0 {
		avg.DurationMS = uint32(durSum / durCnt)
	}
	if altarCnt > 0 {
		avg.AltarMS = uint32(altarSum / altarCnt)
	}
	if prodCnt > 0 {
		avg.FirstProdMS = uint32(prodSum / prodCnt)
	}
	if hero1Cnt > 0 {
		avg.Hero1MS = uint32(hero1Sum / hero1Cnt)
	}
	if tier2Cnt > 0 {
		avg.Tier2MS = uint32(tier2Sum / tier2Cnt)
	}
	if tier3Cnt > 0 {
		avg.Tier3MS = uint32(tier3Sum / tier3Cnt)
	}
	if expoCnt > 0 {
		avg.FirstExpoMS = uint32(expoSum / expoCnt)
	}
	if apmCnt > 0 {
		avg.APM = round1(apmSum / float64(apmCnt))
	}
	if apm5mCnt > 0 {
		avg.APM5m = round1(apm5mSum / float64(apm5mCnt))
	}

	minDurStr := ""
	if minDuration > 0 {
		minDurStr = minDuration.String()
	}

	return StatsOutput{
		Source:      source,
		Player:      resolvedPlayer,
		Format:      formatFilter,
		Race:        raceFilter,
		MinDuration: minDurStr,
		Matches:     matchedMatches,
		Samples:     len(samples),
		Record:      rec,
		Averages:    avg,
		ByHero:      finalizeGroups(heroGroups),
		ByRace:      finalizeGroups(raceGroups),
		ByMap:       finalizeGroups(mapGroups),
	}
}

func finalizeGroups(m map[string]*groupAccum) []StatsGroup {
	if len(m) == 0 {
		return nil
	}
	out := make([]StatsGroup, 0, len(m))
	for _, g := range m {
		out = append(out, g.finalize())
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Games != out[j].Games {
			return out[i].Games > out[j].Games
		}
		if out[i].Wins != out[j].Wins {
			return out[i].Wins > out[j].Wins
		}
		return out[i].Key < out[j].Key
	})
	return out
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}

func formatOptTime(ms uint32) string {
	if ms == 0 {
		return "-"
	}
	return formatGameTime(ms)
}

func formatWinPct(g StatsGroup) string {
	if g.Wins+g.Losses == 0 {
		return "-"
	}
	return fmt.Sprintf("%.1f%%", g.WinRate)
}

func formatOptFloat(v float64) string {
	if v == 0 {
		return "-"
	}
	return fmt.Sprintf("%.0f", math.Round(v))
}

func formatStatsTable(w io.Writer, out StatsOutput) error {
	subject := "All Players"
	if out.Player != "" {
		subject = out.Player
	}
	fmt.Fprintf(w, "Stats for %s (%d matches, %d samples)\n", subject, out.Matches, out.Samples)

	decided := out.Record.Wins + out.Record.Losses
	if decided > 0 {
		fmt.Fprintf(w, "Record:  %dW - %dL - %d? (%.1f%% decided; %d confirmed, %d inferred)\n",
			out.Record.Wins, out.Record.Losses, out.Record.Unknown, out.Record.WinRate, out.Record.Confirmed, out.Record.Inferred)
	} else {
		fmt.Fprintf(w, "Record:  %dW - %dL - %d?\n", out.Record.Wins, out.Record.Losses, out.Record.Unknown)
	}

	apmPart := "-"
	if out.Averages.APM > 0 {
		apmPart = fmt.Sprintf("%.0f (0-5m: %.0f)", math.Round(out.Averages.APM), math.Round(out.Averages.APM5m))
	}
	fmt.Fprintf(w, "Avg:     Duration %s | APM %s | W5m %.1f | U5m %.1f | Upgrades %.1f\n",
		formatOptTime(out.Averages.DurationMS), apmPart, out.Averages.Workers5m, out.Averages.CombatUnits5m, out.Averages.Upgrades)
	fmt.Fprintf(w, "Timings: Altar %s | Hero1 %s | T2 %s | T3 %s | Expo %s\n",
		formatOptTime(out.Averages.AltarMS), formatOptTime(out.Averages.Hero1MS), formatOptTime(out.Averages.Tier2MS), formatOptTime(out.Averages.Tier3MS), formatOptTime(out.Averages.FirstExpoMS))

	if len(out.ByHero) > 0 {
		fmt.Fprintln(w, "\nBY FIRST HERO")
		tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "HERO\tGAMES\tW-L\tWIN%\tAVG H1\tAVG T2\tAVG T3\tAPM")
		for _, g := range out.ByHero {
			fmt.Fprintf(tw, "%s\t%d\t%d-%d\t%s\t%s\t%s\t%s\t%s\n",
				g.Key, g.Games, g.Wins, g.Losses, formatWinPct(g),
				formatOptTime(g.AvgHero1MS), formatOptTime(g.AvgTier2MS), formatOptTime(g.AvgTier3MS), formatOptFloat(g.AvgAPM))
		}
		if err := tw.Flush(); err != nil {
			return err
		}
	}

	if len(out.ByRace) > 0 {
		fmt.Fprintln(w, "\nBY RACE")
		tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "RACE\tGAMES\tW-L\tWIN%\tAPM")
		for _, g := range out.ByRace {
			fmt.Fprintf(tw, "%s\t%d\t%d-%d\t%s\t%s\n",
				g.Key, g.Games, g.Wins, g.Losses, formatWinPct(g), formatOptFloat(g.AvgAPM))
		}
		if err := tw.Flush(); err != nil {
			return err
		}
	}

	if len(out.ByMap) > 0 {
		fmt.Fprintln(w, "\nBY MAP")
		tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "MAP\tGAMES\tW-L\tWIN%")
		for _, g := range out.ByMap {
			fmt.Fprintf(tw, "%s\t%d\t%d-%d\t%s\n",
				g.Key, g.Games, g.Wins, g.Losses, formatWinPct(g))
		}
		if err := tw.Flush(); err != nil {
			return err
		}
	}
	return nil
}

func formatStatsMarkdown(w io.Writer, out StatsOutput) error {
	subject := "All Players"
	if out.Player != "" {
		subject = out.Player
	}
	fmt.Fprintf(w, "## Warcraft III Stats — %s (%d matches)\n\n", subject, out.Matches)
	decided := out.Record.Wins + out.Record.Losses
	if decided > 0 {
		fmt.Fprintf(w, "- **Record:** %dW - %dL - %d? (%.1f%% decided; %d confirmed, %d inferred)\n",
			out.Record.Wins, out.Record.Losses, out.Record.Unknown, out.Record.WinRate, out.Record.Confirmed, out.Record.Inferred)
	} else {
		fmt.Fprintf(w, "- **Record:** %dW - %dL - %d?\n", out.Record.Wins, out.Record.Losses, out.Record.Unknown)
	}
	fmt.Fprintf(w, "- **Averages:** Duration `%s` | APM `%s` | Workers @ 5m `%.1f` | Combat Units @ 5m `%.1f` | Upgrades `%.1f`\n",
		formatOptTime(out.Averages.DurationMS), formatOptFloat(out.Averages.APM), out.Averages.Workers5m, out.Averages.CombatUnits5m, out.Averages.Upgrades)
	fmt.Fprintf(w, "- **Timings:** Altar `%s` | Hero 1 `%s` | Tier 2 `%s` | Tier 3 `%s` | Expo `%s`\n",
		formatOptTime(out.Averages.AltarMS), formatOptTime(out.Averages.Hero1MS), formatOptTime(out.Averages.Tier2MS), formatOptTime(out.Averages.Tier3MS), formatOptTime(out.Averages.FirstExpoMS))

	if len(out.ByHero) > 0 {
		fmt.Fprint(w, "\n### By First Hero\n\n")
		fmt.Fprintln(w, "| Hero | Games | W-L | Win% | Avg H1 | Avg T2 | Avg T3 | APM |")
		fmt.Fprintln(w, "|---|---:|---:|---:|---:|---:|---:|---:|")
		for _, g := range out.ByHero {
			fmt.Fprintf(w, "| %s | %d | %d-%d | %s | %s | %s | %s | %s |\n",
				g.Key, g.Games, g.Wins, g.Losses, formatWinPct(g),
				formatOptTime(g.AvgHero1MS), formatOptTime(g.AvgTier2MS), formatOptTime(g.AvgTier3MS), formatOptFloat(g.AvgAPM))
		}
	}

	if len(out.ByRace) > 0 {
		fmt.Fprint(w, "\n### By Race\n\n")
		fmt.Fprintln(w, "| Race | Games | W-L | Win% | APM |")
		fmt.Fprintln(w, "|---|---:|---:|---:|---:|")
		for _, g := range out.ByRace {
			fmt.Fprintf(w, "| %s | %d | %d-%d | %s | %s |\n",
				g.Key, g.Games, g.Wins, g.Losses, formatWinPct(g), formatOptFloat(g.AvgAPM))
		}
	}

	if len(out.ByMap) > 0 {
		fmt.Fprint(w, "\n### By Map\n\n")
		fmt.Fprintln(w, "| Map | Games | W-L | Win% |")
		fmt.Fprintln(w, "|---|---:|---:|---:|")
		for _, g := range out.ByMap {
			fmt.Fprintf(w, "| %s | %d | %d-%d | %s |\n",
				g.Key, g.Games, g.Wins, g.Losses, formatWinPct(g))
		}
	}
	return nil
}

func formatStatsCSV(w io.Writer, samples []statsSample) error {
	cw := csv.NewWriter(w)
	header := []string{
		"played_at", "format", "map", "duration_ms", "player", "race", "outcome",
		"apm", "apm_5m", "first_hero", "hero1_ms", "altar_ms", "tier2_ms", "tier3_ms",
		"first_expo_ms", "workers_5m", "combat_units_5m", "combat_units_total", "upgrades",
	}
	if err := cw.Write(header); err != nil {
		return err
	}
	for _, s := range samples {
		p := s.player
		h1Name := ""
		var h1MS uint32
		if len(p.Heroes) > 0 {
			h1Name = p.Heroes[0].Name
			h1MS = p.Heroes[0].TimeMS
		}
		row := []string{
			s.match.PlayedAt,
			s.match.Format,
			s.match.Map,
			strconv.FormatUint(uint64(s.match.DurationMS), 10),
			p.Name,
			effectiveRaceOf(p),
			p.Outcome,
			strconv.Itoa(p.APM),
			strconv.Itoa(p.APM5m),
			h1Name,
			strconv.FormatUint(uint64(h1MS), 10),
			strconv.FormatUint(uint64(p.AltarMS), 10),
			strconv.FormatUint(uint64(p.Tier2MS), 10),
			strconv.FormatUint(uint64(p.Tier3MS), 10),
			strconv.FormatUint(uint64(p.FirstExpoMS), 10),
			strconv.Itoa(p.Workers5m),
			strconv.Itoa(p.CombatUnits5m),
			strconv.Itoa(p.CombatUnitsTotal),
			strconv.Itoa(len(p.Upgrades)),
		}
		if err := cw.Write(row); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}
