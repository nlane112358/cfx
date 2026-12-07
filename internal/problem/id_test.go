package problem

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseID(t *testing.T) {
	tests := []struct {
		raw         string
		wantContest string
		wantIndex   string
		wantErr     bool
	}{
		{raw: "71A", wantContest: "71", wantIndex: "A"},
		{raw: "4a", wantContest: "4", wantIndex: "A"},
		{raw: " 2276b1 ", wantContest: "2276", wantIndex: "B1"},
		{raw: "158C2", wantContest: "158", wantIndex: "C2"},
		{raw: "", wantErr: true},
		{raw: "71", wantErr: true},
		{raw: "A", wantErr: true},
		{raw: "-flag", wantErr: true},
		{raw: "71A-1", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.raw, func(t *testing.T) {
			cID, idx, err := ParseID(tc.raw)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ParseID(%q) expected error, got (%q, %q)", tc.raw, cID, idx)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseID(%q) unexpected error: %v", tc.raw, err)
			}
			if cID != tc.wantContest || idx != tc.wantIndex {
				t.Fatalf("ParseID(%q) = (%q, %q), want (%q, %q)", tc.raw, cID, idx, tc.wantContest, tc.wantIndex)
			}
		})
	}
}

func TestParseContestID(t *testing.T) {
	tests := []struct {
		raw     string
		want    string
		wantErr bool
	}{
		{raw: "2276", want: "2276"},
		{raw: " 4 ", want: "4"},
		{raw: "0", wantErr: true},
		{raw: "-1", wantErr: true},
		{raw: "2276A", wantErr: true},
		{raw: "", wantErr: true},
	}

	for _, tc := range tests {
		got, err := ParseContestID(tc.raw)
		if tc.wantErr {
			if err == nil {
				t.Errorf("ParseContestID(%q) expected error, got %q", tc.raw, got)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("ParseContestID(%q) = (%q, %v), want (%q, nil)", tc.raw, got, err, tc.want)
		}
	}
}

func TestParseProblemURL(t *testing.T) {
	tests := []struct {
		url         string
		wantContest string
		wantIndex   string
		wantOK      bool
	}{
		{url: "https://codeforces.com/contest/2276/problem/A", wantContest: "2276", wantIndex: "A", wantOK: true},
		{url: "https://codeforces.com/problemset/problem/71/a", wantContest: "71", wantIndex: "A", wantOK: true},
		{url: "https://codeforces.com/gym/104000/problem/B1", wantContest: "104000", wantIndex: "B1", wantOK: true},
		{url: "https://codeforces.com/group/abc/contest/500/problem/C", wantContest: "500", wantIndex: "C", wantOK: true},
		{url: "https://codeforces.com/contest/2276", wantOK: false},
		{url: "not a url", wantOK: false},
	}

	for _, tc := range tests {
		cID, idx, ok := ParseProblemURL(tc.url)
		if ok != tc.wantOK || cID != tc.wantContest || idx != tc.wantIndex {
			t.Errorf("ParseProblemURL(%q) = (%q, %q, %v), want (%q, %q, %v)",
				tc.url, cID, idx, ok, tc.wantContest, tc.wantIndex, tc.wantOK)
		}
	}
}

func TestInferIDFromDir(t *testing.T) {
	ws := t.TempDir()
	problemDir := filepath.Join(ws, "2276", "A")
	subDir := filepath.Join(problemDir, "nested")
	if err := os.MkdirAll(subDir, 0755); err != nil {
		t.Fatal(err)
	}
	otherDir := t.TempDir()

	tests := []struct {
		name   string
		dir    string
		wantID string
		wantOK bool
	}{
		{name: "problem root", dir: problemDir, wantID: "2276A", wantOK: true},
		{name: "nested subdir", dir: subDir, wantID: "2276A", wantOK: true},
		{name: "contest root", dir: filepath.Join(ws, "2276"), wantOK: false},
		{name: "workspace root", dir: ws, wantOK: false},
		{name: "outside workspace", dir: otherDir, wantOK: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			id, ok := InferIDFromDir(ws, tc.dir)
			if ok != tc.wantOK || id != tc.wantID {
				t.Fatalf("InferIDFromDir = (%q, %v), want (%q, %v)", id, ok, tc.wantID, tc.wantOK)
			}
		})
	}
}

func TestDiscoverLocalProblems(t *testing.T) {
	ws := t.TempDir()
	mustWrite := func(rel, content string) {
		t.Helper()
		full := filepath.Join(ws, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}

	mustWrite("2276/B/solution.cpp", "")
	mustWrite("2276/A/solution.cpp", "")
	mustWrite("2276/A/in1.txt", "1\n")
	mustWrite("2276/A/out1.txt", "1\n")
	mustWrite("2276/A/custom.in", "2\n")
	mustWrite("71/A/solution.cpp", "")

	got, err := DiscoverLocalProblems(ws)
	if err != nil {
		t.Fatalf("DiscoverLocalProblems error: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("got %d problems, want 3", len(got))
	}
	if got[0].ID != "71A" || got[1].ID != "2276A" || got[2].ID != "2276B" {
		t.Fatalf("unexpected order: %+v", got)
	}
	if got[1].SampleCount != 1 || got[1].CustomInputCount != 1 || !got[1].HasSolution {
		t.Fatalf("unexpected counts for 2276A: %+v", got[1])
	}
}
