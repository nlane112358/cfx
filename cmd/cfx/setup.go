package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"cfx/internal/codeforces"
	"cfx/internal/problem"
	"cfx/internal/workspace"
)

func setupProblemCommand(workspaceDir, rawID string, openPage bool, stdout, stderr io.Writer) int {
	contestID, index, err := problem.ParseID(rawID)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	client := codeforces.NewClient()
	problemURL := fmt.Sprintf("https://codeforces.com/contest/%s/problem/%s", contestID, index)
	problemName := "Unknown Problem"
	if ps, err := client.LoadOrFetchProblemSet(nil, stderr); err != nil {
		fmt.Fprintf(stderr, "warning: could not load problem catalog: %v\n", err)
	} else if p, ok := codeforces.FindProblem(ps.Problems, contestID, index); ok {
		problemName = p.Name
	}

	fmt.Fprintf(stdout, "setting up workspace for [%s%s] %s\n", contestID, index, problemName)
	fmt.Fprintf(stdout, "problem page: %s\n", problemURL)

	problemDir := filepath.Join(workspaceDir, contestID, index)
	if workspace.HasSampleFiles(problemDir) {
		fmt.Fprintln(stdout, "existing sample files may be overwritten by refreshed samples; solution.cpp will be kept.")
	}

	fmt.Fprintln(stdout, "scraping sample test cases...")
	samples, scrapeErr := codeforces.ScrapeSampleCases(problemURL)
	if scrapeErr != nil {
		fmt.Fprintf(stderr, "warning: failed to scrape sample test cases: %v\n", scrapeErr)
	} else if len(samples) == 0 {
		fmt.Fprintln(stdout, "no sample cases found; existing sample files were left unchanged.")
	} else {
		fmt.Fprintf(stdout, "found %d sample test case(s).\n", len(samples))
	}

	if err := workspace.WriteProblemWorkspace(workspaceDir, contestID, index, problemName, problemURL, samples, stdout); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	if scrapeErr == nil && len(samples) > 0 {
		fmt.Fprintln(stdout, "saved sample test cases to disk.")
	}

	if openPage {
		fmt.Fprintln(stdout, "opening problem page in browser...")
		if err := openBrowser(problemURL); err != nil {
			fmt.Fprintf(stderr, "warning: could not open browser: %v\n", err)
		}
	}
	return 0
}

func setupContestCommand(workspaceDir, rawContestID string, openPage bool, stdout, stderr io.Writer) int {
	contestID, err := problem.ParseContestID(rawContestID)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}

	client := codeforces.NewClient()
	contest, problems, err := client.FetchContestProblems(contestID)
	if err != nil {
		fmt.Fprintf(stderr, "warning: contest.standings failed (%v); checking problem cache...\n", err)
		ps, cacheErr := client.LoadOrFetchProblemSet(nil, stderr)
		if cacheErr != nil {
			fmt.Fprintf(stderr, "error: could not fetch problems for contest %s: %v\n", contestID, err)
			return 1
		}
		contestNum, _ := strconv.Atoi(contestID)
		for _, p := range ps.Problems {
			if p.ContestID == contestNum {
				problems = append(problems, p)
			}
		}
	}

	if len(problems) == 0 {
		fmt.Fprintf(stderr, "error: no problems found for contest %s\n", contestID)
		return 1
	}

	sort.Slice(problems, func(i, j int) bool {
		return strings.ToUpper(problems[i].Index) < strings.ToUpper(problems[j].Index)
	})

	if contest.Name != "" {
		fmt.Fprintf(stdout, "setting up contest %s: %s (%d problem(s))\n\n", contestID, contest.Name, len(problems))
	} else {
		fmt.Fprintf(stdout, "setting up contest %s (%d problem(s))\n\n", contestID, len(problems))
	}

	scrapeFailures := 0
	for i, p := range problems {
		if i > 0 {
			time.Sleep(250 * time.Millisecond)
		}
		index := strings.ToUpper(p.Index)
		problemURL := fmt.Sprintf("https://codeforces.com/contest/%s/problem/%s", contestID, index)
		fmt.Fprintf(stdout, "[%s%s] %s ... ", contestID, index, p.Name)

		samples, scrapeErr := codeforces.ScrapeSampleCases(problemURL)
		if scrapeErr != nil {
			scrapeFailures++
			fmt.Fprintf(stdout, "scrape warning (%v)\n", scrapeErr)
		} else {
			fmt.Fprintf(stdout, "%d sample(s)\n", len(samples))
		}

		if err := workspace.WriteProblemWorkspace(workspaceDir, contestID, index, p.Name, problemURL, samples, stdout); err != nil {
			fmt.Fprintf(stderr, "error setting up %s%s: %v\n", contestID, index, err)
			return 1
		}
	}

	if scrapeFailures > 0 {
		fmt.Fprintf(stderr, "\nnote: %d problem(s) could not be scraped; you can backfill with 'cfx listen' or 'cfx sync'.\n", scrapeFailures)
	}

	if openPage {
		contestURL := fmt.Sprintf("https://codeforces.com/contest/%s", contestID)
		fmt.Fprintf(stdout, "\nopening contest page: %s\n", contestURL)
		if err := openBrowser(contestURL); err != nil {
			fmt.Fprintf(stderr, "warning: could not open browser: %v\n", err)
		}
	}
	return 0
}

func listenCommand(workspaceDir string, port int, once bool, stdout, stderr io.Writer) int {
	if port <= 0 || port > 65535 {
		fmt.Fprintf(stderr, "error: invalid port %d\n", port)
		return 2
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	addr := fmt.Sprintf("127.0.0.1:%d", port)
	handler := func(cp codeforces.CompanionProblem, contestID, index string) error {
		fmt.Fprintf(stdout, "received [%s%s] %s (%d sample(s))\n", contestID, index, cp.Name, len(cp.Tests))
		return workspace.WriteProblemWorkspace(workspaceDir, contestID, index, cp.Name, cp.URL, cp.SampleCases(), stdout)
	}

	if err := codeforces.Listen(ctx, addr, once, handler, stdout, stderr); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	return 0
}

func openBrowser(url string) error {
	var command string
	var args []string
	switch runtime.GOOS {
	case "windows":
		command, args = "rundll32", []string{"url.dll,FileProtocolHandler", url}
	case "darwin":
		command, args = "open", []string{url}
	default:
		command, args = "xdg-open", []string{url}
	}
	return exec.Command(command, args...).Start()
}

