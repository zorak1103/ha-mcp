package mcp

import "context"

// BuildInfo identifies the running ha-mcp build. It is reported in the
// initialize response and injected into handler contexts.
type BuildInfo struct {
	Version string
	Commit  string
	Date    string
}

// DefaultBuildInfo returns the values of a build without release ldflags.
func DefaultBuildInfo() BuildInfo {
	return BuildInfo{Version: "dev", Commit: "unknown", Date: "unknown"}
}

// buildInfoContextKey is the unexported context key type for BuildInfo.
type buildInfoContextKey struct{}

// WithBuildInfo returns a context with the given BuildInfo injected.
func WithBuildInfo(ctx context.Context, info BuildInfo) context.Context {
	return context.WithValue(ctx, buildInfoContextKey{}, info)
}

// BuildInfoFromContext extracts the BuildInfo from the context.
// Falls back to DefaultBuildInfo if not set.
func BuildInfoFromContext(ctx context.Context) BuildInfo {
	if info, ok := ctx.Value(buildInfoContextKey{}).(BuildInfo); ok {
		return info
	}
	return DefaultBuildInfo()
}

// SetBuildInfo sets the build reported to clients. It is not synchronized:
// call it before Start, like SetWaitConfig.
func (s *Server) SetBuildInfo(info BuildInfo) {
	s.buildInfo = info
}
