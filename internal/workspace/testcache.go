package workspace

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// CachedTestResult stores the outcome of the most recent test run for a problem fingerprint.
type CachedTestResult struct {
	Fingerprint string    `json:"fingerprint"`
	GradedTotal int       `json:"gradedTotal"`
	PassedCount int       `json:"passedCount"`
	CustomTotal int       `json:"customTotal"`
	AllPassed   bool      `json:"allPassed"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

func defaultTestCachePath() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "cfx", "test-cache.json"), nil
}

// ComputeProblemFingerprint hashes solution.cpp and all sample/custom test files in problemDir.
func ComputeProblemFingerprint(problemDir string) (string, error) {
	h := sha256.New()
	solPath := filepath.Join(problemDir, "solution.cpp")
	if err := hashFileInto(h, "solution.cpp", solPath); err != nil {
		return "", err
	}

	cases, _, err := discoverTestCases(problemDir)
	if err != nil {
		return "", err
	}
	sort.Slice(cases, func(i, j int) bool {
		return cases[i].InputPath < cases[j].InputPath
	})
	for _, tc := range cases {
		if err := hashFileInto(h, filepath.Base(tc.InputPath), tc.InputPath); err != nil {
			return "", err
		}
		if tc.HasExpected {
			if err := hashFileInto(h, filepath.Base(tc.OutputPath), tc.OutputPath); err != nil {
				return "", err
			}
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func hashFileInto(h io.Writer, name, path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	_, _ = h.Write([]byte(name))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write(data)
	_, _ = h.Write([]byte{0})
	return nil
}

func loadTestCache(cachePath string) map[string]CachedTestResult {
	if cachePath == "" {
		var err error
		cachePath, err = defaultTestCachePath()
		if err != nil {
			return map[string]CachedTestResult{}
		}
	}
	raw, err := os.ReadFile(cachePath)
	if err != nil {
		return map[string]CachedTestResult{}
	}
	var m map[string]CachedTestResult
	if err := json.Unmarshal(raw, &m); err != nil || m == nil {
		return map[string]CachedTestResult{}
	}
	return m
}

func saveTestCache(cachePath string, m map[string]CachedTestResult) error {
	if cachePath == "" {
		var err error
		cachePath, err = defaultTestCachePath()
		if err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(cachePath), 0755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(cachePath, raw, 0644)
}

func cacheKeyForDir(problemDir string) string {
	abs, err := filepath.Abs(problemDir)
	if err == nil {
		if real, err := filepath.EvalSymlinks(abs); err == nil {
			return filepath.Clean(real)
		}
		return filepath.Clean(abs)
	}
	return filepath.Clean(problemDir)
}

// RecordTestResult persists the latest test summary for problemDir.
func RecordTestResult(cachePath, problemDir string, summary RunSummary) {
	if summary.GradedTotal == 0 {
		return
	}
	fp, err := ComputeProblemFingerprint(problemDir)
	if err != nil {
		return
	}
	m := loadTestCache(cachePath)
	m[cacheKeyForDir(problemDir)] = CachedTestResult{
		Fingerprint: fp,
		GradedTotal: summary.GradedTotal,
		PassedCount: summary.GradedPassed,
		CustomTotal: summary.CustomTotal,
		AllPassed:   summary.AllPassed,
		UpdatedAt:   time.Now(),
	}
	_ = saveTestCache(cachePath, m)
}

// LookupTestResult returns a cached test result only if the current problem files match its fingerprint.
func LookupTestResult(cachePath, problemDir string) (CachedTestResult, bool) {
	m := loadTestCache(cachePath)
	entry, ok := m[cacheKeyForDir(problemDir)]
	if !ok || entry.Fingerprint == "" {
		return CachedTestResult{}, false
	}
	fp, err := ComputeProblemFingerprint(problemDir)
	if err != nil || fp != entry.Fingerprint {
		return CachedTestResult{}, false
	}
	return entry, true
}
