package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"cfx/internal/problem"
)

// Config holds resolved user configuration for cfx.
type Config struct {
	WorkspaceDir string
	Handle       string
	OpenSubmit   bool
}

type rawConfig struct {
	workspaceDir    string
	handle          string
	openSubmit      bool
	hasOpenSubmit   bool
}

func loadConfig() (Config, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return Config{}, fmt.Errorf("get working directory: %w", err)
	}
	return loadConfigFrom(cwd)
}

func loadConfigFrom(startDir string) (Config, error) {
	var cfg Config
	var openSubmitSet bool

	if envDir := strings.TrimSpace(os.Getenv("CFX_DIR")); envDir != "" {
		cfg.WorkspaceDir = resolveConfigPath(startDir, envDir)
	}
	if envHandle := strings.TrimSpace(os.Getenv("CFX_HANDLE")); envHandle != "" {
		cfg.Handle = envHandle
	}
	if envOpen := strings.TrimSpace(os.Getenv("CFX_OPEN_SUBMIT")); envOpen != "" {
		val, err := parseBool(envOpen)
		if err != nil {
			return Config{}, fmt.Errorf("invalid CFX_OPEN_SUBMIT %q: %w", envOpen, err)
		}
		cfg.OpenSubmit = val
		openSubmitSet = true
	}

	// Walk up parent directories looking for .cfx then .env.
	for _, dir := range ancestorDirs(startDir) {
		for _, name := range []string{".cfx", ".env"} {
			candidate := filepath.Join(dir, name)
			info, err := os.Stat(candidate)
			if err != nil || info.IsDir() {
				continue
			}
			strict := name == ".cfx"
			parsed, err := parseConfigFile(candidate, strict)
			if err != nil {
				return Config{}, err
			}
			mergeConfig(&cfg, &openSubmitSet, parsed, dir)
		}
	}

	// Fallback to user-level config files (~/.config/cfx/config and os.UserConfigDir()/cfx/config).
	for _, path := range userConfigPaths() {
		info, err := os.Stat(path)
		if err != nil || info.IsDir() {
			continue
		}
		parsed, err := parseConfigFile(path, true)
		if err != nil {
			return Config{}, err
		}
		mergeConfig(&cfg, &openSubmitSet, parsed, filepath.Dir(path))
	}

	return cfg, nil
}

func mergeConfig(dst *Config, openSubmitSet *bool, src rawConfig, baseDir string) {
	if dst.WorkspaceDir == "" && src.workspaceDir != "" {
		dst.WorkspaceDir = resolveConfigPath(baseDir, src.workspaceDir)
	}
	if dst.Handle == "" && src.handle != "" {
		dst.Handle = src.handle
	}
	if !*openSubmitSet && src.hasOpenSubmit {
		dst.OpenSubmit = src.openSubmit
		*openSubmitSet = true
	}
}

func ancestorDirs(startDir string) []string {
	dir := filepath.Clean(startDir)
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	var dirs []string
	for {
		dirs = append(dirs, dir)
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return dirs
}

func userConfigPaths() []string {
	var paths []string
	seen := make(map[string]bool)
	add := func(p string) {
		if p == "" {
			return
		}
		cleaned := filepath.Clean(p)
		if !seen[cleaned] {
			seen[cleaned] = true
			paths = append(paths, cleaned)
		}
	}

	if home, err := os.UserHomeDir(); err == nil && home != "" {
		add(filepath.Join(home, ".config", "cfx", "config"))
	}
	if cfgDir, err := os.UserConfigDir(); err == nil && cfgDir != "" {
		add(filepath.Join(cfgDir, "cfx", "config"))
	}
	return paths
}

func parseConfigFile(path string, strict bool) (rawConfig, error) {
	contents, err := os.ReadFile(path)
	if err != nil {
		return rawConfig{}, fmt.Errorf("read %s: %w", path, err)
	}

	var out rawConfig
	for i, rawLine := range strings.Split(string(contents), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			if strict || strings.HasPrefix(line, "CFX_") {
				return rawConfig{}, fmt.Errorf("%s:%d: expected KEY=VALUE", path, i+1)
			}
			continue
		}

		key = strings.TrimSpace(key)
		value = cleanConfigValue(value)

		switch key {
		case "CFX_DIR":
			if out.workspaceDir != "" {
				return rawConfig{}, fmt.Errorf("%s: CFX_DIR is defined more than once", path)
			}
			if value == "" {
				return rawConfig{}, fmt.Errorf("%s:%d: CFX_DIR must not be empty", path, i+1)
			}
			out.workspaceDir = value
		case "CFX_HANDLE":
			if out.handle != "" {
				return rawConfig{}, fmt.Errorf("%s: CFX_HANDLE is defined more than once", path)
			}
			out.handle = value
		case "CFX_OPEN_SUBMIT":
			if value == "" {
				continue
			}
			b, err := parseBool(value)
			if err != nil {
				return rawConfig{}, fmt.Errorf("%s:%d: invalid CFX_OPEN_SUBMIT %q", path, i+1, value)
			}
			out.openSubmit = b
			out.hasOpenSubmit = true
		}
	}
	return out, nil
}

func cleanConfigValue(value string) string {
	value = strings.TrimSpace(value)
	if len(value) >= 2 && ((value[0] == '\'' && value[len(value)-1] == '\'') || (value[0] == '"' && value[len(value)-1] == '"')) {
		return value[1 : len(value)-1]
	}
	if comment := strings.Index(value, " #"); comment >= 0 {
		return strings.TrimSpace(value[:comment])
	}
	return value
}

func parseBool(v string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true, nil
	case "0", "false", "no", "off":
		return false, nil
	default:
		return false, fmt.Errorf("expected true/false")
	}
}

func resolveConfigPath(baseDir, rawPath string) string {
	p := strings.TrimSpace(rawPath)
	if p == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Clean(home)
		}
	} else if strings.HasPrefix(p, "~/") || strings.HasPrefix(p, "~\\") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Clean(filepath.Join(home, p[2:]))
		}
	}
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Clean(filepath.Join(baseDir, p))
}

func requireWorkspaceDir(cfg Config) (string, error) {
	if cfg.WorkspaceDir == "" {
		return "", fmt.Errorf("CFX_DIR is not configured; set CFX_DIR env var, add .cfx/.env, or create ~/.config/cfx/config")
	}
	return cfg.WorkspaceDir, nil
}

func resolveProblemID(workspaceDir, explicitID string) (string, error) {
	if explicitID != "" {
		cID, idx, err := problem.ParseID(explicitID)
		if err != nil {
			return "", err
		}
		return cID + idx, nil
	}
	cwd, err := os.Getwd()
	if err == nil {
		if inferred, ok := problem.InferIDFromDir(workspaceDir, cwd); ok {
			return inferred, nil
		}
	}
	return "", fmt.Errorf("missing problem ID (pass an ID or run inside <CFX_DIR>/<contest>/<index>)")
}

