package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

const (
	historySchemaVersion = 1
	historyFileName      = "history.jsonl"
	earlyCutoffMS        = 5 * 60 * 1000
)

// HistoryTimedCode records a hero or research action with its millisecond timestamp.
type HistoryTimedCode struct {
	Code   string `json:"code"`
	Name   string `json:"name"`
	TimeMS uint32 `json:"time_ms"`
}

// HistoryPlayer captures one active player's macro and tech summary in a recorded match.
type HistoryPlayer struct {
	ID               uint8              `json:"id"`
	Name             string             `json:"name"`
	Team             int                `json:"team"`
	Color            int                `json:"color"`
	Race             string             `json:"race"`
	EffectiveRace    string             `json:"effective_race,omitempty"`
	Computer         bool               `json:"computer,omitempty"`
	LeftAtMS         uint32             `json:"left_at_ms,omitempty"`
	Outcome          string             `json:"outcome"`
	APM              int                `json:"apm,omitempty"`
	APM5m            int                `json:"apm_5m,omitempty"`
	AltarMS          uint32             `json:"altar_ms,omitempty"`
	FirstProdMS      uint32             `json:"first_prod_ms,omitempty"`
	Tier2MS          uint32             `json:"tier2_ms,omitempty"`
	Tier3MS          uint32             `json:"tier3_ms,omitempty"`
	FirstExpoMS      uint32             `json:"first_expo_ms,omitempty"`
	Workers5m        int                `json:"workers_5m"`
	WorkersTotal     int                `json:"workers_total"`
	CombatUnits5m    int                `json:"combat_units_5m"`
	CombatUnitsTotal int                `json:"combat_units_total"`
	Cancels          int                `json:"cancels,omitempty"`
	Heroes           []HistoryTimedCode `json:"heroes,omitempty"`
	Upgrades         []HistoryTimedCode `json:"upgrades,omitempty"`
	BuildingCounts   map[string]int     `json:"building_counts,omitempty"`
	UnitCounts       map[string]int     `json:"unit_counts,omitempty"`
}

// HistoryMatch is a single append-only record in history.jsonl.
type HistoryMatch struct {
	SchemaVersion int             `json:"schema_version"`
	ID            string          `json:"id"`
	PlayedAt      string          `json:"played_at"`
	RecordedAt    string          `json:"recorded_at"`
	SourceFile    string          `json:"source_file"`
	ArchivedFile  string          `json:"archived_file,omitempty"`
	Map           string          `json:"map"`
	Format        string          `json:"format"`
	DurationMS    uint32          `json:"duration_ms"`
	Version       uint32          `json:"version"`
	Build         uint16          `json:"build"`
	Players       []HistoryPlayer `json:"players"`
}

type historySyncOutput struct {
	HistoryPath string   `json:"history_path"`
	Scanned     int      `json:"scanned"`
	Added       int      `json:"added"`
	Updated     int      `json:"updated,omitempty"`
	Skipped     int      `json:"skipped"`
	Errors      []string `json:"errors,omitempty"`
}

type historyRecordOutput struct {
	HistoryPath string       `json:"history_path"`
	Added       bool         `json:"added"`
	Match       HistoryMatch `json:"match"`
}

func resolveDataDir(explicitDir string) (string, error) {
	if explicitDir != "" {
		return expandHome(explicitDir), nil
	}
	if env := os.Getenv("WC3_DATA_DIR"); env != "" {
		return expandHome(env), nil
	}
	if xdg := os.Getenv("XDG_DATA_HOME"); xdg != "" {
		return filepath.Join(expandHome(xdg), "wc3"), nil
	}
	if runtime.GOOS == "windows" {
		if localAppData := os.Getenv("LOCALAPPDATA"); localAppData != "" {
			return filepath.Join(localAppData, "wc3"), nil
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolving data directory: %w", err)
	}
	return filepath.Join(home, ".local", "share", "wc3"), nil
}

func historyFilePath(dataDir string) string {
	return filepath.Join(dataDir, historyFileName)
}

func hashFileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func archiveReplayFile(srcPath, dataDir, matchID string, playedAt time.Time) (string, error) {
	archiveDir := filepath.Join(dataDir, "replays")
	if err := os.MkdirAll(archiveDir, 0o755); err != nil {
		return "", fmt.Errorf("creating replay archive dir: %w", err)
	}
	shortID := matchID
	if len(shortID) > 12 {
		shortID = shortID[:12]
	}
	dstName := fmt.Sprintf("%s_%s.w3g", playedAt.Format("2006-01-02"), shortID)
	dstPath := filepath.Join(archiveDir, dstName)
	if _, err := os.Stat(dstPath); err == nil {
		return dstPath, nil
	}

	in, err := os.Open(srcPath)
	if err != nil {
		return "", fmt.Errorf("opening replay to archive: %w", err)
	}
	defer in.Close()

	tmpPath := dstPath + ".tmp"
	out, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return "", fmt.Errorf("creating archive temp file: %w", err)
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmpPath)
		return "", fmt.Errorf("copying replay to archive: %w", err)
	}
	if err := out.Close(); err != nil {
		os.Remove(tmpPath)
		return "", fmt.Errorf("closing archive file: %w", err)
	}
	if err := os.Rename(tmpPath, dstPath); err != nil {
		os.Remove(tmpPath)
		return "", fmt.Errorf("finalizing archive file: %w", err)
	}
	return dstPath, nil
}

func buildHistoryMatch(replayPath string, info os.FileInfo, rep *Replay, now time.Time) (HistoryMatch, error) {
	id, err := hashFileSHA256(replayPath)
	if err != nil {
		return HistoryMatch{}, fmt.Errorf("hashing replay: %w", err)
	}

	playedAt := now
	if info != nil {
		playedAt = info.ModTime()
	}

	var players []HistoryPlayer
	for _, p := range rep.Players {
		if p.Observer {
			continue
		}
		actions := filterPlayerActions(rep.Actions, p.ID, 0, false)
		players = append(players, summarizeHistoryPlayer(rep, p, actions))
	}

	return HistoryMatch{
		SchemaVersion: historySchemaVersion,
		ID:            id,
		PlayedAt:      playedAt.Format(time.RFC3339),
		RecordedAt:    now.Format(time.RFC3339),
		SourceFile:    filepath.Base(replayPath),
		Map:           mapBaseName(rep.Map),
		Format:        rep.Format,
		DurationMS:    rep.DurationMS,
		Version:       rep.Header.Version,
		Build:         rep.Header.Build,
		Players:       players,
	}, nil
}

func summarizeHistoryPlayer(rep *Replay, p Player, actions []BuildAction) HistoryPlayer {
	workerCodes := map[string]bool{"opeo": true, "hpea": true, "uaco": true, "ewsp": true}
	altarCodes := map[string]bool{"oalt": true, "halt": true, "uaod": true, "eate": true}
	prodCodes := map[string]bool{"obar": true, "hbar": true, "usep": true, "eaom": true}
	expoCodes := map[string]bool{"ogre": true, "htow": true, "unpl": true, "ugol": true, "etol": true}
	tier2Codes := map[string]bool{"ostr": true, "hkee": true, "unp1": true, "etoa": true}
	tier3Codes := map[string]bool{"ofrt": true, "hcas": true, "unp2": true, "etoe": true}

	hp := HistoryPlayer{
		ID:             p.ID,
		Name:           p.Name,
		Team:           p.Team,
		Color:          p.Color,
		Race:           p.Race,
		Computer:       p.Computer,
		LeftAtMS:       p.LeftAtMS,
		Outcome:        inferPlayerOutcome(rep, p),
		APM:            p.APM,
		APM5m:          p.APM5m,
		BuildingCounts: map[string]int{},
		UnitCounts:     map[string]int{},
	}

	seenHeroes := make(map[string]bool)

	for _, a := range actions {
		if hp.Race == "Random" && hp.EffectiveRace == "" {
			if inferred := inferRaceFromCode(a.Code); inferred != "" {
				hp.EffectiveRace = inferred
			}
		}

		switch a.Category {
		case "build":
			hp.BuildingCounts[a.Name]++
			if altarCodes[a.Code] && hp.AltarMS == 0 {
				hp.AltarMS = a.TimeMS
			}
			if prodCodes[a.Code] && hp.FirstProdMS == 0 {
				hp.FirstProdMS = a.TimeMS
			}
			if expoCodes[a.Code] && hp.FirstExpoMS == 0 {
				hp.FirstExpoMS = a.TimeMS
			}
		case "train":
			hp.UnitCounts[a.Name]++
			if workerCodes[a.Code] {
				hp.WorkersTotal++
				if a.TimeMS <= earlyCutoffMS {
					hp.Workers5m++
				}
			} else {
				hp.CombatUnitsTotal++
				if a.TimeMS <= earlyCutoffMS {
					hp.CombatUnits5m++
				}
			}
		case "cancel":
			hp.Cancels++
			if _, origCat, known := lookupObject(a.Code); known && origCat == "train" {
				if workerCodes[a.Code] {
					if hp.WorkersTotal > 0 {
						hp.WorkersTotal--
					}
					if a.TimeMS <= earlyCutoffMS && hp.Workers5m > 0 {
						hp.Workers5m--
					}
				} else {
					if hp.CombatUnitsTotal > 0 {
						hp.CombatUnitsTotal--
					}
					if a.TimeMS <= earlyCutoffMS && hp.CombatUnits5m > 0 {
						hp.CombatUnits5m--
					}
				}
			}
		case "hero":
			if !seenHeroes[a.Code] {
				seenHeroes[a.Code] = true
				hp.Heroes = append(hp.Heroes, HistoryTimedCode{
					Code:   a.Code,
					Name:   a.Name,
					TimeMS: a.TimeMS,
				})
			}
		case "upgrade":
			if tier2Codes[a.Code] && hp.Tier2MS == 0 {
				hp.Tier2MS = a.TimeMS
			}
			if tier3Codes[a.Code] && hp.Tier3MS == 0 {
				hp.Tier3MS = a.TimeMS
			}
		case "research":
			hp.Upgrades = append(hp.Upgrades, HistoryTimedCode{
				Code:   a.Code,
				Name:   a.Name,
				TimeMS: a.TimeMS,
			})
		}
	}

	if len(hp.BuildingCounts) == 0 {
		hp.BuildingCounts = nil
	}
	if len(hp.UnitCounts) == 0 {
		hp.UnitCounts = nil
	}
	return hp
}

func inferRaceFromCode(code string) string {
	if len(code) != 4 {
		return ""
	}
	_, cat, known := lookupObject(code)
	if !known || cat == "item" || cat == "skill" {
		return ""
	}
	switch code[0] {
	case 'o', 'O':
		return "Orc"
	case 'h', 'H':
		return "Human"
	case 'u', 'U':
		return "Undead"
	case 'e', 'E':
		return "Night Elf"
	default:
		return ""
	}
}

func loadHistory(path string) ([]HistoryMatch, error) {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("opening history file: %w", err)
	}
	defer f.Close()

	var matches []HistoryMatch
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	lineNum := 0
	for scanner.Scan() {
		lineNum++
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var m HistoryMatch
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			return nil, fmt.Errorf("parsing %s line %d: %w", path, lineNum, err)
		}
		matches = append(matches, m)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("reading history file: %w", err)
	}
	return matches, nil
}

func loadHistoryIDs(path string) (map[string]bool, error) {
	matches, err := loadHistory(path)
	if err != nil {
		return nil, err
	}
	ids := make(map[string]bool, len(matches))
	for _, m := range matches {
		if m.ID != "" {
			ids[m.ID] = true
		}
	}
	return ids, nil
}

func writeHistoryAtomic(dataDir string, matches []HistoryMatch) error {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return fmt.Errorf("creating data directory: %w", err)
	}
	dstPath := historyFilePath(dataDir)
	tmpPath := dstPath + ".tmp"
	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return fmt.Errorf("creating temp history file: %w", err)
	}
	for _, m := range matches {
		line, err := json.Marshal(m)
		if err != nil {
			f.Close()
			os.Remove(tmpPath)
			return fmt.Errorf("encoding history match: %w", err)
		}
		line = append(line, '\n')
		if _, err := f.Write(line); err != nil {
			f.Close()
			os.Remove(tmpPath)
			return fmt.Errorf("writing temp history file: %w", err)
		}
	}
	if err := f.Close(); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("closing temp history file: %w", err)
	}
	if err := os.Rename(tmpPath, dstPath); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("replacing history file: %w", err)
	}
	return nil
}

func appendHistoryMatch(dataDir string, match HistoryMatch) error {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return fmt.Errorf("creating data directory: %w", err)
	}
	line, err := json.Marshal(match)
	if err != nil {
		return fmt.Errorf("encoding history match: %w", err)
	}
	line = append(line, '\n')

	f, err := os.OpenFile(historyFilePath(dataDir), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return fmt.Errorf("opening history file for append: %w", err)
	}
	if _, err := f.Write(line); err != nil {
		f.Close()
		return fmt.Errorf("writing history match: %w", err)
	}
	return f.Close()
}

func recordReplayToHistory(replayPath, dataDir string, archive bool, knownIDs map[string]bool) (HistoryMatch, bool, error) {
	id, err := hashFileSHA256(replayPath)
	if err != nil {
		return HistoryMatch{}, false, fmt.Errorf("hashing replay: %w", err)
	}
	if knownIDs != nil && knownIDs[id] {
		return HistoryMatch{ID: id, SourceFile: filepath.Base(replayPath)}, false, nil
	}

	info, err := os.Stat(replayPath)
	if err != nil {
		return HistoryMatch{}, false, fmt.Errorf("stat replay: %w", err)
	}
	rep, err := parseReplay(replayPath)
	if err != nil {
		return HistoryMatch{}, false, err
	}

	match, err := buildHistoryMatch(replayPath, info, rep, time.Now())
	if err != nil {
		return HistoryMatch{}, false, err
	}
	if archive {
		archived, err := archiveReplayFile(replayPath, dataDir, match.ID, info.ModTime())
		if err != nil {
			return HistoryMatch{}, false, err
		}
		match.ArchivedFile = archived
	}
	if err := appendHistoryMatch(dataDir, match); err != nil {
		return HistoryMatch{}, false, err
	}
	if knownIDs != nil {
		knownIDs[match.ID] = true
	}
	return match, true, nil
}

func runHistory(args []string, stdout, stderr io.Writer) error {
	if len(args) > 0 && isHelpArg(args[0]) {
		printHistoryUsage(stderr)
		return nil
	}
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return runHistoryList(args, stdout, stderr)
	}

	switch args[0] {
	case "list":
		return runHistoryList(args[1:], stdout, stderr)
	case "record":
		return runHistoryRecord(args[1:], stdout, stderr)
	case "sync":
		return runHistorySync(args[1:], stdout, stderr)
	case "path":
		return runHistoryPath(args[1:], stdout, stderr)
	default:
		printHistoryUsage(stderr)
		return fmt.Errorf("unknown history subcommand %q (expected: list, record, sync, path)", args[0])
	}
}

func printHistoryUsage(w io.Writer) {
	fmt.Fprintln(w, `wc3 history - manage local append-only match history (history.jsonl)

Usage:
  wc3 history [list] [flags]      List recorded matches (newest first)
  wc3 history record [file]       Record one replay (or newest replay) into history.jsonl
  wc3 history sync [flags]        Recursively import all .w3g replays (incl. Autosaved/)
  wc3 history path [flags]        Print the resolved path to history.jsonl

Environment:
  WC3_DATA_DIR     Override default data directory (~/.local/share/wc3)`)
}

func runHistoryPath(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("wc3 history path", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dataDirFlag := fs.String("data-dir", "", "data directory (default: WC3_DATA_DIR or ~/.local/share/wc3)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	dataDir, err := resolveDataDir(*dataDirFlag)
	if err != nil {
		return err
	}
	fmt.Fprintln(stdout, historyFilePath(dataDir))
	return nil
}

func runHistoryRecord(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("wc3 history record", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dir := fs.String("dir", os.Getenv("WC3_REPLAY_DIR"), "replay directory (default: WC3_REPLAY_DIR or auto-detected)")
	dataDirFlag := fs.String("data-dir", "", "data directory (default: WC3_DATA_DIR or ~/.local/share/wc3)")
	archive := fs.Bool("archive", false, "copy the .w3g replay into <data-dir>/replays/")
	jsonOut := fs.Bool("json", false, "output as JSON")

	reordered := reorderFlags(args, map[string]bool{
		"dir":      true,
		"data-dir": true,
	})
	if err := fs.Parse(reordered); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	replayPath, err := resolveReplayPath(fs.Args(), *dir)
	if err != nil {
		return err
	}
	dataDir, err := resolveDataDir(*dataDirFlag)
	if err != nil {
		return err
	}
	hPath := historyFilePath(dataDir)
	knownIDs, err := loadHistoryIDs(hPath)
	if err != nil {
		return err
	}

	match, added, err := recordReplayToHistory(replayPath, dataDir, *archive, knownIDs)
	if err != nil {
		return err
	}

	if *jsonOut {
		return writeJSON(stdout, historyRecordOutput{
			HistoryPath: hPath,
			Added:       added,
			Match:       match,
		})
	}

	if !added {
		fmt.Fprintf(stdout, "already recorded: %s (%s)\n", filepath.Base(replayPath), shortHash(match.ID))
		return nil
	}
	fmt.Fprintf(stdout, "recorded %s | %s | %s | %s -> %s\n",
		match.SourceFile, match.Format, formatGameTime(match.DurationMS), match.Map, hPath)
	return nil
}

func runHistorySync(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("wc3 history sync", flag.ContinueOnError)
	flags.SetOutput(stderr)
	dir := flags.String("dir", os.Getenv("WC3_REPLAY_DIR"), "replay directory to scan recursively (default: WC3_REPLAY_DIR or auto-detected)")
	dataDirFlag := flags.String("data-dir", "", "data directory (default: WC3_DATA_DIR or ~/.local/share/wc3)")
	archive := flags.Bool("archive", false, "copy newly recorded .w3g replays into <data-dir>/replays/")
	refresh := flags.Bool("refresh", false, "re-parse already recorded .w3g files and update their entries in history.jsonl")
	jsonOut := flags.Bool("json", false, "output as JSON")

	reordered := reorderFlags(args, map[string]bool{
		"dir":      true,
		"data-dir": true,
	})
	if err := flags.Parse(reordered); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	resolvedDir, err := resolveReplayDir(*dir)
	if err != nil {
		return err
	}
	dataDir, err := resolveDataDir(*dataDirFlag)
	if err != nil {
		return err
	}
	hPath := historyFilePath(dataDir)

	type replayEntry struct {
		path    string
		modTime time.Time
		isLast  bool
	}
	var entries []replayEntry
	walkErr := filepath.WalkDir(resolvedDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if strings.ToLower(filepath.Ext(d.Name())) != ".w3g" {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		entries = append(entries, replayEntry{
			path:    path,
			modTime: info.ModTime(),
			isLast:  strings.EqualFold(d.Name(), "LastReplay.w3g"),
		})
		return nil
	})
	if walkErr != nil {
		return fmt.Errorf("scanning replay directory: %w", walkErr)
	}

	// Sort chronologically; prefer descriptive autosaved filenames over LastReplay.w3g when timestamps match.
	sort.Slice(entries, func(i, j int) bool {
		if !entries[i].modTime.Equal(entries[j].modTime) {
			return entries[i].modTime.Before(entries[j].modTime)
		}
		if entries[i].isLast != entries[j].isLast {
			return !entries[i].isLast
		}
		return entries[i].path < entries[j].path
	})

	out := historySyncOutput{
		HistoryPath: hPath,
		Scanned:     len(entries),
	}

	if *refresh {
		existing, err := loadHistory(hPath)
		if err != nil {
			return err
		}
		indexByID := make(map[string]int, len(existing))
		for i, m := range existing {
			if m.ID != "" {
				indexByID[m.ID] = i
			}
		}
		seenInPass := make(map[string]bool, len(entries))
		dirty := false

		for _, entry := range entries {
			id, err := hashFileSHA256(entry.path)
			if err != nil {
				out.Errors = append(out.Errors, fmt.Sprintf("%s: %v", filepath.Base(entry.path), err))
				continue
			}
			if seenInPass[id] {
				out.Skipped++
				continue
			}
			seenInPass[id] = true

			info, err := os.Stat(entry.path)
			if err != nil {
				out.Errors = append(out.Errors, fmt.Sprintf("%s: %v", filepath.Base(entry.path), err))
				continue
			}
			rep, err := parseReplay(entry.path)
			if err != nil {
				out.Errors = append(out.Errors, fmt.Sprintf("%s: %v", filepath.Base(entry.path), err))
				continue
			}
			match, err := buildHistoryMatch(entry.path, info, rep, time.Now())
			if err != nil {
				out.Errors = append(out.Errors, fmt.Sprintf("%s: %v", filepath.Base(entry.path), err))
				continue
			}

			if idx, exists := indexByID[id]; exists {
				if existing[idx].ArchivedFile != "" {
					match.ArchivedFile = existing[idx].ArchivedFile
				} else if *archive {
					archived, aErr := archiveReplayFile(entry.path, dataDir, match.ID, info.ModTime())
					if aErr != nil {
						out.Errors = append(out.Errors, fmt.Sprintf("%s: %v", filepath.Base(entry.path), aErr))
						continue
					}
					match.ArchivedFile = archived
				}
				existing[idx] = match
				out.Updated++
				dirty = true
			} else {
				if *archive {
					archived, aErr := archiveReplayFile(entry.path, dataDir, match.ID, info.ModTime())
					if aErr != nil {
						out.Errors = append(out.Errors, fmt.Sprintf("%s: %v", filepath.Base(entry.path), aErr))
						continue
					}
					match.ArchivedFile = archived
				}
				indexByID[id] = len(existing)
				existing = append(existing, match)
				out.Added++
				dirty = true
			}
		}

		if dirty {
			if err := writeHistoryAtomic(dataDir, existing); err != nil {
				return err
			}
		}
	} else {
		knownIDs, err := loadHistoryIDs(hPath)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			_, added, err := recordReplayToHistory(entry.path, dataDir, *archive, knownIDs)
			if err != nil {
				out.Errors = append(out.Errors, fmt.Sprintf("%s: %v", filepath.Base(entry.path), err))
				continue
			}
			if added {
				out.Added++
			} else {
				out.Skipped++
			}
		}
	}

	if *jsonOut {
		return writeJSON(stdout, out)
	}

	if *refresh {
		fmt.Fprintf(stdout, "synced %s: scanned %d, added %d, updated %d, skipped %d", resolvedDir, out.Scanned, out.Added, out.Updated, out.Skipped)
	} else {
		fmt.Fprintf(stdout, "synced %s: scanned %d, added %d, skipped %d", resolvedDir, out.Scanned, out.Added, out.Skipped)
	}
	if len(out.Errors) > 0 {
		fmt.Fprintf(stdout, ", errors %d", len(out.Errors))
	}
	fmt.Fprintf(stdout, " -> %s\n", out.HistoryPath)
	for _, e := range out.Errors {
		fmt.Fprintf(stderr, "warning: %s\n", e)
	}
	return nil
}

func runHistoryList(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("wc3 history list", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dataDirFlag := fs.String("data-dir", "", "data directory (default: WC3_DATA_DIR or ~/.local/share/wc3)")
	playerQuery := fs.String("player", os.Getenv("WC3_PLAYER"), "filter to matches containing this player (default: WC3_PLAYER)")
	allPlayers := fs.Bool("all", false, "list all recorded matches (ignores WC3_PLAYER)")
	limit := fs.Int("limit", 20, "maximum matches to display (0 for all)")
	jsonOut := fs.Bool("json", false, "output as JSON")

	reordered := reorderFlags(args, map[string]bool{
		"data-dir": true,
		"player":   true,
		"limit":    true,
	})
	if err := fs.Parse(reordered); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if *allPlayers {
		*playerQuery = ""
	}

	dataDir, err := resolveDataDir(*dataDirFlag)
	if err != nil {
		return err
	}
	matches, err := loadHistory(historyFilePath(dataDir))
	if err != nil {
		return err
	}

	// Sort newest first by played_at.
	sort.SliceStable(matches, func(i, j int) bool {
		return matches[i].PlayedAt > matches[j].PlayedAt
	})

	type matchedRow struct {
		match  HistoryMatch
		player *HistoryPlayer
	}
	var rows []matchedRow
	for i := range matches {
		m := matches[i]
		if *playerQuery != "" {
			p, ok := matchHistoryPlayer(m.Players, *playerQuery)
			if !ok {
				continue
			}
			rows = append(rows, matchedRow{match: m, player: &p})
		} else {
			rows = append(rows, matchedRow{match: m})
		}
	}

	if *limit > 0 && len(rows) > *limit {
		rows = rows[:*limit]
	}

	if *jsonOut {
		outMatches := make([]HistoryMatch, 0, len(rows))
		for _, r := range rows {
			outMatches = append(outMatches, r.match)
		}
		return writeJSON(stdout, outMatches)
	}

	if len(rows) == 0 {
		fmt.Fprintf(stdout, "no recorded matches in %s (run \"wc3 history sync\" or \"wc3 watch\")\n", historyFilePath(dataDir))
		return nil
	}

	for _, r := range rows {
		m := r.match
		played := formatHistoryTimestamp(m.PlayedAt)
		if r.player != nil {
			p := r.player
			race := p.Race
			if p.EffectiveRace != "" {
				race = fmt.Sprintf("Random(%s)", p.EffectiveRace)
			}
			heroStr := "-"
			if len(p.Heroes) > 0 {
				heroStr = fmt.Sprintf("%s@%s", p.Heroes[0].Name, formatGameTime(p.Heroes[0].TimeMS))
			}
			t2 := "-"
			if p.Tier2MS > 0 {
				t2 = formatGameTime(p.Tier2MS)
			}
			t3 := "-"
			if p.Tier3MS > 0 {
				t3 = formatGameTime(p.Tier3MS)
			}
			fmt.Fprintf(stdout, "%s  %-4s  %5s  %-11s  %-10s  APM:%-3d  H1:%-22s  T2:%-5s  T3:%-5s  W5m:%-2d  U5m:%-2d  %s\n",
				played, m.Format, formatGameTime(m.DurationMS), p.Outcome, race, p.APM, heroStr, t2, t3, p.Workers5m, p.CombatUnits5m, m.Map)
		} else {
			fmt.Fprintf(stdout, "%s  %-4s  %5s  %-30s  (%d players)  [%s]\n",
				played, m.Format, formatGameTime(m.DurationMS), m.Map, len(m.Players), shortHash(m.ID))
		}
	}
	return nil
}

func matchHistoryPlayer(players []HistoryPlayer, query string) (HistoryPlayer, bool) {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return HistoryPlayer{}, false
	}
	for _, p := range players {
		if strings.ToLower(p.Name) == q {
			return p, true
		}
	}
	for _, p := range players {
		prefix := p.Name
		if idx := strings.IndexByte(prefix, '#'); idx >= 0 {
			prefix = prefix[:idx]
		}
		if strings.ToLower(prefix) == q {
			return p, true
		}
	}
	var matches []HistoryPlayer
	for _, p := range players {
		if strings.Contains(strings.ToLower(p.Name), q) {
			matches = append(matches, p)
		}
	}
	if len(matches) == 1 {
		return matches[0], true
	}
	return HistoryPlayer{}, false
}

func formatHistoryTimestamp(rfc3339 string) string {
	t, err := time.Parse(time.RFC3339, rfc3339)
	if err != nil {
		if len(rfc3339) >= 16 {
			return rfc3339[:16]
		}
		return rfc3339
	}
	return t.Local().Format("2006-01-02 15:04")
}

func shortHash(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}
