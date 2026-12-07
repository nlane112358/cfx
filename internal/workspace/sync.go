package workspace

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"cfx/internal/codeforces"
	"cfx/internal/problem"
)

// SyncOptions controls how missing sample cases are backfilled across the workspace.
type SyncOptions struct {
	All        bool
	TargetIDs  []string
	Delay      time.Duration
	ScrapeFunc func(url string) ([]codeforces.SampleCase, error)
	Stdout     io.Writer
	Stderr     io.Writer
}

// SyncSummary summarizes a sync run.
type SyncSummary struct {
	Synced  int
	Skipped int
	Empty   int
	Failed  int
}

// SyncSamples scrapes and saves sample test cases for local problems missing samples (or all/selected ones).
func SyncSamples(workspaceDir string, opts SyncOptions) (SyncSummary, error) {
	if opts.Stdout == nil {
		opts.Stdout = os.Stdout
	}
	if opts.Stderr == nil {
		opts.Stderr = os.Stderr
	}
	if opts.ScrapeFunc == nil {
		opts.ScrapeFunc = codeforces.ScrapeSampleCases
	}
	if opts.Delay == 0 {
		opts.Delay = 250 * time.Millisecond
	}

	targets, err := resolveSyncTargets(workspaceDir, opts.TargetIDs)
	if err != nil {
		return SyncSummary{}, err
	}
	if len(targets) == 0 {
		fmt.Fprintln(opts.Stdout, "no local problems found in workspace.")
		return SyncSummary{}, nil
	}

	var summary SyncSummary
	fetchedAny := false
	for _, lp := range targets {
		if !opts.All && len(opts.TargetIDs) == 0 && lp.SampleCount > 0 {
			summary.Skipped++
			continue
		}

		if fetchedAny && opts.Delay > 0 {
			time.Sleep(opts.Delay)
		}
		fetchedAny = true

		problemURL := fmt.Sprintf("https://codeforces.com/contest/%s/problem/%s", lp.ContestID, lp.Index)
		fmt.Fprintf(opts.Stdout, "syncing [%s] ... ", lp.ID)
		samples, err := opts.ScrapeFunc(problemURL)
		if err != nil {
			fmt.Fprintf(opts.Stdout, "failed (%v)\n", err)
			summary.Failed++
			continue
		}
		if len(samples) == 0 {
			fmt.Fprintln(opts.Stdout, "no samples found on page")
			summary.Empty++
			continue
		}
		if err := SaveSampleFiles(lp.Dir, samples); err != nil {
			fmt.Fprintf(opts.Stdout, "failed (%v)\n", err)
			summary.Failed++
			continue
		}
		fmt.Fprintf(opts.Stdout, "saved %d sample(s)\n", len(samples))
		summary.Synced++
	}

	fmt.Fprintf(opts.Stdout, "\nsync complete: %d synced, %d skipped (already had samples), %d empty, %d failed.\n",
		summary.Synced, summary.Skipped, summary.Empty, summary.Failed)

	if summary.Failed > 0 {
		return summary, fmt.Errorf("%d problem(s) failed to sync", summary.Failed)
	}
	return summary, nil
}

func resolveSyncTargets(workspaceDir string, targetIDs []string) ([]problem.LocalProblem, error) {
	if len(targetIDs) == 0 {
		return problem.DiscoverLocalProblems(workspaceDir)
	}
	var targets []problem.LocalProblem
	for _, raw := range targetIDs {
		cID, idx, err := problem.ParseID(raw)
		if err != nil {
			return nil, err
		}
		problemDir := filepath.Join(workspaceDir, cID, idx)
		if _, err := os.Stat(problemDir); os.IsNotExist(err) {
			return nil, fmt.Errorf("problem workspace %s does not exist at %s", cID+idx, problemDir)
		}
		targets = append(targets, problem.LocalProblem{
			ContestID: cID,
			Index:     idx,
			ID:        cID + idx,
			Dir:       problemDir,
		})
	}
	return targets, nil
}
