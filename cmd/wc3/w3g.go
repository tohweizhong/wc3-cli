package main

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const w3gMagic = "Warcraft III recorded game\x1a\x00"

type w3gHeader struct {
	Magic            [28]byte
	HeaderSize       uint32
	CompressedSize   uint32
	HeaderVersion    uint32
	DecompressedSize uint32
	BlockCount       uint32
	GameID           [4]byte
	Version          uint32
	Build            uint16
	Flags            uint16
	DurationMS       uint32
	CRC32            uint32
}

type w3gBlockHeaderReforged struct {
	CompressedSize   uint32
	DecompressedSize uint32
	Checksum         uint32
}

type w3gBlockHeaderClassic struct {
	CompressedSize   uint16
	DecompressedSize uint16
	Checksum         uint32
}

// Player represents a participant or observer in a .w3g replay.
type Player struct {
	ID          uint8  `json:"id"`
	Name        string `json:"name"`
	Team        int    `json:"team"`
	Color       int    `json:"color"`
	Race        string `json:"race"`
	Computer    bool   `json:"computer,omitempty"`
	Observer    bool   `json:"observer,omitempty"`
	LeftAtMS    uint32 `json:"left_at_ms,omitempty"`
	LeftAt      string `json:"left_at,omitempty"`
	APM         int    `json:"apm,omitempty"`
	APM5m       int    `json:"apm_5m,omitempty"`
	LeaveReason uint32 `json:"-"`
	LeaveResult uint32 `json:"-"`
}

// BuildAction represents a build, train, hero, upgrade, research, skill, item, or cancel command.
type BuildAction struct {
	TimeMS   uint32 `json:"time_ms"`
	Time     string `json:"time"`
	PlayerID uint8  `json:"-"`
	Code     string `json:"code"`
	Name     string `json:"name"`
	Category string `json:"category"`
}

// ChatMessage represents an in-game or lobby chat message decoded from a 0x20 block.
type ChatMessage struct {
	TimeMS   uint32 `json:"time_ms"`
	Time     string `json:"time"`
	PlayerID uint8  `json:"player_id"`
	Player   string `json:"player"`
	Mode     string `json:"mode"`
	Message  string `json:"message"`
}

// Replay holds parsed metadata, players, chat messages, and build-order actions from a .w3g file.
type Replay struct {
	Header            w3gHeader
	DecompressedBytes int
	GameName          string
	Map               string
	Creator           string
	DurationMS        uint32
	Format            string
	Players           []Player
	Actions           []BuildAction
	Chat              []ChatMessage
}

func (h w3gHeader) isReforgedBlockHeader() bool {
	return h.Version >= 10032 || h.Build >= 6089
}

func readW3GHeader(path string) (w3gHeader, error) {
	f, err := os.Open(path)
	if err != nil {
		return w3gHeader{}, fmt.Errorf("opening replay: %w", err)
	}
	defer f.Close()

	return parseW3GHeader(f)
}

func parseW3GHeader(r io.Reader) (w3gHeader, error) {
	var hdr w3gHeader
	if err := binary.Read(r, binary.LittleEndian, &hdr); err != nil {
		return w3gHeader{}, fmt.Errorf("reading replay header: %w", err)
	}

	if string(hdr.Magic[:]) != w3gMagic {
		return w3gHeader{}, fmt.Errorf("invalid w3g magic header")
	}

	if hdr.HeaderVersion != 1 {
		return w3gHeader{}, fmt.Errorf("unsupported header version: %d", hdr.HeaderVersion)
	}

	return hdr, nil
}

func readW3G(path string) (w3gHeader, []byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return w3gHeader{}, nil, fmt.Errorf("opening replay: %w", err)
	}
	defer f.Close()

	return parseW3G(f)
}

func parseW3G(r io.Reader) (w3gHeader, []byte, error) {
	hdr, err := parseW3GHeader(r)
	if err != nil {
		return w3gHeader{}, nil, err
	}

	var out bytes.Buffer
	if hdr.DecompressedSize > 0 && hdr.DecompressedSize < 64<<20 {
		out.Grow(int(hdr.DecompressedSize))
	}

	for i := uint32(0); i < hdr.BlockCount; i++ {
		var compSize, decompSize uint32
		if hdr.isReforgedBlockHeader() {
			var blk w3gBlockHeaderReforged
			if err := binary.Read(r, binary.LittleEndian, &blk); err != nil {
				return w3gHeader{}, nil, fmt.Errorf("reading block %d header: %w", i, err)
			}
			compSize, decompSize = blk.CompressedSize, blk.DecompressedSize
		} else {
			var blk w3gBlockHeaderClassic
			if err := binary.Read(r, binary.LittleEndian, &blk); err != nil {
				return w3gHeader{}, nil, fmt.Errorf("reading block %d header: %w", i, err)
			}
			compSize, decompSize = uint32(blk.CompressedSize), uint32(blk.DecompressedSize)
		}

		compressed := make([]byte, compSize)
		if _, err := io.ReadFull(r, compressed); err != nil {
			return w3gHeader{}, nil, fmt.Errorf("reading block %d compressed data: %w", i, err)
		}

		zr, err := zlib.NewReader(bytes.NewReader(compressed))
		if err != nil {
			return w3gHeader{}, nil, fmt.Errorf("opening zlib reader for block %d: %w", i, err)
		}

		decompressed := make([]byte, decompSize)
		_, err = io.ReadFull(zr, decompressed)
		_ = zr.Close()
		if err != nil {
			return w3gHeader{}, nil, fmt.Errorf("decompressing block %d: %w", i, err)
		}

		out.Write(decompressed)
	}

	data := out.Bytes()
	if int(hdr.DecompressedSize) > 0 && len(data) > int(hdr.DecompressedSize) {
		data = data[:hdr.DecompressedSize]
	}

	return hdr, data, nil
}

func parseReplay(path string) (*Replay, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("opening replay: %w", err)
	}
	defer f.Close()

	return parseReplayFromReader(f)
}

func parseReplayFromReader(r io.Reader) (*Replay, error) {
	hdr, data, err := parseW3G(r)
	if err != nil {
		return nil, err
	}

	rep, err := parseDecompressedReplay(hdr, data)
	if err != nil {
		return nil, err
	}
	return rep, nil
}

func parseDecompressedReplay(hdr w3gHeader, data []byte) (*Replay, error) {
	if len(data) < 16 {
		return nil, fmt.Errorf("decompressed replay data too short (%d bytes)", len(data))
	}

	pos := 4 // skip 4 unknown startup bytes

	// Host PlayerRecord: recordID (1) + playerID (1) + name (cstring) + extraLen (1) + extra
	if pos+2 >= len(data) {
		return nil, fmt.Errorf("truncated host player record")
	}
	pos++ // record ID (0x00 or 0x16)
	hostID := data[pos]
	pos++
	hostName, ok := readCString(data, &pos)
	if !ok || pos >= len(data) {
		return nil, fmt.Errorf("truncated host player name")
	}
	hostExtra := int(data[pos])
	pos += 1 + hostExtra
	if pos > len(data) {
		return nil, fmt.Errorf("truncated host player extra data")
	}

	gameName, ok := readCString(data, &pos)
	if !ok || pos >= len(data) {
		return nil, fmt.Errorf("truncated game name")
	}
	pos++ // null byte separating game name and encoded settings string

	encStart := pos
	for pos < len(data) && data[pos] != 0 {
		pos++
	}
	if pos >= len(data) {
		return nil, fmt.Errorf("truncated encoded settings string")
	}
	statBytes := decodeStatString(data[encStart:pos])
	pos++ // consume null terminator

	mapPath, creator := parseStatString(statBytes)

	// Skip playerCount (4) + gameType (4) + langID (4)
	if pos+12 > len(data) {
		return nil, fmt.Errorf("truncated replay startup metadata")
	}
	pos += 12

	playerNames := map[uint8]string{hostID: hostName}

	// Read additional 0x16 player records and Reforged 0x38/0x39 protobuf records until 0x19.
	for pos < len(data) {
		recID := data[pos]
		if recID == 0x16 {
			pos++
			if pos >= len(data) {
				return nil, fmt.Errorf("truncated player record")
			}
			pid := data[pos]
			pos++
			pname, ok := readCString(data, &pos)
			if !ok || pos >= len(data) {
				return nil, fmt.Errorf("truncated player name")
			}
			extra := int(data[pos])
			pos += 1 + extra + 4 // extra + 4 trailing zero bytes
			if pos > len(data) {
				return nil, fmt.Errorf("truncated player record tail")
			}
			playerNames[pid] = pname
		} else if recID == 0x38 || recID == 0x39 {
			if pos+6 > len(data) {
				return nil, fmt.Errorf("truncated reforged metadata record")
			}
			plen := int(binary.LittleEndian.Uint32(data[pos+2 : pos+6]))
			pos += 6 + plen
			if pos > len(data) {
				return nil, fmt.Errorf("truncated reforged metadata payload")
			}
		} else if recID == 0x19 {
			break
		} else {
			return nil, fmt.Errorf("unexpected startup record 0x%02x at offset %d", recID, pos)
		}
	}

	if pos+3 > len(data) || data[pos] != 0x19 {
		return nil, fmt.Errorf("missing GameStartRecord (0x19)")
	}
	pos++ // 0x19
	startLen := int(binary.LittleEndian.Uint16(data[pos : pos+2]))
	pos += 2
	startEnd := pos + startLen
	if startEnd > len(data) || pos >= len(data) {
		return nil, fmt.Errorf("truncated GameStartRecord")
	}

	numSlots := int(data[pos])
	pos++

	playersByID := make(map[uint8]*Player)
	var playerOrder []uint8

	for i := 0; i < numSlots; i++ {
		if pos+9 > startEnd {
			break
		}
		slot := data[pos : pos+9]
		pos += 9

		slotStatus := slot[2]
		if slotStatus != 2 { // 2 == used
			continue
		}
		pid := slot[0]
		team := int(slot[4])
		name := playerNames[pid]
		if name == "" && slot[3] != 0 {
			name = fmt.Sprintf("Computer (Slot %d)", i+1)
		}
		p := &Player{
			ID:       pid,
			Name:     name,
			Team:     team,
			Color:    int(slot[5]),
			Race:     decodeRace(slot[6]),
			Computer: slot[3] != 0,
			Observer: team >= 12, // team 12 or 24 in Reforged = observer/referee
		}
		playersByID[pid] = p
		playerOrder = append(playerOrder, pid)
	}
	pos = startEnd

	// Walk replay data blocks.
	var elapsedMS uint32
	var actions []BuildAction
	var chat []ChatMessage
	apmTotal := make(map[uint8]int)
	apmEarly := make(map[uint8]int)
	const apmEarlyWindowMS = 5 * 60 * 1000

	for pos < len(data) {
		bid := data[pos]
		switch bid {
		case 0x00:
			pos = len(data)
		case 0x17: // LeaveGame (14 bytes total)
			if pos+14 > len(data) {
				pos = len(data)
				break
			}
			reason := binary.LittleEndian.Uint32(data[pos+1 : pos+5])
			pid := data[pos+5]
			result := binary.LittleEndian.Uint32(data[pos+6 : pos+10])
			if p, ok := playersByID[pid]; ok && p.LeftAtMS == 0 {
				p.LeftAtMS = elapsedMS
				p.LeftAt = formatGameTime(elapsedMS)
				p.LeaveReason = reason
				p.LeaveResult = result
			}
			pos += 14
		case 0x1A, 0x1B, 0x1C:
			pos += 5
		case 0x1E, 0x1F: // TimeSlot
			if pos+3 > len(data) {
				pos = len(data)
				break
			}
			n := int(binary.LittleEndian.Uint16(data[pos+1 : pos+3]))
			pos += 3
			end := pos + n
			if end > len(data) || n < 2 {
				pos = len(data)
				break
			}
			inc := binary.LittleEndian.Uint16(data[pos : pos+2])
			pos += 2
			elapsedMS += uint32(inc)

			for pos+3 <= end {
				pid := data[pos]
				alen := int(binary.LittleEndian.Uint16(data[pos+1 : pos+3]))
				pos += 3
				if pos+alen > end {
					pos = end
					break
				}
				ab := data[pos : pos+alen]
				pos += alen
				var count int
				actions, count = parseActionBlock(ab, pid, elapsedMS, actions)
				if count > 0 {
					apmTotal[pid] += count
					if elapsedMS <= apmEarlyWindowMS {
						apmEarly[pid] += count
					}
				}
			}
			pos = end
		case 0x20: // Chat message
			if pos+4 > len(data) {
				pos = len(data)
				break
			}
			pid := data[pos+1]
			n := int(binary.LittleEndian.Uint16(data[pos+2 : pos+4]))
			end := pos + 4 + n
			if end > len(data) {
				pos = len(data)
				break
			}
			if msg, ok := parseChatBlock(data[pos+4:end], pid, elapsedMS, playersByID); ok {
				chat = append(chat, msg)
			}
			pos = end
		case 0x22: // Checksum
			if pos+2 > len(data) {
				pos = len(data)
				break
			}
			pos += 2 + int(data[pos+1])
		case 0x23:
			pos += 11
		case 0x2F: // Forced game end countdown
			pos += 9
		default:
			// Stop cleanly on unknown trailing block rather than failing the whole replay.
			pos = len(data)
		}
	}

	durationMS := hdr.DurationMS
	if durationMS == 0 {
		durationMS = elapsedMS
	}

	players := make([]Player, 0, len(playerOrder))
	for _, pid := range playerOrder {
		p := *playersByID[pid]
		if !p.Observer {
			activeMS := durationMS
			if p.LeftAtMS > 0 && p.LeftAtMS < activeMS {
				activeMS = p.LeftAtMS
			}
			if activeMS > 0 {
				p.APM = computeAPM(apmTotal[pid], activeMS)
				earlyMS := activeMS
				if earlyMS > apmEarlyWindowMS {
					earlyMS = apmEarlyWindowMS
				}
				p.APM5m = computeAPM(apmEarly[pid], earlyMS)
			}
		}
		players = append(players, p)
	}

	return &Replay{
		Header:            hdr,
		DecompressedBytes: len(data),
		GameName:          gameName,
		Map:               mapPath,
		Creator:           creator,
		DurationMS:        durationMS,
		Format:            inferMatchFormat(players),
		Players:           players,
		Actions:           actions,
		Chat:              chat,
	}, nil
}

func parseChatBlock(payload []byte, pid uint8, timeMS uint32, playersByID map[uint8]*Player) (ChatMessage, bool) {
	if len(payload) < 2 {
		return ChatMessage{}, false
	}
	flags := payload[0]
	var mode string
	var msgBytes []byte
	switch flags {
	case 0x20:
		if len(payload) < 6 {
			return ChatMessage{}, false
		}
		switch binary.LittleEndian.Uint32(payload[1:5]) {
		case 0x00:
			mode = "all"
		case 0x01:
			mode = "allies"
		case 0x02:
			mode = "observers"
		default:
			mode = "private"
		}
		msgBytes = payload[5:]
	case 0x10:
		mode = "lobby"
		msgBytes = payload[1:]
	default:
		return ChatMessage{}, false
	}

	if idx := bytes.IndexByte(msgBytes, 0); idx >= 0 {
		msgBytes = msgBytes[:idx]
	}
	text := strings.TrimSpace(string(msgBytes))
	if text == "" {
		return ChatMessage{}, false
	}

	playerName := fmt.Sprintf("Player %d", pid)
	if p, ok := playersByID[pid]; ok && p.Name != "" {
		playerName = p.Name
	}

	return ChatMessage{
		TimeMS:   timeMS,
		Time:     formatGameTime(timeMS),
		PlayerID: pid,
		Player:   playerName,
		Mode:     mode,
		Message:  text,
	}, true
}

func computeAPM(actionCount int, durationMS uint32) int {
	if actionCount <= 0 || durationMS == 0 {
		return 0
	}
	return int(math.Round(float64(actionCount) * 60000.0 / float64(durationMS)))
}

func parseActionBlock(ab []byte, pid uint8, timeMS uint32, out []BuildAction) ([]BuildAction, int) {
	ap := 0
	apmCount := 0
	pendingDeselect := false
	suppressSubgroup := false

	flushDeselect := func() {
		if pendingDeselect {
			apmCount++
			pendingDeselect = false
		}
	}

	for ap < len(ab) {
		aid := ab[ap]
		ap++

		if aid != 0x16 && aid != 0x7A {
			flushDeselect()
		}

		switch aid {
		case 0x01, 0x02, 0x04, 0x05:
			// 0-byte non-APM actions (pause, resume, speed)
		case 0x1A:
			// Pre-subselection (auto-emitted before 0x19)
			suppressSubgroup = true
		case 0x61, 0x66, 0x67:
			// ESC / Choose Hero Skill / Choose Building submenu
			apmCount++
			suppressSubgroup = false
		case 0x03, 0x75:
			ap++
		case 0x06: // Save game (null-terminated filename)
			for ap < len(ab) && ab[ap] != 0 {
				ap++
			}
			ap++
		case 0x07:
			ap += 4
		case 0x10: // Unit/building ability without target (train, hero, upgrade, research, skill, item)
			if ap+14 > len(ab) {
				flushDeselect()
				return out, apmCount
			}
			out = appendObjectAction(out, ab[ap+2:ap+6], pid, timeMS, false)
			apmCount++
			suppressSubgroup = false
			ap += 14
		case 0x11: // Ability with target position (build structure, point-target ability)
			if ap+22 > len(ab) {
				flushDeselect()
				return out, apmCount
			}
			out = appendObjectAction(out, ab[ap+2:ap+6], pid, timeMS, false)
			apmCount++
			suppressSubgroup = false
			ap += 22
		case 0x12: // Ability with target position + object
			if ap+30 > len(ab) {
				flushDeselect()
				return out, apmCount
			}
			out = appendObjectAction(out, ab[ap+2:ap+6], pid, timeMS, false)
			apmCount++
			suppressSubgroup = false
			ap += 30
		case 0x13: // Give or drop item
			if ap+38 > len(ab) {
				flushDeselect()
				return out, apmCount
			}
			apmCount++
			suppressSubgroup = false
			ap += 38
		case 0x14: // Ability with two target positions
			if ap+43 > len(ab) {
				flushDeselect()
				return out, apmCount
			}
			apmCount++
			suppressSubgroup = false
			ap += 43
		case 0x16: // Change selection (deduplicate deselect+select pairs in the same block)
			if ap+3 > len(ab) {
				flushDeselect()
				return out, apmCount
			}
			selectMode := ab[ap]
			cnt := int(binary.LittleEndian.Uint16(ab[ap+1 : ap+3]))
			if ap+3+cnt*8 > len(ab) {
				flushDeselect()
				return out, apmCount
			}
			if selectMode == 0x02 {
				pendingDeselect = true
			} else {
				pendingDeselect = false
				apmCount++
			}
			suppressSubgroup = true
			ap += 3 + cnt*8
		case 0x17: // Assign group hotkey
			if ap+3 > len(ab) {
				flushDeselect()
				return out, apmCount
			}
			cnt := int(binary.LittleEndian.Uint16(ab[ap+1 : ap+3]))
			if ap+3+cnt*8 > len(ab) {
				flushDeselect()
				return out, apmCount
			}
			apmCount++
			suppressSubgroup = false
			ap += 3 + cnt*8
		case 0x18: // Select group hotkey
			if ap+2 > len(ab) {
				flushDeselect()
				return out, apmCount
			}
			apmCount++
			suppressSubgroup = true
			ap += 2
		case 0x19: // Select subgroup (skip auto-emitted subgroup sync right after selection/hotkey)
			if ap+12 > len(ab) {
				flushDeselect()
				return out, apmCount
			}
			if !suppressSubgroup {
				apmCount++
			}
			suppressSubgroup = false
			ap += 12
		case 0x1B: // Unknown / auto-emitted
			if ap+9 > len(ab) {
				flushDeselect()
				return out, apmCount
			}
			ap += 9
		case 0x1C: // Select ground item
			if ap+9 > len(ab) {
				flushDeselect()
				return out, apmCount
			}
			apmCount++
			suppressSubgroup = false
			ap += 9
		case 0x1D: // Cancel hero revival
			if ap+8 > len(ab) {
				flushDeselect()
				return out, apmCount
			}
			apmCount++
			suppressSubgroup = false
			ap += 8
		case 0x1E: // Remove unit/upgrade from building queue
			if ap+5 > len(ab) {
				flushDeselect()
				return out, apmCount
			}
			out = appendObjectAction(out, ab[ap+1:ap+5], pid, timeMS, true)
			apmCount++
			suppressSubgroup = false
			ap += 5
		case 0x50: // Change ally options
			ap += 5
		case 0x51: // Transfer resources
			ap += 9
		case 0x60: // Map trigger chat command
			ap += 8
			for ap < len(ab) && ab[ap] != 0 {
				ap++
			}
			ap++
		case 0x62, 0x68: // Scenario trigger / minimap ping
			ap += 12
		case 0x69, 0x6A: // Continue game
			ap += 16
		case 0x7A: // Reforged 2.0 command prefix (16 payload bytes, 17 bytes total; not an APM click)
			ap += 16
		default:
			flushDeselect()
			return out, apmCount
		}
	}
	flushDeselect()
	return out, apmCount
}

func appendObjectAction(out []BuildAction, raw4 []byte, pid uint8, timeMS uint32, isCancel bool) []BuildAction {
	if !isPrintableObjectCode(raw4) {
		return out
	}
	code := string([]byte{raw4[3], raw4[2], raw4[1], raw4[0]})
	name, cat, _ := lookupObject(code)
	if isCancel {
		cat = "cancel"
	}
	return append(out, BuildAction{
		TimeMS:   timeMS,
		Time:     formatGameTime(timeMS),
		PlayerID: pid,
		Code:     code,
		Name:     name,
		Category: cat,
	})
}

func isPrintableObjectCode(b []byte) bool {
	if len(b) != 4 {
		return false
	}
	for _, c := range b {
		if c < 0x30 || c > 0x7A {
			return false
		}
		isAlphaNum := (c >= '0' && c <= '9') || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
		if !isAlphaNum {
			return false
		}
	}
	return true
}

func readCString(b []byte, pos *int) (string, bool) {
	start := *pos
	for *pos < len(b) && b[*pos] != 0 {
		*pos++
	}
	if *pos >= len(b) {
		return "", false
	}
	s := string(b[start:*pos])
	*pos++
	return s, true
}

func decodeStatString(enc []byte) []byte {
	out := make([]byte, 0, len(enc))
	var mask byte
	for i, c := range enc {
		if i%8 == 0 {
			mask = c
			continue
		}
		bit := byte(1 << (i % 8))
		if mask&bit == 0 {
			out = append(out, c-1)
		} else {
			out = append(out, c)
		}
	}
	return out
}

func parseStatString(stat []byte) (mapPath, creator string) {
	if len(stat) <= 13 {
		return "", ""
	}
	pos := 13
	mapPath, _ = readCString(stat, &pos)
	creator, _ = readCString(stat, &pos)
	return mapPath, creator
}

func formatGameTime(ms uint32) string {
	totalSec := ms / 1000
	mins := totalSec / 60
	secs := totalSec % 60
	return fmt.Sprintf("%02d:%02d", mins, secs)
}

func inferMatchFormat(players []Player) string {
	teamCounts := map[int]int{}
	for _, p := range players {
		if p.Observer {
			continue
		}
		teamCounts[p.Team]++
	}
	if len(teamCounts) == 0 {
		return "unknown"
	}
	if len(teamCounts) > 2 {
		allOnes := true
		for _, c := range teamCounts {
			if c != 1 {
				allOnes = false
				break
			}
		}
		if allOnes {
			return fmt.Sprintf("%d-player FFA", len(teamCounts))
		}
	}
	teams := make([]int, 0, len(teamCounts))
	for t := range teamCounts {
		teams = append(teams, t)
	}
	sort.Ints(teams)
	parts := make([]string, 0, len(teams))
	for _, t := range teams {
		parts = append(parts, fmt.Sprintf("%d", teamCounts[t]))
	}
	return strings.Join(parts, "v")
}

// inferPlayerOutcome returns confirmed ("won"/"lost") or inferred ("likely_won"/"likely_lost"/"unknown") outcome.
func inferPlayerOutcome(rep *Replay, target Player) string {
	if target.Observer {
		return "observer"
	}
	if target.LeaveResult == 0x09 {
		return "won"
	}
	if target.LeaveResult == 0x08 {
		return "lost"
	}

	// If any active player received WC3's confirmed victory code (0x09), we know the winning team.
	for _, p := range rep.Players {
		if p.Observer {
			continue
		}
		if p.LeaveResult == 0x09 {
			if p.Team == target.Team {
				return "won"
			}
			return "lost"
		}
	}

	// Count active players remaining at end of replay per team.
	// A player who actively left has LeaveReason == 0x01 and LeaveResult == 0x0d (or left well before end).
	earlyLeft := func(p Player) bool {
		if p.LeaveReason == 0x01 && p.LeaveResult == 0x0d {
			return true
		}
		if p.LeftAtMS > 0 && rep.DurationMS > 5000 && p.LeftAtMS < rep.DurationMS-2000 {
			return true
		}
		return false
	}

	myTeamTotal, myTeamLeft := 0, 0
	oppTeamsRemaining := map[int]int{}
	oppTeamsTotal := map[int]int{}

	for _, p := range rep.Players {
		if p.Observer {
			continue
		}
		if p.Team == target.Team {
			myTeamTotal++
			if earlyLeft(p) {
				myTeamLeft++
			}
		} else {
			oppTeamsTotal[p.Team]++
			if !earlyLeft(p) {
				oppTeamsRemaining[p.Team]++
			}
		}
	}

	if myTeamTotal == 0 || len(oppTeamsTotal) == 0 {
		return "unknown"
	}

	anyOppFull := false
	allOppEliminated := true
	for t, tot := range oppTeamsTotal {
		rem := oppTeamsRemaining[t]
		if rem > 0 {
			allOppEliminated = false
		}
		if rem == tot {
			anyOppFull = true
		}
	}

	if earlyLeft(target) && anyOppFull && myTeamLeft >= 1 {
		return "likely_lost"
	}
	if !earlyLeft(target) && allOppEliminated {
		return "likely_won"
	}
	return "unknown"
}

// findPlayer resolves a player by exact name, BattleTag prefix (before '#'), or unique substring (all case-insensitive).
func findPlayer(players []Player, query string) (Player, error) {
	var active []Player
	for _, p := range players {
		if !p.Observer {
			active = append(active, p)
		}
	}

	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		if len(active) == 1 {
			return active[0], nil
		}
		return Player{}, fmt.Errorf("--player is required for multi-player replays (available: %s)", formatPlayerList(active))
	}

	// 1. Exact case-insensitive match
	for _, p := range active {
		if strings.ToLower(p.Name) == q {
			return p, nil
		}
	}
	// 2. BattleTag prefix match (e.g. "OrcPlayer" matches "OrcPlayer#1234")
	var prefixMatches []Player
	for _, p := range active {
		base := p.Name
		if idx := strings.IndexByte(base, '#'); idx >= 0 {
			base = base[:idx]
		}
		if strings.ToLower(base) == q {
			prefixMatches = append(prefixMatches, p)
		}
	}
	if len(prefixMatches) == 1 {
		return prefixMatches[0], nil
	}
	// 3. Unique substring match
	var subMatches []Player
	for _, p := range active {
		if strings.Contains(strings.ToLower(p.Name), q) {
			subMatches = append(subMatches, p)
		}
	}
	if len(subMatches) == 1 {
		return subMatches[0], nil
	}
	if len(subMatches) > 1 {
		return Player{}, fmt.Errorf("ambiguous player %q matched %s", query, formatPlayerList(subMatches))
	}
	return Player{}, fmt.Errorf("player %q not found (available: %s)", query, formatPlayerList(active))
}

func formatPlayerList(players []Player) string {
	names := make([]string, 0, len(players))
	for _, p := range players {
		names = append(names, p.Name)
	}
	return strings.Join(names, ", ")
}

func filterPlayerActions(actions []BuildAction, pid uint8, until time.Duration, raw bool) []BuildAction {
	var untilMS uint32
	if until > 0 {
		untilMS = uint32(until / time.Millisecond)
	}

	dedupCategory := func(cat string) bool {
		return cat == "hero" || cat == "upgrade" || cat == "research" || cat == "skill"
	}

	var filtered []BuildAction
	lastSeen := map[string]uint32{}

	for _, a := range actions {
		if a.PlayerID != pid {
			continue
		}
		if untilMS > 0 && a.TimeMS > untilMS {
			continue
		}
		if !raw && dedupCategory(a.Category) {
			if prev, ok := lastSeen[a.Code]; ok && a.TimeMS-prev <= 2000 {
				continue
			}
		}
		lastSeen[a.Code] = a.TimeMS
		filtered = append(filtered, a)
	}
	return filtered
}

func mapBaseName(mapPath string) string {
	if mapPath == "" {
		return ""
	}
	clean := strings.ReplaceAll(mapPath, "\\", "/")
	return filepath.Base(clean)
}
