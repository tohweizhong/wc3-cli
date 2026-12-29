package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeSampleReplayFile(t *testing.T, dir, name string, modTime time.Time) string {
	t.Helper()
	players := []synthPlayer{
		{id: 1, name: "OrcPlayer#1234", team: 0, color: 1, race: 0x02},
		{id: 2, name: "Ally#1111", team: 0, color: 2, race: 0x01},
		{id: 3, name: "EnemyOne#2222", team: 1, color: 3, race: 0x08},
		{id: 4, name: "EnemyTwo#3333", team: 1, color: 4, race: 0x04},
	}
	actions := []synthAction{
		{timeMS: 3000, pid: 1, kind: 0x10, code: "opeo", with7A: true},
		{timeMS: 22000, pid: 1, kind: 0x11, code: "oalt"},
		{timeMS: 35000, pid: 1, kind: 0x11, code: "otrb"},
		{timeMS: 51000, pid: 1, kind: 0x11, code: "ofor"},
		{timeMS: 67000, pid: 1, kind: 0x11, code: "obar"},
		{timeMS: 86000, pid: 1, kind: 0x10, code: "Otch", with7A: true},
		{timeMS: 130000, pid: 1, kind: 0x10, code: "ohun", with7A: true},
		{timeMS: 180000, pid: 1, kind: 0x10, code: "ostr", with7A: true},
		{timeMS: 360000, pid: 1, kind: 0x10, code: "Robk", with7A: true}, // 6m (excluded by 5m)
	}
	data := buildSyntheticW3G(t, true, "Maps/Season9/(8)TwilightRuins_LV.w3x", players, actions, 420000)
	fullPath := filepath.Join(dir, name)
	if err := os.WriteFile(fullPath, data, 0o600); err != nil {
		t.Fatalf("write replay: %v", err)
	}
	if err := os.Chtimes(fullPath, modTime, modTime); err != nil {
		t.Fatalf("chtimes: %v", err)
	}
	return fullPath
}

func TestRunLatestJSONAndEnvFallback(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	writeSampleReplayFile(t, dir, "OldReplay.w3g", now.Add(-10*time.Minute))
	writeSampleReplayFile(t, dir, "LastReplay.w3g", now)

	t.Setenv("WC3_REPLAY_DIR", dir)

	var stdout, stderr bytes.Buffer
	if err := run([]string{"latest", "--json"}, &stdout, &stderr); err != nil {
		t.Fatalf("run latest: %v (stderr: %s)", err, stderr.String())
	}

	var out latestOutput
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, stdout.String())
	}
	if out.Name != "LastReplay.w3g" {
		t.Errorf("name = %q, want LastReplay.w3g", out.Name)
	}
	if out.Format != "2v2" {
		t.Errorf("format = %q, want 2v2", out.Format)
	}
	if len(out.Players) != 4 {
		t.Errorf("len(players) = %d, want 4", len(out.Players))
	}
}

func TestRunBuildPositionalBeforeFlags(t *testing.T) {
	dir := t.TempDir()
	replayPath := writeSampleReplayFile(t, dir, "LastReplay.w3g", time.Now())

	var stdout, stderr bytes.Buffer
	// Target shape: wc3 build LastReplay.w3g --player Name --until 5m --json
	args := []string{"build", replayPath, "--player", "orcplayer", "--until", "5m", "--json"}
	if err := run(args, &stdout, &stderr); err != nil {
		t.Fatalf("run build: %v (stderr: %s)", err, stderr.String())
	}

	var out buildOutput
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, stdout.String())
	}
	if out.Player.Name != "OrcPlayer#1234" {
		t.Errorf("player = %q, want OrcPlayer#1234", out.Player.Name)
	}
	if out.Milestones.FirstHero != "Tauren Chieftain" {
		t.Errorf("first hero = %q, want Tauren Chieftain", out.Milestones.FirstHero)
	}
	if len(out.Actions) != 8 {
		t.Errorf("len(actions) = %d, want 8 (6m Berserker Upgrade should be excluded)", len(out.Actions))
	}
}

func TestRunBuildBareFilenameViaEnvDir(t *testing.T) {
	dir := t.TempDir()
	writeSampleReplayFile(t, dir, "LastReplay.w3g", time.Now())
	t.Setenv("WC3_REPLAY_DIR", dir)

	var stdout, stderr bytes.Buffer
	args := []string{"build", "LastReplay.w3g", "--player", "orcplayer", "--until", "0"}
	if err := run(args, &stdout, &stderr); err != nil {
		t.Fatalf("run build bare filename: %v", err)
	}
	if !strings.Contains(stdout.String(), "Berserker Upgrade") {
		t.Errorf("expected full-game build output to include Berserker Upgrade, got:\n%s", stdout.String())
	}
}

func TestRunHelpAndErrors(t *testing.T) {
	t.Setenv("WC3_REPLAY_DIR", "")

	for _, args := range [][]string{
		{"--help"},
		{"latest", "--help"},
		{"build", "--help"},
		{"watch", "--help"},
	} {
		var stdout, stderr bytes.Buffer
		if err := run(args, &stdout, &stderr); err != nil {
			t.Errorf("run(%v) returned error: %v", args, err)
		}
	}

	var stdout, stderr bytes.Buffer
	if err := run([]string{"latest"}, &stdout, &stderr); err == nil {
		t.Error("expected error when neither --dir nor WC3_REPLAY_DIR is set")
	}
}

func TestRunWatchDetectsNewReplay(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	var stdout, stderr bytes.Buffer
	done := make(chan error, 1)
	go func() {
		done <- runWithContext(ctx, []string{
			"watch",
			"--dir", dir,
			"--player", "orcplayer",
			"--until", "5m",
			"--interval", "20ms",
			"--once",
			"--json",
		}, &stdout, &stderr)
	}()

	time.Sleep(50 * time.Millisecond)
	writeSampleReplayFile(t, dir, "LastReplay.w3g", time.Now())

	if err := <-done; err != nil {
		t.Fatalf("watch error: %v (stderr: %s)", err, stderr.String())
	}

	var out buildOutput
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		t.Fatalf("watch output not valid JSON: %v\n%s", err, stdout.String())
	}
	if out.Name != "LastReplay.w3g" || out.Player.Name != "OrcPlayer#1234" {
		t.Errorf("unexpected watch output: %+v", out)
	}
}
