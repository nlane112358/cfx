package workspace

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"cfx/internal/codeforces"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestRenderTemplate(t *testing.T) {
	t.Run("workspace .template.cpp takes precedence over parent template.cpp", func(t *testing.T) {
		root := t.TempDir()
		ws := filepath.Join(root, "codeforces")
		if err := os.MkdirAll(ws, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "template.cpp"), []byte("// parent {{.ID}}\n"), 0644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(ws, ".template.cpp"), []byte("// ws {{.Name}} [{{.ID}}] {{.URL}}\n"), 0644); err != nil {
			t.Fatal(err)
		}

		rendered, src, err := RenderTemplate(ws, TemplateData{
			Name: "Sandwiches",
			ID:   "2276A",
			URL:  "https://codeforces.com/contest/2276/problem/A",
		})
		if err != nil {
			t.Fatalf("RenderTemplate error: %v", err)
		}
		if !strings.HasSuffix(src, ".template.cpp") {
			t.Fatalf("source = %q, want .template.cpp", src)
		}
		want := "// ws Sandwiches [2276A] https://codeforces.com/contest/2276/problem/A\n"
		if rendered != want {
			t.Fatalf("rendered = %q, want %q", rendered, want)
		}
	})

	t.Run("parent template.cpp used if .template.cpp absent", func(t *testing.T) {
		root := t.TempDir()
		ws := filepath.Join(root, "codeforces")
		if err := os.MkdirAll(ws, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "template.cpp"), []byte("// parent {{.ID}}\n"), 0644); err != nil {
			t.Fatal(err)
		}

		rendered, _, err := RenderTemplate(ws, TemplateData{Name: "Test", ID: "71A"})
		if err != nil || rendered != "// parent 71A\n" {
			t.Fatalf("got (%q, %v)", rendered, err)
		}
	})

	t.Run("built-in fallback drops duplicate iostream include", func(t *testing.T) {
		ws := filepath.Join(t.TempDir(), "codeforces")
		if err := os.MkdirAll(ws, 0755); err != nil {
			t.Fatal(err)
		}
		rendered, src, err := RenderTemplate(ws, TemplateData{
			Name: "Watermelon",
			ID:   "4A",
			URL:  "https://codeforces.com/contest/4/problem/A",
		})
		if err != nil || src != "" {
			t.Fatalf("got src=%q err=%v", src, err)
		}
		if strings.Contains(rendered, "#include <iostream>") {
			t.Fatalf("built-in template should not emit redundant #include <iostream>")
		}
		if !strings.Contains(rendered, "#include <bits/stdc++.h>") || !strings.Contains(rendered, "Watermelon [4A]") {
			t.Fatalf("unexpected built-in template:\n%s", rendered)
		}
	})
}

func TestSyncSamples(t *testing.T) {
	ws := t.TempDir()
	// 71/A has solution.cpp only (missing samples)
	// 4/A already has samples
	for _, rel := range []string{"71/A/solution.cpp", "4/A/solution.cpp", "4/A/in1.txt", "4/A/out1.txt"} {
		full := filepath.Join(ws, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("existing\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}

	var scraped []string
	var out, errOut bytes.Buffer
	summary, err := SyncSamples(ws, SyncOptions{
		Delay:  1,
		Stdout: &out,
		Stderr: &errOut,
		ScrapeFunc: func(url string) ([]codeforces.SampleCase, error) {
			scraped = append(scraped, url)
			return []codeforces.SampleCase{{Input: "word\n", Output: "word\n"}}, nil
		},
	})
	if err != nil {
		t.Fatalf("SyncSamples error: %v", err)
	}
	if summary.Synced != 1 || summary.Skipped != 1 {
		t.Fatalf("summary = %+v, want Synced=1 Skipped=1", summary)
	}
	if len(scraped) != 1 || !strings.Contains(scraped[0], "/71/problem/A") {
		t.Fatalf("scraped = %v", scraped)
	}
	gotIn, _ := os.ReadFile(filepath.Join(ws, "71/A/in1.txt"))
	if string(gotIn) != "word\n" {
		t.Fatalf("in1.txt = %q, want %q", string(gotIn), "word\n")
	}
}

func runGitTestCmd(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
	return string(out)
}

func TestSaveAndStatus(t *testing.T) {
	requireGPP(t)
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available in PATH")
	}

	repo := t.TempDir()
	runGitTestCmd(t, repo, "init")
	runGitTestCmd(t, repo, "config", "user.email", "test@example.com")
	runGitTestCmd(t, repo, "config", "user.name", "Test User")

	ws := filepath.Join(repo, "codeforces")
	p2276A := filepath.Join(ws, "2276", "A")
	p71A := filepath.Join(ws, "71", "A")
	if err := os.MkdirAll(p2276A, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(p71A, 0755); err != nil {
		t.Fatal(err)
	}

	// Commit an initial README plus 71/A so repo has HEAD and mixed git states.
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("ok\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p71A, "solution.cpp"), []byte("int main(){}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	runGitTestCmd(t, repo, "add", "README.md", "codeforces/71/A/solution.cpp")
	runGitTestCmd(t, repo, "commit", "-m", "Initial")

	// Also stage an unrelated file to verify SaveProblem commits ONLY 2276A files.
	if err := os.WriteFile(filepath.Join(repo, "unrelated.txt"), []byte("keep staged\n"), 0644); err != nil {
		t.Fatal(err)
	}
	runGitTestCmd(t, repo, "add", "unrelated.txt")

	badCode := `/* - Problem: Perfect Sandwiches [2276A] */
#include <iostream>
int main() { std::cout << "bad\n"; }`
	if err := os.WriteFile(filepath.Join(p2276A, "solution.cpp"), []byte(badCode), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p2276A, "in1.txt"), []byte("1\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p2276A, "out1.txt"), []byte("good\n"), 0644); err != nil {
		t.Fatal(err)
	}

	cachePath := filepath.Join(t.TempDir(), "test-cache.json")
	var out, errOut bytes.Buffer
	if err := SaveProblem(ws, "2276A", SaveOptions{
		Run: RunOptions{TestCachePath: cachePath, Stdout: &out, Stderr: &errOut},
		Stdout: &out,
		Stderr: &errOut,
	}); err == nil {
		t.Fatal("expected SaveProblem to refuse committing failing solution")
	}

	goodCode := `/*
- Problem: Perfect Sandwiches [2276A]
*/
#include <iostream>
int main() { std::cout << "good\n"; }`
	if err := os.WriteFile(filepath.Join(p2276A, "solution.cpp"), []byte(goodCode), 0644); err != nil {
		t.Fatal(err)
	}

	out.Reset()
	errOut.Reset()
	if err := SaveProblem(ws, "2276A", SaveOptions{
		Run:    RunOptions{TestCachePath: cachePath, Stdout: &out, Stderr: &errOut},
		Stdout: &out,
		Stderr: &errOut,
	}); err != nil {
		t.Fatalf("SaveProblem error: %v\n%s\n%s", err, out.String(), errOut.String())
	}

	lastMsg := strings.TrimSpace(runGitTestCmd(t, repo, "log", "-1", "--pretty=%s"))
	if lastMsg != "Solve 2276A: Perfect Sandwiches" {
		t.Fatalf("commit message = %q, want %q", lastMsg, "Solve 2276A: Perfect Sandwiches")
	}
	// Verify unrelated.txt was NOT swept into the commit.
	committedFiles := runGitTestCmd(t, repo, "show", "--name-only", "--pretty=", "HEAD")
	if strings.Contains(committedFiles, "unrelated.txt") {
		t.Fatalf("unrelated.txt was committed unexpectedly:\n%s", committedFiles)
	}

	// Verify ShowStatus reports passing + committed + CF solved state.
	hc := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"status":"OK","result":[{"problem":{"contestId":2276,"index":"A"},"verdict":"OK"}]}`)),
				Header:     make(http.Header),
			}, nil
		}),
	}

	var statusOut bytes.Buffer
	rows, err := ShowStatus(ws, StatusOptions{
		Handle:        "alice",
		Client:        &codeforces.Client{HTTPClient: hc, BaseURL: "https://example.test", CacheDir: t.TempDir()},
		TestCachePath: cachePath,
		Stdout:        &statusOut,
		Stderr:        &bytes.Buffer{},
	})
	if err != nil {
		t.Fatalf("ShowStatus error: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %+v, want 2 rows", rows)
	}
	if rows[0].ID != "71A" || rows[0].Samples != "none" || rows[0].Git != "committed" || rows[0].CF != "unsolved" {
		t.Fatalf("unexpected 71A status: %+v", rows[0])
	}
	if rows[1].ID != "2276A" || rows[1].Tests != "passing (1/1)" || rows[1].Git != "committed" || rows[1].CF != "solved" {
		t.Fatalf("unexpected 2276A status: %+v", rows[1])
	}
}
