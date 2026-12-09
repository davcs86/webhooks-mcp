package ingest

import (
	"encoding/hex"
	"strings"
	"testing"

	"github.com/davcs86/webhooks-mcp/api/internal/wm"
)

func unhex(s string) []byte {
	b, err := hex.DecodeString(s)
	if err != nil {
		panic(err)
	}
	return b
}

// pyJSON is the stored payload for a minted body, or "!json" / "!unicode" for its 422.
func pyJSON(b []byte) string {
	v, err := parseJSON(b)
	if err != nil {
		return "!json"
	}
	s, err := compactJSON(v)
	if err != nil {
		return "!unicode"
	}
	return s
}

// pyJSONTable was computed with CPython 3.13.18: json.loads(b, parse_constant=<refuse>, parse_float=<refuse
// non-finite>), then json.dumps(v, separators=(",", ":"), ensure_ascii=False).encode("utf-8").
var pyJSONTable = []struct {
	body []byte
	want string
}{
	{[]byte("1.0"), "1.0"},
	{[]byte("1.5e300"), "1.5e+300"},
	{[]byte("-1e-400"), "-0.0"},
	{[]byte("1e-400"), "0.0"},
	{[]byte("123456789012345678"), "123456789012345678"},
	{[]byte("1.7976931348623157e308"), "1.7976931348623157e+308"},
	{[]byte("5e-324"), "5e-324"},
	{[]byte("0.0001"), "0.0001"},
	{[]byte("0.00001"), "1e-05"},
	{[]byte("1e15"), "1000000000000000.0"},
	{[]byte("1e16"), "1e+16"},
	{[]byte("123456789012345.6"), "123456789012345.6"},
	{[]byte("1234567890123456.7"), "1234567890123456.8"},
	{[]byte("0e999999999"), "0.0"},
	{[]byte("-0"), "0"},
	{[]byte("01"), "!json"},
	{[]byte("1."), "!json"},
	{[]byte(".5"), "!json"},
	{[]byte("1e"), "!json"},
	{[]byte("1e+"), "!json"},
	{[]byte("1E-2"), "0.01"},
	{[]byte("-"), "!json"},
	{[]byte("+1"), "!json"},
	{[]byte("[1,]"), "!json"},
	{[]byte("{\"a\":1,}"), "!json"},
	{[]byte("[,1]"), "!json"},
	{[]byte("{\"a\" : 1 , \"b\" :[ ]}"), "{\"a\":1,\"b\":[]}"},
	{[]byte("{1:2}"), "!json"},
	{[]byte("\"\\x\""), "!json"},
	{[]byte("\"\\u12\""), "!json"},
	{[]byte("\"\\u00e9\""), "\"\u00e9\""},
	{[]byte("\"\\uD83D\\uDE00\""), "\"\U0001f600\""},
	{[]byte("\"\\ud83d\\u0041\""), "!unicode"},
	{[]byte("\"\\ud83d\\ud83d\\ude00\""), "!unicode"},
	{[]byte("\"\\udc00\\ud800\""), "!unicode"},
	{unhex("22617f6222"), "\"a\u007fb\""},
	{unhex("22c3a922"), "\"\u00e9\""},
	{unhex("22eda08022"), "!unicode"},
	{unhex("22f490808022"), "!json"},
	{unhex("22c08022"), "!json"},
	{[]byte("\"\\/\""), "\"/\""},
	{[]byte("tru"), "!json"},
	{[]byte("nul"), "!json"},
	{[]byte("true false"), "!json"},
	{[]byte("[NaN]"), "!json"},
	{[]byte("-NaN"), "!json"},
	{[]byte("{\"a\":Infinity}"), "!json"},
	{unhex("efbbbfefbbbf31"), "!json"},
	{unhex("fffe3100"), "1"},
	{unhex("feff0031"), "1"},
	{unhex("fffe31"), "!json"},
	{unhex("3100"), "1"},
	{unhex("0031"), "1"},
	{unhex("00000031"), "1"},
	{unhex("31000000"), "1"},
	{unhex("0000feff000000220000d80000000022"), "!unicode"},
	{unhex("fffe220000d82200"), "!unicode"},
	{unhex("fffe22003dd800de2200"), "\"\U0001f600\""},
	{[]byte("\"\\u0000\""), "\"\\u0000\""},
	{unhex("220922"), "!json"},
	{[]byte("[[]]"), "[[]]"},
	{[]byte("{\"\":{}}"), "{\"\":{}}"},
	{[]byte("\"\\u000a\\u001F\""), "\"\\n\\u001f\""},
	{[]byte("1e309"), "!json"},
	{[]byte("-1e309"), "!json"},
	{[]byte("123e-2"), "1.23"},
	{unhex("0a0d092031200a"), "1"},
	{unhex("0c31"), "!json"},
	{[]byte("[1 2]"), "!json"},
	{[]byte("{\"a\" 1}"), "!json"},
	{[]byte("\"\\ud800\"x"), "!json"},
	{[]byte("\"\\ud800\\uzzzz\""), "!json"},
}

// TestPyJSONTable: parsing and compacting match CPython's json module, beyond the golden corpus.
func TestPyJSONTable(t *testing.T) {
	for _, c := range pyJSONTable {
		if got := pyJSON(c.body); got != c.want {
			t.Errorf("%q: got %q, want %q", c.body, got, c.want)
		}
	}
}

// TestNestingAndDigitLimits: the limits measured on the preparatory image (OQ-5), at the edge and one past it.
func TestNestingAndDigitLimits(t *testing.T) {
	nested := func(n int) []byte { return []byte(strings.Repeat("[", n) + strings.Repeat("]", n)) }
	objects := func(n int) []byte { return []byte(strings.Repeat(`{"a":`, n) + "1" + strings.Repeat("}", n)) }
	for _, c := range []struct {
		name string
		body []byte
		ok   bool
	}{
		{"arrays at the limit", nested(wm.MaxJSONDepth), true},
		{"arrays past it", nested(wm.MaxJSONDepth + 1), false},
		{"objects at the limit", objects(wm.MaxJSONDepth), true},
		{"objects past it", objects(wm.MaxJSONDepth + 1), false},
		{"100000 deep", nested(100_000), false},
		{"digits at the limit", []byte(strings.Repeat("9", wm.MaxJSONIntDigits)), true},
		{"negative digits at the limit", []byte("-" + strings.Repeat("9", wm.MaxJSONIntDigits)), true},
		{"digits past it", []byte(strings.Repeat("9", wm.MaxJSONIntDigits+1)), false},
		{"a float's digits are not limited", []byte("0." + strings.Repeat("1", wm.MaxJSONIntDigits+1)), true},
	} {
		if got := pyJSON(c.body) != "!json"; got != c.ok {
			t.Errorf("%s: accepted %t, want %t", c.name, got, c.ok)
		}
	}
}

// TestObjectsKeepFirstKeyOrderAndLastValue is json.loads's dict: a duplicate key keeps its place and its last value.
func TestObjectsKeepFirstKeyOrderAndLastValue(t *testing.T) {
	if got := pyJSON([]byte(`{"b":1,"a":2,"b":3}`)); got != `{"b":3,"a":2}` {
		t.Fatalf("got %s", got)
	}
}
