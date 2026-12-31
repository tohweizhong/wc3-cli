package main

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"sort"
	"testing"
	"time"
)

type synthPlayer struct {
	id          uint8
	name        string
	team        uint8
	color       uint8
	race        uint8
	observer    bool
	leftAtMS    uint32
	leaveReason uint32
	leaveResult uint32
}

type synthAction struct {
	timeMS uint32
	pid    uint8
	kind   byte // 0x10, 0x11, 0x1E
	code   string
	with7A bool
}

// buildSyntheticW3G constructs a valid Reforged (or classic) .w3g binary in memory for testing.
func buildSyntheticW3G(t *testing.T, reforged bool, mapPath string, players []synthPlayer, actions []synthAction, durationMS uint32) []byte {
	t.Helper()

	var payload bytes.Buffer
	// 4 unknown startup bytes
	payload.Write([]byte{0x10, 0x01, 0x00, 0x00})

	// Host player record (first player)
	host := players[0]
	payload.WriteByte(0x00)
	payload.WriteByte(host.id)
	payload.WriteString(host.name)
	payload.WriteByte(0x00)
	payload.WriteByte(0x00) // extraLen = 0

	// Game name + null separator
	payload.WriteString("BNet")
	payload.WriteByte(0x00)
	payload.WriteByte(0x00)

	// Encoded stat string (13 header bytes + mapPath + \0 + creator + \0)
	var rawStat bytes.Buffer
	rawStat.Write(make([]byte, 13))
	rawStat.WriteString(mapPath)
	rawStat.WriteByte(0x00)
	rawStat.WriteString("Battle.net")
	rawStat.WriteByte(0x00)
	payload.Write(encodeStatString(rawStat.Bytes()))
	payload.WriteByte(0x00)

	// playerCount, gameType, langID
	_ = binary.Write(&payload, binary.LittleEndian, uint32(len(players)))
	_ = binary.Write(&payload, binary.LittleEndian, uint32(0x104080))
	_ = binary.Write(&payload, binary.LittleEndian, uint32(0))

	// Additional 0x16 player records
	for _, p := range players[1:] {
		payload.WriteByte(0x16)
		payload.WriteByte(p.id)
		payload.WriteString(p.name)
		payload.WriteByte(0x00)
		payload.WriteByte(0x00)           // extraLen = 0
		payload.Write([]byte{0, 0, 0, 0}) // 4 trailing zero bytes
	}

	// Reforged 0x38 metadata record
	if reforged {
		payload.WriteByte(0x38)
		payload.WriteByte(0x03)
		_ = binary.Write(&payload, binary.LittleEndian, uint32(4))
		payload.Write([]byte{0xDE, 0xAD, 0xBE, 0xEF})
	}

	// GameStartRecord 0x19
	var startBody bytes.Buffer
	startBody.WriteByte(byte(len(players)))
	for _, p := range players {
		team := p.team
		if p.observer {
			team = 24
		}
		startBody.Write([]byte{
			p.id,
			100, // download progress
			2,   // slot status: used
			0,   // human
			team,
			p.color,
			p.race,
			1,   // AI strength
			100, // handicap
		})
	}
	startBody.Write([]byte{0, 0, 0, 0, 0, byte(len(players))}) // randomSeed + selectMode + startSpots

	payload.WriteByte(0x19)
	_ = binary.Write(&payload, binary.LittleEndian, uint16(startBody.Len()))
	payload.Write(startBody.Bytes())

	// Start blocks
	payload.Write([]byte{0x1A, 1, 0, 0, 0})
	payload.Write([]byte{0x1B, 1, 0, 0, 0})
	payload.Write([]byte{0x1C, 1, 0, 0, 0})

	// Emit TimeSlot blocks (0x1F) for actions in chronological order.
	var curMS uint32
	advanceTime := func(targetMS uint32) {
		for targetMS > curMS {
			delta := targetMS - curMS
			if delta > 50000 {
				delta = 50000
			}
			curMS += delta
			payload.WriteByte(0x1F)
			_ = binary.Write(&payload, binary.LittleEndian, uint16(2))
			_ = binary.Write(&payload, binary.LittleEndian, uint16(delta))
		}
	}

	var leaves []synthPlayer
	for _, p := range players {
		if p.leftAtMS > 0 {
			leaves = append(leaves, p)
		}
	}
	sort.SliceStable(leaves, func(i, j int) bool {
		return leaves[i].leftAtMS < leaves[j].leftAtMS
	})
	emitLeave := func(p synthPlayer) {
		if p.leftAtMS > curMS {
			advanceTime(p.leftAtMS)
		}
		payload.WriteByte(0x17)
		_ = binary.Write(&payload, binary.LittleEndian, p.leaveReason)
		payload.WriteByte(p.id)
		_ = binary.Write(&payload, binary.LittleEndian, p.leaveResult)
		_ = binary.Write(&payload, binary.LittleEndian, uint32(4))
	}
	leaveIdx := 0

	for _, act := range actions {
		for leaveIdx < len(leaves) && leaves[leaveIdx].leftAtMS <= act.timeMS {
			emitLeave(leaves[leaveIdx])
			leaveIdx++
		}
		var inc uint16
		if act.timeMS > curMS {
			if act.timeMS-curMS > 50000 {
				advanceTime(act.timeMS - 1000)
			}
			inc = uint16(act.timeMS - curMS)
			curMS = act.timeMS
		}

		var ab bytes.Buffer
		if act.with7A {
			ab.WriteByte(0x7A)
			ab.Write(make([]byte, 16))
		}
		revCode := []byte{act.code[3], act.code[2], act.code[1], act.code[0]}
		switch act.kind {
		case 0x10:
			ab.WriteByte(0x10)
			ab.Write([]byte{0x00, 0x00}) // flags
			ab.Write(revCode)
			ab.Write(make([]byte, 8))
		case 0x11:
			ab.WriteByte(0x11)
			ab.Write([]byte{0x00, 0x00})
			ab.Write(revCode)
			ab.Write(make([]byte, 16)) // unk(8) + x(4) + y(4)
		case 0x1E:
			ab.WriteByte(0x1E)
			ab.WriteByte(0x00) // slot
			ab.Write(revCode)
		}

		var slotBuf bytes.Buffer
		_ = binary.Write(&slotBuf, binary.LittleEndian, inc)
		slotBuf.WriteByte(act.pid)
		_ = binary.Write(&slotBuf, binary.LittleEndian, uint16(ab.Len()))
		slotBuf.Write(ab.Bytes())

		payload.WriteByte(0x1F)
		_ = binary.Write(&payload, binary.LittleEndian, uint16(slotBuf.Len()))
		payload.Write(slotBuf.Bytes())
	}

	// Emit remaining LeaveGame blocks (0x17)
	for leaveIdx < len(leaves) {
		emitLeave(leaves[leaveIdx])
		leaveIdx++
	}

	// Compress payload into one zlib block.
	raw := payload.Bytes()
	var compBuf bytes.Buffer
	zw := zlib.NewWriter(&compBuf)
	if _, err := zw.Write(raw); err != nil {
		t.Fatalf("zlib write: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zlib close: %v", err)
	}
	comp := compBuf.Bytes()

	// Build 68-byte header + block header + compressed data.
	var hdr w3gHeader
	copy(hdr.Magic[:], w3gMagic)
	hdr.HeaderSize = 68
	hdr.HeaderVersion = 1
	hdr.DecompressedSize = uint32(len(raw))
	hdr.BlockCount = 1
	copy(hdr.GameID[:], "PX3W")
	if reforged {
		hdr.Version = 10200
		hdr.Build = 7003
		hdr.CompressedSize = uint32(68 + 12 + len(comp))
	} else {
		hdr.Version = 26
		hdr.Build = 6059
		hdr.CompressedSize = uint32(68 + 8 + len(comp))
	}
	hdr.Flags = 0x8000
	hdr.DurationMS = durationMS

	var fileBuf bytes.Buffer
	_ = binary.Write(&fileBuf, binary.LittleEndian, &hdr)
	if reforged {
		_ = binary.Write(&fileBuf, binary.LittleEndian, w3gBlockHeaderReforged{
			CompressedSize:   uint32(len(comp)),
			DecompressedSize: uint32(len(raw)),
		})
	} else {
		_ = binary.Write(&fileBuf, binary.LittleEndian, w3gBlockHeaderClassic{
			CompressedSize:   uint16(len(comp)),
			DecompressedSize: uint16(len(raw)),
		})
	}
	fileBuf.Write(comp)
	return fileBuf.Bytes()
}

func encodeStatString(raw []byte) []byte {
	var out []byte
	for i := 0; i < len(raw); i += 7 {
		end := i + 7
		if end > len(raw) {
			end = len(raw)
		}
		chunk := raw[i:end]
		var mask byte = 1
		var encoded []byte
		for j, b := range chunk {
			if b%2 == 0 {
				encoded = append(encoded, b+1)
			} else {
				mask |= 1 << (j + 1)
				encoded = append(encoded, b)
			}
		}
		out = append(out, mask)
		out = append(out, encoded...)
	}
	return out
}

func TestParseReplayReforgedAndClassic(t *testing.T) {
	players := []synthPlayer{
		{id: 1, name: "OrcPlayer#1234", team: 0, color: 1, race: 0x02, leftAtMS: 330000, leaveReason: 0x01, leaveResult: 0x0d},
		{id: 2, name: "Opponent#9999", team: 1, color: 2, race: 0x01, leftAtMS: 330000, leaveReason: 0x0c, leaveResult: 0x07},
		{id: 3, name: "Blizzard", observer: true},
	}
	actions := []synthAction{
		{timeMS: 3000, pid: 1, kind: 0x10, code: "opeo", with7A: true},
		{timeMS: 20000, pid: 1, kind: 0x11, code: "oalt"},
		{timeMS: 35000, pid: 1, kind: 0x11, code: "otrb"},
		{timeMS: 50000, pid: 1, kind: 0x11, code: "ofor"},
		{timeMS: 85000, pid: 1, kind: 0x10, code: "Otch", with7A: true},
		{timeMS: 85500, pid: 1, kind: 0x10, code: "Otch", with7A: true}, // double click -> deduplicated
		{timeMS: 120000, pid: 1, kind: 0x10, code: "ohun", with7A: true},
		{timeMS: 130000, pid: 1, kind: 0x1E, code: "ohun"},
		{timeMS: 180000, pid: 1, kind: 0x10, code: "ostr", with7A: true},
		{timeMS: 320000, pid: 1, kind: 0x10, code: "ofrt", with7A: true}, // past 5m cutoff
		{timeMS: 25000, pid: 2, kind: 0x11, code: "halt"},
	}

	for _, tc := range []struct {
		name     string
		reforged bool
	}{
		{"reforged_2.0", true},
		{"classic_pre132", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := buildSyntheticW3G(t, tc.reforged, "Maps/Season9/(8)TwilightRuins_LV.w3x", players, actions, 330000)
			rep, err := parseReplayFromReader(bytes.NewReader(raw))
			if err != nil {
				t.Fatalf("parseReplayFromReader: %v", err)
			}

			if mapBaseName(rep.Map) != "(8)TwilightRuins_LV.w3x" {
				t.Errorf("map = %q, want (8)TwilightRuins_LV.w3x", rep.Map)
			}
			if rep.Format != "1v1" {
				t.Errorf("format = %q, want 1v1", rep.Format)
			}

			p, err := findPlayer(rep.Players, "orcplayer")
			if err != nil {
				t.Fatalf("findPlayer(orcplayer): %v", err)
			}
			if p.Race != "Orc" {
				t.Errorf("race = %q, want Orc", p.Race)
			}
			if got := inferPlayerOutcome(rep, p); got != "likely_lost" {
				t.Errorf("outcome = %q, want likely_lost", got)
			}

			filtered := filterPlayerActions(rep.Actions, p.ID, 5*time.Minute, false)
			// Expect 8 actions (10 for pid 1 minus 1 dup Otch minus 1 past 5m ofrt)
			if len(filtered) != 8 {
				t.Fatalf("len(filtered) = %d, want 8 (%+v)", len(filtered), filtered)
			}

			m := computeMilestones(filtered)
			if m.FirstHero != "Tauren Chieftain" || m.FirstHeroAt != "01:25" {
				t.Errorf("first hero = %q @ %q, want Tauren Chieftain @ 01:25", m.FirstHero, m.FirstHeroAt)
			}
			if m.Tier2At != "03:00" {
				t.Errorf("tier2 = %q, want 03:00", m.Tier2At)
			}
		})
	}
}

func TestParseW3GInvalidMagic(t *testing.T) {
	bad := make([]byte, 68)
	copy(bad, "Not a Warcraft replay")
	if _, err := parseW3GHeader(bytes.NewReader(bad)); err == nil {
		t.Fatal("expected error for invalid magic header, got nil")
	}
}

func TestParseActionBlockAPM(t *testing.T) {
	// Build a command block with:
	// 1. 0x7A Reforged prefix (0 APM) + 0x10 train Peon (+1 APM)
	// 2. 0x16 deselect (mode=2, 1 unit) + 0x16 select (mode=1, 1 unit) -> paired, counts as +1 APM
	// 3. 0x1A pre-subselection (0 APM) + 0x19 auto subgroup (0 APM because right after 0x16/0x1A)
	// 4. 0x19 manual Tab subgroup switch (+1 APM)
	// 5. 0x18 select hotkey (+1 APM) + 0x19 auto subgroup (0 APM)
	// 6. 0x16 standalone deselect (mode=2, 1 unit) at end of block (+1 APM)
	// Total expected: 5 APM actions.
	var ab []byte
	ab = append(ab, 0x7A)
	ab = append(ab, make([]byte, 16)...)
	ab = append(ab, 0x10, 0, 0, 'o', 'e', 'p', 'o')
	ab = append(ab, make([]byte, 8)...)

	// 0x16 deselect (1 unit = 8 bytes)
	ab = append(ab, 0x16, 0x02, 1, 0)
	ab = append(ab, make([]byte, 8)...)
	// 0x16 select (1 unit = 8 bytes)
	ab = append(ab, 0x16, 0x01, 1, 0)
	ab = append(ab, make([]byte, 8)...)

	// 0x1A + auto 0x19
	ab = append(ab, 0x1A)
	ab = append(ab, 0x19)
	ab = append(ab, make([]byte, 12)...)

	// manual 0x19
	ab = append(ab, 0x19)
	ab = append(ab, make([]byte, 12)...)

	// 0x18 select hotkey + auto 0x19
	ab = append(ab, 0x18, 0x01, 0x00)
	ab = append(ab, 0x19)
	ab = append(ab, make([]byte, 12)...)

	// standalone 0x16 deselect at end
	ab = append(ab, 0x16, 0x02, 1, 0)
	ab = append(ab, make([]byte, 8)...)

	actions, apm := parseActionBlock(ab, 1, 10000, nil)
	if len(actions) != 1 || actions[0].Code != "opeo" {
		t.Errorf("unexpected decoded build actions: %+v", actions)
	}
	if apm != 5 {
		t.Errorf("apm count = %d, want 5", apm)
	}
}

func TestPlayerAPMCalculation(t *testing.T) {
	// 10-minute replay:
	// Player 1 stays full 10m: 10 actions in first 5m (2 APM in 0-5m) + 20 actions in 5-10m = 30 total -> 3 APM overall.
	// Player 2 leaves at 5m: 15 actions in first 5m -> 3 APM overall (using 5m active time, not 10m!).
	players := []synthPlayer{
		{id: 1, name: "FullGame#1111", team: 0, color: 1, race: 0x02, leftAtMS: 600000},
		{id: 2, name: "EarlyLeaver#2222", team: 1, color: 2, race: 0x01, leftAtMS: 300000, leaveReason: 0x01, leaveResult: 0x0d},
	}
	var actions []synthAction
	for i := 0; i < 10; i++ {
		actions = append(actions, synthAction{timeMS: uint32((i + 1) * 20000), pid: 1, kind: 0x10, code: "opeo", with7A: true})
	}
	for i := 0; i < 15; i++ {
		actions = append(actions, synthAction{timeMS: uint32((i + 1) * 15000), pid: 2, kind: 0x10, code: "hpea", with7A: true})
	}
	for i := 0; i < 20; i++ {
		actions = append(actions, synthAction{timeMS: uint32(310000 + i*10000), pid: 1, kind: 0x10, code: "ohun", with7A: true})
	}
	sort.SliceStable(actions, func(i, j int) bool {
		return actions[i].timeMS < actions[j].timeMS
	})

	raw := buildSyntheticW3G(t, true, "Maps/(2)EchoIsles.w3x", players, actions, 600000)
	rep, err := parseReplayFromReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("parseReplayFromReader: %v", err)
	}

	p1, err := findPlayer(rep.Players, "fullgame")
	if err != nil {
		t.Fatal(err)
	}
	if p1.APM != 3 || p1.APM5m != 2 {
		t.Errorf("p1 APM=(%d, 5m:%d), want (3, 2)", p1.APM, p1.APM5m)
	}

	p2, err := findPlayer(rep.Players, "earlyleaver")
	if err != nil {
		t.Fatal(err)
	}
	if p2.APM != 3 || p2.APM5m != 3 {
		t.Errorf("p2 APM=(%d, 5m:%d), want (3, 3) using active play time", p2.APM, p2.APM5m)
	}
}

func TestParseChatBlock(t *testing.T) {
	players := map[uint8]*Player{
		1: {ID: 1, Name: "PlayerOne#1111"},
		2: {ID: 2, Name: "PlayerTwo#2222"},
	}

	// All-chat message (flags=0x20, mode=0x00)
	var allBuf bytes.Buffer
	allBuf.WriteByte(0x20)
	_ = binary.Write(&allBuf, binary.LittleEndian, uint32(0x00))
	allBuf.WriteString("glhf\x00")
	msg, ok := parseChatBlock(allBuf.Bytes(), 1, 5000, players)
	if !ok || msg.Mode != "all" || msg.Player != "PlayerOne#1111" || msg.Message != "glhf" || msg.Time != "00:05" {
		t.Errorf("unexpected all-chat parse: ok=%v msg=%+v", ok, msg)
	}

	// Allied-chat message (flags=0x20, mode=0x01)
	var allyBuf bytes.Buffer
	allyBuf.WriteByte(0x20)
	_ = binary.Write(&allyBuf, binary.LittleEndian, uint32(0x01))
	allyBuf.WriteString("pushing at 8:30\x00")
	msg2, ok := parseChatBlock(allyBuf.Bytes(), 2, 480000, players)
	if !ok || msg2.Mode != "allies" || msg2.Player != "PlayerTwo#2222" || msg2.Message != "pushing at 8:30" {
		t.Errorf("unexpected ally-chat parse: ok=%v msg=%+v", ok, msg2)
	}

	// Lobby chat (flags=0x10)
	lobby := append([]byte{0x10}, []byte("ready?\x00")...)
	msg3, ok := parseChatBlock(lobby, 1, 0, players)
	if !ok || msg3.Mode != "lobby" || msg3.Message != "ready?" {
		t.Errorf("unexpected lobby-chat parse: ok=%v msg=%+v", ok, msg3)
	}
}
