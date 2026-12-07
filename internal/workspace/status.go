package workspace

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"cfx/internal/codeforces"
	"cfx/internal/problem"
)

// StatusOptions configures workspace status inspection.
type StatusOptions struct {
	TargetID      string
	Handle        string
	RunTests      bool
	Client        *codeforces.Client
	TestCachePath string
	Compiler      string
	Stdout        io.Writer
	Stderr        io.Writer
}

// ProblemStatus captures the local and Codeforces state of a problem directory.
type ProblemStatus struct {
	ID      string
	Name    string
	Samples string
	Tests   string
	Git     string
	CF      string
}

// ShowStatus reports the status of local problems in workspaceDir.
func ShowStatus(workspaceDir string, opts StatusOptions) ([]ProblemStatus, error) {
	if opts.Stdout == nil {
		opts.Stdout = os.Stdout
	}
	if opts.Stderr == nil {
		opts.Stderr = os.Stderr
	}
	if opts.Client == nil {
		opts.Client = codeforces.NewClient()
	}

	locals, err := problem.DiscoverLocalProblems(workspaceDir)
	if err != nil {
		return nil, fmt.Errorf("scan workspace: %w", err)
	}
	if opts.TargetID != "" {
		cID, idx, err := problem.ParseID(opts.TargetID)
		if err != nil {
			return nil, err
		}
		target := cID + idx
		var filtered []problem.LocalProblem
		for _, lp := range locals {
			if lp.ID == target {
				filtered = append(filtered, lp)
			}
		}
		if len(filtered) == 0 {
			return nil, fmt.Errorf("problem %s not found in %s", target, workspaceDir)
		}
		locals = filtered
	}
	if len(locals) == 0 {
		fmt.Fprintf(opts.Stdout, "no problems found in %s\n", workspaceDir)
		return nil, nil
	}

	var problemMeta []codeforces.Problem
	if cached, ok := opts.Client.LoadCachedProblemSet(); ok {
		problemMeta = cached.Problems
	}

	gitStates, gitErr := gitProblemStates(workspaceDir)
	hasGit := gitErr == nil

	var cfStates map[string]string
	if opts.Handle != "" {
		var err error
		cfStates, err = opts.Client.FetchUserSubmissions(opts.Handle)
		if err != nil {
			fmt.Fprintf(opts.Stderr, "warning: could not fetch Codeforces submissions for %s: %v\n", opts.Handle, err)
		}
	}

	rows := make([]ProblemStatus, 0, len(locals))
	for _, lp := range locals {
		row := ProblemStatus{
			ID:      lp.ID,
			Name:    resolveLocalProblemName(lp, problemMeta),
			Samples: formatSampleStatus(lp),
			Tests:   resolveTestStatus(workspaceDir, lp, opts),
			Git:     resolveGitStatus(lp, gitStates, hasGit),
			CF:      resolveCFStatus(lp, cfStates, opts.Handle),
		}
		rows = append(rows, row)
	}

	printStatusTable(opts.Stdout, rows, opts.Handle != "")
	return rows, nil
}

func resolveLocalProblemName(lp problem.LocalProblem, problemMeta []codeforces.Problem) string {
	if p, ok := codeforces.FindProblem(problemMeta, lp.ContestID, lp.Index); ok {
		return p.Name
	}
	if name := ParseSolutionProblemName(filepath.Join(lp.Dir, "solution.cpp")); name != "" {
		return name
	}
	return "-"
}

func formatSampleStatus(lp problem.LocalProblem) string {
	if lp.SampleCount == 0 && lp.CustomInputCount == 0 {
		return "none"
	}
	if lp.CustomInputCount > 0 && lp.SampleCount > 0 {
		return fmt.Sprintf("%d+%d custom", lp.SampleCount, lp.CustomInputCount)
	}
	if lp.CustomInputCount > 0 {
		return fmt.Sprintf("%d custom", lp.CustomInputCount)
	}
	return fmt.Sprintf("%d", lp.SampleCount)
}

func resolveTestStatus(workspaceDir string, lp problem.LocalProblem, opts StatusOptions) string {
	if !lp.HasSolution {
		return "no solution.cpp"
	}
	if lp.SampleCount == 0 {
		if lp.CustomInputCount > 0 {
			return "custom only"
		}
		return "no samples"
	}

	if opts.RunTests {
		summary, err := RunTests(workspaceDir, lp.ID, RunOptions{
			TestCachePath: opts.TestCachePath,
			Compiler:      opts.Compiler,
			Stdout:        io.Discard,
			Stderr:        io.Discard,
		})
		if summary.GradedTotal > 0 {
			if err == nil && summary.AllPassed {
				return fmt.Sprintf("passing (%d/%d)", summary.GradedPassed, summary.GradedTotal)
			}
			return fmt.Sprintf("failing (%d/%d)", summary.GradedPassed, summary.GradedTotal)
		}
		if err != nil {
			return "error"
		}
	}

	if cached, ok := LookupTestResult(opts.TestCachePath, lp.Dir); ok {
		if cached.AllPassed {
			return fmt.Sprintf("passing (%d/%d)", cached.PassedCount, cached.GradedTotal)
		}
		return fmt.Sprintf("failing (%d/%d)", cached.PassedCount, cached.GradedTotal)
	}
	return "untested"
}

func resolveGitStatus(lp problem.LocalProblem, gitStates map[string]string, hasGit bool) string {
	if !hasGit {
		return "-"
	}
	key := problem.KeyStrings(lp.ContestID, lp.Index)
	if st, ok := gitStates[key]; ok {
		return st
	}
	return "committed"
}

func resolveCFStatus(lp problem.LocalProblem, cfStates map[string]string, handle string) string {
	if handle == "" || cfStates == nil {
		return "-"
	}
	key := problem.KeyStrings(lp.ContestID, lp.Index)
	if st, ok := cfStates[key]; ok {
		return st
	}
	return "unsolved"
}

func printStatusTable(w io.Writer, rows []ProblemStatus, showCF bool) {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	if showCF {
		fmt.Fprintln(tw, "ID\tNAME\tSAMPLES\tTESTS\tGIT\tCF")
	} else {
		fmt.Fprintln(tw, "ID\tNAME\tSAMPLES\tTESTS\tGIT")
	}
	for _, r := range rows {
		name := truncateText(r.Name, 32)
		if showCF {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", r.ID, name, r.Samples, r.Tests, r.Git, r.CF)
		} else {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", r.ID, name, r.Samples, r.Tests, r.Git)
		}
	}
	_ = tw.Flush()
}

func truncateText(s string, maxLen int) string {
	s = strings.TrimSpace(s)
	if maxLen <= 3 || len(s) <= maxLen {
		return s
	}
	return s[:maxLen-3] + "..."
}
