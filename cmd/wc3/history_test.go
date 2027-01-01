package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeRichReplayFile(t *testing.T, path string, mapName string, durationMS uint32, modTime time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	players := []synthPlayer{
		{id: 1, name: "OrcPlayer#1234", team: 0, color: 1, race: 0x02},
		{id: 2, name: "RandAlly#1111", team: 0, color: 2, race: 0x20}, // Random -> Human
		{id: 3, name: "EnemyOne#2222", team: 1, color: 3, race: 0x08},
		{id: 4, name: "EnemyTwo#3333", team: 1, color: 4, race: 0x04},
	}
	actions := []synthAction{
		{timeMS: 3000, pid: 1, kind: 0x10, code: "opeo", with7A: true},
		{timeMS: 18000, pid: 1, kind: 0x10, code: "opeo", with7A: true},
		{timeMS: 22000, pid: 1, kind: 0x11, code: "oalt"},
		{timeMS: 64000, pid: 1, kind: 0x11, code: "obar"},
		{timeMS: 86000, pid: 1, kind: 0x10, code: "Ofar", with7A: true},
		{timeMS: 125000, pid: 1, kind: 0x10, code: "ohun", with7A: true},
		{timeMS: 126000, pid: 1, kind: 0x10, code: "ohun", with7A: true},
		{timeMS: 130000, pid: 1, kind: 0x1E, code: "ohun"}, // cancel 1 HH
		{timeMS: 160000, pid: 1, kind: 0x10, code: "ostr", with7A: true},
		{timeMS: 315000, pid: 1, kind: 0x10, code: "Oshd", with7A: true},
		{timeMS: 375000, pid: 1, kind: 0x10, code: "ofrt", with7A: true},
		{timeMS: 420000, pid: 1, kind: 0x10, code: "Robk", with7A: true},
		{timeMS: 480000, pid: 1, kind: 0x11, code: "ogre"},
		{timeMS: 510000, pid: 1, kind: 0x10, code: "otbk", with7A: true},
		// Random player builds Human Peasant + Altar -> effective_race Human
		{timeMS: 4000, pid: 2, kind: 0x10, code: "hpea", with7A: true},
		{timeMS: 20000, pid: 2, kind: 0x11, code: "halt"},
	}
	data := buildSyntheticW3G(t, true, mapName, players, actions, durationMS)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write replay: %v", err)
	}
	if err := os.Chtimes(path, modTime, modTime); err != nil {
		t.Fatalf("chtimes: %v", err)
	}
}

func TestHistoryRecordAndDeduplication(t *testing.T) {
	replayDir := t.TempDir()
	dataDir := t.TempDir()
	replayPath := filepath.Join(replayDir, "LastReplay.w3g")
	modTime := time.Date(2026, 12, 31, 9, 37, 0, 0, time.UTC)
	writeRichReplayFile(t, replayPath, "Maps/Season9/(8)Monopoly_S2_v1.5.w3x", 600000, modTime)

	// Record first time with --archive.
	var stdout, stderr bytes.Buffer
	args := []string{"history", "record", replayPath, "--data-dir", dataDir, "--archive", "--json"}
	if err := run(args, &stdout, &stderr); err != nil {
		t.Fatalf("history record failed: %v (stderr: %s)", err, stderr.String())
	}

	var rec historyRecordOutput
	if err := json.Unmarshal(stdout.Bytes(), &rec); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, stdout.String())
	}
	if !rec.Added {
		t.Fatalf("expected Added=true on first record")
	}
	if rec.Match.SchemaVersion != historySchemaVersion {
		t.Errorf("schema_version = %d, want %d", rec.Match.SchemaVersion, historySchemaVersion)
	}
	if rec.Match.ArchivedFile == "" {
		t.Errorf("expected ArchivedFile to be populated with --archive")
	} else if _, err := os.Stat(rec.Match.ArchivedFile); err != nil {
		t.Errorf("archived file missing at %s: %v", rec.Match.ArchivedFile, err)
	}
	if len(rec.Match.Players) != 4 {
		t.Fatalf("len(players) = %d, want 4", len(rec.Match.Players))
	}

	orc, ok := matchHistoryPlayer(rec.Match.Players, "orcplayer")
	if !ok {
		t.Fatalf("OrcPlayer not found in recorded players")
	}
	if orc.AltarMS != 22000 || orc.FirstProdMS != 64000 || orc.Tier2MS != 160000 || orc.Tier3MS != 375000 || orc.FirstExpoMS != 480000 {
		t.Errorf("unexpected timings: altar=%d prod=%d t2=%d t3=%d expo=%d",
			orc.AltarMS, orc.FirstProdMS, orc.Tier2MS, orc.Tier3MS, orc.FirstExpoMS)
	}
	if orc.Workers5m != 2 || orc.WorkersTotal != 2 {
		t.Errorf("workers = (%d, %d), want (2, 2)", orc.Workers5m, orc.WorkersTotal)
	}
	if orc.CombatUnits5m != 1 || orc.CombatUnitsTotal != 2 || orc.Cancels != 1 {
		t.Errorf("combat/cancels = (5m:%d, total:%d, cancels:%d), want (1, 2, 1)",
			orc.CombatUnits5m, orc.CombatUnitsTotal, orc.Cancels)
	}
	if len(orc.Heroes) != 2 || orc.Heroes[0].Name != "Far Seer" || orc.Heroes[1].Name != "Shadow Hunter" {
		t.Errorf("unexpected heroes: %+v", orc.Heroes)
	}
	if len(orc.Upgrades) != 1 || orc.Upgrades[0].Code != "Robk" {
		t.Errorf("unexpected upgrades: %+v", orc.Upgrades)
	}

	randPlayer, ok := matchHistoryPlayer(rec.Match.Players, "randally")
	if !ok {
		t.Fatalf("RandAlly not found")
	}
	if randPlayer.Race != "Random" || randPlayer.EffectiveRace != "Human" {
		t.Errorf("random player race = (%q, %q), want (Random, Human)", randPlayer.Race, randPlayer.EffectiveRace)
	}

	// Recording the exact same file again must deduplicate.
	stdout.Reset()
	stderr.Reset()
	if err := run(args, &stdout, &stderr); err != nil {
		t.Fatalf("second history record failed: %v", err)
	}
	var rec2 historyRecordOutput
	if err := json.Unmarshal(stdout.Bytes(), &rec2); err != nil {
		t.Fatalf("invalid second JSON: %v", err)
	}
	if rec2.Added {
		t.Errorf("expected Added=false on duplicate record")
	}

	matches, err := loadHistory(historyFilePath(dataDir))
	if err != nil {
		t.Fatalf("loadHistory: %v", err)
	}
	if len(matches) != 1 {
		t.Errorf("history.jsonl has %d matches, want 1", len(matches))
	}
}

func TestHistorySyncRecursiveAndDedup(t *testing.T) {
	replayDir := t.TempDir()
	dataDir := t.TempDir()

	t1 := time.Date(2026, 12, 30, 20, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 12, 31, 9, 37, 0, 0, time.UTC)

	olderAutosave := filepath.Join(replayDir, "Autosaved", "Multiplayer", "Replay_2026_12_30.w3g")
	newerAutosave := filepath.Join(replayDir, "Autosaved", "Multiplayer", "Replay_2026_12_31.w3g")
	lastReplay := filepath.Join(replayDir, "LastReplay.w3g")
	corruptReplay := filepath.Join(replayDir, "Autosaved", "Multiplayer", "Broken.w3g")

	writeRichReplayFile(t, olderAutosave, "Maps/(8)TwilightRuins_LV.w3x", 420000, t1)
	writeRichReplayFile(t, newerAutosave, "Maps/(8)Monopoly_S2_v1.5.w3x", 600000, t2)

	// Make LastReplay.w3g an exact byte duplicate of newerAutosave with the same ModTime.
	rawBytes, err := os.ReadFile(newerAutosave)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lastReplay, rawBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(lastReplay, t2, t2); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(corruptReplay, []byte("not a valid w3g"), 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	args := []string{"history", "sync", "--dir", replayDir, "--data-dir", dataDir, "--json"}
	if err := run(args, &stdout, &stderr); err != nil {
		t.Fatalf("history sync failed: %v (stderr: %s)", err, stderr.String())
	}

	var out historySyncOutput
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		t.Fatalf("invalid sync JSON: %v\n%s", err, stdout.String())
	}
	if out.Scanned != 4 || out.Added != 2 || out.Skipped != 1 || len(out.Errors) != 1 {
		t.Errorf("unexpected sync counts: %+v", out)
	}

	// Verify descriptive autosaved filename won over LastReplay.w3g.
	matches, err := loadHistory(historyFilePath(dataDir))
	if err != nil {
		t.Fatalf("loadHistory: %v", err)
	}
	if len(matches) != 2 {
		t.Fatalf("len(matches) = %d, want 2", len(matches))
	}
	if matches[1].SourceFile != "Replay_2026_12_31.w3g" {
		t.Errorf("newest source_file = %q, want Replay_2026_12_31.w3g", matches[1].SourceFile)
	}

	// Second sync should add 0 new matches.
	stdout.Reset()
	stderr.Reset()
	if err := run(args, &stdout, &stderr); err != nil {
		t.Fatalf("second history sync failed: %v", err)
	}
	var out2 historySyncOutput
	if err := json.Unmarshal(stdout.Bytes(), &out2); err != nil {
		t.Fatalf("invalid second sync JSON: %v", err)
	}
	if out2.Added != 0 || out2.Skipped != 3 || len(out2.Errors) != 1 {
		t.Errorf("unexpected second sync counts: %+v", out2)
	}

	// Verify history list (sorted newest-first) with --player filter.
	stdout.Reset()
	stderr.Reset()
	if err := run([]string{"history", "--data-dir", dataDir, "--player", "orcplayer"}, &stdout, &stderr); err != nil {
		t.Fatalf("history list failed: %v", err)
	}
	listText := stdout.String()
	lines := strings.Split(strings.TrimSpace(listText), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 lines in history list, got %d:\n%s", len(lines), listText)
	}
	if !strings.Contains(lines[0], "Monopoly") || !strings.Contains(lines[1], "TwilightRuins") {
		t.Errorf("expected newest-first ordering, got:\n%s", listText)
	}
	if !strings.Contains(lines[0], "Far Seer@01:26") {
		t.Errorf("expected hero timing in player history list, got:\n%s", lines[0])
	}
}

func TestHistoryPathAndHelp(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("WC3_DATA_DIR", dataDir)

	var stdout, stderr bytes.Buffer
	if err := run([]string{"history", "path"}, &stdout, &stderr); err != nil {
		t.Fatalf("history path failed: %v", err)
	}
	want := filepath.Join(dataDir, historyFileName)
	if got := strings.TrimSpace(stdout.String()); got != want {
		t.Errorf("history path = %q, want %q", got, want)
	}

	stdout.Reset()
	stderr.Reset()
	if err := run([]string{"history", "--help"}, &stdout, &stderr); err != nil {
		t.Fatalf("history --help failed: %v", err)
	}
}

func TestHistorySyncRefreshBackfillsAndPreservesOrphans(t *testing.T) {
	replayDir := t.TempDir()
	dataDir := t.TempDir()

	repPath := filepath.Join(replayDir, "Autosaved", "Multiplayer", "Game1.w3g")
	modTime := time.Date(2026, 12, 31, 9, 37, 0, 0, time.UTC)
	writeRichReplayFile(t, repPath, "Maps/(8)Monopoly_S2_v1.5.w3x", 600000, modTime)

	// Pre-seed history.jsonl with:
	// 1. An older entry for Game1 with stale APM=0 and missing upgrades (simulating pre-APM schema)
	// 2. An orphaned older match whose .w3g file is no longer on disk (must be preserved!)
	id, err := hashFileSHA256(repPath)
	if err != nil {
		t.Fatal(err)
	}
	stale := HistoryMatch{
		SchemaVersion: 1,
		ID:            id,
		PlayedAt:      modTime.Format(time.RFC3339),
		SourceFile:    "LastReplay.w3g",
		ArchivedFile:  "/keep/this/archive.w3g",
		Map:           "(8)Monopoly_S2_v1.5.w3x",
		Format:        "2v2",
		DurationMS:    600000,
		Players:       []HistoryPlayer{{Name: "OrcPlayer#1234", Race: "Orc", Outcome: "unknown", APM: 0}},
	}
	orphan := HistoryMatch{
		SchemaVersion: 1,
		ID:            "orphan-id-no-file-on-disk",
		PlayedAt:      modTime.Add(-24 * time.Hour).Format(time.RFC3339),
		SourceFile:    "DeletedReplay.w3g",
		Map:           "(8)OldMap.w3x",
		Format:        "4v4",
		DurationMS:    500000,
		Players:       []HistoryPlayer{{Name: "OrcPlayer#1234", Race: "Orc", Outcome: "won"}},
	}
	if err := appendHistoryMatch(dataDir, orphan); err != nil {
		t.Fatal(err)
	}
	if err := appendHistoryMatch(dataDir, stale); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	args := []string{"history", "sync", "--refresh", "--dir", replayDir, "--data-dir", dataDir, "--json"}
	if err := run(args, &stdout, &stderr); err != nil {
		t.Fatalf("history sync --refresh failed: %v (stderr: %s)", err, stderr.String())
	}

	var out historySyncOutput
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		t.Fatalf("invalid refresh JSON: %v\n%s", err, stdout.String())
	}
	if out.Scanned != 1 || out.Added != 0 || out.Updated != 1 || out.Skipped != 0 {
		t.Errorf("unexpected refresh counts: %+v", out)
	}

	matches, err := loadHistory(historyFilePath(dataDir))
	if err != nil {
		t.Fatalf("loadHistory: %v", err)
	}
	if len(matches) != 2 {
		t.Fatalf("len(matches) = %d, want 2 (orphan must be preserved)", len(matches))
	}
	if matches[0].ID != "orphan-id-no-file-on-disk" {
		t.Errorf("orphan match was not preserved: %+v", matches[0])
	}
	refreshed := matches[1]
	if refreshed.ArchivedFile != "/keep/this/archive.w3g" {
		t.Errorf("ArchivedFile = %q, want preserved /keep/this/archive.w3g", refreshed.ArchivedFile)
	}
	orc, ok := matchHistoryPlayer(refreshed.Players, "orcplayer")
	if !ok || orc.APM == 0 || orc.AltarMS != 22000 {
		t.Errorf("expected refreshed player metrics (APM>0, AltarMS=22000), got: %+v", orc)
	}
}
