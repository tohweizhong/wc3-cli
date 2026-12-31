package main

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStatsFromHistoryAndExports(t *testing.T) {
	dataDir := t.TempDir()

	matches := []HistoryMatch{
		{
			SchemaVersion: historySchemaVersion,
			ID:            "m1",
			PlayedAt:      time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC).Format(time.RFC3339),
			Map:           "(8)Monopoly_S2_v1.5.w3x",
			Format:        "4v4",
			DurationMS:    1000000,
			Players: []HistoryPlayer{
				{
					Name: "HeroUser#1111", Race: "Orc", Outcome: "won", APM: 100, APM5m: 90,
					AltarMS: 10000, Tier2MS: 160000, Tier3MS: 360000, Workers5m: 10, CombatUnits5m: 6,
					Heroes: []HistoryTimedCode{{Code: "Ofar", Name: "Far Seer", TimeMS: 72000}},
				},
			},
		},
		{
			SchemaVersion: historySchemaVersion,
			ID:            "m2",
			PlayedAt:      time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC).Format(time.RFC3339),
			Map:           "(8)Sanctuary_LV_S2.w3x",
			Format:        "4v4",
			DurationMS:    1200000,
			Players: []HistoryPlayer{
				{
					Name: "HeroUser#1111", Race: "Orc", Outcome: "likely_lost", APM: 80, APM5m: 70,
					AltarMS: 20000, Tier2MS: 180000, Workers5m: 8, CombatUnits5m: 4,
					Heroes: []HistoryTimedCode{{Code: "Otch", Name: "Tauren Chieftain", TimeMS: 80000}},
				},
			},
		},
		{
			SchemaVersion: historySchemaVersion,
			ID:            "m3",
			PlayedAt:      time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC).Format(time.RFC3339),
			Map:           "(8)Sanctuary_LV_S2.w3x",
			Format:        "4v4",
			DurationMS:    1100000,
			Players: []HistoryPlayer{
				{
					Name: "HeroUser#1111", Race: "Random", EffectiveRace: "Orc", Outcome: "likely_won", APM: 120, APM5m: 110,
					AltarMS: 15000, Tier2MS: 170000, Tier3MS: 380000, Workers5m: 9, CombatUnits5m: 5,
					Heroes: []HistoryTimedCode{{Code: "Ofar", Name: "Far Seer", TimeMS: 76000}},
				},
			},
		},
		{
			// Short remake (<5m) should be excluded by default --min-duration 5m
			SchemaVersion: historySchemaVersion,
			ID:            "m_short",
			PlayedAt:      time.Date(2026, 12, 31, 11, 0, 0, 0, time.UTC).Format(time.RFC3339),
			Map:           "(8)Battleground_LV.w3x",
			Format:        "4v4",
			DurationMS:    30000,
			Players: []HistoryPlayer{
				{Name: "HeroUser#1111", Race: "Orc", Outcome: "likely_lost"},
			},
		},
	}

	for _, m := range matches {
		if err := appendHistoryMatch(dataDir, m); err != nil {
			t.Fatalf("appendHistoryMatch: %v", err)
		}
	}

	// JSON output test
	var stdout, stderr bytes.Buffer
	if err := run([]string{"stats", "--data-dir", dataDir, "--player", "herouser", "--json"}, &stdout, &stderr); err != nil {
		t.Fatalf("stats --json failed: %v (stderr: %s)", err, stderr.String())
	}
	var out StatsOutput
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		t.Fatalf("invalid stats JSON: %v\n%s", err, stdout.String())
	}
	if out.Matches != 3 || out.Record.Wins != 2 || out.Record.Losses != 1 || out.Record.Confirmed != 1 || out.Record.Inferred != 2 {
		t.Fatalf("unexpected record: %+v", out.Record)
	}
	if out.Record.WinRate != 66.7 {
		t.Errorf("win_rate = %.1f, want 66.7", out.Record.WinRate)
	}
	if out.Averages.APM != 100.0 || out.Averages.AltarMS != 15000 {
		t.Errorf("unexpected averages: %+v", out.Averages)
	}
	if len(out.ByHero) != 2 || out.ByHero[0].Key != "Far Seer" || out.ByHero[0].Games != 2 || out.ByHero[0].WinRate != 100.0 {
		t.Errorf("unexpected ByHero: %+v", out.ByHero)
	}
	if len(out.ByRace) != 1 || out.ByRace[0].Key != "Orc" || out.ByRace[0].Games != 3 {
		t.Errorf("expected Random(Orc) grouped under Orc in ByRace, got: %+v", out.ByRace)
	}

	// --last 2 should pick only the 2 most recent valid matches (m3 and m2 -> 1W 1L = 50%)
	stdout.Reset()
	stderr.Reset()
	if err := run([]string{"stats", "--data-dir", dataDir, "--player", "herouser", "--last", "2", "--json"}, &stdout, &stderr); err != nil {
		t.Fatalf("stats --last 2 failed: %v", err)
	}
	var lastOut StatsOutput
	if err := json.Unmarshal(stdout.Bytes(), &lastOut); err != nil {
		t.Fatalf("invalid --last JSON: %v", err)
	}
	if lastOut.Matches != 2 || lastOut.Record.WinRate != 50.0 {
		t.Errorf("unexpected --last 2 result: matches=%d winrate=%.1f", lastOut.Matches, lastOut.Record.WinRate)
	}

	// Markdown export
	stdout.Reset()
	stderr.Reset()
	if err := run([]string{"stats", "--data-dir", dataDir, "--player", "herouser", "--md"}, &stdout, &stderr); err != nil {
		t.Fatalf("stats --md failed: %v", err)
	}
	if !strings.Contains(stdout.String(), "## Warcraft III Stats") || !strings.Contains(stdout.String(), "| Far Seer |") {
		t.Errorf("unexpected --md output:\n%s", stdout.String())
	}

	// CSV export
	stdout.Reset()
	stderr.Reset()
	if err := run([]string{"stats", "--data-dir", dataDir, "--player", "herouser", "--csv"}, &stdout, &stderr); err != nil {
		t.Fatalf("stats --csv failed: %v", err)
	}
	rows, err := csv.NewReader(strings.NewReader(stdout.String())).ReadAll()
	if err != nil {
		t.Fatalf("invalid CSV: %v", err)
	}
	if len(rows) != 4 { // header + 3 valid matches
		t.Errorf("CSV row count = %d, want 4", len(rows))
	}
}

func TestStatsFromReplayDir(t *testing.T) {
	dir := t.TempDir()
	writeBenchmarkReplay(t, filepath.Join(dir, "g1.w3g"), 10000, 70000, 150000, 4, 600000)
	writeBenchmarkReplay(t, filepath.Join(dir, "g2.w3g"), 14000, 76000, 170000, 6, 620000)

	var stdout, stderr bytes.Buffer
	if err := run([]string{"stats", "--dir", dir, "--player", "proorc"}, &stdout, &stderr); err != nil {
		t.Fatalf("stats --dir failed: %v (stderr: %s)", err, stderr.String())
	}
	text := stdout.String()
	if !strings.Contains(text, "ProOrc#1000 (2 matches, 2 samples)") || !strings.Contains(text, "Far Seer") {
		t.Errorf("unexpected stats --dir output:\n%s", text)
	}
}
