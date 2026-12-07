package workspace

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOutputsMatch(t *testing.T) {
	tests := []struct {
		name       string
		expected   string
		actual     string
		ignoreCase bool
		eps        float64
		want       bool
	}{
		{
			name:     "trailing spaces and CRLF normalized",
			expected: "1 2\n3 4\n",
			actual:   "1 2   \r\n3 4\t\r\n\r\n",
			want:     true,
		},
		{
			name:     "internal blank line mismatch still fails",
			expected: "1\n\n2\n",
			actual:   "1\n2\n",
			want:     false,
		},
		{
			name:       "ignore case YES/NO",
			expected:   "YES\nNO\n",
			actual:     "Yes\nno\n",
			ignoreCase: true,
			want:       true,
		},
		{
			name:     "case mismatch fails without ignoreCase",
			expected: "YES\n",
			actual:   "yes\n",
			want:     false,
		},
		{
			name:     "float tolerance matches within eps",
			expected: "ok 3.14159265\n",
			actual:   "ok 3.14159290\n",
			eps:      1e-6,
			want:     true,
		},
		{
			name:     "float tolerance fails outside eps",
			expected: "3.14159265\n",
			actual:   "3.142\n",
			eps:      1e-6,
			want:     false,
		},
		{
			name:     "float tolerance checks non-float tokens too",
			expected: "YES 1.000\n",
			actual:   "NO 1.000\n",
			eps:      1e-6,
			want:     false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := OutputsMatch(tc.expected, tc.actual, tc.ignoreCase, tc.eps)
			if got != tc.want {
				t.Fatalf("OutputsMatch = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestDiscoverTestCases(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"in2.txt", "out2.txt", "in1.txt", "out1.txt", "in3.txt", "custom1.in", "custom2.in", "custom2.out", "info.txt"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("x\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}

	cases, warnings, err := discoverTestCases(dir)
	if err != nil {
		t.Fatalf("discoverTestCases error: %v", err)
	}
	if len(warnings) != 1 {
		t.Fatalf("warnings = %v, want 1 warning for info.txt", warnings)
	}
	if len(cases) != 5 {
		t.Fatalf("got %d cases, want 5: %+v", len(cases), cases)
	}
	if cases[0].Label != "1" || !cases[0].HasExpected ||
		cases[1].Label != "2" || !cases[1].HasExpected ||
		cases[2].Label != "3" || cases[2].HasExpected ||
		cases[3].Label != "custom1.in" || cases[3].HasExpected ||
		cases[4].Label != "custom2.in" || !cases[4].HasExpected {
		t.Fatalf("unexpected discovered cases: %+v", cases)
	}
}

func TestPrintOutputDiff(t *testing.T) {
	var buf bytes.Buffer
	printOutputDiff(&buf, "a\nb\nc", "a\nx\nc\nd")
	out := buf.String()
	for _, want := range []string{"--- expected", "+++ actual", " a", "-b", "+x", " c", "+d"} {
		if !strings.Contains(out, want) {
			t.Fatalf("diff output missing %q:\n%s", want, out)
		}
	}
}

func requireGPP(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("g++"); err != nil {
		t.Skip("g++ not available in PATH")
	}
}

func TestRunTestsIntegration(t *testing.T) {
	requireGPP(t)

	setupWS := func(t *testing.T, code string, files map[string]string) (string, string) {
		t.Helper()
		ws := t.TempDir()
		pDir := filepath.Join(ws, "2276", "A")
		if err := os.MkdirAll(pDir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(pDir, "solution.cpp"), []byte(code), 0644); err != nil {
			t.Fatal(err)
		}
		for k, v := range files {
			if err := os.WriteFile(filepath.Join(pDir, k), []byte(v), 0644); err != nil {
				t.Fatal(err)
			}
		}
		return ws, pDir
	}

	t.Run("passes with LOCAL dbg stderr, input-only scratch case, and leaves no binary", func(t *testing.T) {
		code := `#include <bits/stdc++.h>
using namespace std;
#ifdef LOCAL
#define dbg(x) cerr << "dbg:" << #x << "=" << x << "\n"
#else
#define dbg(x)
#endif
int main() {
    int n;
    if (!(cin >> n)) return 0;
    dbg(n);
    cout << n * 2 << "\n";
}
`
		ws, pDir := setupWS(t, code, map[string]string{
			"in1.txt":   "5\n",
			"out1.txt":  "10  \n",
			"in2.txt":   "7\n",
			"custom.in": "9\n",
		})
		cachePath := filepath.Join(t.TempDir(), "test-cache.json")
		var out, errOut bytes.Buffer
		summary, err := RunTests(ws, "2276A", RunOptions{
			TestCachePath: cachePath,
			Stdout:        &out,
			Stderr:        &errOut,
		})
		if err != nil {
			t.Fatalf("RunTests unexpected error: %v\nstdout:\n%s\nstderr:\n%s", err, out.String(), errOut.String())
		}
		if summary.GradedTotal != 1 || summary.GradedPassed != 1 || summary.CustomTotal != 2 || !summary.AllPassed {
			t.Fatalf("unexpected summary: %+v", summary)
		}
		if !strings.Contains(out.String(), "dbg:n=5") || !strings.Contains(out.String(), "18") {
			t.Fatalf("expected dbg stderr and custom stdout in output:\n%s", out.String())
		}
		if _, statErr := os.Stat(filepath.Join(pDir, "solution")); !os.IsNotExist(statErr) {
			t.Fatalf("compiled binary leaked into problemDir")
		}
		if cached, ok := LookupTestResult(cachePath, pDir); !ok || !cached.AllPassed {
			t.Fatalf("expected cached passing result, got (%+v, %v)", cached, ok)
		}
	})

	t.Run("wrong answer prints captured stderr", func(t *testing.T) {
		code := `#include <iostream>
int main() {
    std::cerr << "debug value=42\n";
    std::cout << "wrong\n";
}
`
		ws, _ := setupWS(t, code, map[string]string{
			"in1.txt":  "1\n",
			"out1.txt": "right\n",
		})
		var out, errOut bytes.Buffer
		_, err := RunTests(ws, "2276A", RunOptions{
			TestCachePath: filepath.Join(t.TempDir(), "c.json"),
			Stdout:        &out,
			Stderr:        &errOut,
		})
		if err == nil {
			t.Fatal("expected failure on wrong answer")
		}
		if !strings.Contains(out.String(), "debug value=42") || !strings.Contains(out.String(), "-right") || !strings.Contains(out.String(), "+wrong") {
			t.Fatalf("expected stderr and diff in output:\n%s", out.String())
		}
	})

	t.Run("infinite loop reports time limit exceeded", func(t *testing.T) {
		code := `int main() { volatile int x = 0; while (true) { x++; } }`
		ws, _ := setupWS(t, code, map[string]string{
			"in1.txt":  "1\n",
			"out1.txt": "1\n",
		})
		var out, errOut bytes.Buffer
		_, err := RunTests(ws, "2276A", RunOptions{
			Timeout:       200 * time.Millisecond,
			TestCachePath: filepath.Join(t.TempDir(), "c.json"),
			Stdout:        &out,
			Stderr:        &errOut,
		})
		if err == nil {
			t.Fatal("expected TLE error")
		}
		if !strings.Contains(out.String(), "time limit exceeded") {
			t.Fatalf("expected time limit exceeded message, got:\n%s", out.String())
		}
	})
}
