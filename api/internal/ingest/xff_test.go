package ingest

import (
	"net/http"
	"testing"
)

// TestXFFTable: the stored source_ip for an X-Forwarded-For value, as Python's str(ipaddress.ip_address(x)) gives
// it (computed with CPython 3.13.18), or the peer. The goldens' xff_* cases replay the same over the wire.
func TestXFFTable(t *testing.T) {
	const peer = "192.0.2.50"
	for _, c := range []struct{ xff, want string }{
		{"203.0.113.9", "203.0.113.9"},
		{"203.0.113.11, 198.51.100.1", "203.0.113.11"},
		{"203.0.113.13 , 198.51.100.4", "203.0.113.13"},
		{"\x85\xa0\x1c203.0.113.14\v\f", "203.0.113.14"},
		{"2001:db8::1, 10.0.0.1", "2001:db8::1"},
		{"2001:0DB8:0000:0000:0000:0000:0000:0002", "2001:db8::2"},
		{"::ffff:192.0.2.1", "::ffff:192.0.2.1"},
		{"::ffff:0:1.2.3.4", "::ffff:0:102:304"},
		{"::1.2.3.4", "::102:304"},
		{"1:0:0:2:0:0:0:3", "1:0:0:2::3"},
		{"1:0:0:2:0:0:3:4", "1::2:0:0:3:4"},
		{"1:2:3:4:5:6:7::", "1:2:3:4:5:6:7:0"},
		{"FE80::0001", "fe80::1"},
		{"fe80::1%eth0", peer},
		{"fe80::1%", peer},
		{"01.2.3.4", peer},
		{"1.2.3.4.5", peer},
		{"999.1.1.1", peer},
		{"00001::", peer},
		{"1::2::3", peer},
		{"١.2.3.4", peer},
		{"[::1]", peer},
		{"1.2.3.4/32", peer},
		{",", peer},
		{"", peer},
		{"not-an-ip", peer},
	} {
		r := &http.Request{Header: http.Header{"X-Forwarded-For": {c.xff}}, RemoteAddr: peer + ":40000"}
		if got := sourceIP(r); got == nil || *got != c.want {
			t.Errorf("%q: got %v, want %s", c.xff, got, c.want)
		}
	}
	r := &http.Request{Header: http.Header{"X-Forwarded-For": {"203.0.113.12", "198.51.100.2"}}, RemoteAddr: "[2001:db8::9]:1"}
	if got := sourceIP(r); *got != "203.0.113.12" {
		t.Errorf("two headers: got %s, want the first", *got)
	}
	if got := sourceIP(&http.Request{Header: http.Header{}, RemoteAddr: "[2001:db8::9]:1"}); *got != "2001:db8::9" {
		t.Errorf("no header: got %s, want the IPv6 peer", *got)
	}
}
