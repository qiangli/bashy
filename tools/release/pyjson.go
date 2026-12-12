package main

// Python-compatible JSON. The release receipts and manifests were written by
// Python's json.dumps, and some of them are hashed (module_graphs_sha256) or
// compared byte-for-byte, so this file reproduces its output exactly:
// insertion-ordered objects, ensure_ascii escaping, float repr, and the
// indent=2 / separators=(',', ':') layouts. Decoding keeps key order and the
// int/float distinction the way json.loads does.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// KV is one member of an ordered JSON object.
type KV struct {
	Key string
	Val any
}

// Object is a JSON object that keeps insertion order, like a Python dict.
type Object []KV

// Float marks a JSON number Python would hold as a float.
type Float float64

// Int is a JSON integer literal Python would hold as an int (arbitrary size).
type Int string

// Get returns the value stored under key.
func (o Object) Get(key string) (any, bool) {
	for _, kv := range o {
		if kv.Key == key {
			return kv.Val, true
		}
	}
	return nil, false
}

// Has reports whether key is present (Python `key in dict`).
func (o Object) Has(key string) bool {
	_, ok := o.Get(key)
	return ok
}

// With returns o with key set: an existing key keeps its position, a new key
// is appended (Python dict assignment).
func (o Object) With(key string, val any) Object {
	out := append(Object(nil), o...)
	for i := range out {
		if out[i].Key == key {
			out[i].Val = val
			return out
		}
	}
	return append(out, KV{key, val})
}

// keyError mirrors Python's KeyError: str() of it is the quoted key.
type keyError struct{ key string }

func (e keyError) Error() string { return pyRepr(e.key) }

// IsKeyError reports whether err is a missing-key error.
func IsKeyError(err error) bool {
	var k keyError
	return errors.As(err, &k)
}

// Need returns o[key] or a KeyError.
func (o Object) Need(key string) (any, error) {
	v, ok := o.Get(key)
	if !ok {
		return nil, keyError{key}
	}
	return v, nil
}

// asObject converts v to an Object; Python would raise AttributeError or
// TypeError for anything that is not a dict.
func asObject(v any, what string) (Object, error) {
	if o, ok := v.(Object); ok {
		return o, nil
	}
	return nil, fmt.Errorf("%s is not an object", what)
}

// ---- decoding ----

// Loads parses one JSON document the way json.loads does.
func Loads(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	v, err := decodeValue(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("Extra data")
	}
	return v, nil
}

// LoadsStream yields every concatenated JSON value in text (the receipt's
// objects() helper over raw_decode).
func LoadsStream(data []byte) ([]any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var out []any
	for {
		v, err := decodeValue(dec)
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
}

func decodeValue(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			var o Object
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return nil, err
				}
				key, _ := kt.(string)
				v, err := decodeValue(dec)
				if err != nil {
					return nil, err
				}
				o = o.With(key, v)
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			if o == nil {
				o = Object{}
			}
			return o, nil
		case '[':
			list := []any{}
			for dec.More() {
				v, err := decodeValue(dec)
				if err != nil {
					return nil, err
				}
				list = append(list, v)
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			return list, nil
		}
		return nil, fmt.Errorf("unexpected delimiter %v", t)
	case json.Number:
		s := string(t)
		if strings.ContainsAny(s, ".eE") {
			f, err := strconv.ParseFloat(s, 64)
			if err != nil && !errors.Is(err, strconv.ErrRange) {
				return nil, err
			}
			return Float(f), nil
		}
		n, ok := new(big.Int).SetString(s, 10)
		if !ok {
			return nil, fmt.Errorf("invalid number %q", s)
		}
		return Int(n.String()), nil
	default:
		return t, nil // string, bool, nil
	}
}

// ---- Python semantics helpers ----

// truthy is Python's bool(v).
func truthy(v any) bool {
	switch t := v.(type) {
	case nil:
		return false
	case bool:
		return t
	case string:
		return t != ""
	case Int:
		return t != "0"
	case int:
		return t != 0
	case int64:
		return t != 0
	case Float:
		return t != 0
	case float64:
		return t != 0
	case []any:
		return len(t) > 0
	case []string:
		return len(t) > 0
	case Object:
		return len(t) > 0
	}
	return true
}

// number returns v as a big.Float when it is a JSON number.
func number(v any) (*big.Float, bool) {
	switch t := v.(type) {
	case Int:
		f, ok := new(big.Float).SetString(string(t))
		return f, ok
	case int:
		return new(big.Float).SetInt64(int64(t)), true
	case int64:
		return new(big.Float).SetInt64(t), true
	case Float:
		if math.IsNaN(float64(t)) || math.IsInf(float64(t), 0) {
			return nil, false
		}
		return big.NewFloat(float64(t)), true
	case float64:
		if math.IsNaN(t) || math.IsInf(t, 0) {
			return nil, false
		}
		return big.NewFloat(t), true
	case bool: // Python: True == 1
		if t {
			return big.NewFloat(1), true
		}
		return big.NewFloat(0), true
	}
	return nil, false
}

// pyEqual is Python's == over decoded JSON values (dicts compare unordered,
// 1 == 1.0).
func pyEqual(a, b any) bool {
	if na, ok := number(a); ok {
		if nb, ok := number(b); ok {
			return na.Cmp(nb) == 0
		}
		return false
	}
	switch x := a.(type) {
	case nil:
		return b == nil
	case string:
		y, ok := b.(string)
		return ok && x == y
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !pyEqual(x[i], y[i]) {
				return false
			}
		}
		return true
	case Object:
		y, ok := b.(Object)
		if !ok || len(x) != len(y) {
			return false
		}
		for _, kv := range x {
			w, ok := y.Get(kv.Key)
			if !ok || !pyEqual(kv.Val, w) {
				return false
			}
		}
		return true
	}
	return false
}

// pyRepr renders a string the way Python's repr does.
func pyRepr(s string) string {
	quote := byte('\'')
	if strings.Contains(s, "'") && !strings.Contains(s, "\"") {
		quote = '"'
	}
	var b strings.Builder
	b.WriteByte(quote)
	for _, r := range s {
		switch {
		case r == '\\':
			b.WriteString(`\\`)
		case r == rune(quote):
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, `\x%02x`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte(quote)
	return b.String()
}

// pyReprList renders a list of strings like Python's repr(list).
func pyReprList(items []string) string {
	parts := make([]string, len(items))
	for i, s := range items {
		parts[i] = pyRepr(s)
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

// pyStr is Python's str() of a decoded JSON value.
func pyStr(v any) string {
	switch t := v.(type) {
	case nil:
		return "None"
	case bool:
		if t {
			return "True"
		}
		return "False"
	case string:
		return t
	case Float:
		return pyFloat(float64(t))
	case float64:
		return pyFloat(t)
	case Int:
		return string(t)
	}
	return fmt.Sprint(v)
}

// pyFloat is Python's repr(float).
func pyFloat(f float64) string {
	switch {
	case math.IsNaN(f):
		return "nan"
	case math.IsInf(f, 1):
		return "inf"
	case math.IsInf(f, -1):
		return "-inf"
	}
	e := strconv.FormatFloat(f, 'e', -1, 64) // -d.ddde±XX
	mant, expPart, _ := strings.Cut(e, "e")
	exp, _ := strconv.Atoi(expPart)
	neg := strings.HasPrefix(mant, "-")
	mant = strings.TrimPrefix(mant, "-")
	digits := strings.Replace(mant, ".", "", 1)
	sign := ""
	if neg {
		sign = "-"
	}
	if exp < -4 || exp >= 16 {
		m := digits[:1]
		if len(digits) > 1 {
			m += "." + digits[1:]
		}
		es := "+"
		if exp < 0 {
			es = "-"
			exp = -exp
		}
		return fmt.Sprintf("%s%se%s%02d", sign, m, es, exp)
	}
	if exp < 0 {
		return sign + "0." + strings.Repeat("0", -exp-1) + digits
	}
	if len(digits) <= exp+1 {
		return sign + digits + strings.Repeat("0", exp+1-len(digits)) + ".0"
	}
	return sign + digits[:exp+1] + "." + digits[exp+1:]
}

// ---- encoding ----

// DumpOptions selects a json.dumps layout.
type DumpOptions struct {
	Indent   int  // 0: compact
	SortKeys bool // sort_keys=True
	Compact  bool // separators=(',', ':') rather than the default (', ', ': ')
}

// Dumps renders v exactly like Python's json.dumps with ensure_ascii=True.
func Dumps(v any, opt DumpOptions) (string, error) {
	var b strings.Builder
	if err := dumpValue(&b, v, opt, 0); err != nil {
		return "", err
	}
	return b.String(), nil
}

// MustDumps is Dumps for values built in this program.
func MustDumps(v any, opt DumpOptions) string {
	s, err := Dumps(v, opt)
	if err != nil {
		panic(err)
	}
	return s
}

// Indent2 is json.dumps(value, indent=2).
func Indent2(v any) string { return MustDumps(v, DumpOptions{Indent: 2}) }

func dumpValue(b *strings.Builder, v any, opt DumpOptions, level int) error {
	switch t := v.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		if t {
			b.WriteString("true")
		} else {
			b.WriteString("false")
		}
	case string:
		writeString(b, t)
	case Int:
		b.WriteString(string(t))
	case int:
		b.WriteString(strconv.Itoa(t))
	case int64:
		b.WriteString(strconv.FormatInt(t, 10))
	case Float:
		writeFloat(b, float64(t))
	case float64:
		writeFloat(b, t)
	case []string:
		list := make([]any, len(t))
		for i, s := range t {
			list[i] = s
		}
		return dumpList(b, list, opt, level)
	case []any:
		return dumpList(b, t, opt, level)
	case []Object:
		list := make([]any, len(t))
		for i, o := range t {
			list[i] = o
		}
		return dumpList(b, list, opt, level)
	case Object:
		return dumpObject(b, t, opt, level)
	default:
		return fmt.Errorf("Object of type %T is not JSON serializable", v)
	}
	return nil
}

func writeFloat(b *strings.Builder, f float64) {
	switch {
	case math.IsNaN(f):
		b.WriteString("NaN")
	case math.IsInf(f, 1):
		b.WriteString("Infinity")
	case math.IsInf(f, -1):
		b.WriteString("-Infinity")
	default:
		b.WriteString(pyFloat(f))
	}
}

func separators(opt DumpOptions) (item, key string) {
	switch {
	case opt.Compact:
		return ",", ":"
	case opt.Indent > 0:
		return ",", ": "
	}
	return ", ", ": "
}

func newline(b *strings.Builder, opt DumpOptions, level int) {
	if opt.Indent > 0 {
		b.WriteByte('\n')
		b.WriteString(strings.Repeat(" ", opt.Indent*level))
	}
}

func dumpList(b *strings.Builder, list []any, opt DumpOptions, level int) error {
	if len(list) == 0 {
		b.WriteString("[]")
		return nil
	}
	item, _ := separators(opt)
	b.WriteByte('[')
	for i, v := range list {
		if i > 0 {
			b.WriteString(item)
		}
		newline(b, opt, level+1)
		if err := dumpValue(b, v, opt, level+1); err != nil {
			return err
		}
	}
	newline(b, opt, level)
	b.WriteByte(']')
	return nil
}

func dumpObject(b *strings.Builder, o Object, opt DumpOptions, level int) error {
	if len(o) == 0 {
		b.WriteString("{}")
		return nil
	}
	if opt.SortKeys {
		o = append(Object(nil), o...)
		sort.SliceStable(o, func(i, j int) bool { return codePointLess(o[i].Key, o[j].Key) })
	}
	item, key := separators(opt)
	b.WriteByte('{')
	for i, kv := range o {
		if i > 0 {
			b.WriteString(item)
		}
		newline(b, opt, level+1)
		writeString(b, kv.Key)
		b.WriteString(key)
		if err := dumpValue(b, kv.Val, opt, level+1); err != nil {
			return err
		}
	}
	newline(b, opt, level)
	b.WriteByte('}')
	return nil
}

// codePointLess orders keys by code point, as Python's sorted() does on str.
func codePointLess(a, b string) bool {
	for a != "" && b != "" {
		ra, na := utf8.DecodeRuneInString(a)
		rb, nb := utf8.DecodeRuneInString(b)
		if ra != rb {
			return ra < rb
		}
		a, b = a[na:], b[nb:]
	}
	return a == "" && b != ""
}

// writeString is ensure_ascii string encoding (py_encode_basestring_ascii).
func writeString(b *strings.Builder, s string) {
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		default:
			switch {
			case r >= 0x20 && r <= 0x7e:
				b.WriteRune(r)
			case r > 0xffff:
				r -= 0x10000
				fmt.Fprintf(b, `\u%04x\u%04x`, 0xd800|((r>>10)&0x3ff), 0xdc00|(r&0x3ff))
			default:
				fmt.Fprintf(b, `\u%04x`, r)
			}
		}
	}
	b.WriteByte('"')
}
