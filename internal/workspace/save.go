package workspace

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"cfx/internal/codeforces"
	"cfx/internal/problem"
)

// SaveOptions configures testing and committing a solved problem.
type SaveOptions struct {
	Run    RunOptions
	Client *codeforces.Client
	Stdout io.Writer
	Stderr io.Writer
}

// SaveProblem runs tests for rawID and, if all graded tests pass, stages and commits solution.cpp and samples.
func SaveProblem(workspaceDir, rawID string, opts SaveOptions) error {
	if opts.Stdout == nil {
		opts.Stdout = os.Stdout
	}
	if opts.Stderr == nil {
		opts.Stderr = os.Stderr
	}
	if opts.Run.Stdout == nil {
		opts.Run.Stdout = opts.Stdout
	}
	if opts.Run.Stderr == nil {
		opts.Run.Stderr = opts.Stderr
	}
	if opts.Client == nil {
		opts.Client = codeforces.NewClient()
	}

	contestID, index, err := problem.ParseID(rawID)
	if err != nil {
		return err
	}
	id := contestID + index
	problemDir := filepath.Join(workspaceDir, contestID, index)

	summary, err := RunTests(workspaceDir, id, opts.Run)
	if err != nil {
		return fmt.Errorf("tests did not pass; refusing to commit (%w)", err)
	}
	if summary.GradedTotal == 0 {
		return fmt.Errorf("no graded sample tests (inN.txt/outN.txt) found; add expected outputs before saving")
	}

	files, err := collectSaveFiles(problemDir)
	if err != nil {
		return err
	}

	name := resolveProblemTitle(problemDir, contestID, index, opts.Client)
	commitMsg := fmt.Sprintf("Solve %s", id)
	if name != "" {
		commitMsg = fmt.Sprintf("Solve %s: %s", id, name)
	}

	committed, err := gitStageAndCommit(problemDir, commitMsg, files)
	if err != nil {
		return err
	}
	if !committed {
		fmt.Fprintf(opts.Stdout, "nothing new to commit for %s.\n", id)
		return nil
	}

	fmt.Fprintf(opts.Stdout, "committed %s with message %q\n", id, commitMsg)
	return nil
}

func collectSaveFiles(problemDir string) ([]string, error) {
	solutionPath := filepath.Join(problemDir, "solution.cpp")
	if _, err := os.Stat(solutionPath); err != nil {
		return nil, fmt.Errorf("solution.cpp missing at %s: %w", solutionPath, err)
	}
	files := []string{solutionPath}

	entries, err := os.ReadDir(problemDir)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		isSampleTxt := (strings.HasPrefix(name, "in") || strings.HasPrefix(name, "out")) && strings.HasSuffix(name, ".txt")
		isCustom := strings.HasSuffix(name, ".in") || strings.HasSuffix(name, ".out")
		if isSampleTxt || isCustom {
			files = append(files, filepath.Join(problemDir, name))
		}
	}
	return files, nil
}

func resolveProblemTitle(problemDir, contestID, index string, client *codeforces.Client) string {
	if name := ParseSolutionProblemName(filepath.Join(problemDir, "solution.cpp")); name != "" {
		return name
	}
	if cached, ok := client.LoadCachedProblemSet(); ok {
		if p, found := codeforces.FindProblem(cached.Problems, contestID, index); found {
			return p.Name
		}
	}
	return ""
}
