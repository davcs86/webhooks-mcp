package service_test

import (
	"maps"
	"strings"
	"testing"

	"github.com/davcs86/webhooks-mcp/api/internal/service"
)

// Ports of tests/test_config.py at webhooks-mcp c425368, for INGEST_BASE_URLS; the AUTH_MODE, MCP_AUTH_KEY, OAUTH_*
// and DATA_DIR cases are the kit's settings now (docs/contracts.md C4).

func getenv(vars map[string]string) func(string) string {
	return func(k string) string { return vars[k] }
}

// test_from_env_ok (test_config.py:9): a trailing "/" is stripped.
func TestIngestBaseURLsOK(t *testing.T) {
	got, err := service.LoadIngestBaseURLs(getenv(map[string]string{"INGEST_BASE_URLS": `{"default":"https://h/","staging":"http://h.staging:9101//"}`}))
	want := map[string]string{"default": "https://h", "staging": "http://h.staging:9101"}
	if err != nil || !maps.Equal(got, want) {
		t.Fatalf("got %v, %v; want %v", got, err, want)
	}
}

// test_from_env_errors_name_the_variable (test_config.py:36), its INGEST_BASE_URLS cases, plus urlsplit's refusal of
// an unbalanced bracket; the error never holds the value.
func TestIngestBaseURLsErrorsNameTheVariable(t *testing.T) {
	for _, raw := range []string{"", "not json", `{"staging":"https://h"}`, `["https://h"]`, `{"default":""}`,
		`{"default":"ftp://h"}`, `{"default":3}`, `{"default":"https://"}`, `{"default":"http:///x"}`,
		`{"default":"https://[::1"}`, `{"default":"hooks.example"}`} {
		_, err := service.LoadIngestBaseURLs(getenv(map[string]string{"INGEST_BASE_URLS": raw}))
		if err == nil || !strings.Contains(err.Error(), "INGEST_BASE_URLS") || (raw != "" && strings.Contains(err.Error(), raw)) {
			t.Errorf("%q: err %v, want one naming INGEST_BASE_URLS without its value", raw, err)
		}
	}
}

// urlsplit's leniency is kept: a mixed-case scheme, leading spaces and tabs or newlines inside are accepted, and the
// value itself is stored without its trailing "/" only.
func TestIngestBaseURLsAcceptWhatURLSplitAccepts(t *testing.T) {
	for raw, want := range map[string]string{"HTTPS://h/": "HTTPS://h", " https://h": " https://h", "https://h\t.example/": "https://h\t.example"} {
		got, err := service.LoadIngestBaseURLs(getenv(map[string]string{"INGEST_BASE_URLS": `{"default":` + quote(raw) + `}`}))
		if err != nil || got["default"] != want {
			t.Errorf("%q: got %q, %v; want %q", raw, got["default"], err, want)
		}
	}
}

func quote(s string) string { return `"` + strings.NewReplacer("\t", `\t`, `"`, `\"`).Replace(s) + `"` }
