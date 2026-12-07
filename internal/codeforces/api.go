package codeforces

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"cfx/internal/problem"
)

const (
	defaultBaseURL  = "https://codeforces.com"
	defaultCacheTTL = 24 * time.Hour
	defaultTimeout  = 30 * time.Second
)

// Client accesses the Codeforces HTTP API and local problem cache.
type Client struct {
	HTTPClient *http.Client
	BaseURL    string
	CacheDir   string
	CacheTTL   time.Duration
	Now        func() time.Time
}

// NewClient constructs a Client with default endpoints, timeout, and user cache dir.
func NewClient() *Client {
	return &Client{
		HTTPClient: &http.Client{Timeout: defaultTimeout},
		BaseURL:    defaultBaseURL,
		CacheTTL:   defaultCacheTTL,
		Now:        time.Now,
	}
}

func (c *Client) cacheFilePath() (string, error) {
	dir := c.CacheDir
	if dir == "" {
		base, err := os.UserCacheDir()
		if err != nil {
			return "", fmt.Errorf("locate user cache directory: %w", err)
		}
		dir = filepath.Join(base, "cfx")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", fmt.Errorf("create cache directory: %w", err)
	}
	return filepath.Join(dir, "problems.json"), nil
}

func (c *Client) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *Client) httpClient() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return &http.Client{Timeout: defaultTimeout}
}

func (c *Client) baseURL() string {
	if c.BaseURL != "" {
		return c.BaseURL
	}
	return defaultBaseURL
}

func (c *Client) cacheTTL() time.Duration {
	if c.CacheTTL > 0 {
		return c.CacheTTL
	}
	return defaultCacheTTL
}

// LoadCachedProblemSet reads the cached problems.json without contacting Codeforces.
func (c *Client) LoadCachedProblemSet() (ProblemSetResult, bool) {
	cacheFile, err := c.cacheFilePath()
	if err != nil {
		return ProblemSetResult{}, false
	}
	fileBytes, err := os.ReadFile(cacheFile)
	if err != nil {
		return ProblemSetResult{}, false
	}
	var data ProblemSetResponse
	if err := json.Unmarshal(fileBytes, &data); err != nil {
		return ProblemSetResult{}, false
	}
	if data.Status != "OK" || len(data.Result.Problems) == 0 {
		return ProblemSetResult{}, false
	}
	return data.Result, true
}

// LoadOrFetchProblemSet returns cached Codeforces problems or refreshes them when stale.
// If Codeforces is unreachable or returns an error, any valid stale cache is returned with a warning.
func (c *Client) LoadOrFetchProblemSet(statusOut, warnOut io.Writer) (ProblemSetResult, error) {
	cacheFile, err := c.cacheFilePath()
	if err != nil {
		return ProblemSetResult{}, err
	}

	var staleData ProblemSetResponse
	hasStale := false
	if info, err := os.Stat(cacheFile); err == nil {
		if fileBytes, readErr := os.ReadFile(cacheFile); readErr == nil {
			if unmarshalErr := json.Unmarshal(fileBytes, &staleData); unmarshalErr == nil &&
				staleData.Status == "OK" && len(staleData.Result.Problems) > 0 {
				hasStale = true
				if c.now().Sub(info.ModTime()) < c.cacheTTL() {
					return staleData.Result, nil
				}
			}
		}
	}

	if statusOut != nil {
		fmt.Fprintln(statusOut, "Fetching problems from Codeforces API...")
	}

	var data ProblemSetResponse
	fetchErr := c.getJSON(c.baseURL()+"/api/problemset.problems", &data)
	if fetchErr == nil && data.Status != "OK" {
		fetchErr = fmt.Errorf("Codeforces API status %q: %s", data.Status, data.Comment)
	}
	if fetchErr == nil && len(data.Result.Problems) == 0 {
		fetchErr = fmt.Errorf("Codeforces API returned empty problem list")
	}
	if fetchErr != nil {
		if hasStale {
			if warnOut != nil {
				fmt.Fprintf(warnOut, "warning: failed to refresh problem cache (%v); using cached problems\n", fetchErr)
			}
			return staleData.Result, nil
		}
		return ProblemSetResult{}, fetchErr
	}

	if prettyJSON, err := json.MarshalIndent(data, "", " "); err == nil {
		_ = writeFileAtomic(cacheFile, prettyJSON, 0644)
	}

	return data.Result, nil
}

// FetchContestProblems retrieves the problem list for a specific contest from Codeforces.
func (c *Client) FetchContestProblems(contestID string) (Contest, []Problem, error) {
	// Codeforces rejects extra query params (such as from/count) on anonymous non-gym contest.standings requests.
	endpoint := fmt.Sprintf("%s/api/contest.standings?contestId=%s",
		c.baseURL(), url.QueryEscape(contestID))
	var resp ContestStandingsResponse
	if err := c.getJSON(endpoint, &resp); err != nil {
		return Contest{}, nil, err
	}
	if resp.Status != "OK" {
		return Contest{}, nil, fmt.Errorf("Codeforces API error: %s", resp.Comment)
	}
	return resp.Result.Contest, resp.Result.Problems, nil
}

// FetchUserRating fetches the current Codeforces rating for handle.
func (c *Client) FetchUserRating(handle string) (int, error) {
	endpoint := fmt.Sprintf("%s/api/user.info?handles=%s", c.baseURL(), url.QueryEscape(handle))
	var resp UserInfoResponse
	if err := c.getJSON(endpoint, &resp); err != nil {
		return 0, err
	}
	if resp.Status != "OK" || len(resp.Result) == 0 {
		if resp.Comment != "" {
			return 0, fmt.Errorf("could not fetch user info for %q: %s", handle, resp.Comment)
		}
		return 0, fmt.Errorf("could not fetch user info for %q", handle)
	}
	return resp.Result[0].Rating, nil
}

// FetchUserSubmissions returns a map from canonical problem key to "solved" or "attempted".
func (c *Client) FetchUserSubmissions(handle string) (map[string]string, error) {
	endpoint := fmt.Sprintf("%s/api/user.status?handle=%s", c.baseURL(), url.QueryEscape(handle))
	var resp SubmissionResponse
	if err := c.getJSON(endpoint, &resp); err != nil {
		return nil, err
	}
	if resp.Status != "OK" {
		return nil, fmt.Errorf("could not fetch submissions for %q: %s", handle, resp.Comment)
	}
	states := make(map[string]string)
	for _, sub := range resp.Result {
		if sub.Problem.ContestID == 0 || sub.Problem.Index == "" {
			continue
		}
		key := problem.Key(sub.Problem.ContestID, sub.Problem.Index)
		if sub.Verdict == "OK" {
			states[key] = "solved"
		} else if states[key] == "" {
			states[key] = "attempted"
		}
	}
	return states, nil
}

func (c *Client) getJSON(endpoint string, dst any) error {
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("User-Agent", "CFX/1.0")

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return fmt.Errorf("failed to connect to Codeforces: %w", err)
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("failed to read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		var apiErr struct {
			Status  string `json:"status"`
			Comment string `json:"comment"`
		}
		if json.Unmarshal(bodyBytes, &apiErr) == nil && apiErr.Comment != "" {
			return fmt.Errorf("Codeforces API HTTP %d: %s", resp.StatusCode, apiErr.Comment)
		}
		return fmt.Errorf("Codeforces API returned HTTP %d", resp.StatusCode)
	}
	if err := json.Unmarshal(bodyBytes, dst); err != nil {
		return fmt.Errorf("failed to parse JSON response: %w", err)
	}
	return nil
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

