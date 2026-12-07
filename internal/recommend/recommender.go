package recommend

import (
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"cfx/internal/codeforces"
	"cfx/internal/problem"
)

// Options controls problem recommendation filtering, sorting, and output.
type Options struct {
	Handle       string
	Tag          string
	RatingSpec   string
	Limit        int
	Sort         string
	IncludeLocal bool
	WorkspaceDir string
	Client       *codeforces.Client
	Seed         uint64
	Stdout       io.Writer
	Stderr       io.Writer
}

type candidate struct {
	problem     codeforces.Problem
	solvedCount int
	inWorkspace bool
}

// ParseRatingRange parses a single rating ("1400") or inclusive range ("1200-1500").
func ParseRatingRange(spec string) (int, int, error) {
	trimmed := strings.TrimSpace(spec)
	if trimmed == "" {
		return 0, 0, fmt.Errorf("rating filter must not be empty")
	}
	if lowStr, highStr, ok := strings.Cut(trimmed, "-"); ok {
		low, err1 := strconv.Atoi(strings.TrimSpace(lowStr))
		high, err2 := strconv.Atoi(strings.TrimSpace(highStr))
		if err1 != nil || err2 != nil || low <= 0 || high <= 0 || low > high {
			return 0, 0, fmt.Errorf("invalid rating range %q; use e.g. '1400' or '1200-1500'", spec)
		}
		return low, high, nil
	}
	val, err := strconv.Atoi(trimmed)
	if err != nil || val <= 0 {
		return 0, 0, fmt.Errorf("invalid rating %q; use e.g. '1400' or '1200-1500'", spec)
	}
	return val, val, nil
}

// RecommendProblems filters, ranks, and prints recommended Codeforces problems.
func RecommendProblems(opts Options) error {
	if opts.Stdout == nil {
		opts.Stdout = os.Stdout
	}
	if opts.Stderr == nil {
		opts.Stderr = os.Stderr
	}
	if opts.Client == nil {
		opts.Client = codeforces.NewClient()
	}
	if opts.Limit <= 0 {
		opts.Limit = 10
	}
	if opts.Sort == "" {
		opts.Sort = "popular"
	}
	switch opts.Sort {
	case "popular", "solved", "random", "newest":
	default:
		return fmt.Errorf("invalid sort mode %q (choose popular, solved, random, or newest)", opts.Sort)
	}

	if opts.Handle == "" && opts.RatingSpec == "" {
		return fmt.Errorf("missing Codeforces handle; pass <HANDLE>, set CFX_HANDLE, or specify --rating")
	}

	var targetMin, targetMax int
	if opts.RatingSpec != "" {
		var err error
		targetMin, targetMax, err = ParseRatingRange(opts.RatingSpec)
		if err != nil {
			return err
		}
	}

	var cfStates map[string]string
	if opts.Handle != "" {
		fmt.Fprintf(opts.Stdout, "fetching user info for %s...\n", opts.Handle)
		rating, err := opts.Client.FetchUserRating(opts.Handle)
		if err != nil {
			return err
		}
		if rating == 0 {
			rating = 800
			fmt.Fprintln(opts.Stdout, "notice: user is unrated, defaulting rating baseline to 800.")
		} else {
			fmt.Fprintf(opts.Stdout, "current rating: %d\n", rating)
		}
		if opts.RatingSpec == "" {
			targetMin = max(800, rating)
			targetMax = targetMin + 200
		}

		fmt.Fprintln(opts.Stdout, "fetching submission history...")
		cfStates, err = opts.Client.FetchUserSubmissions(opts.Handle)
		if err != nil {
			fmt.Fprintf(opts.Stderr, "warning: could not fetch submission history (%v)\n", err)
		}
	}

	localSet := loadLocalProblemSet(opts.WorkspaceDir, opts.Stderr)

	problemSet, err := opts.Client.LoadOrFetchProblemSet(opts.Stdout, opts.Stderr)
	if err != nil {
		return err
	}
	statsMap := codeforces.StatsMap(problemSet.ProblemStatistics)

	candidates, skippedLocal := filterCandidates(problemSet.Problems, statsMap, cfStates, localSet, targetMin, targetMax, opts.Tag, opts.IncludeLocal)

	seed := opts.Seed
	if seed == 0 {
		seed = uint64(time.Now().UnixNano())
	}
	selected := selectCandidates(candidates, opts.Limit, opts.Sort, seed)

	fmt.Fprintf(opts.Stdout, "\nrecommending problems (rating %d-%d", targetMin, targetMax)
	if opts.Tag != "" {
		fmt.Fprintf(opts.Stdout, ", tag %q", opts.Tag)
	}
	fmt.Fprintf(opts.Stdout, ", sort %s):\n\n", opts.Sort)

	for _, c := range selected {
		p := c.problem
		localMark := ""
		if c.inWorkspace {
			localMark = " [in workspace]"
		}
		fmt.Fprintf(opts.Stdout, "[%d%s] %s (rating: %d, solved: %d) [%s]%s\n",
			p.ContestID, p.Index, p.Name, p.Rating, c.solvedCount, strings.Join(p.Tags, ", "), localMark)
		fmt.Fprintf(opts.Stdout, "  https://codeforces.com/contest/%d/problem/%s\n", p.ContestID, p.Index)
	}

	if len(selected) == 0 {
		fmt.Fprintln(opts.Stdout, "no recommendations found matching criteria.")
	}
	if skippedLocal > 0 && !opts.IncludeLocal {
		fmt.Fprintf(opts.Stdout, "\n(skipped %d problem(s) already in workspace; pass --include-local to show)\n", skippedLocal)
	}
	return nil
}

func loadLocalProblemSet(workspaceDir string, warnOut io.Writer) map[string]bool {
	set := make(map[string]bool)
	if workspaceDir == "" {
		return set
	}
	locals, err := problem.DiscoverLocalProblems(workspaceDir)
	if err != nil {
		if warnOut != nil {
			fmt.Fprintf(warnOut, "warning: could not scan workspace %s: %v\n", workspaceDir, err)
		}
		return set
	}
	for _, lp := range locals {
		set[problem.KeyStrings(lp.ContestID, lp.Index)] = true
	}
	return set
}

func filterCandidates(
	problems []codeforces.Problem,
	statsMap map[string]int,
	cfStates map[string]string,
	localSet map[string]bool,
	targetMin, targetMax int,
	tagFilter string,
	includeLocal bool,
) ([]candidate, int) {
	var out []candidate
	skippedLocal := 0
	for _, p := range problems {
		if p.Rating < targetMin || p.Rating > targetMax {
			continue
		}
		key := problem.Key(p.ContestID, p.Index)
		if cfStates[key] == "solved" {
			continue
		}
		inWS := localSet[key]
		if inWS && !includeLocal {
			skippedLocal++
			continue
		}
		if tagFilter != "" && !hasTag(p.Tags, tagFilter) {
			continue
		}
		out = append(out, candidate{
			problem:     p,
			solvedCount: statsMap[key],
			inWorkspace: inWS,
		})
	}
	return out, skippedLocal
}

func hasTag(tags []string, filter string) bool {
	for _, t := range tags {
		if strings.EqualFold(t, filter) {
			return true
		}
	}
	return false
}

func selectCandidates(candidates []candidate, limit int, sortMode string, seed uint64) []candidate {
	if len(candidates) == 0 || limit <= 0 {
		return nil
	}
	cp := make([]candidate, len(candidates))
	copy(cp, candidates)

	switch sortMode {
	case "newest":
		if len(cp) > limit {
			return cp[:limit]
		}
		return cp
	case "solved":
		sortByPopularity(cp)
		if len(cp) > limit {
			return cp[:limit]
		}
		return cp
	case "random":
		rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
		rng.Shuffle(len(cp), func(i, j int) {
			cp[i], cp[j] = cp[j], cp[i]
		})
		if len(cp) > limit {
			return cp[:limit]
		}
		return cp
	default: // "popular": weighted sampling without replacement from top popular pool
		sortByPopularity(cp)
		poolSize := min(len(cp), max(limit*5, 40))
		pool := cp[:poolSize]
		rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
		return weightedSample(pool, min(limit, len(pool)), rng)
	}
}

func sortByPopularity(candidates []candidate) {
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].solvedCount != candidates[j].solvedCount {
			return candidates[i].solvedCount > candidates[j].solvedCount
		}
		if candidates[i].problem.ContestID != candidates[j].problem.ContestID {
			return candidates[i].problem.ContestID > candidates[j].problem.ContestID
		}
		return candidates[i].problem.Index < candidates[j].problem.Index
	})
}

func weightedSample(pool []candidate, k int, rng *rand.Rand) []candidate {
	remaining := make([]candidate, len(pool))
	copy(remaining, pool)
	selected := make([]candidate, 0, k)

	for len(selected) < k && len(remaining) > 0 {
		var totalWeight int64
		for _, c := range remaining {
			totalWeight += int64(max(1, c.solvedCount))
		}
		pick := rng.Int64N(totalWeight)
		var acc int64
		chosenIdx := len(remaining) - 1
		for i, c := range remaining {
			acc += int64(max(1, c.solvedCount))
			if pick < acc {
				chosenIdx = i
				break
			}
		}
		selected = append(selected, remaining[chosenIdx])
		remaining = append(remaining[:chosenIdx], remaining[chosenIdx+1:]...)
	}
	return selected
}

