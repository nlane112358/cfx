package workspace

import (
	"bytes"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"

	"cfx/internal/problem"
)

func findGitRoot(dir string) (string, error) {
	cmd := exec.Command("git", "-C", dir, "rev-parse", "--show-toplevel")
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errBuf.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("not a git repository: %s", msg)
	}
	return canonicalPath(strings.TrimSpace(out.String())), nil
}

func canonicalPath(p string) string {
	abs, err := filepath.Abs(p)
	if err == nil {
		p = abs
	}
	if real, err := filepath.EvalSymlinks(p); err == nil {
		return filepath.Clean(real)
	}
	return filepath.Clean(p)
}

type gitProblemFlags struct {
	untracked bool
	modified  bool
}

func gitProblemStates(workspaceDir string) (map[string]string, error) {
	repoRoot, err := findGitRoot(workspaceDir)
	if err != nil {
		return nil, err
	}
	wsReal := canonicalPath(workspaceDir)
	relWS, err := filepath.Rel(repoRoot, wsReal)
	if err != nil {
		return nil, err
	}

	args := []string{"-c", "core.quotePath=false", "-C", repoRoot, "status", "--porcelain=v1", "-uall", "-z"}
	if relWS != "." {
		args = append(args, "--", filepath.ToSlash(relWS))
	}

	cmd := exec.Command("git", args...)
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("git status: %s", strings.TrimSpace(errBuf.String()))
	}

	flags := make(map[string]gitProblemFlags)
	tokens := bytes.Split(out.Bytes(), []byte{0})
	wsPrefix := ""
	if relWS != "." {
		wsPrefix = strings.TrimSuffix(filepath.ToSlash(relWS), "/") + "/"
	}

	for i := 0; i < len(tokens); i++ {
		entry := string(tokens[i])
		if len(entry) < 4 {
			continue
		}
		statusCode := entry[:2]
		path := filepath.ToSlash(entry[3:])
		// Rename/copy porcelain entries include a second NUL-terminated original path.
		if statusCode[0] == 'R' || statusCode[0] == 'C' {
			i++
		}

		if wsPrefix != "" {
			if !strings.HasPrefix(path, wsPrefix) {
				continue
			}
			path = strings.TrimPrefix(path, wsPrefix)
		}

		parts := strings.Split(path, "/")
		if len(parts) < 3 {
			continue
		}
		cID, idx, err := problem.ParseID(parts[0] + parts[1])
		if err != nil {
			continue
		}
		key := problem.KeyStrings(cID, idx)
		f := flags[key]
		if statusCode == "??" {
			f.untracked = true
		} else {
			f.modified = true
		}
		flags[key] = f
	}

	states := make(map[string]string, len(flags))
	for k, f := range flags {
		switch {
		case f.modified && f.untracked:
			states[k] = "dirty"
		case f.modified:
			states[k] = "modified"
		case f.untracked:
			states[k] = "untracked"
		}
	}
	return states, nil
}

func gitStageAndCommit(problemDir, message string, files []string) (bool, error) {
	if len(files) == 0 {
		return false, fmt.Errorf("no files to commit")
	}
	repoRoot, err := findGitRoot(problemDir)
	if err != nil {
		return false, err
	}

	relFiles := make([]string, 0, len(files))
	for _, f := range files {
		rel, err := filepath.Rel(repoRoot, canonicalPath(f))
		if err != nil {
			return false, fmt.Errorf("resolve relative path for %s: %w", f, err)
		}
		relFiles = append(relFiles, filepath.ToSlash(rel))
	}

	addArgs := append([]string{"-C", repoRoot, "add", "--"}, relFiles...)
	if out, err := runGitCombined(addArgs...); err != nil {
		return false, fmt.Errorf("git add failed: %s", out)
	}

	hasChanges, err := hasStagedChanges(repoRoot, relFiles)
	if err != nil {
		return false, err
	}
	if !hasChanges {
		return false, nil
	}

	commitArgs := append([]string{"-C", repoRoot, "commit", "-m", message, "--"}, relFiles...)
	if out, err := runGitCombined(commitArgs...); err != nil {
		return false, fmt.Errorf("git commit failed: %s", out)
	}
	return true, nil
}

func hasStagedChanges(repoRoot string, relFiles []string) (bool, error) {
	headCheck := exec.Command("git", "-C", repoRoot, "rev-parse", "--verify", "HEAD")
	if err := headCheck.Run(); err != nil {
		// Repository has no commits yet; check porcelain status for the target paths.
		args := append([]string{"-C", repoRoot, "status", "--porcelain", "--"}, relFiles...)
		out, statusErr := runGitCombined(args...)
		if statusErr != nil {
			return false, fmt.Errorf("git status failed: %s", out)
		}
		return strings.TrimSpace(out) != "", nil
	}

	args := append([]string{"-C", repoRoot, "diff", "--cached", "--quiet", "--"}, relFiles...)
	cmd := exec.Command("git", args...)
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if ok := asExitError(err, &exitErr); ok && exitErr.ExitCode() == 1 {
			return true, nil
		}
		return false, fmt.Errorf("git diff --cached failed: %w", err)
	}
	return false, nil
}

func asExitError(err error, target **exec.ExitError) bool {
	exitErr, ok := err.(*exec.ExitError)
	if ok {
		*target = exitErr
	}
	return ok
}

func runGitCombined(args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}
