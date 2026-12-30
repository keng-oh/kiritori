package server

import (
	"net/http/httptest"
	"net/netip"
	"slices"
	"testing"
)

func TestClientIP(t *testing.T) {
	const (
		proxies = "10.0.0.0/8"
		proxy   = "10.0.0.1:5000"
		direct  = "198.51.100.1:5000"
		real    = "203.0.113.9"
		fake    = "192.0.2.66"
	)
	xff := func(v ...string) map[string][]string { return map[string][]string{"X-Forwarded-For": v} }
	cf := map[string][]string{"Cf-Connecting-Ip": {fake}}
	both := map[string][]string{"X-Forwarded-For": {fake}, "Cf-Connecting-Ip": {fake}}

	tests := []struct {
		name    string
		trusted string
		remote  string
		header  map[string][]string
		want    string
	}{
		{"no config, no header", "", direct, nil, "198.51.100.1"},
		{"no config ignores X-Forwarded-For", "", direct, xff(fake), "198.51.100.1"},
		{"no config ignores both headers", "", proxy, both, "10.0.0.1"},
		{"no config ignores headers from loopback", "", "127.0.0.1:5000", both, "127.0.0.1"},
		{"untrusted peer, X-Forwarded-For", proxies, direct, xff(fake), "198.51.100.1"},
		{"untrusted peer, CF-Connecting-IP", proxies, direct, cf, "198.51.100.1"},
		{"untrusted peer, both", proxies, direct, both, "198.51.100.1"},

		{"trusted peer", proxies, proxy, xff(real), real},
		{"value added by visitor is ignored", proxies, proxy, xff(fake + ", " + real), real},
		{"visitor claims a trusted address", proxies, proxy, xff("10.9.9.9, " + real), real},
		{"two proxies", proxies, proxy, xff(fake + ", " + real + ", 10.0.0.2"), real},
		{"no spaces", proxies, proxy, xff(fake + "," + real + ",10.0.0.2"), real},
		{"multiple header lines", proxies, proxy, xff(fake, real, "10.0.0.2"), real},
		{"visitor's own header line", proxies, proxy, xff(fake, real), real},
		{"trusted peer, no header", proxies, proxy, nil, "10.0.0.1"},
		{"trusted peer, empty header", proxies, proxy, xff(""), "10.0.0.1"},
		{"CF-Connecting-IP is never read", proxies, proxy, cf, "10.0.0.1"},
		{"X-Forwarded-For wins over CF-Connecting-IP", proxies, proxy,
			map[string][]string{"X-Forwarded-For": {real}, "Cf-Connecting-Ip": {fake}}, real},
		{"all hops trusted", proxies, proxy, xff("10.0.0.3, 10.0.0.2"), "10.0.0.3"},
		{"unreadable rightmost value", proxies, proxy, xff(fake + ", garbage"), "10.0.0.1"},
		{"unreadable value stops the walk", proxies, proxy, xff(fake + ", garbage, 10.0.0.2"), "10.0.0.2"},
		{"multiple trusted ranges", "172.16.0.0/12,10.0.0.0/8", proxy, xff(fake + ", " + real + ", 172.16.0.5"), real},

		{"IPv4-mapped peer", proxies, "[::ffff:10.0.0.1]:5000", xff(real), real},
		{"IPv4-mapped forwarded values", proxies, proxy, xff("::ffff:" + real + ", ::ffff:10.0.0.2"), real},
		{"IPv4-mapped direct peer", "", "[::ffff:198.51.100.1]:5000", nil, "198.51.100.1"},

		{"IPv6 is rounded to /64", "", "[2001:db8:1:2:3:4:5:6]:5000", nil, "2001:db8:1:2::"},
		{"forwarded IPv6 is rounded to /64", proxies, proxy, xff("2001:db8:1:2:aaaa:bbbb:cccc:dddd"), "2001:db8:1:2::"},
		{"trust is checked before rounding", "2001:db8:ffff::1/128", "[2001:db8:ffff::1]:5000", xff(real), real},
		{"neighbour in the same /64 is not trusted", "2001:db8:ffff::1/128", "[2001:db8:ffff::2]:5000", xff(fake), "2001:db8:ffff::"},
		{"zone is dropped", "", "[fe80::1%eth0]:5000", nil, "fe80::"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			trusted, err := ParseTrustedProxies(tt.trusted)
			if err != nil {
				t.Fatal(err)
			}
			r := httptest.NewRequest("POST", "/c/abc1234567/view", nil)
			r.RemoteAddr = tt.remote
			for k, vs := range tt.header {
				for _, v := range vs {
					r.Header.Add(k, v)
				}
			}
			if got, want := clientIP(r, trusted), netip.MustParseAddr(tt.want); got != want {
				t.Fatalf("clientIP = %v, want %v", got, want)
			}
		})
	}
}

func TestParseTrustedProxies(t *testing.T) {
	ok := []struct {
		in   string
		want []string
	}{
		{"", nil},
		{"   ", nil},
		{"127.0.0.1/32", []string{"127.0.0.1/32"}},
		{"10.0.0.0/8,192.168.1.0/24", []string{"10.0.0.0/8", "192.168.1.0/24"}},
		{" 10.0.0.0/8 , 2001:db8::/32 ", []string{"10.0.0.0/8", "2001:db8::/32"}},
	}
	for _, tt := range ok {
		var want []netip.Prefix
		for _, s := range tt.want {
			want = append(want, netip.MustParsePrefix(s))
		}
		got, err := ParseTrustedProxies(tt.in)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("ParseTrustedProxies(%q) = %v, %v; want %v", tt.in, got, err, want)
		}
	}
	for _, in := range []string{
		"abc", "10.0.0.1", "10.0.0.0/33", "2001:db8::/129", "10.0.0/8",
		"127.0.0.1/32,abc", "10.0.0.0/8 192.168.0.0/16", "10.0.0.0/8;192.168.0.0/16",
	} {
		if got, err := ParseTrustedProxies(in); err == nil {
			t.Errorf("ParseTrustedProxies(%q) = %v, want error", in, got)
		}
	}
}
