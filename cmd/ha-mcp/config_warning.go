package main

import (
	"os"
	"path/filepath"
)

// ignoredConfigFiles returns the config files that exist in the usual locations although cfgFile
// (--config) is empty. The server reads a config file only with --config, so settings in these
// files, including access control, are not applied.
func ignoredConfigFiles(cfgFile string) []string {
	if cfgFile != "" {
		return nil
	}

	candidates := []string{"config.yaml", filepath.Join("configs", "config.yaml")}
	if home, err := os.UserHomeDir(); err == nil {
		candidates = append(candidates, filepath.Join(home, ".config", "ha-mcp", "config.yaml"))
	}
	candidates = append(candidates, "/etc/ha-mcp/config.yaml")

	var found []string
	for _, path := range candidates {
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			found = append(found, path)
		}
	}
	return found
}
