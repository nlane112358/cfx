package codeforces

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLoadOrFetchProblemSet(t *testing.T) {
	validJSON := `{"status":"OK","result":{"problems":[{"contestId":2276,"index":"A","name":"Perfect Sandwiches","rating":1000,"tags":["math"]}],"problemStatistics":[{"contestId":2276,"index":"A","solvedCount":5000}]}}`

	t.Run("fresh cache skips network", func(t *testing.T) {
		cacheDir := t.TempDir()
		if err := os.WriteFile(filepath.Join(cacheDir, "problems.json"), []byte(validJSON), 0644); err != nil {
			t.Fatal(err)
		}
		hits := 0
		hc := &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				hits++
				return httpResponse(http.StatusOK, validJSON), nil
			}),
		}

		c := &Client{
			HTTPClient: hc,
			BaseURL:    "https://example.test",
			CacheDir:   cacheDir,
			CacheTTL:   24 * time.Hour,
		}
		res, err := c.LoadOrFetchProblemSet(nil, nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if hits != 0 {
			t.Fatalf("expected 0 HTTP hits for fresh cache, got %d", hits)
		}
		if len(res.Problems) != 1 || res.Problems[0].Name != "Perfect Sandwiches" {
			t.Fatalf("unexpected problems: %+v", res.Problems)
		}
	})

	t.Run("503 response preserves stale cache and falls back cleanly", func(t *testing.T) {
		cacheDir := t.TempDir()
		cachePath := filepath.Join(cacheDir, "problems.json")
		if err := os.WriteFile(cachePath, []byte(validJSON), 0644); err != nil {
			t.Fatal(err)
		}
		old := time.Now().Add(-48 * time.Hour)
		if err := os.Chtimes(cachePath, old, old); err != nil {
			t.Fatal(err)
		}

		hc := &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return httpResponse(http.StatusServiceUnavailable, "unavailable"), nil
			}),
		}

		var warnOut bytes.Buffer
		c := &Client{
			HTTPClient: hc,
			BaseURL:    "https://example.test",
			CacheDir:   cacheDir,
			CacheTTL:   24 * time.Hour,
		}
		res, err := c.LoadOrFetchProblemSet(nil, &warnOut)
		if err != nil {
			t.Fatalf("expected fallback to stale cache, got error: %v", err)
		}
		if len(res.Problems) != 1 {
			t.Fatalf("expected stale problem, got %+v", res.Problems)
		}
		if !strings.Contains(warnOut.String(), "using cached problems") {
			t.Fatalf("expected stale cache warning, got %q", warnOut.String())
		}
		disk, _ := os.ReadFile(cachePath)
		if string(disk) != validJSON {
			t.Fatalf("stale cache was modified on failed fetch")
		}
	})

	t.Run("API status FAILED does not overwrite cache", func(t *testing.T) {
		cacheDir := t.TempDir()
		cachePath := filepath.Join(cacheDir, "problems.json")
		if err := os.WriteFile(cachePath, []byte(validJSON), 0644); err != nil {
			t.Fatal(err)
		}
		old := time.Now().Add(-48 * time.Hour)
		_ = os.Chtimes(cachePath, old, old)

		hc := &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return httpResponse(http.StatusOK, `{"status":"FAILED","comment":"limit exceeded"}`), nil
			}),
		}

		c := &Client{
			HTTPClient: hc,
			BaseURL:    "https://example.test",
			CacheDir:   cacheDir,
			CacheTTL:   24 * time.Hour,
		}
		res, err := c.LoadOrFetchProblemSet(nil, nil)
		if err != nil || len(res.Problems) != 1 {
			t.Fatalf("expected fallback to stale cache, got (%+v, %v)", res, err)
		}
	})

	t.Run("no cache and server failure returns error", func(t *testing.T) {
		hc := &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return httpResponse(http.StatusBadGateway, ""), nil
			}),
		}

		c := &Client{
			HTTPClient: hc,
			BaseURL:    "https://example.test",
			CacheDir:   t.TempDir(),
		}
		if _, err := c.LoadOrFetchProblemSet(nil, nil); err == nil {
			t.Fatal("expected error when no cache and API returns 502")
		}
	})
}

func TestClientEndpoints(t *testing.T) {
	hc := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			switch r.URL.Path {
			case "/api/contest.standings":
				if r.URL.Query().Get("from") != "" || r.URL.Query().Get("count") != "" {
					return httpResponse(http.StatusBadRequest, `{"status":"FAILED","comment":"extra parameters forbidden"}`), nil
				}
				if r.URL.Query().Get("contestId") == "999999" {
					return httpResponse(http.StatusBadRequest, `{"status":"FAILED","comment":"contestId: Contest with id 999999 not found"}`), nil
				}
				return httpResponse(http.StatusOK, `{"status":"OK","result":{"contest":{"id":2276,"name":"Round X"},"problems":[{"contestId":2276,"index":"A","name":"P1"},{"contestId":2276,"index":"B","name":"P2"}]}}`), nil
			case "/api/user.info":
				return httpResponse(http.StatusOK, `{"status":"OK","result":[{"handle":"alice","rating":1450}]}`), nil
			case "/api/user.status":
				return httpResponse(http.StatusOK, `{"status":"OK","result":[{"problem":{"contestId":2276,"index":"A"},"verdict":"OK"},{"problem":{"contestId":2276,"index":"B"},"verdict":"WRONG_ANSWER"}]}`), nil
			default:
				return httpResponse(http.StatusNotFound, ""), nil
			}
		}),
	}

	c := &Client{HTTPClient: hc, BaseURL: "https://example.test", CacheDir: t.TempDir()}

	contest, probs, err := c.FetchContestProblems("2276")
	if err != nil || contest.Name != "Round X" || len(probs) != 2 {
		t.Fatalf("FetchContestProblems = (%+v, %+v, %v)", contest, probs, err)
	}

	_, _, err = c.FetchContestProblems("999999")
	if err == nil || !strings.Contains(err.Error(), "Contest with id 999999 not found") {
		t.Fatalf("expected API comment in 400 error, got: %v", err)
	}

	rating, err := c.FetchUserRating("alice")
	if err != nil || rating != 1450 {
		t.Fatalf("FetchUserRating = (%d, %v)", rating, err)
	}

	subs, err := c.FetchUserSubmissions("alice")
	if err != nil || subs["2276-A"] != "solved" || subs["2276-B"] != "attempted" {
		t.Fatalf("FetchUserSubmissions = (%+v, %v)", subs, err)
	}
}
