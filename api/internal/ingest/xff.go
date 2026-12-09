package ingest

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// pySpace is what Python's str.strip() removes from a header value decoded as latin-1.
const pySpace = "\t\n\v\f\r\x1c\x1d\x1e\x1f \x85\xa0"

// sourceIP is the first X-Forwarded-For value's first entry, stripped, refused if it holds a zone ("%"), in Python's
// str(ipaddress.ip_address(x)) form, which netip's String matches (TestXFFTable); else the peer's address.
func sourceIP(r *http.Request) *string {
	if vals := r.Header.Values("X-Forwarded-For"); len(vals) > 0 {
		first, _, _ := strings.Cut(vals[0], ",")
		first = trimPySpace(first)
		if !strings.Contains(first, "%") {
			if addr, err := netip.ParseAddr(first); err == nil {
				s := addr.String()
				return &s
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return nil
	}
	return &host
}

func trimPySpace(s string) string {
	for len(s) > 0 && strings.IndexByte(pySpace, s[0]) >= 0 {
		s = s[1:]
	}
	for len(s) > 0 && strings.IndexByte(pySpace, s[len(s)-1]) >= 0 {
		s = s[:len(s)-1]
	}
	return s
}
