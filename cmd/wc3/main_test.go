package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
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
	emptyHome := t.TempDir()
	t.Setenv("WC3_REPLAY_DIR", "")
	t.Setenv("HOME", emptyHome)
	t.Setenv("USERPROFILE", emptyHome)
	t.Setenv("OneDrive", "")

	for _, args := range [][]string{
		{"--help"},
		{"--version"},
		{"version"},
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
		t.Error("expected error when no replay dir can be found and neither --dir nor WC3_REPLAY_DIR is set")
	}
}

func TestDiscoverReplayDirCrossPlatform(t *testing.T) {
	now := time.Now()

	t.Run("darwin picks BattleNet account with newest replay", func(t *testing.T) {
		home := t.TempDir()
		olderDir := filepath.Join(home, "Library", "Application Support", "Warcraft III", "BattleNet", "111111", "Replays")
		newerDir := filepath.Join(home, "Library", "Application Support", "Warcraft III", "BattleNet", "222222", "Replays")
		if err := os.MkdirAll(olderDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(newerDir, 0o755); err != nil {
			t.Fatal(err)
		}
		writeSampleReplayFile(t, olderDir, "LastReplay.w3g", now.Add(-1*time.Hour))
		writeSampleReplayFile(t, newerDir, "LastReplay.w3g", now)

		got, err := discoverReplayDir("darwin", home, "")
		if err != nil {
			t.Fatalf("discoverReplayDir darwin: %v", err)
		}
		if got != newerDir {
			t.Errorf("got %q, want %q", got, newerDir)
		}
	})

	t.Run("darwin falls back to empty existing replay dir", func(t *testing.T) {
		home := t.TempDir()
		emptyDir := filepath.Join(home, "Library", "Application Support", "Warcraft III", "BattleNet", "999999", "Replays")
		if err := os.MkdirAll(emptyDir, 0o755); err != nil {
			t.Fatal(err)
		}

		got, err := discoverReplayDir("darwin", home, "")
		if err != nil {
			t.Fatalf("discoverReplayDir empty: %v", err)
		}
		if got != emptyDir {
			t.Errorf("got %q, want %q", got, emptyDir)
		}
	})

	t.Run("windows detects OneDrive Documents replay dir", func(t *testing.T) {
		home := t.TempDir()
		oneDrive := filepath.Join(home, "OneDrive")
		replayDir := filepath.Join(oneDrive, "Documents", "Warcraft III", "BattleNet", "424242", "Replays")
		if err := os.MkdirAll(replayDir, 0o755); err != nil {
			t.Fatal(err)
		}
		writeSampleReplayFile(t, replayDir, "LastReplay.w3g", now)

		got, err := discoverReplayDir("windows", home, oneDrive)
		if err != nil {
			t.Fatalf("discoverReplayDir windows OneDrive: %v", err)
		}
		if got != replayDir {
			t.Errorf("got %q, want %q", got, replayDir)
		}
	})

	t.Run("linux detects Lutris and Steam Proton replay dirs", func(t *testing.T) {
		home := t.TempDir()
		lutrisDir := filepath.Join(home, "Games", "battlenet", "drive_c", "users", "player", "Documents", "Warcraft III", "BattleNet", "100", "Replays")
		protonDir := filepath.Join(home, ".local", "share", "Steam", "steamapps", "compatdata", "12345", "pfx", "drive_c", "users", "steamuser", "Documents", "Warcraft III", "BattleNet", "200", "Replays")
		if err := os.MkdirAll(lutrisDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(protonDir, 0o755); err != nil {
			t.Fatal(err)
		}
		writeSampleReplayFile(t, lutrisDir, "LastReplay.w3g", now.Add(-2*time.Hour))
		writeSampleReplayFile(t, protonDir, "LastReplay.w3g", now)

		got, err := discoverReplayDir("linux", home, "")
		if err != nil {
			t.Fatalf("discoverReplayDir linux: %v", err)
		}
		if got != protonDir {
			t.Errorf("got %q, want %q", got, protonDir)
		}
	})
}

func TestRunAutoDetectWithoutEnvOrFlag(t *testing.T) {
	home := t.TempDir()
	t.Setenv("WC3_REPLAY_DIR", "")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("OneDrive", "")

	var replayDir string
	switch runtime.GOOS {
	case "darwin":
		replayDir = filepath.Join(home, "Library", "Application Support", "Warcraft III", "BattleNet", "123456789", "Replays")
	default:
		replayDir = filepath.Join(home, "Documents", "Warcraft III", "BattleNet", "123456789", "Replays")
	}
	if err := os.MkdirAll(replayDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeSampleReplayFile(t, replayDir, "LastReplay.w3g", time.Now())

	var stdout, stderr bytes.Buffer
	if err := run([]string{"latest", "--json"}, &stdout, &stderr); err != nil {
		t.Fatalf("auto-detected latest failed: %v (stderr: %s)", err, stderr.String())
	}
	var latest latestOutput
	if err := json.Unmarshal(stdout.Bytes(), &latest); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if latest.Name != "LastReplay.w3g" {
		t.Errorf("name = %q, want LastReplay.w3g", latest.Name)
	}

	stdout.Reset()
	stderr.Reset()
	if err := run([]string{"build", "LastReplay.w3g", "--player", "orcplayer", "--json"}, &stdout, &stderr); err != nil {
		t.Fatalf("auto-detected build failed: %v (stderr: %s)", err, stderr.String())
	}
	var buildOut buildOutput
	if err := json.Unmarshal(stdout.Bytes(), &buildOut); err != nil {
		t.Fatalf("invalid build JSON: %v", err)
	}
	if buildOut.Player.Name != "OrcPlayer#1234" {
		t.Errorf("player = %q, want OrcPlayer#1234", buildOut.Player.Name)
	}

	// Verify WC3_PLAYER removes the need to repeat --player / --a.
	t.Setenv("WC3_PLAYER", "orcplayer")
	stdout.Reset()
	stderr.Reset()
	if err := run([]string{"build", "--json"}, &stdout, &stderr); err != nil {
		t.Fatalf("WC3_PLAYER build failed: %v (stderr: %s)", err, stderr.String())
	}
	var envBuildOut buildOutput
	if err := json.Unmarshal(stdout.Bytes(), &envBuildOut); err != nil {
		t.Fatalf("invalid WC3_PLAYER build JSON: %v", err)
	}
	if envBuildOut.Player.Name != "OrcPlayer#1234" {
		t.Errorf("WC3_PLAYER build player = %q, want OrcPlayer#1234", envBuildOut.Player.Name)
	}
}

func TestRunWatchDetectsNewReplay(t *testing.T) {
	dir := t.TempDir()
	dataDir := t.TempDir()
	t.Setenv("WC3_DATA_DIR", dataDir)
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

	matches, err := loadHistory(historyFilePath(dataDir))
	if err != nil {
		t.Fatalf("loadHistory after watch: %v", err)
	}
	if len(matches) != 1 {
		t.Errorf("expected watch to record 1 match into history.jsonl, got %d", len(matches))
	}
}
