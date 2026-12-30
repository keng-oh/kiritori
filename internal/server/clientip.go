package server

import (
	"net/http"
	"net/netip"
	"slices"
	"strings"
)

// ParseTrustedProxies parses a comma-separated list of CIDR ranges.
// An empty string means no proxy is trusted.
func ParseTrustedProxies(s string) ([]netip.Prefix, error) {
	if strings.TrimSpace(s) == "" {
		return nil, nil
	}
	var prefixes []netip.Prefix
	for _, v := range strings.Split(s, ",") {
		p, err := netip.ParsePrefix(strings.TrimSpace(v))
		if err != nil {
			return nil, err
		}
		prefixes = append(prefixes, p)
	}
	return prefixes, nil
}

// clientIP returns the visitor's address. X-Forwarded-For is followed only
// through trusted proxies, from the right: anything further left may have been
// written by the visitor. IPv6 addresses are truncated to /64.
func clientIP(r *http.Request, trusted []netip.Prefix) netip.Addr {
	remote, _ := netip.ParseAddrPort(r.RemoteAddr)
	ip := normalizeIP(remote.Addr())

	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	isTrusted := func() bool {
		return slices.ContainsFunc(trusted, func(p netip.Prefix) bool { return p.Contains(ip) })
	}
	for i := len(hops) - 1; i >= 0 && isTrusted(); i-- {
		next, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil {
			break
		}
		ip = normalizeIP(next)
	}

	if ip.Is6() {
		p, _ := ip.Prefix(64) // IPv6 なら 64 は常に有効
		ip = p.Addr()
	}
	return ip
}

// normalizeIP makes ip comparable with the trusted ranges.
func normalizeIP(ip netip.Addr) netip.Addr {
	return ip.Unmap().WithZone("")
}
