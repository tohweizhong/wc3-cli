package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

type latestOutput struct {
	Name              string   `json:"name"`
	Path              string   `json:"path"`
	SizeBytes         int64    `json:"size_bytes"`
	ModTime           string   `json:"mod_time"`
	Version           uint32   `json:"version"`
	Build             uint16   `json:"build"`
	BlockCount        uint32   `json:"block_count"`
	DecompressedBytes int      `json:"decompressed_bytes"`
	Map               string   `json:"map"`
	Format            string   `json:"format"`
	Duration          string   `json:"duration"`
	DurationMS        uint32   `json:"duration_ms"`
	Players           []Player `json:"players"`
}

type buildPlayerInfo struct {
	ID      uint8  `json:"id"`
	Name    string `json:"name"`
	Race    string `json:"race"`
	Team    int    `json:"team"`
	Outcome string `json:"outcome"`
}

type buildMilestones struct {
	FirstHero      string         `json:"first_hero,omitempty"`
	FirstHeroAt    string         `json:"first_hero_at,omitempty"`
	Tier2At        string         `json:"tier2_at,omitempty"`
	Tier3At        string         `json:"tier3_at,omitempty"`
	BuildingCounts map[string]int `json:"building_counts,omitempty"`
	UnitCounts     map[string]int `json:"unit_counts,omitempty"`
}

type buildOutput struct {
	Name       string          `json:"name"`
	Path       string          `json:"path"`
	Map        string          `json:"map"`
	Format     string          `json:"format"`
	Version    uint32          `json:"version"`
	Build      uint16          `json:"build"`
	Duration   string          `json:"duration"`
	DurationMS uint32          `json:"duration_ms"`
	Until      string          `json:"until"`
	Player     buildPlayerInfo `json:"player"`
	Milestones buildMilestones `json:"milestones"`
	Actions    []BuildAction   `json:"actions"`
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := runWithContext(ctx, os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	return runWithContext(context.Background(), args, stdout, stderr)
}

func runWithContext(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 || isHelpArg(args[0]) {
		printRootUsage(stderr)
		return nil
	}

	switch args[0] {
	case "latest":
		return runLatest(args[1:], stdout, stderr)
	case "build":
		return runBuild(args[1:], stdout, stderr)
	case "watch":
		return runWatch(ctx, args[1:], stdout, stderr)
	default:
		printRootUsage(stderr)
		return fmt.Errorf("unknown command %q (expected: latest, build, watch)", args[0])
	}
}

func isHelpArg(s string) bool {
	return s == "-h" || s == "--help" || s == "help"
}

func printRootUsage(w io.Writer) {
	fmt.Fprintln(w, `wc3 - read-only Warcraft III (.w3g) replay inspector

Usage:
  wc3 <command> [flags]

Commands:
  latest   Show summary and players for the newest .w3g replay
  build    Show a player's build order up to a time cutoff
  watch    Poll a replay folder and inspect new replays as games finish

Environment:
  WC3_REPLAY_DIR   Default replay folder when --dir is not specified

Run "wc3 <command> --help" for command flags.`)
}

func runLatest(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("wc3 latest", flag.ContinueOnError)
	fs.SetOutput(stderr)

	dir := fs.String("dir", os.Getenv("WC3_REPLAY_DIR"), "directory to search for .w3g files")
	jsonOut := fs.Bool("json", false, "output as JSON")

	reordered := reorderFlags(args, map[string]bool{"dir": true})
	if err := fs.Parse(reordered); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	if *dir == "" {
		return fmt.Errorf("replay directory required: pass --dir or set WC3_REPLAY_DIR")
	}

	newest, err := findNewestReplay(*dir)
	if err != nil {
		return err
	}

	replayPath := filepath.Join(*dir, newest.Name())
	return emitLatest(replayPath, newest, *jsonOut, stdout)
}

func emitLatest(replayPath string, info os.FileInfo, jsonOut bool, stdout io.Writer) error {
	rep, err := parseReplay(replayPath)
	if err != nil {
		return err
	}

	out := latestOutput{
		Name:              info.Name(),
		Path:              replayPath,
		SizeBytes:         info.Size(),
		ModTime:           info.ModTime().Format(time.RFC3339),
		Version:           rep.Header.Version,
		Build:             rep.Header.Build,
		BlockCount:        rep.Header.BlockCount,
		DecompressedBytes: rep.DecompressedBytes,
		Map:               mapBaseName(rep.Map),
		Format:            rep.Format,
		Duration:          (time.Duration(rep.DurationMS) * time.Millisecond).String(),
		DurationMS:        rep.DurationMS,
		Players:           rep.Players,
	}

	if jsonOut {
		return writeJSON(stdout, out)
	}

	fmt.Fprintf(stdout, "%s (%s, %s)\n", out.Name, out.Format, out.Duration)
	fmt.Fprintf(stdout, "Map:     %s\n", out.Map)
	fmt.Fprintf(stdout, "Version: %d (build %d, %d blocks, %d bytes decompressed)\n",
		out.Version, out.Build, out.BlockCount, out.DecompressedBytes)
	fmt.Fprintln(stdout, "Players:")
	for _, p := range out.Players {
		if p.Observer {
			continue
		}
		left := ""
		if p.LeftAt != "" {
			left = fmt.Sprintf(" (left %s)", p.LeftAt)
		}
		fmt.Fprintf(stdout, "  Team %d | %-22s | %-9s%s\n", p.Team+1, p.Name, p.Race, left)
	}
	return nil
}

func runBuild(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("wc3 build", flag.ContinueOnError)
	fs.SetOutput(stderr)

	dir := fs.String("dir", os.Getenv("WC3_REPLAY_DIR"), "replay directory (used when no path is given or to resolve a bare filename)")
	playerQuery := fs.String("player", "", "player name or BattleTag prefix to filter by")
	until := fs.Duration("until", 5*time.Minute, "time cutoff (e.g. 5m, 8m30s; 0 for full game)")
	raw := fs.Bool("raw", false, "include raw un-deduplicated hero/upgrade clicks")
	jsonOut := fs.Bool("json", false, "output as JSON")

	reordered := reorderFlags(args, map[string]bool{
		"dir":    true,
		"player": true,
		"until":  true,
	})
	if err := fs.Parse(reordered); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	if *until < 0 {
		return fmt.Errorf("--until must be non-negative (got %s)", *until)
	}

	replayPath, err := resolveReplayPath(fs.Args(), *dir)
	if err != nil {
		return err
	}

	return emitBuild(replayPath, *playerQuery, *until, *raw, *jsonOut, stdout)
}

func emitBuild(replayPath, playerQuery string, until time.Duration, raw, jsonOut bool, stdout io.Writer) error {
	rep, err := parseReplay(replayPath)
	if err != nil {
		return err
	}

	player, err := findPlayer(rep.Players, playerQuery)
	if err != nil {
		return err
	}

	actions := filterPlayerActions(rep.Actions, player.ID, until, raw)
	milestones := computeMilestones(actions)

	untilStr := "full"
	if until > 0 {
		untilStr = until.String()
	}

	out := buildOutput{
		Name:       filepath.Base(replayPath),
		Path:       replayPath,
		Map:        mapBaseName(rep.Map),
		Format:     rep.Format,
		Version:    rep.Header.Version,
		Build:      rep.Header.Build,
		Duration:   (time.Duration(rep.DurationMS) * time.Millisecond).String(),
		DurationMS: rep.DurationMS,
		Until:      untilStr,
		Player: buildPlayerInfo{
			ID:      player.ID,
			Name:    player.Name,
			Race:    player.Race,
			Team:    player.Team,
			Outcome: inferPlayerOutcome(rep, player),
		},
		Milestones: milestones,
		Actions:    actions,
	}

	if jsonOut {
		return writeJSON(stdout, out)
	}

	fmt.Fprintf(stdout, "%s | %s (%s) | %s | Team %d | outcome: %s\n",
		out.Name, out.Player.Name, out.Player.Race, out.Map, out.Player.Team+1, out.Player.Outcome)
	fmt.Fprintf(stdout, "Duration: %s | Showing build up to %s (%d actions)\n",
		out.Duration, out.Until, len(out.Actions))
	if milestones.FirstHero != "" || milestones.Tier2At != "" || milestones.Tier3At != "" {
		var parts []string
		if milestones.FirstHero != "" {
			parts = append(parts, fmt.Sprintf("Hero1: %s @ %s", milestones.FirstHero, milestones.FirstHeroAt))
		}
		if milestones.Tier2At != "" {
			parts = append(parts, fmt.Sprintf("Tier2 @ %s", milestones.Tier2At))
		}
		if milestones.Tier3At != "" {
			parts = append(parts, fmt.Sprintf("Tier3 @ %s", milestones.Tier3At))
		}
		fmt.Fprintf(stdout, "Milestones: %s\n", strings.Join(parts, " | "))
	}
	fmt.Fprintln(stdout)
	for _, a := range out.Actions {
		fmt.Fprintf(stdout, "  %s  %-8s  %-26s (%s)\n", a.Time, a.Category, a.Name, a.Code)
	}
	return nil
}

func runWatch(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("wc3 watch", flag.ContinueOnError)
	fs.SetOutput(stderr)

	dir := fs.String("dir", os.Getenv("WC3_REPLAY_DIR"), "directory to watch for new .w3g files")
	playerQuery := fs.String("player", "", "if set, emit build order for this player; otherwise emit match summary")
	until := fs.Duration("until", 5*time.Minute, "time cutoff when --player is set (0 for full game)")
	interval := fs.Duration("interval", 2*time.Second, "polling interval")
	once := fs.Bool("once", false, "exit after processing the first new/updated replay")
	raw := fs.Bool("raw", false, "include raw un-deduplicated hero/upgrade clicks")
	jsonOut := fs.Bool("json", false, "output as JSON")

	reordered := reorderFlags(args, map[string]bool{
		"dir":      true,
		"player":   true,
		"until":    true,
		"interval": true,
	})
	if err := fs.Parse(reordered); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	if *dir == "" {
		return fmt.Errorf("replay directory required: pass --dir or set WC3_REPLAY_DIR")
	}
	if *interval <= 0 {
		return fmt.Errorf("--interval must be positive")
	}

	type fileSig struct {
		name    string
		size    int64
		modTime time.Time
	}
	sigOf := func(info os.FileInfo) fileSig {
		return fileSig{name: info.Name(), size: info.Size(), modTime: info.ModTime()}
	}

	var lastEmitted fileSig
	if info, err := findNewestReplay(*dir); err == nil {
		lastEmitted = sigOf(info)
	}

	fmt.Fprintf(stderr, "watching %s every %s (Ctrl-C to stop)...\n", *dir, *interval)

	ticker := time.NewTicker(*interval)
	defer ticker.Stop()

	var pending fileSig
	var hasPending bool

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			info, err := findNewestReplay(*dir)
			if err != nil {
				continue
			}
			cur := sigOf(info)
			if cur == lastEmitted {
				hasPending = false
				continue
			}
			// Wait for one consecutive identical poll so WC3 finishes writing LastReplay.w3g.
			if !hasPending || cur != pending {
				pending = cur
				hasPending = true
				continue
			}

			replayPath := filepath.Join(*dir, info.Name())
			var emitErr error
			if *playerQuery != "" {
				emitErr = emitBuild(replayPath, *playerQuery, *until, *raw, *jsonOut, stdout)
			} else {
				emitErr = emitLatest(replayPath, info, *jsonOut, stdout)
			}
			if emitErr != nil {
				fmt.Fprintf(stderr, "watch: skipping %s: %v\n", info.Name(), emitErr)
				continue
			}

			lastEmitted = cur
			hasPending = false
			if *once {
				return nil
			}
		}
	}
}

func findNewestReplay(dir string) (os.FileInfo, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("reading directory: %w", err)
	}

	var newest os.FileInfo
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if strings.ToLower(filepath.Ext(entry.Name())) != ".w3g" {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return nil, fmt.Errorf("reading file info: %w", err)
		}
		if newest == nil || info.ModTime().After(newest.ModTime()) {
			newest = info
		}
	}
	if newest == nil {
		return nil, fmt.Errorf("no .w3g files found in %s", dir)
	}
	return newest, nil
}

func resolveReplayPath(posArgs []string, dir string) (string, error) {
	if len(posArgs) == 0 {
		if dir == "" {
			return "", fmt.Errorf("replay file or directory required: pass <file.w3g>, --dir, or set WC3_REPLAY_DIR")
		}
		newest, err := findNewestReplay(dir)
		if err != nil {
			return "", err
		}
		return filepath.Join(dir, newest.Name()), nil
	}

	candidate := posArgs[0]
	if _, err := os.Stat(candidate); err == nil {
		return candidate, nil
	}
	if dir != "" && !filepath.IsAbs(candidate) {
		joined := filepath.Join(dir, candidate)
		if _, err := os.Stat(joined); err == nil {
			return joined, nil
		}
	}
	return "", fmt.Errorf("replay file not found: %s", candidate)
}

func computeMilestones(actions []BuildAction) buildMilestones {
	m := buildMilestones{
		BuildingCounts: map[string]int{},
		UnitCounts:     map[string]int{},
	}

	tier2Codes := map[string]bool{"ostr": true, "hkee": true, "unp1": true, "etoa": true}
	tier3Codes := map[string]bool{"ofrt": true, "hcas": true, "unp2": true, "etoe": true}

	for _, a := range actions {
		switch a.Category {
		case "hero":
			if m.FirstHero == "" {
				m.FirstHero = a.Name
				m.FirstHeroAt = a.Time
			}
		case "upgrade":
			if tier2Codes[a.Code] && m.Tier2At == "" {
				m.Tier2At = a.Time
			}
			if tier3Codes[a.Code] && m.Tier3At == "" {
				m.Tier3At = a.Time
			}
		case "build":
			m.BuildingCounts[a.Name]++
		case "train":
			m.UnitCounts[a.Name]++
		}
	}

	if len(m.BuildingCounts) == 0 {
		m.BuildingCounts = nil
	}
	if len(m.UnitCounts) == 0 {
		m.UnitCounts = nil
	}
	return m
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// reorderFlags moves flags before positional args so Go's flag.FlagSet accepts both
// "wc3 build LastReplay.w3g --player Name --json" and "wc3 build --player Name LastReplay.w3g".
func reorderFlags(args []string, valueFlags map[string]bool) []string {
	var flags, positional []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if strings.HasPrefix(arg, "-") && arg != "-" {
			flags = append(flags, arg)
			name := strings.TrimLeft(arg, "-")
			if strings.Contains(name, "=") {
				continue
			}
			if valueFlags[name] && i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
		} else {
			positional = append(positional, arg)
		}
	}
	// Keep deterministic slice order: flags first, then positional args.
	out := make([]string, 0, len(flags)+len(positional))
	out = append(out, flags...)
	out = append(out, positional...)
	return out
}
