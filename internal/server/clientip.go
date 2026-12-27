package server

import (
	"context"
	"fmt"
	"net/http"
	"net/netip"
	"strings"
	"unicode"
)

// ParseTrustedProxies parses TRUSTED_PROXY: IP addresses or CIDR ranges separated by
// commas or spaces. A single address trusts exactly that address.
func ParseTrustedProxies(raw string) ([]netip.Prefix, error) {
	var trusted []netip.Prefix
	for _, field := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || unicode.IsSpace(r) }) {
		var p netip.Prefix
		var err error
		if strings.Contains(field, "/") {
			p, err = netip.ParsePrefix(field)
		} else {
			var a netip.Addr
			if a, err = netip.ParseAddr(field); err == nil && a.Zone() == "" {
				p = netip.PrefixFrom(a, a.BitLen())
			}
		}
		if err != nil || !p.IsValid() {
			return nil, fmt.Errorf("%q is not an IP address or CIDR range", field)
		}
		// Peers are compared unmapped, so ::ffff:127.0.0.1 means 127.0.0.1.
		if p.Addr().Is4In6() && p.Bits() >= 96 {
			p = netip.PrefixFrom(p.Addr().Unmap(), p.Bits()-96)
		}
		trusted = append(trusted, p.Masked())
	}
	return trusted, nil
}

func (s *Server) trusted(a netip.Addr) bool {
	for _, p := range s.trustedProxies {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// parseIP reads an address with an optional port, as an IPv4 address when IPv4-mapped.
func parseIP(raw string) (netip.Addr, bool) {
	raw = strings.TrimSpace(raw)
	a, err := netip.ParseAddr(raw)
	if err != nil {
		ap, err := netip.ParseAddrPort(raw)
		if err != nil {
			return netip.Addr{}, false
		}
		a = ap.Addr()
	}
	return a.Unmap().WithZone(""), true
}

// resolveClientIP returns the connecting peer's address, or when the peer is a trusted
// proxy, the nearest address in X-Forwarded-For that isn't a trusted proxy. Entries left
// of it can be forged by the client, so the walk goes right to left. A malformed entry
// stops the walk at the last trusted hop rather than guessing.
func (s *Server) resolveClientIP(r *http.Request) string {
	addr, ok := parseIP(r.RemoteAddr)
	if !ok {
		return r.RemoteAddr
	}
	if !s.trusted(addr) {
		return addr.String()
	}
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(hops) - 1; i >= 0; i-- {
		hop, ok := parseIP(hops[i])
		if !ok {
			break
		}
		addr = hop
		if !s.trusted(addr) {
			break
		}
	}
	return addr.String()
}

type clientIPKey struct{}

// resolveClient resolves each request's client address once, before any handler,
// so HTTP handlers, rate limits, WebSocket connections and logs agree.
func (s *Server) resolveClient(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), clientIPKey{}, s.resolveClientIP(r))))
	})
}

// clientIP is the request's client address as resolved by resolveClient.
func (s *Server) clientIP(r *http.Request) string {
	if ip, ok := r.Context().Value(clientIPKey{}).(string); ok {
		return ip
	}
	return s.resolveClientIP(r)
}
