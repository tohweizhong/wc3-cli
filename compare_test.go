package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

func writeBenchmarkReplay(t *testing.T, path string, altarMS, hero1MS, tier2MS uint32, hh5m int, durationMS uint32) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	players := []synthPlayer{
		{id: 1, name: "ProOrc#1000", team: 0, color: 1, race: 0x02},
		{id: 2, name: "Ally#2000", team: 0, color: 2, race: 0x01},
		{id: 3, name: "EnemyOrc#3000", team: 1, color: 3, race: 0x02},
		{id: 4, name: "EnemyHU#4000", team: 1, color: 4, race: 0x01},
	}
	actions := []synthAction{
		{timeMS: 2000, pid: 1, kind: 0x10, code: "opeo", with7A: true},
		{timeMS: 17000, pid: 1, kind: 0x10, code: "opeo", with7A: true},
		{timeMS: altarMS, pid: 1, kind: 0x11, code: "oalt"},
		{timeMS: 55000, pid: 1, kind: 0x11, code: "obar"},
		{timeMS: hero1MS, pid: 1, kind: 0x10, code: "Ofar", with7A: true},
		{timeMS: tier2MS, pid: 1, kind: 0x10, code: "ostr", with7A: true},
		{timeMS: 380000, pid: 1, kind: 0x10, code: "ofrt", with7A: true},
		{timeMS: 440000, pid: 1, kind: 0x10, code: "Robk", with7A: true},
		// Enemy Orc with slower tech and different hero (Blademaster)
		{timeMS: 12000, pid: 3, kind: 0x11, code: "oalt"},
		{timeMS: 73000, pid: 3, kind: 0x10, code: "Obla", with7A: true},
		{timeMS: 260000, pid: 3, kind: 0x10, code: "ostr", with7A: true},
	}
	for i := 0; i < hh5m; i++ {
		actions = append(actions, synthAction{
			timeMS: uint32(120000 + i*22000),
			pid:    1,
			kind:   0x10,
			code:   "ohun",
			with7A: true,
		})
	}
	sort.SliceStable(actions, func(i, j int) bool {
		return actions[i].timeMS < actions[j].timeMS
	})
	raw := buildSyntheticW3G(t, true, "Maps/(8)Monopoly_S2_v1.5.w3x", players, actions, durationMS)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestBenchmarkBuildShowAndCompareBaseline(t *testing.T) {
	refDir := t.TempDir()
	outFile := filepath.Join(t.TempDir(), "orc-fs.json")

	// Three valid reference replays + one short remake (<5m) that should be filtered out.
	writeBenchmarkReplay(t, filepath.Join(refDir, "gm1.w3g"), 10000, 70000, 150000, 4, 600000)
	writeBenchmarkReplay(t, filepath.Join(refDir, "gm2.w3g"), 12000, 74000, 160000, 6, 620000)
	writeBenchmarkReplay(t, filepath.Join(refDir, "gm3.w3g"), 16000, 80000, 180000, 8, 640000)
	writeBenchmarkReplay(t, filepath.Join(refDir, "remake.w3g"), 9000, 68000, 140000, 1, 180000)

	var stdout, stderr bytes.Buffer
	args := []string{
		"benchmark", "build", refDir,
		"--race", "Orc",
		"--unit", "Headhunter,Berserker",
		"--min-unit", "4",
		"--format", "2v2",
		"--label", "GM Orc HH",
		"--workers", "2",
		"--out", outFile,
	}
	if err := run(args, &stdout, &stderr); err != nil {
		t.Fatalf("benchmark build failed: %v (stderr: %s)", err, stderr.String())
	}

	bench, err := loadBenchmark(outFile)
	if err != nil {
		t.Fatalf("loadBenchmark: %v", err)
	}
	if bench.Samples != 3 || bench.Replays != 3 {
		t.Fatalf("got samples=%d replays=%d, want 3, 3 (non-HH EnemyOrc and short remake must be excluded)", bench.Samples, bench.Replays)
	}
	if bench.Metrics.AltarMS == nil || bench.Metrics.AltarMS.P50 != 12000 {
		t.Errorf("AltarMS P50 = %+v, want 12000", bench.Metrics.AltarMS)
	}
	if bench.Metrics.Hero1MS == nil || bench.Metrics.Hero1MS.P50 != 74000 {
		t.Errorf("Hero1MS P50 = %+v, want 74000", bench.Metrics.Hero1MS)
	}
	if bench.Metrics.CombatUnits5m == nil || bench.Metrics.CombatUnits5m.P50 != 6 {
		t.Errorf("CombatUnits5m P50 = %+v, want 6", bench.Metrics.CombatUnits5m)
	}

	// Verify `wc3 benchmark show`.
	stdout.Reset()
	stderr.Reset()
	if err := run([]string{"benchmark", "show", outFile}, &stdout, &stderr); err != nil {
		t.Fatalf("benchmark show failed: %v", err)
	}
	if !strings.Contains(stdout.String(), "GM Orc HH") || !strings.Contains(stdout.String(), "01:14") {
		t.Errorf("unexpected benchmark show output:\n%s", stdout.String())
	}

	// Compare a slower player replay against the saved benchmark JSON.
	myReplay := filepath.Join(t.TempDir(), "my_game.w3g")
	writeBenchmarkReplay(t, myReplay, 22000, 86000, 155000, 3, 600000)

	stdout.Reset()
	stderr.Reset()
	if err := run([]string{"compare", myReplay, "--a", "proorc", "--baseline", outFile, "--json"}, &stdout, &stderr); err != nil {
		t.Fatalf("compare baseline failed: %v (stderr: %s)", err, stderr.String())
	}
	var cmp compareOutput
	if err := json.Unmarshal(stdout.Bytes(), &cmp); err != nil {
		t.Fatalf("invalid compare JSON: %v\n%s", err, stdout.String())
	}
	if cmp.Mode != "baseline" || cmp.B.Samples != 3 {
		t.Fatalf("unexpected compare baseline header: %+v", cmp)
	}

	rowByMetric := map[string]compareMetricRow{}
	for _, r := range cmp.Rows {
		rowByMetric[r.Metric] = r
	}
	if rowByMetric["Altar"].Delta != "+10s" {
		t.Errorf("Altar delta = %q, want +10s", rowByMetric["Altar"].Delta)
	}
	if rowByMetric["Hero 1"].Delta != "+12s" {
		t.Errorf("Hero 1 delta = %q, want +12s", rowByMetric["Hero 1"].Delta)
	}
	if rowByMetric["Tier 2"].Delta != "-5s" {
		t.Errorf("Tier 2 delta = %q, want -5s", rowByMetric["Tier 2"].Delta)
	}
	if rowByMetric["Combat Units @ 5:00"].Delta != "-3" {
		t.Errorf("Combat Units @ 5:00 delta = %q, want -3", rowByMetric["Combat Units @ 5:00"].Delta)
	}
}

func TestCompareSameReplayAndCrossReplay(t *testing.T) {
	dir := t.TempDir()
	repA := filepath.Join(dir, "gameA.w3g")
	repB := filepath.Join(dir, "gameB.w3g")
	writeBenchmarkReplay(t, repA, 22000, 86000, 160000, 3, 600000)
	writeBenchmarkReplay(t, repB, 10000, 72000, 180000, 6, 600000)

	// Same replay comparison.
	var stdout, stderr bytes.Buffer
	if err := run([]string{"compare", repA, "--a", "proorc", "--b", "enemyorc"}, &stdout, &stderr); err != nil {
		t.Fatalf("compare same replay failed: %v (stderr: %s)", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "ProOrc#1000") || !strings.Contains(stdout.String(), "EnemyOrc#3000") || !strings.Contains(stdout.String(), "+10s") {
		t.Errorf("unexpected same-replay compare table:\n%s", stdout.String())
	}

	// Cross-replay comparison via positional args.
	stdout.Reset()
	stderr.Reset()
	if err := run([]string{"compare", repA, repB, "--a", "proorc", "--b", "proorc", "--json"}, &stdout, &stderr); err != nil {
		t.Fatalf("compare cross replay failed: %v (stderr: %s)", err, stderr.String())
	}
	var cmp compareOutput
	if err := json.Unmarshal(stdout.Bytes(), &cmp); err != nil {
		t.Fatalf("invalid cross-replay JSON: %v", err)
	}
	if cmp.Mode != "cross_replay" {
		t.Errorf("mode = %q, want cross_replay", cmp.Mode)
	}
}

func TestBenchmarkFromHistory(t *testing.T) {
	replayDir := t.TempDir()
	dataDir := t.TempDir()
	repPath := filepath.Join(replayDir, "LastReplay.w3g")
	writeBenchmarkReplay(t, repPath, 15000, 78000, 165000, 5, 600000)
	if err := os.Chtimes(repPath, time.Now(), time.Now()); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	if err := run([]string{"history", "record", repPath, "--data-dir", dataDir}, &stdout, &stderr); err != nil {
		t.Fatalf("history record: %v", err)
	}

	stdout.Reset()
	stderr.Reset()
	if err := run([]string{"benchmark", "build", "--from-history", "--data-dir", dataDir, "--player", "proorc"}, &stdout, &stderr); err != nil {
		t.Fatalf("benchmark build --from-history: %v (stderr: %s)", err, stderr.String())
	}
	var bench Benchmark
	if err := json.Unmarshal(stdout.Bytes(), &bench); err != nil {
		t.Fatalf("invalid benchmark JSON: %v", err)
	}
	if bench.Samples != 1 || bench.Metrics.Hero1MS == nil || bench.Metrics.Hero1MS.P50 != 78000 {
		t.Errorf("unexpected history benchmark: %+v", bench)
	}
}
