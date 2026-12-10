package ingest

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/davcs86/webhooks-mcp/api/internal/wm"
)

// A parsed value is what CPython 3.13's json.loads returns: nil, bool, string, pyInt, float64, []any or *object.
// A string is generalized UTF-8: a lone surrogate is kept as its 3-byte form, so it stays distinct and detectable.

// pyInt is an integer as Python holds it: exact, in canonical decimal.
type pyInt string

// object is a dict: keys in first-insertion order, a duplicate key's last value.
type object struct {
	keys []string
	vals map[string]any
}

func (o *object) set(k string, v any) {
	if _, ok := o.vals[k]; !ok {
		o.keys = append(o.keys, k)
	}
	o.vals[k] = v
}

func (o *object) get(k string) (any, bool) {
	v, ok := o.vals[k]
	return v, ok
}

var (
	errInvalidJSON    = errors.New("body is not valid JSON")
	errInvalidUnicode = errors.New("body contains invalid unicode")
)

// parseJSON is json.loads(b, parse_constant=<refuse>, parse_float=<refuse non-finite>): the encoding detected and
// decoded with surrogatepass, NaN and Infinity refused, integers over wm.MaxJSONIntDigits digits and nesting deeper
// than wm.MaxJSONDepth refused.
func parseJSON(b []byte) (any, error) {
	s, err := decodeJSONBytes(b)
	if err != nil {
		return nil, err
	}
	p := &jsonParser{s: s}
	p.ws()
	v, err := p.value(0)
	if err != nil {
		return nil, err
	}
	if p.ws(); p.i != len(p.s) {
		return nil, errInvalidJSON
	}
	return v, nil
}

// decodeJSONBytes is json.detect_encoding, then bytes.decode(encoding, "surrogatepass").
func decodeJSONBytes(b []byte) (string, error) {
	switch {
	case bytes.HasPrefix(b, []byte{0, 0, 0xfe, 0xff}):
		return decodeUnits(b[4:], 4, binary.BigEndian)
	case bytes.HasPrefix(b, []byte{0xff, 0xfe, 0, 0}):
		return decodeUnits(b[4:], 4, binary.LittleEndian)
	case bytes.HasPrefix(b, []byte{0xfe, 0xff}):
		return decodeUnits(b[2:], 2, binary.BigEndian)
	case bytes.HasPrefix(b, []byte{0xff, 0xfe}):
		return decodeUnits(b[2:], 2, binary.LittleEndian)
	case bytes.HasPrefix(b, []byte{0xef, 0xbb, 0xbf}):
		return decodeUTF8(b[3:])
	}
	switch {
	case len(b) >= 4 && b[0] == 0 && b[1] != 0:
		return decodeUnits(b, 2, binary.BigEndian)
	case len(b) >= 4 && b[0] == 0:
		return decodeUnits(b, 4, binary.BigEndian)
	case len(b) >= 4 && b[1] == 0 && (b[2] != 0 || b[3] != 0):
		return decodeUnits(b, 2, binary.LittleEndian)
	case len(b) >= 4 && b[1] == 0:
		return decodeUnits(b, 4, binary.LittleEndian)
	case len(b) == 2 && b[0] == 0:
		return decodeUnits(b, 2, binary.BigEndian)
	case len(b) == 2 && b[1] == 0:
		return decodeUnits(b, 2, binary.LittleEndian)
	}
	return decodeUTF8(b)
}

// decodeUTF8 accepts UTF-8 and, as surrogatepass does, an encoded surrogate.
func decodeUTF8(b []byte) (string, error) {
	for i := 0; i < len(b); {
		r, n := utf8.DecodeRune(b[i:])
		if r == utf8.RuneError && n == 1 {
			if len(b)-i < 3 || b[i] != 0xed || b[i+1] < 0xa0 || b[i+1] > 0xbf || b[i+2]&0xc0 != 0x80 {
				return "", errInvalidJSON
			}
			n = 3
		}
		i += n
	}
	return string(b), nil
}

// decodeUnits decodes UTF-16 (size 2) or UTF-32 (size 4) code units; UTF-16 pairs join, lone surrogates pass.
func decodeUnits(b []byte, size int, order binary.ByteOrder) (string, error) {
	if len(b)%size != 0 {
		return "", errInvalidJSON
	}
	out := make([]byte, 0, len(b))
	for i := 0; i < len(b); i += size {
		var r rune
		if size == 4 {
			u := order.Uint32(b[i:])
			if u > utf8.MaxRune {
				return "", errInvalidJSON
			}
			r = rune(u)
		} else {
			r = rune(order.Uint16(b[i:]))
			if r >= 0xd800 && r < 0xdc00 && i+3 < len(b) {
				if lo := rune(order.Uint16(b[i+2:])); lo >= 0xdc00 && lo < 0xe000 {
					r = 0x10000 + (r-0xd800)<<10 + (lo - 0xdc00)
					i += 2
				}
			}
		}
		out = appendCodePoint(out, r)
	}
	return string(out), nil
}

// appendCodePoint is utf8.AppendRune, except that a surrogate keeps its own 3-byte form.
func appendCodePoint(b []byte, r rune) []byte {
	if r >= 0xd800 && r < 0xe000 {
		return append(b, 0xe0|byte(r>>12), 0x80|byte(r>>6)&0x3f, 0x80|byte(r)&0x3f)
	}
	return utf8.AppendRune(b, r)
}

// jsonParser is CPython's C scanner (Modules/_json.c) over decoded text.
type jsonParser struct {
	s string
	i int
}

func (p *jsonParser) ws() {
	for p.i < len(p.s) && strings.IndexByte(" \t\n\r", p.s[p.i]) >= 0 {
		p.i++
	}
}

func (p *jsonParser) literal(word string) bool {
	if strings.HasPrefix(p.s[p.i:], word) {
		p.i += len(word)
		return true
	}
	return false
}

func (p *jsonParser) value(depth int) (any, error) {
	if p.i >= len(p.s) {
		return nil, errInvalidJSON
	}
	switch c := p.s[p.i]; {
	case c == '"':
		p.i++
		return p.str()
	case c == '{' || c == '[':
		if depth >= wm.MaxJSONDepth {
			return nil, errInvalidJSON
		}
		p.i++
		if c == '{' {
			return p.object(depth + 1)
		}
		return p.array(depth + 1)
	case p.literal("null"):
		return nil, nil
	case p.literal("true"):
		return true, nil
	case p.literal("false"):
		return false, nil
	case c == '-' || c >= '0' && c <= '9':
		return p.number()
	}
	// NaN, Infinity and -Infinity reach parse_constant, which refuses them, as does any other text.
	return nil, errInvalidJSON
}

func (p *jsonParser) object(depth int) (any, error) {
	o := &object{vals: map[string]any{}}
	p.ws()
	if p.i < len(p.s) && p.s[p.i] == '}' {
		p.i++
		return o, nil
	}
	for {
		if p.i >= len(p.s) || p.s[p.i] != '"' {
			return nil, errInvalidJSON
		}
		p.i++
		k, err := p.str()
		if err != nil {
			return nil, err
		}
		if p.ws(); p.i >= len(p.s) || p.s[p.i] != ':' {
			return nil, errInvalidJSON
		}
		p.i++
		p.ws()
		v, err := p.value(depth)
		if err != nil {
			return nil, err
		}
		o.set(k.(string), v)
		if p.ws(); p.i >= len(p.s) {
			return nil, errInvalidJSON
		}
		switch p.s[p.i] {
		case '}':
			p.i++
			return o, nil
		case ',':
			p.i++
			p.ws()
		default:
			return nil, errInvalidJSON
		}
	}
}

func (p *jsonParser) array(depth int) (any, error) {
	a := []any{}
	p.ws()
	if p.i < len(p.s) && p.s[p.i] == ']' {
		p.i++
		return a, nil
	}
	for {
		v, err := p.value(depth)
		if err != nil {
			return nil, err
		}
		a = append(a, v)
		if p.ws(); p.i >= len(p.s) {
			return nil, errInvalidJSON
		}
		switch p.s[p.i] {
		case ']':
			p.i++
			return a, nil
		case ',':
			p.i++
			p.ws()
		default:
			return nil, errInvalidJSON
		}
	}
}

func hex4(s string) (rune, bool) {
	if len(s) < 4 {
		return 0, false
	}
	v, err := strconv.ParseUint(s[:4], 16, 16)
	return rune(v), err == nil && !strings.ContainsAny(s[:4], "+-_xX")
}

// str reads a string after its opening quote: control characters refused, \uXXXX pairs joined, lone ones kept.
func (p *jsonParser) str() (any, error) {
	var b []byte
	for {
		if p.i >= len(p.s) {
			return nil, errInvalidJSON
		}
		c := p.s[p.i]
		switch {
		case c == '"':
			p.i++
			return string(b), nil
		case c < 0x20:
			return nil, errInvalidJSON
		case c != '\\':
			b = append(b, c)
			p.i++
			continue
		}
		if p.i+1 >= len(p.s) {
			return nil, errInvalidJSON
		}
		esc := p.s[p.i+1]
		p.i += 2
		if i := strings.IndexByte(`"\/bfnrt`, esc); i >= 0 {
			b = append(b, "\"\\/\b\f\n\r\t"[i])
			continue
		}
		if esc != 'u' {
			return nil, errInvalidJSON
		}
		r, ok := hex4(p.s[p.i:])
		if !ok {
			return nil, errInvalidJSON
		}
		p.i += 4
		if r >= 0xd800 && r < 0xdc00 && strings.HasPrefix(p.s[p.i:], `\u`) && len(p.s)-p.i > 6 {
			lo, ok := hex4(p.s[p.i+2:])
			if !ok {
				return nil, errInvalidJSON
			}
			if lo >= 0xdc00 && lo < 0xe000 {
				r = 0x10000 + (r-0xd800)<<10 + (lo - 0xdc00)
				p.i += 6
			}
		}
		b = appendCodePoint(b, r)
	}
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// number is _match_number_unicode: an integer stays exact, a fraction or exponent makes a float, and a float that
// overflows is refused, as parse_float refuses non-finite values.
func (p *jsonParser) number() (any, error) {
	start, s := p.i, p.s
	i := p.i
	if s[i] == '-' {
		i++
	}
	switch {
	case i < len(s) && s[i] >= '1' && s[i] <= '9':
		for i < len(s) && isDigit(s[i]) {
			i++
		}
	case i < len(s) && s[i] == '0':
		i++
	default:
		return nil, errInvalidJSON
	}
	isFloat := false
	if i+1 < len(s) && s[i] == '.' && isDigit(s[i+1]) {
		isFloat = true
		for i += 2; i < len(s) && isDigit(s[i]); i++ {
		}
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		e := i
		i++
		if i < len(s) && (s[i] == '-' || s[i] == '+') {
			i++
		}
		for i < len(s) && isDigit(s[i]) {
			i++
		}
		if isDigit(s[i-1]) {
			isFloat = true
		} else {
			i = e
		}
	}
	p.i = i
	text := s[start:i]
	if isFloat {
		f, err := strconv.ParseFloat(text, 64)
		if err != nil || math.IsInf(f, 0) {
			return nil, errInvalidJSON
		}
		return f, nil
	}
	digits := strings.TrimPrefix(text, "-")
	if len(digits) > wm.MaxJSONIntDigits {
		return nil, errInvalidJSON
	}
	if digits == "0" {
		return pyInt("0"), nil
	}
	return pyInt(text), nil
}

// compactJSON is json.dumps(v, separators=(",", ":"), ensure_ascii=False) followed by .encode("utf-8"): a lone
// surrogate anywhere is errInvalidUnicode.
func compactJSON(v any) (string, error) {
	var b strings.Builder
	writeCompact(&b, v)
	out := b.String()
	if !utf8.ValidString(out) {
		return "", errInvalidUnicode
	}
	return out, nil
}

func writeCompact(b *strings.Builder, v any) {
	switch v := v.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		b.WriteString(strconv.FormatBool(v))
	case pyInt:
		b.WriteString(string(v))
	case float64:
		b.WriteString(floatRepr(v))
	case string:
		writeString(b, v)
	case []any:
		b.WriteByte('[')
		for i, e := range v {
			if i > 0 {
				b.WriteByte(',')
			}
			writeCompact(b, e)
		}
		b.WriteByte(']')
	case *object:
		b.WriteByte('{')
		for i, k := range v.keys {
			if i > 0 {
				b.WriteByte(',')
			}
			writeString(b, k)
			b.WriteByte(':')
			writeCompact(b, v.vals[k])
		}
		b.WriteByte('}')
	}
}

// writeString escapes as the C encoder does without ensure_ascii: \" \\ \n \r \t \b \f, other controls as \u00xx.
func writeString(b *strings.Builder, s string) {
	const hex = "0123456789abcdef"
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		switch c := s[i]; c {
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
			if c < 0x20 {
				b.WriteString(`\u00`)
				b.WriteByte(hex[c>>4])
				b.WriteByte(hex[c&0xf])
			} else {
				b.WriteByte(c)
			}
		}
	}
	b.WriteByte('"')
}

// floatRepr is Python's repr(float): the shortest round-trip digits, in exponent form when the decimal point
// position is at most -4 or over 16, else positional with at least one fractional digit.
func floatRepr(f float64) string {
	e := strconv.FormatFloat(f, 'e', -1, 64)
	sign := ""
	if e[0] == '-' {
		sign, e = "-", e[1:]
	}
	mant, exp, _ := strings.Cut(e, "e")
	digits := strings.Replace(mant, ".", "", 1)
	x, _ := strconv.Atoi(exp)
	decpt := x + 1
	if digits == "0" {
		decpt = 1
	}
	switch {
	case decpt <= -4 || decpt > 16:
		out := digits[:1]
		if len(digits) > 1 {
			out += "." + digits[1:]
		}
		es := strconv.Itoa(max(x, -x))
		if len(es) < 2 {
			es = "0" + es
		}
		if x < 0 {
			return sign + out + "e-" + es
		}
		return sign + out + "e+" + es
	case decpt <= 0:
		return sign + "0." + strings.Repeat("0", -decpt) + digits
	case decpt >= len(digits):
		return sign + digits + strings.Repeat("0", decpt-len(digits)) + ".0"
	default:
		return sign + digits[:decpt] + "." + digits[decpt:]
	}
}
