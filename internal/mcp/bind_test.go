package mcp

import "testing"

func TestListenAddr(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		host string
		want string
	}{
		{name: "unset binds all interfaces", host: "", want: ":8080"},
		{name: "localhost", host: "localhost", want: "localhost:8080"},
		{name: "all IPv4 interfaces", host: "0.0.0.0", want: "0.0.0.0:8080"},
		{name: "IPv6 loopback", host: "::1", want: "[::1]:8080"},
		{name: "bracketed IPv6 loopback", host: "[::1]", want: "[::1]:8080"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := listenAddr(tt.host, 8080); got != tt.want {
				t.Errorf("listenAddr(%q, 8080) = %q, want %q", tt.host, got, tt.want)
			}
		})
	}
}

func TestDefaultTokenExposed(t *testing.T) {
	t.Parallel()

	const token = "test-token-12345"
	tests := []struct {
		name  string
		host  string
		token string
		want  bool
	}{
		{name: "token on all interfaces", host: "", token: token, want: true},
		{name: "token on 0.0.0.0", host: "0.0.0.0", token: token, want: true},
		{name: "token on IPv6 any", host: "::", token: token, want: true},
		{name: "token on LAN address", host: "192.168.1.10", token: token, want: true},
		{name: "token on LAN hostname", host: "nas.local", token: token, want: true},
		{name: "token on localhost", host: "localhost", token: token, want: false},
		{name: "token on mixed-case localhost", host: "LocalHost", token: token, want: false},
		{name: "token on 127.0.0.1", host: "127.0.0.1", token: token, want: false},
		{name: "token on other 127/8 address", host: "127.0.0.2", token: token, want: false},
		{name: "token on ::1", host: "::1", token: token, want: false},
		{name: "token on bracketed ::1", host: "[::1]", token: token, want: false},
		{name: "no token on all interfaces", host: "", token: "", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := DefaultTokenExposed(tt.host, tt.token); got != tt.want {
				t.Errorf("DefaultTokenExposed(%q, token set: %v) = %v, want %v", tt.host, tt.token != "", got, tt.want)
			}
		})
	}
}

func TestServer_SetHost(t *testing.T) {
	t.Parallel()

	s := newTestServer(&mockHAClient{}, NewRegistry(), 8080, nil)
	if got := s.HTTPServer().Addr; got != ":8080" {
		t.Errorf("Addr without SetHost = %q, want %q", got, ":8080")
	}

	s.SetHost("127.0.0.1")
	if got := s.HTTPServer().Addr; got != "127.0.0.1:8080" {
		t.Errorf("Addr after SetHost = %q, want %q", got, "127.0.0.1:8080")
	}
}
