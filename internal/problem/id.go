package problem

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var (
	idFormat        = regexp.MustCompile(`^(\d+)([A-Z]\d*)$`)
	contestIDFormat = regexp.MustCompile(`^\d+$`)
)

// LocalProblem describes a problem directory inside the local workspace.
type LocalProblem struct {
	ContestID        string
	ContestNum       int
	Index            string
	ID               string
	Dir              string
	HasSolution      bool
	SampleCount      int
	CustomInputCount int
}

// ParseID parses a Codeforces problem identifier such as "71A" or "2276b1".
func ParseID(raw string) (string, string, error) {
	cleaned := strings.ToUpper(strings.TrimSpace(raw))
	matches := idFormat.FindStringSubmatch(cleaned)
	if len(matches) != 3 {
		return "", "", fmt.Errorf("invalid problem ID format '%s'. use format like '71A' or '4A'", raw)
	}
	return matches[1], matches[2], nil
}

// ParseContestID validates a numeric Codeforces contest identifier such as "2276".
func ParseContestID(raw string) (string, error) {
	cleaned := strings.TrimSpace(raw)
	if !contestIDFormat.MatchString(cleaned) {
		return "", fmt.Errorf("invalid contest ID %q: expected digits like '2276'", raw)
	}
	num, err := strconv.Atoi(cleaned)
	if err != nil || num <= 0 {
		return "", fmt.Errorf("invalid contest ID %q: expected a positive number", raw)
	}
	return cleaned, nil
}

// Key returns the canonical lookup key for a contest ID and problem index.
func Key(contestID int, index string) string {
	return fmt.Sprintf("%d-%s", contestID, strings.ToUpper(strings.TrimSpace(index)))
}

// KeyStrings returns the canonical lookup key from string contest ID and index.
func KeyStrings(contestID, index string) string {
	num, err := strconv.Atoi(strings.TrimSpace(contestID))
	if err != nil {
		return fmt.Sprintf("%s-%s", strings.TrimSpace(contestID), strings.ToUpper(strings.TrimSpace(index)))
	}
	return Key(num, index)
}

// ParseProblemURL extracts contest ID and index from a Codeforces problem URL.
func ParseProblemURL(rawURL string) (string, string, bool) {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || parsed.Path == "" {
		return "", "", false
	}
	parts := strings.Split(strings.Trim(parsed.Path, "/"), "/")
	for i := 0; i < len(parts); i++ {
		switch parts[i] {
		case "contest", "gym":
			if i+3 < len(parts) && parts[i+2] == "problem" {
				cID, idx, err := ParseID(parts[i+1] + parts[i+3])
				return cID, idx, err == nil
			}
		case "problemset":
			if i+3 < len(parts) && parts[i+1] == "problem" {
				cID, idx, err := ParseID(parts[i+2] + parts[i+3])
				return cID, idx, err == nil
			}
		}
	}
	return "", "", false
}

// InferIDFromDir infers a Codeforces problem ID when dir is inside <workspaceDir>/<contest>/<index>.
func InferIDFromDir(workspaceDir, dir string) (string, bool) {
	if workspaceDir == "" || dir == "" {
		return "", false
	}
	realWS := resolveCanonicalPath(workspaceDir)
	realDir := resolveCanonicalPath(dir)

	rel, err := filepath.Rel(realWS, realDir)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", false
	}
	parts := strings.Split(rel, string(filepath.Separator))
	if len(parts) < 2 {
		return "", false
	}
	contestID, index, err := ParseID(parts[0] + parts[1])
	if err != nil {
		return "", false
	}
	return contestID + index, true
}

// DiscoverLocalProblems scans workspaceDir/<contest>/<index> and returns sorted problems.
func DiscoverLocalProblems(workspaceDir string) ([]LocalProblem, error) {
	contestEntries, err := os.ReadDir(workspaceDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	var problems []LocalProblem
	for _, contestEntry := range contestEntries {
		if !contestEntry.IsDir() || !contestIDFormat.MatchString(contestEntry.Name()) {
			continue
		}
		contestNum, err := strconv.Atoi(contestEntry.Name())
		if err != nil {
			continue
		}
		contestPath := filepath.Join(workspaceDir, contestEntry.Name())
		indexEntries, err := os.ReadDir(contestPath)
		if err != nil {
			continue
		}
		for _, indexEntry := range indexEntries {
			if !indexEntry.IsDir() {
				continue
			}
			cID, idx, err := ParseID(contestEntry.Name() + indexEntry.Name())
			if err != nil {
				continue
			}
			problemDir := filepath.Join(contestPath, indexEntry.Name())
			lp := inspectLocalProblem(cID, contestNum, idx, problemDir)
			problems = append(problems, lp)
		}
	}

	sort.Slice(problems, func(i, j int) bool {
		if problems[i].ContestNum != problems[j].ContestNum {
			return problems[i].ContestNum < problems[j].ContestNum
		}
		return problems[i].Index < problems[j].Index
	})
	return problems, nil
}

func inspectLocalProblem(contestID string, contestNum int, index, problemDir string) LocalProblem {
	lp := LocalProblem{
		ContestID:  contestID,
		ContestNum: contestNum,
		Index:      index,
		ID:         contestID + index,
		Dir:        problemDir,
	}

	entries, err := os.ReadDir(problemDir)
	if err != nil {
		return lp
	}
	entrySet := make(map[string]bool, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			entrySet[e.Name()] = true
		}
	}
	lp.HasSolution = entrySet["solution.cpp"]

	for name := range entrySet {
		if strings.HasPrefix(name, "in") && strings.HasSuffix(name, ".txt") {
			numStr := strings.TrimSuffix(strings.TrimPrefix(name, "in"), ".txt")
			if _, err := strconv.Atoi(numStr); err == nil {
				if entrySet["out"+numStr+".txt"] {
					lp.SampleCount++
				} else {
					lp.CustomInputCount++
				}
			}
		} else if strings.HasSuffix(name, ".in") {
			stem := strings.TrimSuffix(name, ".in")
			if entrySet[stem+".out"] {
				lp.SampleCount++
			} else {
				lp.CustomInputCount++
			}
		}
	}
	return lp
}

func resolveCanonicalPath(p string) string {
	abs, err := filepath.Abs(p)
	if err == nil {
		p = abs
	}
	if real, err := filepath.EvalSymlinks(p); err == nil {
		return filepath.Clean(real)
	}
	return filepath.Clean(p)
}

