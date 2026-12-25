# GoReleaser v2 multi-arch Dockerfile
# Binary is pre-built by GoReleaser and placed in platform-specific directories
FROM alpine:3.25

# Install runtime dependencies
RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -g 1000 hamcp \
    && adduser -D -u 1000 -G hamcp hamcp

# Copy pre-built binary from GoReleaser (platform-specific path)
ARG TARGETPLATFORM
COPY ${TARGETPLATFORM}/ha-mcp /usr/local/bin/ha-mcp

# Use non-root user for security
USER hamcp

# Bind all interfaces inside the container. Otherwise a mounted config with host "localhost"
# makes the published port unreachable. Limit access with -p 127.0.0.1:8080:8080 instead.
ENV HA_MCP_HOST=0.0.0.0

# Expose MCP server port
EXPOSE 8080

ENTRYPOINT ["ha-mcp"]
CMD []
