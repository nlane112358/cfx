package recommend

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cfx/internal/codeforces"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func httpResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Body:       io.NopCloser(strings.NewReader(body)),
		Header:     make(http.Header),
	}
}

func TestParseRatingRange(t *testing.T) {
	tests := []struct {
		spec    string
		wantMin int
		wantMax int
		wantErr bool
	}{
		{spec: "1400", wantMin: 1400, wantMax: 1400},
		{spec: "1200-1500", wantMin: 1200, wantMax: 1500},
		{spec: " 800 - 1000 ", wantMin: 800, wantMax: 1000},
		{spec: "1500-1200", wantErr: true},
		{spec: "abc", wantErr: true},
		{spec: "", wantErr: true},
	}
	for _, tc := range tests {
		lo, hi, err := ParseRatingRange(tc.spec)
		if tc.wantErr {
			if err == nil {
				t.Errorf("ParseRatingRange(%q) expected error, got (%d, %d)", tc.spec, lo, hi)
			}
			continue
		}
		if err != nil || lo != tc.wantMin || hi != tc.wantMax {
			t.Errorf("ParseRatingRange(%q) = (%d, %d, %v), want (%d, %d, nil)", tc.spec, lo, hi, err, tc.wantMin, tc.wantMax)
		}
	}
}

func TestRecommendProblemsIntegration(t *testing.T) {
	ws := t.TempDir()
	// 2276A exists locally in workspace
	if err := os.MkdirAll(filepath.Join(ws, "2276", "A"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "2276", "A", "solution.cpp"), []byte(""), 0644); err != nil {
		t.Fatal(err)
	}

	hc := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			switch r.URL.Path {
			case "/api/user.info":
				return httpResponse(http.StatusOK, `{"status":"OK","result":[{"handle":"alice","rating":1000}]}`), nil
			case "/api/user.status":
				return httpResponse(http.StatusOK, `{"status":"OK","result":[{"problem":{"contestId":100,"index":"A"},"verdict":"OK"}]}`), nil
			case "/api/problemset.problems":
				return httpResponse(http.StatusOK, `{
				"status":"OK",
				"result":{
					"problems":[
						{"contestId":100,"index":"A","name":"Already Solved On CF","rating":1000,"tags":["dp"]},
						{"contestId":2276,"index":"A","name":"Local Problem","rating":1000,"tags":["dp"]},
						{"contestId":200,"index":"A","name":"Less Popular DP","rating":1100,"tags":["dp"]},
						{"contestId":300,"index":"A","name":"Most Popular DP","rating":1100,"tags":["dp","greedy"]},
						{"contestId":400,"index":"A","name":"Other Tag","rating":1100,"tags":["graphs"]}
					],
					"problemStatistics":[
						{"contestId":200,"index":"A","solvedCount":500},
						{"contestId":300,"index":"A","solvedCount":25000},
						{"contestId":400,"index":"A","solvedCount":30000}
					]
				}
			}`), nil
			default:
				return httpResponse(http.StatusNotFound, ""), nil
			}
		}),
	}

	client := &codeforces.Client{
		HTTPClient: hc,
		BaseURL:    "https://example.test",
		CacheDir:   t.TempDir(),
	}

	var out, errOut bytes.Buffer
	err := RecommendProblems(Options{
		Handle:       "alice",
		Tag:          "dp",
		Sort:         "solved",
		WorkspaceDir: ws,
		Client:       client,
		Stdout:       &out,
		Stderr:       &errOut,
	})
	if err != nil {
		t.Fatalf("RecommendProblems error: %v", err)
	}
	txt := out.String()
	if strings.Contains(txt, "Already Solved On CF") {
		t.Fatalf("should filter CF solved problem:\n%s", txt)
	}
	if strings.Contains(txt, "Local Problem") {
		t.Fatalf("should filter local workspace problem by default:\n%s", txt)
	}
	if strings.Contains(txt, "Other Tag") {
		t.Fatalf("should filter by --tag dp:\n%s", txt)
	}
	idxMost := strings.Index(txt, "Most Popular DP")
	idxLess := strings.Index(txt, "Less Popular DP")
	if idxMost < 0 || idxLess < 0 || idxMost > idxLess {
		t.Fatalf("expected Most Popular DP before Less Popular DP:\n%s", txt)
	}
	if !strings.Contains(txt, "skipped 1 problem(s) already in workspace") {
		t.Fatalf("expected skipped local notice:\n%s", txt)
	}

	// Verify --include-local shows Local Problem with [in workspace] marker.
	out.Reset()
	err = RecommendProblems(Options{
		Handle:       "alice",
		Tag:          "dp",
		Sort:         "solved",
		IncludeLocal: true,
		WorkspaceDir: ws,
		Client:       client,
		Stdout:       &out,
		Stderr:       &errOut,
	})
	if err != nil {
		t.Fatalf("RecommendProblems include-local error: %v", err)
	}
	if !strings.Contains(out.String(), "Local Problem") || !strings.Contains(out.String(), "[in workspace]") {
		t.Fatalf("expected Local Problem marked [in workspace]:\n%s", out.String())
	}
}
