package mcp

import (
	"net"
	"strconv"
	"strings"
)

// listenAddr builds the listen address. An empty host binds all interfaces.
func listenAddr(host string, port int) string {
	return net.JoinHostPort(trimIPv6Brackets(host), strconv.Itoa(port))
}

// isLoopbackHost reports whether host is "localhost" or a loopback IP literal. Names are not
// resolved, so any other hostname counts as reachable from outside.
func isLoopbackHost(host string) bool {
	host = trimIPv6Brackets(host)
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// trimIPv6Brackets turns "[::1]" into "::1", since net.JoinHostPort adds its own brackets.
func trimIPv6Brackets(host string) string {
	if inner, ok := strings.CutPrefix(host, "["); ok {
		if inner, ok = strings.CutSuffix(inner, "]"); ok {
			return inner
		}
	}
	return host
}

// DefaultTokenExposed reports whether a server bound to host serves requests with the default
// Home Assistant token to clients on other machines.
func DefaultTokenExposed(host, defaultToken string) bool {
	return defaultToken != "" && !isLoopbackHost(host)
}
