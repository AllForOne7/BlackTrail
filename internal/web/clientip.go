package web

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// clientAddr is the address the request really comes from.
//
// It is the address of the connection, unless that is one of the configured
// reverse proxies. Then X-Forwarded-For is read from the right, and the first
// address that is not a proxy is the client: everything to its left was written
// by somebody who is not trusted and may say anything. A header that cannot be
// read is ignored as a whole.
func clientAddr(r *http.Request, trusted []netip.Prefix) netip.Addr {
	remote := remoteAddr(r)
	if len(trusted) == 0 || !isTrusted(remote, trusted) {
		return remote
	}
	var hops []string
	for _, line := range r.Header.Values("X-Forwarded-For") {
		for hop := range strings.SplitSeq(line, ",") {
			hops = append(hops, strings.TrimSpace(hop))
		}
	}
	for i := len(hops) - 1; i >= 0; i-- {
		a, err := netip.ParseAddr(hops[i])
		if err != nil {
			return remote
		}
		a = a.Unmap()
		if !isTrusted(a, trusted) {
			return a
		}
	}
	return remote
}

func remoteAddr(r *http.Request) netip.Addr {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	a, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}
	}
	return a.Unmap()
}

func isTrusted(a netip.Addr, trusted []netip.Prefix) bool {
	for _, p := range trusted {
		if p.Contains(a) {
			return true
		}
	}
	return false
}
