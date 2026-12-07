package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"cfx/internal/problem"
)

func submitCommand(cfg Config, explicitID string, openFlag, noOpenFlag bool, stdout, stderr io.Writer) int {
	shouldOpen := (openFlag || cfg.OpenSubmit) && !noOpenFlag

	var contestID, index, solutionPath, missingHint string
	if explicitID != "" {
		workspaceDir, err := requireWorkspaceDir(cfg)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 2
		}
		var parseErr error
		contestID, index, parseErr = problem.ParseID(explicitID)
		if parseErr != nil {
			fmt.Fprintf(stderr, "error: %v\n", parseErr)
			return 2
		}
		solutionPath = filepath.Join(workspaceDir, contestID, index, "solution.cpp")
	} else {
		cwd, _ := os.Getwd()
		if cfg.WorkspaceDir != "" {
			if inferred, ok := problem.InferIDFromDir(cfg.WorkspaceDir, cwd); ok {
				contestID, index, _ = problem.ParseID(inferred)
				solutionPath = filepath.Join(cfg.WorkspaceDir, contestID, index, "solution.cpp")
			}
		}
		if solutionPath == "" {
			solutionPath = "solution.cpp"
			missingHint = "run from a problem directory or pass a problem ID"
		}
	}

	if code := copySolutionFile(solutionPath, missingHint, stdout, stderr); code != 0 {
		return code
	}

	if shouldOpen {
		if contestID != "" && index != "" {
			submitURL := fmt.Sprintf("https://codeforces.com/contest/%s/submit?submittedProblemIndex=%s", contestID, index)
			fmt.Fprintf(stdout, "opening submit page: %s\n", submitURL)
			if err := openBrowser(submitURL); err != nil {
				fmt.Fprintf(stderr, "warning: could not open browser: %v\n", err)
			}
		} else {
			fmt.Fprintln(stderr, "warning: could not infer problem ID from current directory to open submit page")
		}
	}
	return 0
}

func copySolutionFile(solutionPath, missingHint string, stdout, stderr io.Writer) int {
	solution, err := os.ReadFile(solutionPath)
	if err != nil {
		if os.IsNotExist(err) {
			fmt.Fprintf(stderr, "error: solution not found at %s", solutionPath)
			if missingHint != "" {
				fmt.Fprintf(stderr, "; %s", missingHint)
			}
			fmt.Fprintln(stderr)
		} else {
			fmt.Fprintf(stderr, "error: could not read %s: %v\n", solutionPath, err)
		}
		return 1
	}

	if err := copyToClipboard(solution); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, "copied solution.cpp to clipboard; paste it into the browser.")
	return 0
}

func copyToClipboard(contents []byte) error {
	command, args, err := clipboardCommand()
	if err != nil {
		return err
	}

	cmd := exec.Command(command, args...)
	cmd.Stdin = bytes.NewReader(contents)
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("clipboard command %s failed: %w", command, err)
	}
	return nil
}

func clipboardCommand() (string, []string, error) {
	switch runtime.GOOS {
	case "darwin":
		return "pbcopy", nil, nil
	case "windows":
		return "clip", nil, nil
	case "linux":
		candidates := []struct {
			name string
			args []string
		}{
			{name: "xclip", args: []string{"-selection", "clipboard"}},
			{name: "xsel", args: []string{"--clipboard", "--input"}},
			{name: "wl-copy"},
		}
		if os.Getenv("WAYLAND_DISPLAY") != "" {
			candidates[0], candidates[2] = candidates[2], candidates[0]
		}
		for _, candidate := range candidates {
			if path, err := exec.LookPath(candidate.name); err == nil {
				return path, candidate.args, nil
			}
		}
		return "", nil, fmt.Errorf("no clipboard command found; install wl-clipboard, xclip, or xsel")
	default:
		return "", nil, fmt.Errorf("clipboard is not supported on %s", runtime.GOOS)
	}
}

