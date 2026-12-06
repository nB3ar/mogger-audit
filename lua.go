package main

// Reading and writing the Lua table literals World of Warcraft uses for SavedVariables.
// Handles strings with escapes, long strings, numbers, booleans, nil, [key] = value
// entries, array items and -- comments. Tables become map[string]any, with array
// items under "1", "2" and so on; numbers become float64.

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

type luaReader struct {
	src string
	pos int
}

func (r *luaReader) fail(msg string) error {
	return fmt.Errorf("Lua parse error at %d: %s", r.pos, msg)
}

func (r *luaReader) skip() {
	for {
		for r.pos < len(r.src) && strings.IndexByte(" \t\r\n\f\v", r.src[r.pos]) >= 0 {
			r.pos++
		}
		switch {
		case strings.HasPrefix(r.src[r.pos:], "--[["):
			end := strings.Index(r.src[r.pos+4:], "]]")
			if end < 0 {
				r.pos = len(r.src)
			} else {
				r.pos += 4 + end + 2
			}
		case strings.HasPrefix(r.src[r.pos:], "--"):
			for r.pos < len(r.src) && r.src[r.pos] != '\n' {
				r.pos++
			}
		default:
			return
		}
	}
}

func isIdentStart(c byte) bool { return c == '_' || (c|0x20) >= 'a' && (c|0x20) <= 'z' }
func isDigit(c byte) bool      { return c >= '0' && c <= '9' }

func (r *luaReader) ident() string {
	if r.pos >= len(r.src) || !isIdentStart(r.src[r.pos]) {
		return ""
	}
	start := r.pos
	for r.pos < len(r.src) && (isIdentStart(r.src[r.pos]) || isDigit(r.src[r.pos])) {
		r.pos++
	}
	return r.src[start:r.pos]
}

func (r *luaReader) str() (string, error) {
	quote := r.src[r.pos]
	r.pos++
	var b strings.Builder
	for r.pos < len(r.src) {
		c := r.src[r.pos]
		r.pos++
		if c == quote {
			return b.String(), nil
		}
		if c != '\\' {
			b.WriteByte(c)
			continue
		}
		if r.pos >= len(r.src) {
			break
		}
		e := r.src[r.pos]
		r.pos++
		switch e {
		case 'n', '\n':
			b.WriteByte('\n')
		case 't':
			b.WriteByte('\t')
		case 'r':
			b.WriteByte('\r')
		case 'a':
			b.WriteByte(7)
		case 'b':
			b.WriteByte(8)
		case 'f':
			b.WriteByte(12)
		case 'v':
			b.WriteByte(11)
		default:
			if isDigit(e) {
				n := int(e - '0')
				for i := 0; i < 2 && r.pos < len(r.src) && isDigit(r.src[r.pos]); i++ {
					n = n*10 + int(r.src[r.pos]-'0')
					r.pos++
				}
				b.WriteByte(byte(n))
			} else {
				b.WriteByte(e)
			}
		}
	}
	return "", r.fail("unterminated string")
}

// longOpen returns the level of a long bracket ([[ or [==[) at the cursor, or -1.
func (r *luaReader) longOpen() int {
	if r.pos >= len(r.src) || r.src[r.pos] != '[' {
		return -1
	}
	i := r.pos + 1
	for i < len(r.src) && r.src[i] == '=' {
		i++
	}
	if i < len(r.src) && r.src[i] == '[' {
		return i - r.pos - 1
	}
	return -1
}

func (r *luaReader) longString(level int) (string, error) {
	start := r.pos + level + 2
	closer := "]" + strings.Repeat("=", level) + "]"
	end := strings.Index(r.src[start:], closer)
	if end < 0 {
		return "", r.fail("unterminated long string")
	}
	r.pos = start + end + len(closer)
	s := r.src[start : start+end]
	return strings.TrimPrefix(strings.TrimPrefix(s, "\r"), "\n"), nil
}

func (r *luaReader) number() (float64, error) {
	start := r.pos
	if r.src[r.pos] == '-' {
		r.pos++
	}
	rest := strings.ToLower(r.src[r.pos:min(len(r.src), r.pos+4)])
	switch {
	case strings.HasPrefix(rest, "inf"):
		r.pos += 3
		return math.Inf(map[bool]int{true: -1, false: 1}[r.src[start] == '-']), nil
	case strings.HasPrefix(rest, "nan"):
		r.pos += 3
		return math.NaN(), nil
	case strings.HasPrefix(rest, "0x"):
		r.pos += 2
		for r.pos < len(r.src) && strings.IndexByte("0123456789abcdefABCDEF", r.src[r.pos]) >= 0 {
			r.pos++
		}
		n, err := strconv.ParseInt(strings.Replace(r.src[start:r.pos], "0x", "", 1), 16, 64)
		if err != nil {
			return 0, r.fail("bad number")
		}
		return float64(n), nil
	}
	for r.pos < len(r.src) && (isDigit(r.src[r.pos]) || strings.IndexByte(".eE", r.src[r.pos]) >= 0 ||
		((r.src[r.pos] == '+' || r.src[r.pos] == '-') && (r.src[r.pos-1]|0x20) == 'e')) {
		r.pos++
	}
	n, err := strconv.ParseFloat(r.src[start:r.pos], 64)
	if err != nil {
		return 0, r.fail("bad number")
	}
	return n, nil
}

func (r *luaReader) value(depth int) (any, error) {
	if depth > 64 {
		return nil, r.fail("tables nested too deep")
	}
	r.skip()
	if r.pos >= len(r.src) {
		return nil, r.fail("unexpected end")
	}
	c := r.src[r.pos]
	switch {
	case c == '{':
		return r.table(depth + 1)
	case c == '"' || c == '\'':
		return r.str()
	case c == '[' && r.longOpen() >= 0:
		return r.longString(r.longOpen())
	case c == '-' || c == '.' || isDigit(c):
		return r.number()
	}
	switch id := r.ident(); id {
	case "true":
		return true, nil
	case "false":
		return false, nil
	case "nil":
		return nil, nil
	}
	return nil, r.fail("unexpected value")
}

func luaKey(v any) string {
	switch k := v.(type) {
	case float64:
		if k == math.Trunc(k) && math.Abs(k) < 1e15 {
			return strconv.FormatInt(int64(k), 10)
		}
		return strconv.FormatFloat(k, 'g', -1, 64)
	case bool:
		return strconv.FormatBool(k)
	case string:
		return k
	}
	return fmt.Sprint(v)
}

func (r *luaReader) table(depth int) (map[string]any, error) {
	r.pos++ // {
	t := map[string]any{}
	index := 1
	for {
		r.skip()
		if r.pos >= len(r.src) {
			return nil, r.fail("unterminated table")
		}
		if r.src[r.pos] == '}' {
			r.pos++
			return t, nil
		}
		if r.src[r.pos] == '[' && r.longOpen() < 0 {
			r.pos++
			k, err := r.value(depth)
			if err != nil {
				return nil, err
			}
			r.skip()
			if r.pos >= len(r.src) || r.src[r.pos] != ']' {
				return nil, r.fail("expected ]")
			}
			r.pos++
			r.skip()
			if r.pos >= len(r.src) || r.src[r.pos] != '=' {
				return nil, r.fail("expected =")
			}
			r.pos++
			v, err := r.value(depth)
			if err != nil {
				return nil, err
			}
			if v != nil {
				t[luaKey(k)] = v
			}
		} else {
			save := r.pos
			id := r.ident()
			r.skip()
			if id != "" && r.pos < len(r.src) && r.src[r.pos] == '=' && (r.pos+1 >= len(r.src) || r.src[r.pos+1] != '=') {
				r.pos++
				v, err := r.value(depth)
				if err != nil {
					return nil, err
				}
				if v != nil {
					t[id] = v
				}
			} else {
				r.pos = save
				v, err := r.value(depth)
				if err != nil {
					return nil, err
				}
				if v != nil {
					t[strconv.Itoa(index)] = v
				}
				index++
			}
		}
		r.skip()
		if r.pos < len(r.src) && (r.src[r.pos] == ',' || r.src[r.pos] == ';') {
			r.pos++
		}
	}
}

// ParseSavedVariables reads a SavedVariables file: NAME = value lines.
func ParseSavedVariables(src string) (map[string]any, error) {
	r := &luaReader{src: strings.TrimPrefix(src, "\xef\xbb\xbf")}
	out := map[string]any{}
	for {
		r.skip()
		if r.pos >= len(r.src) {
			return out, nil
		}
		name := r.ident()
		if name == "" {
			return nil, r.fail("expected a variable name")
		}
		r.skip()
		if r.pos >= len(r.src) || r.src[r.pos] != '=' {
			return nil, r.fail("expected =")
		}
		r.pos++
		v, err := r.value(0)
		if err != nil {
			return nil, err
		}
		out[name] = v
	}
}

// luaArray returns a table's array items in order.
func luaArray(v any) []any {
	t, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	var out []any
	for i := 1; ; i++ {
		item, ok := t[strconv.Itoa(i)]
		if !ok {
			return out
		}
		out = append(out, item)
	}
}

// luaValues returns a table's values, array or keyed, in key order.
func luaValues(v any) []any {
	t, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	keys := make([]string, 0, len(t))
	for k := range t {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]any, 0, len(keys))
	for _, k := range keys {
		out = append(out, t[k])
	}
	return out
}

var luaReserved = map[string]bool{"and": true, "break": true, "do": true, "else": true, "elseif": true, "end": true,
	"false": true, "for": true, "function": true, "goto": true, "if": true, "in": true, "local": true, "nil": true,
	"not": true, "or": true, "repeat": true, "return": true, "then": true, "true": true, "until": true, "while": true}

func luaQuote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\\':
			b.WriteString(`\\`)
		case c == '"':
			b.WriteString(`\"`)
		case c == '\n':
			b.WriteString(`\n`)
		case c == '\r':
			b.WriteString(`\r`)
		case c < 0x20 || c == 0x7f:
			fmt.Fprintf(&b, `\%03d`, c)
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func isLuaName(k string) bool {
	if k == "" || !isIdentStart(k[0]) || luaReserved[k] {
		return false
	}
	for i := 0; i < len(k); i++ {
		if !isIdentStart(k[i]) && !isDigit(k[i]) {
			return false
		}
	}
	return true
}

// ToLua writes JSON-like data (from encoding/json or built in Go) as a Lua literal.
// Slices become Lua arrays; map keys are sorted so the file is the same every time.
func ToLua(v any) string {
	var b strings.Builder
	writeLua(&b, v, "")
	return b.String()
}

func writeLua(b *strings.Builder, v any, indent string) {
	inner := indent + "  "
	switch x := v.(type) {
	case nil:
		b.WriteString("nil")
	case bool:
		b.WriteString(strconv.FormatBool(x))
	case string:
		b.WriteString(luaQuote(x))
	case json.Number:
		if f, err := x.Float64(); err == nil {
			writeLua(b, f, indent)
		} else {
			b.WriteString("0")
		}
	case int:
		b.WriteString(strconv.Itoa(x))
	case int64:
		b.WriteString(strconv.FormatInt(x, 10))
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			b.WriteString("0")
		} else if x == math.Trunc(x) && math.Abs(x) < 1e15 {
			b.WriteString(strconv.FormatInt(int64(x), 10))
		} else {
			b.WriteString(strconv.FormatFloat(x, 'g', -1, 64))
		}
	case []any:
		if len(x) == 0 {
			b.WriteString("{}")
			return
		}
		b.WriteString("{\n")
		for _, item := range x {
			b.WriteString(inner)
			writeLua(b, item, inner)
			b.WriteString(",\n")
		}
		b.WriteString(indent + "}")
	case []string:
		items := make([]any, len(x))
		for i, s := range x {
			items[i] = s
		}
		writeLua(b, items, indent)
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k, item := range x {
			if item != nil {
				keys = append(keys, k)
			}
		}
		if len(keys) == 0 {
			b.WriteString("{}")
			return
		}
		sort.Strings(keys)
		b.WriteString("{\n")
		for _, k := range keys {
			b.WriteString(inner)
			if isLuaName(k) {
				b.WriteString(k)
			} else {
				b.WriteString("[" + luaQuote(k) + "]")
			}
			b.WriteString(" = ")
			writeLua(b, x[k], inner)
			b.WriteString(",\n")
		}
		b.WriteString(indent + "}")
	default:
		b.WriteString(luaQuote(fmt.Sprint(x)))
	}
}
