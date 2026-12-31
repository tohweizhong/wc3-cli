package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"text/tabwriter"
	"time"
)

const benchmarkSchemaVersion = 1

// StatSummary holds distribution statistics for a benchmark metric.
type StatSummary struct {
	Count int     `json:"count"`
	P25   float64 `json:"p25"`
	P50   float64 `json:"p50"`
	P75   float64 `json:"p75"`
	Mean  float64 `json:"mean"`
}

// BenchmarkFilters records which slice of replays/players produced a benchmark.
type BenchmarkFilters struct {
	Format      string `json:"format,omitempty"`
	Race        string `json:"race,omitempty"`
	Hero        string `json:"hero,omitempty"`
	Unit        string `json:"unit,omitempty"`
	MinUnit     int    `json:"min_unit,omitempty"`
	Player      string `json:"player,omitempty"`
	MinDuration string `json:"min_duration,omitempty"`
}

// BenchmarkMetrics aggregates timing and volume distributions across samples.
type BenchmarkMetrics struct {
	AltarMS          *StatSummary `json:"altar_ms,omitempty"`
	FirstProdMS      *StatSummary `json:"first_prod_ms,omitempty"`
	Hero1MS          *StatSummary `json:"hero1_ms,omitempty"`
	Hero2MS          *StatSummary `json:"hero2_ms,omitempty"`
	Hero3MS          *StatSummary `json:"hero3_ms,omitempty"`
	Tier2MS          *StatSummary `json:"tier2_ms,omitempty"`
	Tier3MS          *StatSummary `json:"tier3_ms,omitempty"`
	FirstExpoMS      *StatSummary `json:"first_expo_ms,omitempty"`
	Workers5m        *StatSummary `json:"workers_5m,omitempty"`
	WorkersTotal     *StatSummary `json:"workers_total,omitempty"`
	CombatUnits5m    *StatSummary `json:"combat_units_5m,omitempty"`
	CombatUnitsTotal *StatSummary `json:"combat_units_total,omitempty"`
	Cancels          *StatSummary `json:"cancels,omitempty"`
	UpgradesTotal    *StatSummary `json:"upgrades_total,omitempty"`
	APM              *StatSummary `json:"apm,omitempty"`
	APM5m            *StatSummary `json:"apm_5m,omitempty"`
}

// Benchmark is a shareable JSON timing baseline computed from one or more replays.
type Benchmark struct {
	SchemaVersion int              `json:"schema_version"`
	Label         string           `json:"label"`
	CreatedAt     string           `json:"created_at"`
	Replays       int              `json:"replays"`
	Samples       int              `json:"samples"`
	Filters       BenchmarkFilters `json:"filters,omitempty"`
	HeroCounts    map[string]int   `json:"hero_counts,omitempty"`
	UpgradeCounts map[string]int   `json:"upgrade_counts,omitempty"`
	Metrics       BenchmarkMetrics `json:"metrics"`
}

func runBenchmark(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 || isHelpArg(args[0]) {
		printBenchmarkUsage(stderr)
		return nil
	}

	switch args[0] {
	case "build":
		return runBenchmarkBuild(args[1:], stdout, stderr)
	case "show":
		return runBenchmarkShow(args[1:], stdout, stderr)
	default:
		printBenchmarkUsage(stderr)
		return fmt.Errorf("unknown benchmark subcommand %q (expected: build, show)", args[0])
	}
}

func printBenchmarkUsage(w io.Writer) {
	fmt.Fprintln(w, `wc3 benchmark - build and inspect timing baselines from replay folders or history.jsonl

Usage:
  wc3 benchmark build [dir] [flags]   Parse .w3g replays in parallel and compute P25/median/P75 timings
  wc3 benchmark show <file.json>      Display a saved benchmark JSON file as a formatted table

Examples:
  wc3 benchmark build ./benchmarks/replays --race Orc --unit "Headhunter,Berserker" --format 4v4 --out benchmarks/4v4-orc-hh.json
  wc3 benchmark build --from-history --player YourName --format 4v4 --label "My 4v4 Baseline" --out my-4v4.json
  wc3 benchmark show benchmarks/4v4-orc-hh.json`)
}

func runBenchmarkBuild(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("wc3 benchmark build", flag.ContinueOnError)
	flags.SetOutput(stderr)

	dirFlag := flags.String("dir", "", "directory of .w3g replays to scan recursively")
	fromHistory := flags.Bool("from-history", false, "build benchmark from local history.jsonl instead of scanning .w3g files")
	dataDirFlag := flags.String("data-dir", "", "data directory for history.jsonl when --from-history is set")
	formatFilter := flags.String("format", "", "filter matches by format (e.g. 4v4, 2v2, 1v1)")
	raceFilter := flags.String("race", "", "filter players by race (Orc, Human, Undead, Night Elf)")
	heroFilter := flags.String("hero", "", "filter players by first hero name or code (e.g. 'Far Seer' or Ofar)")
	unitFilter := flags.String("unit", "", "filter players by core unit name(s), comma-separated substrings (e.g. 'Headhunter,Berserker')")
	minUnit := flags.Int("min-unit", 3, "minimum combined count of --unit required for a player sample to match")
	playerFilter := flags.String("player", "", "filter to a specific player (exact, BattleTag prefix, or substring)")
	minDuration := flags.Duration("min-duration", 5*time.Minute, "skip matches shorter than this duration (0 to include all)")
	workers := flags.Int("workers", runtime.NumCPU(), "number of parallel replay parser workers")
	label := flags.String("label", "", "human-readable benchmark label")
	outPath := flags.String("out", "", "write benchmark JSON to this file (prints to stdout if omitted)")

	reordered := reorderFlags(args, map[string]bool{
		"dir":          true,
		"data-dir":     true,
		"format":       true,
		"race":         true,
		"hero":         true,
		"unit":         true,
		"min-unit":     true,
		"player":       true,
		"min-duration": true,
		"workers":      true,
		"label":        true,
		"out":          true,
	})
	if err := flags.Parse(reordered); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	if *workers <= 0 {
		*workers = 1
	}

	var matches []HistoryMatch
	var parseErrs []string

	if *fromHistory {
		dataDir, err := resolveDataDir(*dataDirFlag)
		if err != nil {
			return err
		}
		matches, err = loadHistory(historyFilePath(dataDir))
		if err != nil {
			return err
		}
		if len(matches) == 0 {
			return fmt.Errorf("no recorded matches in %s (run \"wc3 history sync\" first)", historyFilePath(dataDir))
		}
	} else {
		scanDir := *dirFlag
		if scanDir == "" && len(flags.Args()) > 0 {
			scanDir = flags.Args()[0]
		}
		if scanDir == "" {
			var err error
			scanDir, err = resolveReplayDir(os.Getenv("WC3_REPLAY_DIR"))
			if err != nil {
				return err
			}
		} else {
			scanDir = expandHome(scanDir)
		}

		var err error
		matches, parseErrs, err = parseReplayDirParallel(scanDir, *workers)
		if err != nil {
			return err
		}
		if len(matches) == 0 {
			return fmt.Errorf("no valid .w3g replays found in %s", scanDir)
		}
	}

	for _, e := range parseErrs {
		fmt.Fprintf(stderr, "warning: %s\n", e)
	}

	filters := BenchmarkFilters{
		Format: strings.TrimSpace(*formatFilter),
		Race:   strings.TrimSpace(*raceFilter),
		Hero:   strings.TrimSpace(*heroFilter),
		Unit:   strings.TrimSpace(*unitFilter),
		Player: strings.TrimSpace(*playerFilter),
	}
	if filters.Unit != "" {
		if *minUnit <= 0 {
			*minUnit = 1
		}
		filters.MinUnit = *minUnit
	}
	if *minDuration > 0 {
		filters.MinDuration = minDuration.String()
	}

	benchLabel := strings.TrimSpace(*label)
	if benchLabel == "" {
		benchLabel = defaultBenchmarkLabel(filters)
	}

	bench := computeBenchmark(matches, filters, *minDuration, benchLabel, time.Now())
	if bench.Samples == 0 {
		return fmt.Errorf("no matching player samples found across %d replays (check --race, --hero, --format, --player, --min-duration)", len(matches))
	}

	if *outPath != "" {
		target := expandHome(*outPath)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return fmt.Errorf("creating output directory: %w", err)
		}
		data, err := json.MarshalIndent(bench, "", "  ")
		if err != nil {
			return fmt.Errorf("encoding benchmark JSON: %w", err)
		}
		data = append(data, '\n')
		if err := os.WriteFile(target, data, 0o644); err != nil {
			return fmt.Errorf("writing benchmark file: %w", err)
		}
		fmt.Fprintf(stdout, "wrote benchmark %q (%d samples from %d replays) -> %s\n",
			bench.Label, bench.Samples, bench.Replays, target)
		return nil
	}

	return writeJSON(stdout, bench)
}

func runBenchmarkShow(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("wc3 benchmark show", flag.ContinueOnError)
	flags.SetOutput(stderr)
	jsonOut := flags.Bool("json", false, "output raw JSON")

	reordered := reorderFlags(args, nil)
	if err := flags.Parse(reordered); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if len(flags.Args()) == 0 {
		return fmt.Errorf("benchmark JSON file required: wc3 benchmark show <file.json>")
	}

	bench, err := loadBenchmark(expandHome(flags.Args()[0]))
	if err != nil {
		return err
	}
	if *jsonOut {
		return writeJSON(stdout, bench)
	}
	return formatBenchmarkTable(stdout, bench)
}

func loadBenchmark(path string) (Benchmark, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Benchmark{}, fmt.Errorf("reading benchmark file: %w", err)
	}
	var bench Benchmark
	if err := json.Unmarshal(data, &bench); err != nil {
		return Benchmark{}, fmt.Errorf("parsing benchmark JSON: %w", err)
	}
	if bench.Samples == 0 {
		return Benchmark{}, fmt.Errorf("benchmark file %s contains 0 samples", path)
	}
	return bench, nil
}

// parseReplayDirParallel recursively scans dir for .w3g files and parses them concurrently
// using a bounded goroutine worker pool, deduplicating identical files by SHA-256 hash.
func parseReplayDirParallel(dir string, numWorkers int) ([]HistoryMatch, []string, error) {
	var paths []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if strings.ToLower(filepath.Ext(d.Name())) == ".w3g" {
			paths = append(paths, path)
		}
		return nil
	})
	if err != nil {
		return nil, nil, fmt.Errorf("scanning replay directory: %w", err)
	}
	sort.Strings(paths)
	if len(paths) == 0 {
		return nil, nil, nil
	}

	if numWorkers > len(paths) {
		numWorkers = len(paths)
	}

	type parseResult struct {
		match HistoryMatch
		err   string
	}

	jobs := make(chan string, len(paths))
	results := make(chan parseResult, len(paths))

	var wg sync.WaitGroup
	now := time.Now()
	for i := 0; i < numWorkers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for path := range jobs {
				info, err := os.Stat(path)
				if err != nil {
					results <- parseResult{err: fmt.Sprintf("%s: %v", filepath.Base(path), err)}
					continue
				}
				rep, err := parseReplay(path)
				if err != nil {
					results <- parseResult{err: fmt.Sprintf("%s: %v", filepath.Base(path), err)}
					continue
				}
				match, err := buildHistoryMatch(path, info, rep, now)
				if err != nil {
					results <- parseResult{err: fmt.Sprintf("%s: %v", filepath.Base(path), err)}
					continue
				}
				results <- parseResult{match: match}
			}
		}()
	}

	for _, p := range paths {
		jobs <- p
	}
	close(jobs)

	go func() {
		wg.Wait()
		close(results)
	}()

	seen := make(map[string]bool)
	var matches []HistoryMatch
	var parseErrs []string

	for res := range results {
		if res.err != "" {
			parseErrs = append(parseErrs, res.err)
			continue
		}
		if res.match.ID != "" {
			if seen[res.match.ID] {
				continue
			}
			seen[res.match.ID] = true
		}
		matches = append(matches, res.match)
	}

	sort.Slice(matches, func(i, j int) bool {
		if matches[i].PlayedAt != matches[j].PlayedAt {
			return matches[i].PlayedAt < matches[j].PlayedAt
		}
		return matches[i].ID < matches[j].ID
	})
	sort.Strings(parseErrs)
	return matches, parseErrs, nil
}

func computeBenchmark(matches []HistoryMatch, filters BenchmarkFilters, minDuration time.Duration, label string, now time.Time) Benchmark {
	var (
		altarMS          []float64
		firstProdMS      []float64
		hero1MS          []float64
		hero2MS          []float64
		hero3MS          []float64
		tier2MS          []float64
		tier3MS          []float64
		firstExpoMS      []float64
		workers5m        []float64
		workersTotal     []float64
		combatUnits5m    []float64
		combatUnitsTotal []float64
		cancels          []float64
		upgradesTotal    []float64
		apms             []float64
		apm5ms           []float64
	)

	heroCounts := map[string]int{}
	upgradeCounts := map[string]int{}
	matchedReplays := 0
	samples := 0
	minDurationMS := uint32(0)
	if minDuration > 0 {
		minDurationMS = uint32(minDuration.Milliseconds())
	}

	for _, m := range matches {
		if minDurationMS > 0 && m.DurationMS < minDurationMS {
			continue
		}
		if filters.Format != "" && !strings.EqualFold(m.Format, filters.Format) {
			continue
		}

		replayMatched := false
		for _, p := range m.Players {
			if p.Computer {
				continue
			}
			if !playerMatchesBenchmarkFilters(p, filters) {
				continue
			}
			replayMatched = true
			samples++

			if p.AltarMS > 0 {
				altarMS = append(altarMS, float64(p.AltarMS))
			}
			if p.FirstProdMS > 0 {
				firstProdMS = append(firstProdMS, float64(p.FirstProdMS))
			}
			if len(p.Heroes) >= 1 {
				hero1MS = append(hero1MS, float64(p.Heroes[0].TimeMS))
			}
			if len(p.Heroes) >= 2 {
				hero2MS = append(hero2MS, float64(p.Heroes[1].TimeMS))
			}
			if len(p.Heroes) >= 3 {
				hero3MS = append(hero3MS, float64(p.Heroes[2].TimeMS))
			}
			for _, h := range p.Heroes {
				heroCounts[h.Name]++
			}
			if p.Tier2MS > 0 {
				tier2MS = append(tier2MS, float64(p.Tier2MS))
			}
			if p.Tier3MS > 0 {
				tier3MS = append(tier3MS, float64(p.Tier3MS))
			}
			if p.FirstExpoMS > 0 {
				firstExpoMS = append(firstExpoMS, float64(p.FirstExpoMS))
			}

			workers5m = append(workers5m, float64(p.Workers5m))
			workersTotal = append(workersTotal, float64(p.WorkersTotal))
			combatUnits5m = append(combatUnits5m, float64(p.CombatUnits5m))
			combatUnitsTotal = append(combatUnitsTotal, float64(p.CombatUnitsTotal))
			cancels = append(cancels, float64(p.Cancels))
			upgradesTotal = append(upgradesTotal, float64(len(p.Upgrades)))
			if p.APM > 0 {
				apms = append(apms, float64(p.APM))
			}
			if p.APM5m > 0 {
				apm5ms = append(apm5ms, float64(p.APM5m))
			}

			seenUpgrade := map[string]bool{}
			for _, u := range p.Upgrades {
				if !seenUpgrade[u.Name] {
					seenUpgrade[u.Name] = true
					upgradeCounts[u.Name]++
				}
			}
		}
		if replayMatched {
			matchedReplays++
		}
	}

	if len(heroCounts) == 0 {
		heroCounts = nil
	}
	if len(upgradeCounts) == 0 {
		upgradeCounts = nil
	}

	return Benchmark{
		SchemaVersion: benchmarkSchemaVersion,
		Label:         label,
		CreatedAt:     now.UTC().Format(time.RFC3339),
		Replays:       matchedReplays,
		Samples:       samples,
		Filters:       filters,
		HeroCounts:    heroCounts,
		UpgradeCounts: upgradeCounts,
		Metrics: BenchmarkMetrics{
			AltarMS:          summarizeFloatStats(altarMS),
			FirstProdMS:      summarizeFloatStats(firstProdMS),
			Hero1MS:          summarizeFloatStats(hero1MS),
			Hero2MS:          summarizeFloatStats(hero2MS),
			Hero3MS:          summarizeFloatStats(hero3MS),
			Tier2MS:          summarizeFloatStats(tier2MS),
			Tier3MS:          summarizeFloatStats(tier3MS),
			FirstExpoMS:      summarizeFloatStats(firstExpoMS),
			Workers5m:        summarizeFloatStats(workers5m),
			WorkersTotal:     summarizeFloatStats(workersTotal),
			CombatUnits5m:    summarizeFloatStats(combatUnits5m),
			CombatUnitsTotal: summarizeFloatStats(combatUnitsTotal),
			Cancels:          summarizeFloatStats(cancels),
			UpgradesTotal:    summarizeFloatStats(upgradesTotal),
			APM:              summarizeFloatStats(apms),
			APM5m:            summarizeFloatStats(apm5ms),
		},
	}
}

func playerMatchesBenchmarkFilters(p HistoryPlayer, f BenchmarkFilters) bool {
	if f.Race != "" {
		race := p.Race
		if p.EffectiveRace != "" {
			race = p.EffectiveRace
		}
		if !strings.EqualFold(race, f.Race) {
			return false
		}
	}
	if f.Hero != "" {
		if len(p.Heroes) == 0 {
			return false
		}
		q := strings.ToLower(f.Hero)
		h := p.Heroes[0]
		if !strings.EqualFold(h.Name, f.Hero) && !strings.EqualFold(h.Code, f.Hero) && !strings.Contains(strings.ToLower(h.Name), q) {
			return false
		}
	}
	if f.Unit != "" {
		minCount := f.MinUnit
		if minCount <= 0 {
			minCount = 1
		}
		if matchingUnitCount(p.UnitCounts, f.Unit) < minCount {
			return false
		}
	}
	if f.Player != "" {
		if _, ok := matchHistoryPlayer([]HistoryPlayer{p}, f.Player); !ok {
			return false
		}
	}
	return true
}

func matchingUnitCount(unitCounts map[string]int, query string) int {
	if len(unitCounts) == 0 {
		return 0
	}
	var needles []string
	for _, part := range strings.Split(query, ",") {
		p := strings.ToLower(strings.TrimSpace(part))
		if p != "" {
			needles = append(needles, p)
		}
	}
	if len(needles) == 0 {
		return 0
	}
	total := 0
	for name, count := range unitCounts {
		lowerName := strings.ToLower(name)
		for _, n := range needles {
			if strings.Contains(lowerName, n) {
				total += count
				break
			}
		}
	}
	return total
}

func defaultBenchmarkLabel(f BenchmarkFilters) string {
	var parts []string
	if f.Format != "" {
		parts = append(parts, f.Format)
	}
	if f.Race != "" {
		parts = append(parts, f.Race)
	}
	if f.Unit != "" {
		parts = append(parts, f.Unit)
	}
	if f.Hero != "" {
		parts = append(parts, f.Hero)
	}
	if f.Player != "" {
		parts = append(parts, f.Player)
	}
	if len(parts) == 0 {
		return "All Replays Baseline"
	}
	return strings.Join(parts, " ") + " Baseline"
}

func summarizeFloatStats(vals []float64) *StatSummary {
	if len(vals) == 0 {
		return nil
	}
	cp := make([]float64, len(vals))
	copy(cp, vals)
	sort.Float64s(cp)

	sum := 0.0
	for _, v := range cp {
		sum += v
	}
	return &StatSummary{
		Count: len(cp),
		P25:   math.Round(percentileSorted(cp, 0.25)),
		P50:   math.Round(percentileSorted(cp, 0.50)),
		P75:   math.Round(percentileSorted(cp, 0.75)),
		Mean:  math.Round(sum / float64(len(cp))),
	}
}

func percentileSorted(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	if len(sorted) == 1 {
		return sorted[0]
	}
	pos := p * float64(len(sorted)-1)
	lo := int(math.Floor(pos))
	hi := int(math.Ceil(pos))
	if lo == hi {
		return sorted[lo]
	}
	frac := pos - float64(lo)
	return sorted[lo]*(1-frac) + sorted[hi]*frac
}

func formatBenchmarkTable(w io.Writer, b Benchmark) error {
	fmt.Fprintf(w, "%s (%d samples across %d replays)\n", b.Label, b.Samples, b.Replays)
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "METRIC\tP25\tMEDIAN\tP75\tSAMPLES")

	writeTime := func(name string, s *StatSummary) {
		if s == nil {
			return
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%d/%d\n",
			name,
			formatGameTime(uint32(s.P25)),
			formatGameTime(uint32(s.P50)),
			formatGameTime(uint32(s.P75)),
			s.Count, b.Samples)
	}
	writeCount := func(name string, s *StatSummary) {
		if s == nil {
			return
		}
		fmt.Fprintf(tw, "%s\t%.0f\t%.0f\t%.0f\t%d/%d\n",
			name, s.P25, s.P50, s.P75, s.Count, b.Samples)
	}

	writeTime("Altar", b.Metrics.AltarMS)
	writeTime("First Production", b.Metrics.FirstProdMS)
	writeTime("Hero 1", b.Metrics.Hero1MS)
	writeTime("Hero 2", b.Metrics.Hero2MS)
	writeTime("Hero 3", b.Metrics.Hero3MS)
	writeTime("Tier 2", b.Metrics.Tier2MS)
	writeTime("Tier 3", b.Metrics.Tier3MS)
	writeTime("First Expo", b.Metrics.FirstExpoMS)
	writeCount("Workers @ 5:00", b.Metrics.Workers5m)
	writeCount("Workers (total)", b.Metrics.WorkersTotal)
	writeCount("Combat Units @ 5:00", b.Metrics.CombatUnits5m)
	writeCount("Combat Units (total)", b.Metrics.CombatUnitsTotal)
	writeCount("Cancels", b.Metrics.Cancels)
	writeCount("Upgrades", b.Metrics.UpgradesTotal)
	writeCount("APM", b.Metrics.APM)
	writeCount("APM (0-5m)", b.Metrics.APM5m)
	return tw.Flush()
}
