package workspace

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"cfx/internal/problem"
)

const DefaultTestTimeout = 2 * time.Second

// RunOptions configures compilation, execution, and output comparison for RunTests.
type RunOptions struct {
	Timeout       time.Duration
	IgnoreCase    bool
	FloatEps      float64
	Compiler      string
	TestCachePath string
	Stdout        io.Writer
	Stderr        io.Writer
}

// RunSummary captures counts from executing a problem's test cases.
type RunSummary struct {
	GradedTotal  int
	GradedPassed int
	CustomTotal  int
	CustomFailed int
	AllPassed    bool
}

type testCase struct {
	Label       string
	InputPath   string
	OutputPath  string
	HasExpected bool
	sortGroup   int
	sortNumber  int
}

// RunTests compiles solution.cpp into a temporary directory and runs all test cases for rawID.
func RunTests(workspaceDir, rawID string, opts RunOptions) (RunSummary, error) {
	if opts.Stdout == nil {
		opts.Stdout = os.Stdout
	}
	if opts.Stderr == nil {
		opts.Stderr = os.Stderr
	}
	if opts.Timeout <= 0 {
		opts.Timeout = DefaultTestTimeout
	}
	if opts.Compiler == "" {
		opts.Compiler = "g++"
	}

	contestID, index, err := problem.ParseID(rawID)
	if err != nil {
		return RunSummary{}, err
	}

	problemDir := filepath.Join(workspaceDir, contestID, index)
	solutionPath := filepath.Join(problemDir, "solution.cpp")
	if _, err := os.Stat(solutionPath); os.IsNotExist(err) {
		return RunSummary{}, fmt.Errorf("solution file not found at %s; run setup first", solutionPath)
	} else if err != nil {
		return RunSummary{}, fmt.Errorf("check solution file %s: %w", solutionPath, err)
	}

	cases, warnings, err := discoverTestCases(problemDir)
	if err != nil {
		return RunSummary{}, fmt.Errorf("find test cases: %w", err)
	}
	for _, w := range warnings {
		fmt.Fprintln(opts.Stderr, w)
	}
	if len(cases) == 0 {
		return RunSummary{}, fmt.Errorf("no test cases found; run setup to fetch samples or add inN.txt/outN.txt or *.in files")
	}

	tmpDir, err := os.MkdirTemp("", "cfx-*")
	if err != nil {
		return RunSummary{}, fmt.Errorf("create temp build dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	binPath := filepath.Join(tmpDir, "solution")
	if runtime.GOOS == "windows" {
		binPath += ".exe"
	}

	fmt.Fprintln(opts.Stdout, "compiling solution.cpp...")
	compileArgs := buildCompileArgs(solutionPath, binPath)
	compileCmd := exec.Command(opts.Compiler, compileArgs...)
	var compileStderr bytes.Buffer
	compileCmd.Stderr = &compileStderr
	if err := compileCmd.Run(); err != nil {
		return RunSummary{}, fmt.Errorf("compilation failed:\n%s", strings.TrimSpace(compileStderr.String()))
	}
	if compileStderr.Len() > 0 {
		fmt.Fprintf(opts.Stderr, "compiler warnings:\n%s\n", strings.TrimSpace(compileStderr.String()))
	}

	fmt.Fprintf(opts.Stdout, "running %d test case(s)...\n\n", len(cases))

	var summary RunSummary
	for _, tc := range cases {
		if tc.HasExpected {
			summary.GradedTotal++
		} else {
			summary.CustomTotal++
		}

		passed := runSingleCase(binPath, tc, opts)
		if tc.HasExpected {
			if passed {
				summary.GradedPassed++
			}
		} else if !passed {
			summary.CustomFailed++
		}
	}

	summary.AllPassed = summary.GradedPassed == summary.GradedTotal && summary.CustomFailed == 0
	printRunSummary(opts.Stdout, summary)
	RecordTestResult(opts.TestCachePath, problemDir, summary)

	if !summary.AllPassed {
		return summary, fmt.Errorf("%d test(s) failed", (summary.GradedTotal-summary.GradedPassed)+summary.CustomFailed)
	}
	return summary, nil
}

func buildCompileArgs(solutionPath, binPath string) []string {
	args := []string{
		"-O2",
		"-std=c++20",
		"-DLOCAL",
		"-Wall",
		"-Wextra",
		"-Wno-unused-const-variable",
		"-fsanitize=address,undefined",
	}
	if runtime.GOOS == "darwin" {
		// Apple Clang + libc++ does not define _GLIBCXX_HOSTED, which GCC's bits/stdc++.h shim guards on.
		args = append(args, "-D_GLIBCXX_HOSTED=1")
	}
	args = append(args, solutionPath, "-o", binPath)
	return args
}

func discoverTestCases(problemDir string) ([]testCase, []string, error) {
	entries, err := os.ReadDir(problemDir)
	if err != nil {
		return nil, nil, err
	}

	entryMap := make(map[string]bool, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			entryMap[e.Name()] = true
		}
	}

	var cases []testCase
	var warnings []string

	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		switch {
		case strings.HasPrefix(name, "in") && strings.HasSuffix(name, ".txt"):
			numStr := strings.TrimSuffix(strings.TrimPrefix(name, "in"), ".txt")
			number, err := strconv.Atoi(numStr)
			if err != nil {
				warnings = append(warnings, fmt.Sprintf("warning: ignoring unexpected test input file %s", filepath.Join(problemDir, name)))
				continue
			}
			outName := fmt.Sprintf("out%d.txt", number)
			cases = append(cases, testCase{
				Label:       strconv.Itoa(number),
				InputPath:   filepath.Join(problemDir, name),
				OutputPath:  filepath.Join(problemDir, outName),
				HasExpected: entryMap[outName],
				sortGroup:   0,
				sortNumber:  number,
			})
		case strings.HasSuffix(name, ".in"):
			stem := strings.TrimSuffix(name, ".in")
			outName := stem + ".out"
			cases = append(cases, testCase{
				Label:       name,
				InputPath:   filepath.Join(problemDir, name),
				OutputPath:  filepath.Join(problemDir, outName),
				HasExpected: entryMap[outName],
				sortGroup:   1,
			})
		}
	}

	sort.Slice(cases, func(i, j int) bool {
		if cases[i].sortGroup != cases[j].sortGroup {
			return cases[i].sortGroup < cases[j].sortGroup
		}
		if cases[i].sortGroup == 0 && cases[i].sortNumber != cases[j].sortNumber {
			return cases[i].sortNumber < cases[j].sortNumber
		}
		return cases[i].Label < cases[j].Label
	})
	return cases, warnings, nil
}

func runSingleCase(binPath string, tc testCase, opts RunOptions) bool {
	inputBytes, err := os.ReadFile(tc.InputPath)
	if err != nil {
		fmt.Fprintf(opts.Stdout, "test %s ... FAILED (error reading input: %v)\n", tc.Label, err)
		return false
	}

	var expectedOutput string
	if tc.HasExpected {
		expectedBytes, err := os.ReadFile(tc.OutputPath)
		if err != nil {
			fmt.Fprintf(opts.Stdout, "test %s ... FAILED (error reading expected output: %v)\n", tc.Label, err)
			return false
		}
		expectedOutput = string(expectedBytes)
	}

	ctx, cancel := context.WithTimeout(context.Background(), opts.Timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, binPath)
	cmd.Stdin = bytes.NewReader(inputBytes)
	var outBytes, errBytes bytes.Buffer
	cmd.Stdout = &outBytes
	cmd.Stderr = &errBytes

	start := time.Now()
	runErr := cmd.Run()
	duration := time.Since(start)
	elapsedMs := float64(duration.Microseconds()) / 1000.0

	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		fmt.Fprintf(opts.Stdout, "test %s ... FAILED (time limit exceeded >%dms) [%.2fms]\n",
			tc.Label, opts.Timeout.Milliseconds(), elapsedMs)
		printStderrBlock(opts.Stdout, errBytes.String())
		return false
	}

	if runErr != nil {
		fmt.Fprintf(opts.Stdout, "test %s ... FAILED (runtime error: %v) [%.2fms]\n", tc.Label, runErr, elapsedMs)
		printStderrBlock(opts.Stdout, errBytes.String())
		return false
	}

	actualOutput := outBytes.String()
	if !tc.HasExpected {
		fmt.Fprintf(opts.Stdout, "test %s (no expected output) ... ran [%.2fms]\n", tc.Label, elapsedMs)
		fmt.Fprintln(opts.Stdout, "--- stdout ---")
		trimmed := NormalizeOutput(actualOutput)
		if trimmed == "" {
			fmt.Fprintln(opts.Stdout, "(empty)")
		} else {
			fmt.Fprintln(opts.Stdout, trimmed)
		}
		printStderrBlock(opts.Stdout, errBytes.String())
		return true
	}

	if OutputsMatch(expectedOutput, actualOutput, opts.IgnoreCase, opts.FloatEps) {
		fmt.Fprintf(opts.Stdout, "test %s ... ok [%.2fms]\n", tc.Label, elapsedMs)
		printStderrBlock(opts.Stdout, errBytes.String())
		return true
	}

	fmt.Fprintf(opts.Stdout, "test %s ... FAILED [%.2fms]\n", tc.Label, elapsedMs)
	fmt.Fprintln(opts.Stdout, "--- input ---")
	fmt.Fprintln(opts.Stdout, strings.TrimRight(strings.ReplaceAll(string(inputBytes), "\r\n", "\n"), "\n"))
	printStderrBlock(opts.Stdout, errBytes.String())
	printOutputDiff(opts.Stdout, NormalizeOutput(expectedOutput), NormalizeOutput(actualOutput))
	return false
}

func printStderrBlock(w io.Writer, stderr string) {
	if strings.TrimSpace(stderr) == "" {
		return
	}
	fmt.Fprintln(w, "--- stderr ---")
	fmt.Fprintln(w, strings.TrimRight(stderr, "\n"))
}

func printRunSummary(w io.Writer, s RunSummary) {
	switch {
	case s.GradedTotal > 0 && s.CustomTotal > 0:
		fmt.Fprintf(w, "\nresult: %d/%d graded tests passed (%d input-only run).\n",
			s.GradedPassed, s.GradedTotal, s.CustomTotal)
	case s.GradedTotal > 0:
		fmt.Fprintf(w, "\nresult: %d/%d tests passed.\n", s.GradedPassed, s.GradedTotal)
	default:
		fmt.Fprintf(w, "\nresult: %d input-only test(s) run (%d failed).\n", s.CustomTotal, s.CustomFailed)
	}
}

// NormalizeOutput converts CRLF to LF, trims trailing horizontal spaces per line, and drops leading/trailing blank lines.
func NormalizeOutput(raw string) string {
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	lines := strings.Split(normalized, "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " \t")
	}
	for len(lines) > 0 && lines[0] == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return strings.Join(lines, "\n")
}

// OutputsMatch compares expected and actual output with whitespace normalization and optional case/float tolerances.
func OutputsMatch(expected, actual string, ignoreCase bool, floatEps float64) bool {
	normExp := NormalizeOutput(expected)
	normAct := NormalizeOutput(actual)

	if floatEps <= 0 {
		if ignoreCase {
			return strings.EqualFold(normExp, normAct)
		}
		return normExp == normAct
	}

	expLines := outputLines(normExp)
	actLines := outputLines(normAct)
	if len(expLines) != len(actLines) {
		return false
	}
	for i := range expLines {
		expFields := strings.Fields(expLines[i])
		actFields := strings.Fields(actLines[i])
		if len(expFields) != len(actFields) {
			return false
		}
		for j := range expFields {
			if !tokensMatch(expFields[j], actFields[j], ignoreCase, floatEps) {
				return false
			}
		}
	}
	return true
}

func tokensMatch(expTok, actTok string, ignoreCase bool, floatEps float64) bool {
	if ef, errE := strconv.ParseFloat(expTok, 64); errE == nil && !math.IsNaN(ef) && !math.IsInf(ef, 0) {
		if af, errA := strconv.ParseFloat(actTok, 64); errA == nil && !math.IsNaN(af) && !math.IsInf(af, 0) {
			tol := floatEps * math.Max(1.0, math.Abs(ef))
			return math.Abs(af-ef) <= tol
		}
	}
	if ignoreCase {
		return strings.EqualFold(expTok, actTok)
	}
	return expTok == actTok
}

func printOutputDiff(w io.Writer, expected, actual string) {
	expectedLines := outputLines(expected)
	actualLines := outputLines(actual)
	fmt.Fprintln(w, "--- expected")
	fmt.Fprintln(w, "+++ actual")

	if len(expectedLines) > 100_000/max(1, len(actualLines)) {
		limit := max(len(expectedLines), len(actualLines))
		for i := 0; i < limit; i++ {
			if i < len(expectedLines) && i < len(actualLines) && expectedLines[i] == actualLines[i] {
				continue
			}
			if i < len(expectedLines) {
				fmt.Fprintf(w, "-%s\n", expectedLines[i])
			}
			if i < len(actualLines) {
				fmt.Fprintf(w, "+%s\n", actualLines[i])
			}
		}
		return
	}

	lcs := make([][]int, len(expectedLines)+1)
	for i := range lcs {
		lcs[i] = make([]int, len(actualLines)+1)
	}
	for i := len(expectedLines) - 1; i >= 0; i-- {
		for j := len(actualLines) - 1; j >= 0; j-- {
			if expectedLines[i] == actualLines[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}

	for i, j := 0, 0; i < len(expectedLines) || j < len(actualLines); {
		switch {
		case i < len(expectedLines) && j < len(actualLines) && expectedLines[i] == actualLines[j]:
			fmt.Fprintf(w, " %s\n", expectedLines[i])
			i++
			j++
		case i < len(expectedLines) && (j == len(actualLines) || lcs[i+1][j] >= lcs[i][j+1]):
			fmt.Fprintf(w, "-%s\n", expectedLines[i])
			i++
		default:
			fmt.Fprintf(w, "+%s\n", actualLines[j])
			j++
		}
	}
}

func outputLines(output string) []string {
	if output == "" {
		return nil
	}
	return strings.Split(output, "\n")
}

