package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"
)

type compareSubject struct {
	Label   string `json:"label"`
	Replay  string `json:"replay,omitempty"`
	Map     string `json:"map,omitempty"`
	Format  string `json:"format,omitempty"`
	Race    string `json:"race,omitempty"`
	Outcome string `json:"outcome,omitempty"`
	Samples int    `json:"samples,omitempty"`
}

type compareMetricRow struct {
	Metric  string `json:"metric"`
	Kind    string `json:"kind"` // "time" or "count"
	A       string `json:"a"`
	B       string `json:"b"`
	BRange  string `json:"b_range,omitempty"`
	Delta   string `json:"delta,omitempty"`
	DeltaMS *int64 `json:"delta_ms,omitempty"`
	DeltaN  *int   `json:"delta_n,omitempty"`
}

type compareOutput struct {
	Mode string             `json:"mode"` // "same_replay", "cross_replay", "baseline"
	A    compareSubject     `json:"a"`
	B    compareSubject     `json:"b"`
	Rows []compareMetricRow `json:"rows"`
}

func runCompare(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("wc3 compare", flag.ContinueOnError)
	flags.SetOutput(stderr)

	dir := flags.String("dir", os.Getenv("WC3_REPLAY_DIR"), "replay directory (default: WC3_REPLAY_DIR or auto-detected)")
	playerAQuery := flags.String("a", os.Getenv("WC3_PLAYER"), "player A name, BattleTag prefix, or substring (default: WC3_PLAYER)")
	playerBQuery := flags.String("b", "", "player B name, BattleTag prefix, or substring (required unless --baseline is set)")
	replayBFlag := flags.String("b-replay", "", "optional second replay file for player B (defaults to second positional arg or same replay)")
	baselinePath := flags.String("baseline", "", "compare player A against a saved benchmark JSON file instead of player B")
	jsonOut := flags.Bool("json", false, "output as JSON")

	reordered := reorderFlags(args, map[string]bool{
		"dir":      true,
		"a":        true,
		"b":        true,
		"b-replay": true,
		"baseline": true,
	})
	if err := flags.Parse(reordered); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	if strings.TrimSpace(*playerAQuery) == "" {
		return fmt.Errorf("--a <player> is required")
	}
	if *baselinePath != "" && *playerBQuery != "" {
		return fmt.Errorf("use either --b <player> or --baseline <file.json>, not both")
	}
	if *baselinePath == "" && strings.TrimSpace(*playerBQuery) == "" {
		return fmt.Errorf("either --b <player> or --baseline <file.json> is required")
	}

	posArgs := flags.Args()
	var replayAArg []string
	if len(posArgs) >= 1 {
		replayAArg = []string{posArgs[0]}
	}
	replayAPath, err := resolveReplayPath(replayAArg, *dir)
	if err != nil {
		return err
	}

	repA, err := parseReplay(replayAPath)
	if err != nil {
		return err
	}
	pA, err := findPlayer(repA.Players, *playerAQuery)
	if err != nil {
		return fmt.Errorf("player A: %w", err)
	}
	hpA := summarizeHistoryPlayer(repA, pA, filterPlayerActions(repA.Actions, pA.ID, 0, false))

	var out compareOutput
	if *baselinePath != "" {
		bench, err := loadBenchmark(expandHome(*baselinePath))
		if err != nil {
			return err
		}
		out = comparePlayerToBenchmark(replayAPath, repA, hpA, bench)
	} else {
		replayBInput := *replayBFlag
		if replayBInput == "" && len(posArgs) >= 2 {
			replayBInput = posArgs[1]
		}

		var replayBPath string
		var repB *Replay
		mode := "same_replay"
		if replayBInput == "" {
			replayBPath = replayAPath
			repB = repA
		} else {
			mode = "cross_replay"
			replayBPath, err = resolveReplayPath([]string{replayBInput}, *dir)
			if err != nil {
				return fmt.Errorf("replay B: %w", err)
			}
			repB, err = parseReplay(replayBPath)
			if err != nil {
				return fmt.Errorf("replay B: %w", err)
			}
		}

		pB, err := findPlayer(repB.Players, *playerBQuery)
		if err != nil {
			return fmt.Errorf("player B: %w", err)
		}
		hpB := summarizeHistoryPlayer(repB, pB, filterPlayerActions(repB.Actions, pB.ID, 0, false))
		out = compareTwoPlayers(mode, replayAPath, repA, hpA, replayBPath, repB, hpB)
	}

	if *jsonOut {
		return writeJSON(stdout, out)
	}
	return formatCompareTable(stdout, out)
}

func displayRace(p HistoryPlayer) string {
	if p.EffectiveRace != "" {
		return fmt.Sprintf("Random(%s)", p.EffectiveRace)
	}
	return p.Race
}

func heroAt(p HistoryPlayer, idx int) (string, uint32) {
	if idx >= len(p.Heroes) {
		return "", 0
	}
	return p.Heroes[idx].Name, p.Heroes[idx].TimeMS
}

func compareTwoPlayers(mode, pathA string, repA *Replay, a HistoryPlayer, pathB string, repB *Replay, b HistoryPlayer) compareOutput {
	rows := []compareMetricRow{
		timeCompareRow("Altar", a.AltarMS, b.AltarMS, "", ""),
		timeCompareRow("First Production", a.FirstProdMS, b.FirstProdMS, "", ""),
	}

	h1A, h1AMS := heroAt(a, 0)
	h1B, h1BMS := heroAt(b, 0)
	rows = append(rows, timeCompareRow("Hero 1", h1AMS, h1BMS, h1A, h1B))

	h2A, h2AMS := heroAt(a, 1)
	h2B, h2BMS := heroAt(b, 1)
	if h2AMS > 0 || h2BMS > 0 {
		rows = append(rows, timeCompareRow("Hero 2", h2AMS, h2BMS, h2A, h2B))
	}

	h3A, h3AMS := heroAt(a, 2)
	h3B, h3BMS := heroAt(b, 2)
	if h3AMS > 0 || h3BMS > 0 {
		rows = append(rows, timeCompareRow("Hero 3", h3AMS, h3BMS, h3A, h3B))
	}

	rows = append(rows,
		timeCompareRow("Tier 2", a.Tier2MS, b.Tier2MS, "", ""),
		timeCompareRow("Tier 3", a.Tier3MS, b.Tier3MS, "", ""),
		timeCompareRow("First Expo", a.FirstExpoMS, b.FirstExpoMS, "", ""),
		countCompareRow("Workers @ 5:00", a.Workers5m, b.Workers5m),
		countCompareRow("Workers (total)", a.WorkersTotal, b.WorkersTotal),
		countCompareRow("Combat Units @ 5:00", a.CombatUnits5m, b.CombatUnits5m),
		countCompareRow("Combat Units (total)", a.CombatUnitsTotal, b.CombatUnitsTotal),
		countCompareRow("Cancels", a.Cancels, b.Cancels),
		countCompareRow("Upgrades", len(a.Upgrades), len(b.Upgrades)),
		countCompareRow("APM", a.APM, b.APM),
		countCompareRow("APM (0-5m)", a.APM5m, b.APM5m),
	)

	return compareOutput{
		Mode: mode,
		A: compareSubject{
			Label:   a.Name,
			Replay:  filepath.Base(pathA),
			Map:     mapBaseName(repA.Map),
			Format:  repA.Format,
			Race:    displayRace(a),
			Outcome: a.Outcome,
		},
		B: compareSubject{
			Label:   b.Name,
			Replay:  filepath.Base(pathB),
			Map:     mapBaseName(repB.Map),
			Format:  repB.Format,
			Race:    displayRace(b),
			Outcome: b.Outcome,
		},
		Rows: rows,
	}
}

func comparePlayerToBenchmark(pathA string, repA *Replay, a HistoryPlayer, bench Benchmark) compareOutput {
	var rows []compareMetricRow

	addTime := func(label string, aMS uint32, aPrefix string, s *StatSummary) {
		if aMS == 0 && s == nil {
			return
		}
		var bMS uint32
		bRange := ""
		if s != nil {
			bMS = uint32(s.P50)
			bRange = fmt.Sprintf("%s-%s", formatGameTime(uint32(s.P25)), formatGameTime(uint32(s.P75)))
		}
		row := timeCompareRow(label, aMS, bMS, aPrefix, "")
		row.BRange = bRange
		rows = append(rows, row)
	}
	addCount := func(label string, aVal int, s *StatSummary) {
		if s == nil {
			return
		}
		row := countCompareRow(label, aVal, int(s.P50))
		row.BRange = fmt.Sprintf("%.0f-%.0f", s.P25, s.P75)
		rows = append(rows, row)
	}

	addTime("Altar", a.AltarMS, "", bench.Metrics.AltarMS)
	addTime("First Production", a.FirstProdMS, "", bench.Metrics.FirstProdMS)

	h1A, h1AMS := heroAt(a, 0)
	addTime("Hero 1", h1AMS, h1A, bench.Metrics.Hero1MS)
	h2A, h2AMS := heroAt(a, 1)
	addTime("Hero 2", h2AMS, h2A, bench.Metrics.Hero2MS)
	h3A, h3AMS := heroAt(a, 2)
	addTime("Hero 3", h3AMS, h3A, bench.Metrics.Hero3MS)

	addTime("Tier 2", a.Tier2MS, "", bench.Metrics.Tier2MS)
	addTime("Tier 3", a.Tier3MS, "", bench.Metrics.Tier3MS)
	addTime("First Expo", a.FirstExpoMS, "", bench.Metrics.FirstExpoMS)

	addCount("Workers @ 5:00", a.Workers5m, bench.Metrics.Workers5m)
	addCount("Workers (total)", a.WorkersTotal, bench.Metrics.WorkersTotal)
	addCount("Combat Units @ 5:00", a.CombatUnits5m, bench.Metrics.CombatUnits5m)
	addCount("Combat Units (total)", a.CombatUnitsTotal, bench.Metrics.CombatUnitsTotal)
	addCount("Cancels", a.Cancels, bench.Metrics.Cancels)
	addCount("Upgrades", len(a.Upgrades), bench.Metrics.UpgradesTotal)
	addCount("APM", a.APM, bench.Metrics.APM)
	addCount("APM (0-5m)", a.APM5m, bench.Metrics.APM5m)

	return compareOutput{
		Mode: "baseline",
		A: compareSubject{
			Label:   a.Name,
			Replay:  filepath.Base(pathA),
			Map:     mapBaseName(repA.Map),
			Format:  repA.Format,
			Race:    displayRace(a),
			Outcome: a.Outcome,
		},
		B: compareSubject{
			Label:   bench.Label,
			Format:  bench.Filters.Format,
			Race:    bench.Filters.Race,
			Samples: bench.Samples,
		},
		Rows: rows,
	}
}

func timeCompareRow(metric string, aMS, bMS uint32, aPrefix, bPrefix string) compareMetricRow {
	row := compareMetricRow{
		Metric: metric,
		Kind:   "time",
		A:      formatLabeledTime(aPrefix, aMS),
		B:      formatLabeledTime(bPrefix, bMS),
	}
	if aMS > 0 && bMS > 0 {
		diff := int64(aMS) - int64(bMS)
		row.DeltaMS = &diff
		row.Delta = formatSignedDurationMS(diff)
	}
	return row
}

func countCompareRow(metric string, aVal, bVal int) compareMetricRow {
	diff := aVal - bVal
	delta := fmt.Sprintf("%+d", diff)
	if diff == 0 {
		delta = "0"
	}
	return compareMetricRow{
		Metric: metric,
		Kind:   "count",
		A:      fmt.Sprintf("%d", aVal),
		B:      fmt.Sprintf("%d", bVal),
		Delta:  delta,
		DeltaN: &diff,
	}
}

func formatLabeledTime(prefix string, ms uint32) string {
	if ms == 0 {
		return "-"
	}
	t := formatGameTime(ms)
	if prefix != "" {
		return fmt.Sprintf("%s (%s)", prefix, t)
	}
	return t
}

func formatSignedDurationMS(diffMS int64) string {
	sign := "+"
	absMS := diffMS
	if diffMS < 0 {
		sign = "-"
		absMS = -diffMS
	}
	totalSec := absMS / 1000
	if totalSec == 0 {
		return "0s"
	}
	min := totalSec / 60
	sec := totalSec % 60
	if min == 0 {
		return fmt.Sprintf("%s%ds", sign, sec)
	}
	return fmt.Sprintf("%s%dm%02ds", sign, min, sec)
}

func formatCompareTable(w io.Writer, out compareOutput) error {
	if out.Mode == "baseline" {
		fmt.Fprintf(w, "Compare: %s (%s, %s, %s) vs. %s (%d samples)\n",
			out.A.Label, out.A.Race, out.A.Map, out.A.Outcome, out.B.Label, out.B.Samples)
	} else {
		fmt.Fprintf(w, "Compare: %s (%s, %s) vs. %s (%s, %s)\n",
			out.A.Label, out.A.Race, out.A.Replay, out.B.Label, out.B.Race, out.B.Replay)
	}

	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	if out.Mode == "baseline" {
		fmt.Fprintf(tw, "METRIC\t%s\tMEDIAN\tP25-P75\tDELTA\n", out.A.Label)
		for _, r := range out.Rows {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", r.Metric, r.A, r.B, r.BRange, r.Delta)
		}
	} else {
		fmt.Fprintf(tw, "METRIC\t%s\t%s\tDELTA (A-B)\n", out.A.Label, out.B.Label)
		for _, r := range out.Rows {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", r.Metric, r.A, r.B, r.Delta)
		}
	}
	return tw.Flush()
}
