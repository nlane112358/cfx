package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadConfigFrom(t *testing.T) {
	t.Run("walks up parent dirs for .cfx and resolves relative path", func(t *testing.T) {
		t.Setenv("CFX_DIR", "")
		t.Setenv("CFX_HANDLE", "")
		t.Setenv("CFX_OPEN_SUBMIT", "")
		t.Setenv("HOME", t.TempDir())
		t.Setenv("XDG_CONFIG_HOME", t.TempDir())

		root := t.TempDir()
		problemSubdir := filepath.Join(root, "codeforces", "2276", "A")
		if err := os.MkdirAll(problemSubdir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, ".cfx"), []byte("CFX_DIR=codeforces\nCFX_HANDLE=tourist\nCFX_OPEN_SUBMIT=true\n"), 0644); err != nil {
			t.Fatal(err)
		}

		cfg, err := loadConfigFrom(problemSubdir)
		if err != nil {
			t.Fatalf("loadConfigFrom error: %v", err)
		}
		wantWS := filepath.Join(root, "codeforces")
		if cfg.WorkspaceDir != wantWS {
			t.Fatalf("WorkspaceDir = %q, want %q", cfg.WorkspaceDir, wantWS)
		}
		if cfg.Handle != "tourist" || !cfg.OpenSubmit {
			t.Fatalf("unexpected cfg: %+v", cfg)
		}
	})

	t.Run("env var overrides config files", func(t *testing.T) {
		override := t.TempDir()
		t.Setenv("CFX_DIR", override)
		t.Setenv("CFX_HANDLE", "benq")
		t.Setenv("CFX_OPEN_SUBMIT", "false")

		root := t.TempDir()
		_ = os.WriteFile(filepath.Join(root, ".cfx"), []byte("CFX_DIR=other\nCFX_HANDLE=tourist\n"), 0644)

		cfg, err := loadConfigFrom(root)
		if err != nil {
			t.Fatalf("loadConfigFrom error: %v", err)
		}
		if cfg.WorkspaceDir != filepath.Clean(override) || cfg.Handle != "benq" || cfg.OpenSubmit {
			t.Fatalf("unexpected cfg: %+v", cfg)
		}
	})

	t.Run("falls back to ~/.config/cfx/config and ignores unrelated .env lines", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
		t.Setenv("CFX_DIR", "")
		t.Setenv("CFX_HANDLE", "")
		t.Setenv("CFX_OPEN_SUBMIT", "")

		globalCfgDir := filepath.Join(home, ".config", "cfx")
		if err := os.MkdirAll(globalCfgDir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(globalCfgDir, "config"), []byte("CFX_DIR=~/ok/codeforces\nCFX_HANDLE=jiangly\n"), 0644); err != nil {
			t.Fatal(err)
		}

		workDir := t.TempDir()
		if err := os.WriteFile(filepath.Join(workDir, ".env"), []byte("SOME_UNRELATED_VAR\nFOO=bar\n"), 0644); err != nil {
			t.Fatal(err)
		}

		cfg, err := loadConfigFrom(workDir)
		if err != nil {
			t.Fatalf("loadConfigFrom error: %v", err)
		}
		wantWS := filepath.Join(home, "ok", "codeforces")
		if cfg.WorkspaceDir != wantWS || cfg.Handle != "jiangly" {
			t.Fatalf("unexpected cfg: %+v, want WorkspaceDir=%q", cfg, wantWS)
		}
	})

	t.Run("rejects duplicate CFX_DIR in .cfx", func(t *testing.T) {
		t.Setenv("CFX_DIR", "")
		dir := t.TempDir()
		_ = os.WriteFile(filepath.Join(dir, ".cfx"), []byte("CFX_DIR=a\nCFX_DIR=b\n"), 0644)
		if _, err := loadConfigFrom(dir); err == nil {
			t.Fatal("expected duplicate CFX_DIR error")
		}
	})
}

func TestCLIDispatch(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{"version"}, &out, &errOut); code != 0 || !strings.Contains(out.String(), "cfx ") {
		t.Fatalf("version failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"help", "contest"}, &out, &errOut); code != 0 || !strings.Contains(out.String(), "cfx contest") {
		t.Fatalf("help contest failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"--bogus"}, &out, &errOut); code != 2 {
		t.Fatalf("unknown flag code = %d, want 2", code)
	}
}
