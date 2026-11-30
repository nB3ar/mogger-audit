package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// ---------------------------------------------------------------------------
// Lua literals as WoW writes them
// ---------------------------------------------------------------------------

var errUnterminated = errors.New("unterminated string in the saved file")

// readLuaString reads a Lua string literal from just after its opening quote.
// WoW writes "...", with \" \\ \n and \ddd escapes. \ddd is one byte, so an
// escaped UTF-8 character comes back whole.
func readLuaString(text []byte, start int) ([]byte, error) {
	out := make([]byte, 0, 256)
	i := start
	for i < len(text) {
		c := text[i]
		if c == '"' {
			return out, nil
		}
		if c != '\\' {
			out = append(out, c)
			i++
			continue
		}
		i++
		if i >= len(text) {
			break
		}
		n := text[i]
		switch n {
		case 'n':
			out = append(out, '\n')
		case 't':
			out = append(out, '\t')
		case 'r':
			out = append(out, '\r')
		case 'a':
			out = append(out, 7)
		case 'b':
			out = append(out, 8)
		case 'f':
			out = append(out, 12)
		case 'v':
			out = append(out, 11)
		case '\n':
			out = append(out, '\n')
		default:
			if n >= '0' && n <= '9' {
				v, k := 0, 0
				for k < 3 && i < len(text) && text[i] >= '0' && text[i] <= '9' {
					v = v*10 + int(text[i]-'0')
					i++
					k++
				}
				out = append(out, byte(v))
				continue
			}
			out = append(out, n) // \" \\ \' and anything else: the character itself
		}
		i++
	}
	return nil, errUnterminated
}

// ---------------------------------------------------------------------------
// MMS: ActivePromoterDB.auditExport.json
// ---------------------------------------------------------------------------

var (
	reAuditExport = regexp.MustCompile(`\["auditExport"\]\s*=\s*\{`)
	reJSONField   = regexp.MustCompile(`\["json"\]\s*=\s*"`)
)

// readMmsExport returns the export MMS saved, or nil when the file holds none.
func readMmsExport(path string) (map[string]any, error) {
	text, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	block := reAuditExport.FindIndex(text)
	if block == nil {
		return nil, nil
	}
	field := reJSONField.FindIndex(text[block[0]:])
	if field == nil {
		return nil, nil
	}
	raw, err := readLuaString(text, block[0]+field[1])
	if err != nil {
		return nil, err
	}
	var payload any
	if err := decodeJSON(raw, &payload); err != nil {
		return nil, fmt.Errorf("the MMS export is not valid JSON: %w", err)
	}
	m, ok := payload.(map[string]any)
	if !ok {
		return nil, errors.New("the MMS export is not a JSON object")
	}
	return m, nil
}

// ---------------------------------------------------------------------------
// Bank OS: GBL_Data[guild].ledger and GBL_InventoryExport
// ---------------------------------------------------------------------------

type BankTx struct {
	TransactionID string  `json:"transactionId"`
	Timestamp     int64   `json:"timestamp"`
	Type          string  `json:"type"`
	Character     string  `json:"character"`
	Stream        int64   `json:"stream"`
	Copper        *int64  `json:"copper,omitempty"`
	Quantity      *int64  `json:"quantity,omitempty"`
	ItemID        *int64  `json:"itemId,omitempty"`
	Item          *string `json:"item,omitempty"`
	TargetTab     *int64  `json:"targetTab,omitempty"`
}

type InvTab struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type InvItem struct {
	Tab      int64  `json:"tab"`
	Slot     int64  `json:"slot"`
	ItemID   int64  `json:"itemId"`
	Quantity int64  `json:"quantity"`
	Link     string `json:"link"`
	Name     string `json:"name"`
}

type Inventory struct {
	SnapshotID string    `json:"snapshotId"`
	ScannedAt  int64     `json:"scannedAt"`
	Scanner    string    `json:"scanner"`
	Gold       int64     `json:"gold"`
	Complete   bool      `json:"complete"`
	Tabs       []InvTab  `json:"tabs"`
	Items      []InvItem `json:"items"`
}

type BankPayload struct {
	GuildKey     string
	Transactions []BankTx
	Inventory    *Inventory
}

var (
	reGblData   = regexp.MustCompile(`GBL_Data\s*=\s*\{`)
	reGuildKey  = regexp.MustCompile(`\["((?:\\.|[^"\\])+)"\]\s*=\s*\{`)
	reLedger    = regexp.MustCompile(`(?:\["ledger"\]|ledger)\s*=\s*\{`)
	reHasLid    = regexp.MustCompile(`(?i)(?:\["lid"\]|(?:^|[^\w])lid)\s*=`)
	reInventory = regexp.MustCompile(`GBL_InventoryExport\s*=\s*"`)
	fieldRes    = map[string]*regexp.Regexp{}
)

// A ledger row's field, bracketed (["lid"] = ...) or bare (lid = ...), as text or a whole number.
func fieldRe(name string) *regexp.Regexp {
	if re, ok := fieldRes[name]; ok {
		return re
	}
	q := regexp.QuoteMeta(name)
	re := regexp.MustCompile(`(?:\["` + q + `"\]|(?:^|[^\w])` + q + `)\s*=\s*(?:"((?:\\.|[^"\\])*)"|(-?\d+))`)
	fieldRes[name] = re
	return re
}

func init() {
	for _, f := range []string{"lid", "ty", "k", "t", "n", "g", "c", "id", "nm", "t2"} {
		fieldRe(f)
	}
}

type luaField struct {
	text  string
	num   int64
	isNum bool
}

func getField(row []byte, name string) *luaField {
	m := fieldRe(name).FindSubmatchIndex(row)
	if m == nil {
		return nil
	}
	if m[2] >= 0 {
		s := string(row[m[2]:m[3]])
		s = strings.ReplaceAll(s, `\\`, `\`)
		s = strings.ReplaceAll(s, `\"`, `"`)
		return &luaField{text: s}
	}
	n, err := strconv.ParseInt(string(row[m[4]:m[5]]), 10, 64)
	if err != nil {
		return nil
	}
	return &luaField{num: n, isNum: true}
}

func (f *luaField) str() string {
	if f == nil {
		return ""
	}
	if f.isNum {
		return strconv.FormatInt(f.num, 10)
	}
	return f.text
}

func (f *luaField) truthy() bool {
	if f == nil {
		return false
	}
	if f.isNum {
		return f.num != 0
	}
	return f.text != ""
}

func (f *luaField) long(name string) (int64, error) {
	if f.isNum {
		return f.num, nil
	}
	v, err := asInt64(f.text)
	if err != nil {
		return 0, fmt.Errorf("ledger field %s: %w", name, err)
	}
	return v, nil
}

func optLong(row []byte, name string) (*int64, error) {
	f := getField(row, name)
	if f == nil {
		return nil, nil
	}
	v, err := f.long(name)
	if err != nil {
		return nil, err
	}
	return &v, nil
}

var bankTypes = map[string]string{"d": "deposit", "w": "withdraw", "m": "move", "r": "repair", "b": "buyTab", "s": "summary"}

// readBankSavedVariables extracts each serialized ledger row without running Lua.
func readBankSavedVariables(path string) (*BankPayload, error) {
	text, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	data := reGblData.FindIndex(text)
	if data == nil {
		return nil, nil
	}
	afterData := data[1]
	gm := reGuildKey.FindSubmatchIndex(text[afterData:])
	if gm == nil {
		return nil, nil
	}
	guildKey := string(text[afterData+gm[2] : afterData+gm[3]])
	ledgerStart := afterData + gm[1]
	lm := reLedger.FindIndex(text[ledgerStart:])
	if lm == nil {
		return nil, nil
	}
	start := ledgerStart + lm[1]

	var rows [][]byte
	depth, quoted, escaped, tableStart := 1, false, false, -1
	for i := start; i < len(text); i++ {
		ch := text[i]
		if quoted {
			switch {
			case escaped:
				escaped = false
			case ch == '\\':
				escaped = true
			case ch == '"':
				quoted = false
			}
			continue
		}
		if ch == '"' {
			quoted = true
			continue
		}
		if ch == '{' {
			if depth == 1 {
				tableStart = i
			}
			depth++
			continue
		}
		if ch == '}' {
			depth--
			if depth == 1 && tableStart >= 0 {
				chunk := text[tableStart : i+1]
				if reHasLid.Match(chunk) {
					rows = append(rows, chunk)
				}
				tableStart = -1
			}
			if depth == 0 {
				break
			}
		}
	}

	txs := make([]BankTx, 0, len(rows))
	for _, row := range rows {
		lid, ty, stream, ts, character := getField(row, "lid"), getField(row, "ty"), getField(row, "k"), getField(row, "t"), getField(row, "n")
		if !lid.truthy() || ty == nil || stream == nil || ts == nil || !character.truthy() {
			continue
		}
		typ, ok := bankTypes[strings.ToLower(ty.str())]
		if !ok {
			continue
		}
		tsv, err := ts.long("t")
		if err != nil {
			return nil, err
		}
		sv, err := stream.long("k")
		if err != nil {
			return nil, err
		}
		name := []rune(character.str())
		if len(name) > 80 {
			name = name[:80]
		}
		tx := BankTx{TransactionID: "mbo:" + guildKey + ":" + lid.str(), Timestamp: tsv, Type: typ, Character: string(name), Stream: sv}
		if tx.Copper, err = optLong(row, "g"); err != nil {
			return nil, err
		}
		if tx.Quantity, err = optLong(row, "c"); err != nil {
			return nil, err
		}
		if tx.ItemID, err = optLong(row, "id"); err != nil {
			return nil, err
		}
		if item := getField(row, "nm"); item.truthy() {
			s := item.str()
			tx.Item = &s
		}
		if tx.TargetTab, err = optLong(row, "t2"); err != nil {
			return nil, err
		}
		txs = append(txs, tx)
	}

	inv, err := readInventoryExport(text)
	if err != nil {
		return nil, err
	}
	return &BankPayload{GuildKey: guildKey, Transactions: txs, Inventory: inv}, nil
}

// readInventoryExport reads GBL_InventoryExport: a compact line protocol whose separators
// are the literal two-character sequences \n and \t inside the saved string.
func readInventoryExport(text []byte) (*Inventory, error) {
	m := reInventory.FindIndex(text)
	if m == nil {
		return nil, nil
	}
	raw, err := readLuaString(text, m[1])
	if err != nil {
		return nil, err
	}
	var meta *Inventory
	tabs := []InvTab{}
	items := []InvItem{}
	num := func(s string) (int64, error) { return asInt64(s) }
	for _, line := range strings.Split(string(raw), `\n`) {
		if line == "" {
			continue
		}
		p := strings.Split(line, `\t`)
		switch {
		case p[0] == "$meta" && len(p) >= 6:
			at, err := num(p[2])
			if err != nil {
				return nil, err
			}
			gold, err := num(p[4])
			if err != nil {
				return nil, err
			}
			meta = &Inventory{SnapshotID: p[1], ScannedAt: at, Scanner: p[3], Gold: gold, Complete: p[5] == "1"}
		case p[0] == "$tab" && len(p) >= 3:
			id, err := num(p[1])
			if err != nil {
				return nil, err
			}
			tabs = append(tabs, InvTab{ID: id, Name: p[2]})
		case p[0] == "$item" && len(p) >= 7:
			var v [4]int64
			for k := 0; k < 4; k++ {
				if v[k], err = num(p[k+1]); err != nil {
					return nil, err
				}
			}
			items = append(items, InvItem{Tab: v[0], Slot: v[1], ItemID: v[2], Quantity: v[3], Link: p[5], Name: p[6]})
		}
	}
	if meta != nil && meta.SnapshotID != "" && meta.ScannedAt > 0 && meta.Complete && len(tabs) > 0 {
		meta.Tabs, meta.Items = tabs, items
		return meta, nil
	}
	return nil, nil
}

// ---------------------------------------------------------------------------
// The saved files
// ---------------------------------------------------------------------------

type savedFile struct {
	Path string
	Wow  string
	Time int64
	Kind string // mms or bank
}

// savedFiles finds WTF/Account/*/SavedVariables/{MoggerManagementSystem,MoggerBankOS}.lua.
func savedFiles(c *Config) []savedFile {
	var out []savedFile
	for _, wow := range c.WowFolders {
		accounts, err := os.ReadDir(filepath.Join(wow, "WTF", "Account"))
		if err != nil {
			continue
		}
		names := make([]string, 0, len(accounts))
		for _, d := range accounts {
			if d.IsDir() {
				names = append(names, d.Name())
			}
		}
		sort.Strings(names)
		for _, kind := range []struct{ file, kind string }{{"MoggerManagementSystem.lua", "mms"}, {"MoggerBankOS.lua", "bank"}} {
			for _, acct := range names {
				p := filepath.Join(wow, "WTF", "Account", acct, "SavedVariables", kind.file)
				fi, err := os.Stat(p)
				if err != nil || fi.IsDir() {
					continue
				}
				out = append(out, savedFile{Path: p, Wow: wow, Time: fi.ModTime().UnixNano(), Kind: kind.kind})
			}
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// MMS records -> ClavAI schemas
// ---------------------------------------------------------------------------

type ApiEvent struct {
	EventID            string  `json:"eventId"`
	EventType          string  `json:"eventType"`
	Character          string  `json:"character"`
	Actor              any     `json:"actor"`
	OldRank            any     `json:"oldRank"`
	NewRank            any     `json:"newRank"`
	Rank               any     `json:"rank"`
	Timestamp          *string `json:"timestamp"`
	TimestampPrecision string  `json:"timestampPrecision"`
	Source             string  `json:"source"`
	RecordedAt         *string `json:"recordedAt"`
}

type ApiSnapshot struct {
	SnapshotID  string  `json:"snapshotId"`
	TakenAt     *string `json:"takenAt"`
	MemberCount int64   `json:"memberCount"`
	OnlineCount *int64  `json:"onlineCount"`
	Reason      string  `json:"reason"`
}

type ChatDay struct {
	Date     string `json:"date"`
	Messages int64  `json:"messages"`
}

func eqFold(v any, options ...string) bool {
	s := asString(v)
	for _, o := range options {
		if strings.EqualFold(s, o) {
			return true
		}
	}
	return false
}

// toApiEvent maps MMS's event to the ClavAI 1.8.22 event schema.
func toApiEvent(e map[string]any) (*ApiEvent, error) {
	source := "manual"
	if eqFold(e["source"], "live") {
		source = "live"
	} else if eqFold(e["source"], "eventlog") {
		source = "guild-event-log"
	}
	// ClavAI accepts only lowercase; the script passed MMS's spelling through.
	precision := "unknown"
	if eqFold(e["timestampPrecision"], "exact", "approximate") {
		precision = strings.ToLower(asString(e["timestampPrecision"]))
	}
	ts, err := isoTime(e["timestamp"])
	if err != nil {
		return nil, err
	}
	rec, err := isoTime(e["recordedAt"])
	if err != nil {
		return nil, err
	}
	return &ApiEvent{
		EventID: asString(e["eventId"]), EventType: asString(e["eventType"]), Character: asString(e["character"]),
		Actor: e["actor"], OldRank: e["oldRank"], NewRank: e["newRank"], Rank: e["newRank"],
		Timestamp: ts, TimestampPrecision: precision, Source: source, RecordedAt: rec,
	}, nil
}

// toApiSnapshot maps MMS's member-count snapshot to the ClavAI 1.12.3 rosterSnapshots schema.
func toApiSnapshot(s map[string]any) (*ApiSnapshot, error) {
	reason := "manual"
	if eqFold(s["reason"], "login", "change", "hourly") {
		reason = asString(s["reason"])
	}
	taken, err := isoTime(s["takenAt"])
	if err != nil {
		return nil, err
	}
	count, err := asInt64(s["memberCount"])
	if err != nil {
		return nil, err
	}
	out := &ApiSnapshot{SnapshotID: asString(s["snapshotId"]), TakenAt: taken, MemberCount: count, Reason: reason}
	if s["onlineCount"] != nil {
		n, err := asInt64(s["onlineCount"])
		if err != nil {
			return nil, err
		}
		out.OnlineCount = &n
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Into the outbox
// ---------------------------------------------------------------------------

func (s *State) known(id string) bool {
	_, a := s.Acked[id]
	_, o := s.Outbox[id]
	_, r := s.Rejected[id]
	return a || o || r
}

var reNotKeyChar = regexp.MustCompile(`[^A-Za-z0-9_-]`)

func bankInstall(guildKey string) string {
	return "bank-" + reNotKeyChar.ReplaceAllString(guildKey, "-")
}

// addExport copies events from an MMS export into the outbox. Confirmed and
// queued events are skipped, so reading the same file twice is harmless.
func (a *App) addExport(st *State, p map[string]any, wow string) (int, error) {
	install := asString(p["installId"])
	guildKey := asString(p["guildKey"])
	if guildKey == "" {
		guildKey = asString(p["guild"]) + "-" + asString(p["realm"])
	}
	if install == "" {
		return 0, errors.New("the MMS export has no installId")
	}
	if wow != "" {
		st.Installs[install] = InstallInfo{Wow: wow, GuildKey: guildKey}
	}
	now := a.stamp()
	added := 0
	for _, raw := range asList(p["events"]) {
		e, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		id := asString(e["eventId"])
		if id == "" || st.known(id) {
			continue
		}
		ev, err := toApiEvent(e)
		if err != nil {
			return added, fmt.Errorf("event %s: %w", id, err)
		}
		st.Outbox[id] = &OutboxItem{Kind: "event", Install: install, GuildKey: guildKey, Event: ev, QueuedAt: now}
		added++
	}
	if v, has := p["rosterSnapshots"]; has {
		for _, raw := range asList(v) {
			s, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			id := asString(s["snapshotId"])
			if id == "" || s["memberCount"] == nil || st.known(id) {
				continue
			}
			snap, err := toApiSnapshot(s)
			if err != nil {
				return added, fmt.Errorf("member count %s: %w", id, err)
			}
			st.Outbox[id] = &OutboxItem{Kind: "snapshot", Install: install, GuildKey: guildKey, Snapshot: snap, QueuedAt: now}
			added++
		}
	}
	// Daily chat totals: MMS sends the last 35 days every time. A day is queued
	// only when its total is higher than what ClavAI already confirmed.
	if v, has := p["chatDays"]; has {
		for _, raw := range asList(v) {
			c, ok := raw.(map[string]any)
			if !ok || !truthy(c["date"]) || c["messages"] == nil {
				continue
			}
			date := asString(c["date"])
			id := install + "-chat-" + date
			messages, err := asInt64(c["messages"])
			if err != nil {
				return added, fmt.Errorf("chat day %s: %w", date, err)
			}
			if q, ok := st.Outbox[id]; ok {
				if q.ChatDay != nil && messages > q.ChatDay.Messages {
					q.ChatDay.Messages = messages
					added++
				}
				continue
			}
			if _, ok := st.Rejected[id]; ok {
				continue
			}
			if ack, ok := st.Acked[id]; ok {
				var had int64
				if ack.Messages != nil {
					had = *ack.Messages
				}
				if had >= messages {
					continue
				}
			}
			st.Outbox[id] = &OutboxItem{Kind: "chatday", Install: install, GuildKey: guildKey, ChatDay: &ChatDay{Date: date, Messages: messages}, QueuedAt: now}
			added++
		}
	}
	return added, nil
}

func (a *App) addBankExport(st *State, p *BankPayload, wow string) int {
	if p == nil || p.GuildKey == "" {
		return 0
	}
	install := bankInstall(p.GuildKey)
	if wow != "" {
		st.Installs[install] = InstallInfo{Wow: wow, GuildKey: p.GuildKey}
	}
	now := a.stamp()
	added := 0
	for i := range p.Transactions {
		tx := p.Transactions[i]
		if tx.TransactionID == "" || st.known(tx.TransactionID) {
			continue
		}
		st.Outbox[tx.TransactionID] = &OutboxItem{Kind: "banktransaction", Install: install, GuildKey: p.GuildKey, Transaction: &tx, QueuedAt: now}
		added++
	}
	return added
}

func (a *App) addInventory(st *State, p *BankPayload, wow string) int {
	if p == nil || p.GuildKey == "" || p.Inventory == nil {
		return 0
	}
	snap := p.Inventory
	if !snap.Complete || snap.SnapshotID == "" || snap.ScannedAt <= 0 {
		return 0
	}
	install := bankInstall(p.GuildKey)
	if wow != "" {
		st.Installs[install] = InstallInfo{Wow: wow, GuildKey: p.GuildKey}
	}
	id := "mbi:" + p.GuildKey + ":" + snap.SnapshotID
	if _, ok := st.Acked[id]; ok {
		return 0
	}
	if _, ok := st.InventoryOutbox[id]; ok {
		return 0
	}
	st.InventoryOutbox[id] = &InventoryEntry{Install: install, GuildKey: p.GuildKey, Snapshot: *snap, QueuedAt: a.stamp()}
	return 1
}

// importNew reads every saved file that changed since the last pass.
func (a *App) importNew(c *Config, st *State) int {
	total := 0
	for _, f := range savedFiles(c) {
		if f.Kind == "bank" {
			if t, ok := st.BankFiles[f.Path]; ok && t == f.Time {
				continue
			}
			p, err := readBankSavedVariables(f.Path)
			if err != nil {
				a.Log("Couldn't read %s yet: %v", f.Path, err) // WoW may be writing it; next pass
				continue
			}
			if p != nil {
				n := a.addBankExport(st, p, f.Wow)
				inv := a.addInventory(st, p, f.Wow)
				total += n + inv
				st.BankFiles[f.Path] = f.Time
				if n > 0 {
					a.Log("Queued %d new Bank OS transactions from %s", n, f.Path)
				}
				if inv > 0 {
					a.Log("Queued inventory snapshot %s (%d items) from %s", p.Inventory.SnapshotID, len(p.Inventory.Items), f.Path)
				}
			}
			continue
		}
		if t, ok := st.Files[f.Path]; ok && t == f.Time {
			continue
		}
		p, err := readMmsExport(f.Path)
		if err == nil && p != nil {
			var n int
			n, err = a.addExport(st, p, f.Wow)
			if n > 0 {
				a.Log("Queued %d new records from %s", n, f.Path)
			}
			total += n
		}
		if err != nil {
			a.Log("Couldn't read %s yet: %v", f.Path, err)
			continue
		}
		st.Files[f.Path] = f.Time
	}
	return total
}
