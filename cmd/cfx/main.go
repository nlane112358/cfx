package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"cfx/internal/codeforces"
	"cfx/internal/recommend"
	"cfx/internal/workspace"
)

var version = "devel"

const usage = `usage: cfx <ID>
       cfx setup [ID] [--no-open]
       cfx contest <CONTEST_ID> [--no-open]
       cfx test [ID] [--timeout 2s] [--ignore-case] [--eps 1e-6]
       cfx submit [ID] [--open] [--no-open]
       cfx recommend [HANDLE] [--tag TAG] [--rating RANGE] [--limit N] [--sort popular|solved|random|newest] [--include-local]
       cfx sync [ID...] [--all]
       cfx status [ID] [--test] [--handle HANDLE]
       cfx save [ID] [--timeout 2s] [--ignore-case] [--eps 1e-6]
       cfx listen [--port 10043] [--once]
       cfx help [COMMAND]
       cfx version
`

const (
	setupUsage = `usage: cfx <ID>
       cfx setup [ID] [--no-open]
`
	contestUsage = `usage: cfx contest <CONTEST_ID> [--no-open]
`
	testUsage = `usage: cfx test [ID] [--timeout 2s] [--ignore-case] [--eps 1e-6]
`
	submitUsage = `usage: cfx submit [ID] [--open] [--no-open]
`
	recommendUsage = `usage: cfx recommend [HANDLE] [--handle HANDLE] [--tag TAG] [--rating N|MIN-MAX] [--limit N] [--sort popular|solved|random|newest] [--include-local]
`
	syncUsage = `usage: cfx sync [ID...] [--all]
`
	statusUsage = `usage: cfx status [ID] [--test] [--handle HANDLE]
`
	saveUsage = `usage: cfx save [ID] [--timeout 2s] [--ignore-case] [--eps 1e-6]
`
	listenUsage = `usage: cfx listen [--port 10043] [--once]
`
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}

	switch args[0] {
	case "help", "-h", "--help":
		if len(args) > 2 {
			fmt.Fprintf(stderr, "error: unexpected argument %q\n", args[2])
			return 2
		}
		if len(args) == 1 {
			fmt.Fprint(stdout, usage)
			return 0
		}
		return printCommandHelp(args[1], stdout, stderr)
	case "version", "--version", "-v":
		if len(args) > 1 {
			fmt.Fprintf(stderr, "error: unexpected argument %q\n", args[1])
			return 2
		}
		fmt.Fprintf(stdout, "cfx %s\n", version)
		return 0
	case "setup":
		return runSetupCmd(args[1:], stdout, stderr)
	case "contest":
		return runContestCmd(args[1:], stdout, stderr)
	case "test":
		return runTestCmd(args[1:], stdout, stderr)
	case "submit":
		return runSubmitCmd(args[1:], stdout, stderr)
	case "recommend":
		return runRecommendCmd(args[1:], stdout, stderr)
	case "sync":
		return runSyncCmd(args[1:], stdout, stderr)
	case "status":
		return runStatusCmd(args[1:], stdout, stderr)
	case "save":
		return runSaveCmd(args[1:], stdout, stderr)
	case "listen":
		return runListenCmd(args[1:], stdout, stderr)
	default:
		if strings.HasPrefix(args[0], "-") {
			fmt.Fprintf(stderr, "error: unknown flag %q\n%s", args[0], usage)
			return 2
		}
		return runSetupCmd(args, stdout, stderr)
	}
}

func runSetupCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("setup", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	noOpen := fs.Bool("no-open", false, "do not open problem page in browser")

	pos, err := parseFlagsAndPositionals(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(stdout, setupUsage)
		return 0
	}
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n%s", err, setupUsage)
		return 2
	}
	if len(pos) > 1 {
		fmt.Fprintf(stderr, "error: unexpected argument %q\n%s", pos[1], setupUsage)
		return 2
	}

	cfg, err := loadConfig()
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	workspaceDir, err := requireWorkspaceDir(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}

	explicitID := ""
	if len(pos) == 1 {
		explicitID = pos[0]
	}
	id, err := resolveProblemID(workspaceDir, explicitID)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n%s", err, setupUsage)
		return 2
	}

	return setupProblemCommand(workspaceDir, id, !*noOpen, stdout, stderr)
}

func runContestCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("contest", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	noOpen := fs.Bool("no-open", false, "do not open contest page in browser")

	pos, err := parseFlagsAndPositionals(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(stdout, contestUsage)
		return 0
	}
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n%s", err, contestUsage)
		return 2
	}
	if len(pos) == 0 {
		fmt.Fprintf(stderr, "error: missing contest ID\n%s", contestUsage)
		return 2
	}
	if len(pos) > 1 {
		fmt.Fprintf(stderr, "error: unexpected argument %q\n%s", pos[1], contestUsage)
		return 2
	}

	cfg, err := loadConfig()
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	workspaceDir, err := requireWorkspaceDir(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	return setupContestCommand(workspaceDir, pos[0], !*noOpen, stdout, stderr)
}

func addTestFlags(fs *flag.FlagSet) (timeout *time.Duration, ignoreCase *bool, yesno *bool, eps *float64) {
	timeout = fs.Duration("timeout", workspace.DefaultTestTimeout, "per-test timeout (e.g. 2s, 500ms)")
	ignoreCase = fs.Bool("ignore-case", false, "compare output case-insensitively")
	yesno = fs.Bool("yesno", false, "alias for --ignore-case")
	eps = fs.Float64("eps", 0, "floating-point comparison tolerance (e.g. 1e-6)")
	return
}

func runTestCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	timeout, ignoreCase, yesno, eps := addTestFlags(fs)

	pos, err := parseFlagsAndPositionals(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(stdout, testUsage)
		return 0
	}
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n%s", err, testUsage)
		return 2
	}
	if len(pos) > 1 {
		fmt.Fprintf(stderr, "error: unexpected argument %q\n%s", pos[1], testUsage)
		return 2
	}

	cfg, err := loadConfig()
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	workspaceDir, err := requireWorkspaceDir(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	explicitID := ""
	if len(pos) == 1 {
		explicitID = pos[0]
	}
	id, err := resolveProblemID(workspaceDir, explicitID)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n%s", err, testUsage)
		return 2
	}

	_, runErr := workspace.RunTests(workspaceDir, id, workspace.RunOptions{
		Timeout:    *timeout,
		IgnoreCase: *ignoreCase || *yesno,
		FloatEps:   *eps,
		Stdout:     stdout,
		Stderr:     stderr,
	})
	if runErr != nil {
		fmt.Fprintf(stderr, "error: %v\n", runErr)
		return 1
	}
	return 0
}

func runSubmitCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("submit", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	openFlag := fs.Bool("open", false, "open Codeforces submit page in browser")
	openShort := fs.Bool("o", false, "alias for --open")
	noOpenFlag := fs.Bool("no-open", false, "do not open submit page even if CFX_OPEN_SUBMIT is set")

	pos, err := parseFlagsAndPositionals(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(stdout, submitUsage)
		return 0
	}
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n%s", err, submitUsage)
		return 2
	}
	if len(pos) > 1 {
		fmt.Fprintf(stderr, "error: unexpected argument %q\n%s", pos[1], submitUsage)
		return 2
	}

	cfg, err := loadConfig()
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	explicitID := ""
	if len(pos) == 1 {
		explicitID = pos[0]
	}
	return submitCommand(cfg, explicitID, *openFlag || *openShort, *noOpenFlag, stdout, stderr)
}

func runRecommendCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("recommend", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	handleFlag := fs.String("handle", "", "Codeforces handle (overrides CFX_HANDLE)")
	tagFlag := fs.String("tag", "", "filter by Codeforces problem tag")
	ratingFlag := fs.String("rating", "", "rating or range (e.g. 1400 or 1200-1500)")
	limitFlag := fs.Int("limit", 10, "maximum number of problems to show")
	sortFlag := fs.String("sort", "popular", "sort mode: popular, solved, random, or newest")
	includeLocal := fs.Bool("include-local", false, "include problems already present in workspace")

	pos, err := parseFlagsAndPositionals(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(stdout, recommendUsage)
		return 0
	}
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n%s", err, recommendUsage)
		return 2
	}
	if len(pos) > 1 {
		fmt.Fprintf(stderr, "error: unexpected argument %q\n%s", pos[1], recommendUsage)
		return 2
	}

	cfg, err := loadConfig()
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}

	handle := cfg.Handle
	if *handleFlag != "" {
		handle = *handleFlag
	}
	if len(pos) == 1 {
		handle = pos[0]
	}

	err = recommend.RecommendProblems(recommend.Options{
		Handle:       handle,
		Tag:          *tagFlag,
		RatingSpec:   *ratingFlag,
		Limit:        *limitFlag,
		Sort:         *sortFlag,
		IncludeLocal: *includeLocal,
		WorkspaceDir: cfg.WorkspaceDir,
		Stdout:       stdout,
		Stderr:       stderr,
	})
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	return 0
}

func runSyncCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("sync", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	allFlag := fs.Bool("all", false, "refresh samples for all local problems, not just missing ones")

	pos, err := parseFlagsAndPositionals(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(stdout, syncUsage)
		return 0
	}
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n%s", err, syncUsage)
		return 2
	}

	cfg, err := loadConfig()
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	workspaceDir, err := requireWorkspaceDir(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}

	_, syncErr := workspace.SyncSamples(workspaceDir, workspace.SyncOptions{
		All:       *allFlag,
		TargetIDs: pos,
		Stdout:    stdout,
		Stderr:    stderr,
	})
	if syncErr != nil {
		fmt.Fprintf(stderr, "error: %v\n", syncErr)
		return 1
	}
	return 0
}

func runStatusCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	runTests := fs.Bool("test", false, "run tests for local problems before reporting")
	handleFlag := fs.String("handle", "", "Codeforces handle to check solved status")

	pos, err := parseFlagsAndPositionals(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(stdout, statusUsage)
		return 0
	}
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n%s", err, statusUsage)
		return 2
	}
	if len(pos) > 1 {
		fmt.Fprintf(stderr, "error: unexpected argument %q\n%s", pos[1], statusUsage)
		return 2
	}

	cfg, err := loadConfig()
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	workspaceDir, err := requireWorkspaceDir(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}

	targetID := ""
	if len(pos) == 1 {
		targetID = pos[0]
	}
	handle := cfg.Handle
	if *handleFlag != "" {
		handle = *handleFlag
	}

	_, statusErr := workspace.ShowStatus(workspaceDir, workspace.StatusOptions{
		TargetID: targetID,
		Handle:   handle,
		RunTests: *runTests,
		Stdout:   stdout,
		Stderr:   stderr,
	})
	if statusErr != nil {
		fmt.Fprintf(stderr, "error: %v\n", statusErr)
		return 1
	}
	return 0
}

func runSaveCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("save", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	timeout, ignoreCase, yesno, eps := addTestFlags(fs)

	pos, err := parseFlagsAndPositionals(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(stdout, saveUsage)
		return 0
	}
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n%s", err, saveUsage)
		return 2
	}
	if len(pos) > 1 {
		fmt.Fprintf(stderr, "error: unexpected argument %q\n%s", pos[1], saveUsage)
		return 2
	}

	cfg, err := loadConfig()
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	workspaceDir, err := requireWorkspaceDir(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	explicitID := ""
	if len(pos) == 1 {
		explicitID = pos[0]
	}
	id, err := resolveProblemID(workspaceDir, explicitID)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n%s", err, saveUsage)
		return 2
	}

	err = workspace.SaveProblem(workspaceDir, id, workspace.SaveOptions{
		Run: workspace.RunOptions{
			Timeout:    *timeout,
			IgnoreCase: *ignoreCase || *yesno,
			FloatEps:   *eps,
			Stdout:     stdout,
			Stderr:     stderr,
		},
		Stdout: stdout,
		Stderr: stderr,
	})
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	return 0
}

func runListenCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("listen", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	port := fs.Int("port", codeforces.DefaultCompanionPort, "localhost port for Competitive Companion")
	once := fs.Bool("once", false, "exit after receiving one problem or batch")

	pos, err := parseFlagsAndPositionals(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(stdout, listenUsage)
		return 0
	}
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n%s", err, listenUsage)
		return 2
	}
	if len(pos) > 0 {
		fmt.Fprintf(stderr, "error: unexpected argument %q\n%s", pos[0], listenUsage)
		return 2
	}

	cfg, err := loadConfig()
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	workspaceDir, err := requireWorkspaceDir(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	return listenCommand(workspaceDir, *port, *once, stdout, stderr)
}

// parseFlagsAndPositionals allows flags and positional arguments to appear in any order.
func parseFlagsAndPositionals(fs *flag.FlagSet, args []string) ([]string, error) {
	var positionals []string
	rest := args
	for len(rest) > 0 {
		if rest[0] == "--" {
			positionals = append(positionals, rest[1:]...)
			break
		}
		if err := fs.Parse(rest); err != nil {
			return nil, err
		}
		rem := fs.Args()
		if len(rem) == 0 {
			break
		}
		positionals = append(positionals, rem[0])
		rest = rem[1:]
	}
	return positionals, nil
}

func printCommandHelp(command string, stdout, stderr io.Writer) int {
	switch command {
	case "setup":
		fmt.Fprint(stdout, setupUsage)
	case "contest":
		fmt.Fprint(stdout, contestUsage)
	case "test":
		fmt.Fprint(stdout, testUsage)
	case "submit":
		fmt.Fprint(stdout, submitUsage)
	case "recommend":
		fmt.Fprint(stdout, recommendUsage)
	case "sync":
		fmt.Fprint(stdout, syncUsage)
	case "status":
		fmt.Fprint(stdout, statusUsage)
	case "save":
		fmt.Fprint(stdout, saveUsage)
	case "listen":
		fmt.Fprint(stdout, listenUsage)
	case "help", "version":
		fmt.Fprint(stdout, usage)
	default:
		fmt.Fprintf(stderr, "error: unknown command %q\n", command)
		return 2
	}
	return 0
}

