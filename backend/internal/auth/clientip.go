package auth

import (
	"net"
	"net/netip"
	"strings"
)

// ClientIP returns the client address for logs, sessions and rate limits.
// peerAddr is the "host:port" of the TCP peer. When trustProxy is true, the server runs behind
// one reverse proxy that appends the client address to X-Forwarded-For, so the last entry of
// that header is used. Never enable trustProxy without such a proxy: clients could fake the IP.
// The result is the zero Addr when the address is unknown.
func ClientIP(peerAddr, forwardedFor string, trustProxy bool) netip.Addr {
	if trustProxy {
		parts := strings.Split(forwardedFor, ",")
		if last := strings.TrimSpace(parts[len(parts)-1]); last != "" {
			if a, err := netip.ParseAddr(last); err == nil {
				return a.Unmap()
			}
		}
	}
	host := peerAddr
	if h, _, err := net.SplitHostPort(peerAddr); err == nil {
		host = h
	}
	a, err := netip.ParseAddr(strings.Trim(host, "[]"))
	if err != nil {
		return netip.Addr{}
	}
	return a.Unmap().WithZone("")
}
