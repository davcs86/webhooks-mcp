package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/davcs86/homelab-tenant-kit/go/config"
)

// LoadIngestBaseURLs reads INGEST_BASE_URLS as the legacy config.py did: a JSON object of label to http(s) URL that
// holds "default", each URL without its trailing "/". An error names the variable, never a value.
func LoadIngestBaseURLs(getenv func(string) string) (map[string]string, error) {
	var c struct {
		Raw string `env:"INGEST_BASE_URLS,required"`
	}
	if err := config.Load(getenv, &c); err != nil {
		return nil, err
	}
	var parsed any
	if err := json.Unmarshal([]byte(c.Raw), &parsed); err != nil {
		return nil, errors.New("config: INGEST_BASE_URLS is not valid JSON")
	}
	entries, ok := parsed.(map[string]any)
	if !ok {
		return nil, errors.New("config: INGEST_BASE_URLS must be a JSON object")
	}
	bases := make(map[string]string, len(entries))
	for _, label := range slices.Sorted(maps.Keys(entries)) {
		url, ok := entries[label].(string)
		if !ok || !isHTTPURL(url) {
			return nil, fmt.Errorf("config: INGEST_BASE_URLS entry %q must be an http(s) URL", label)
		}
		bases[label] = strings.TrimRight(url, "/")
	}
	if _, ok := bases["default"]; !ok {
		return nil, errors.New("config: INGEST_BASE_URLS must contain a 'default' key")
	}
	return bases, nil
}

// isHTTPURL is config.py's _is_http_url: urllib.parse.urlsplit finds scheme http or https and a host part.
func isHTTPURL(raw string) bool {
	s := strings.TrimLeft(raw, "\x00\x01\x02\x03\x04\x05\x06\x07\x08\t\n\v\f\r\x0e\x0f\x10\x11\x12\x13\x14\x15\x16\x17\x18\x19\x1a\x1b\x1c\x1d\x1e\x1f ")
	s = strings.NewReplacer("\t", "", "\r", "", "\n", "").Replace(s)
	scheme, rest, ok := strings.Cut(s, ":")
	if !ok || scheme == "" || !isASCIILetter(scheme[0]) || strings.Trim(scheme, schemeChars) != "" {
		return false
	}
	if scheme = strings.ToLower(scheme); scheme != "http" && scheme != "https" {
		return false
	}
	netloc, ok := strings.CutPrefix(rest, "//")
	if !ok {
		return false
	}
	if i := strings.IndexAny(netloc, "/?#"); i >= 0 {
		netloc = netloc[:i]
	}
	return netloc != "" && strings.Contains(netloc, "[") == strings.Contains(netloc, "]")
}

const schemeChars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789+-."

func isASCIILetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }
