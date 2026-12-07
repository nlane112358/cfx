package codeforces

import (
	"strconv"
	"strings"

	"cfx/internal/problem"
)

type Problem struct {
	ContestID int      `json:"contestId"`
	Index     string   `json:"index"`
	Name      string   `json:"name"`
	Type      string   `json:"type"`
	Points    float64  `json:"points"`
	Rating    int      `json:"rating"`
	Tags      []string `json:"tags"`
}

type ProblemStatistics struct {
	ContestID   int    `json:"contestId"`
	Index       string `json:"index"`
	SolvedCount int    `json:"solvedCount"`
}

type ProblemSetResult struct {
	Problems          []Problem           `json:"problems"`
	ProblemStatistics []ProblemStatistics `json:"problemStatistics"`
}

type ProblemSetResponse struct {
	Status  string           `json:"status"`
	Comment string           `json:"comment,omitempty"`
	Result  ProblemSetResult `json:"result"`
}

type Contest struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Type  string `json:"type"`
	Phase string `json:"phase"`
}

type ContestStandingsResponse struct {
	Status  string `json:"status"`
	Comment string `json:"comment,omitempty"`
	Result  struct {
		Contest  Contest   `json:"contest"`
		Problems []Problem `json:"problems"`
	} `json:"result"`
}

type UserInfoResponse struct {
	Status  string `json:"status"`
	Comment string `json:"comment,omitempty"`
	Result  []struct {
		Handle string `json:"handle"`
		Rating int    `json:"rating"`
	} `json:"result"`
}

type SubmissionResponse struct {
	Status  string `json:"status"`
	Comment string `json:"comment,omitempty"`
	Result  []struct {
		Problem struct {
			ContestID int    `json:"contestId"`
			Index     string `json:"index"`
		} `json:"problem"`
		Verdict string `json:"verdict"`
	} `json:"result"`
}

type SampleCase struct {
	Input  string
	Output string
}

// FindProblem finds a problem by contest ID and index in a slice of problems.
func FindProblem(problems []Problem, contestID, index string) (Problem, bool) {
	contestNumber, err := strconv.Atoi(strings.TrimSpace(contestID))
	if err != nil {
		return Problem{}, false
	}
	for _, p := range problems {
		if p.ContestID == contestNumber && strings.EqualFold(p.Index, index) {
			return p, true
		}
	}
	return Problem{}, false
}

// StatsMap builds a lookup table from canonical problem key to solved count.
func StatsMap(stats []ProblemStatistics) map[string]int {
	m := make(map[string]int, len(stats))
	for _, s := range stats {
		m[problem.Key(s.ContestID, s.Index)] = s.SolvedCount
	}
	return m
}

