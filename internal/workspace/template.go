package workspace

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/template"

	"cfx/internal/codeforces"
)

// TemplateData provides placeholder values when rendering solution.cpp templates.
type TemplateData struct {
	Name      string
	ID        string
	ContestID string
	Index     string
	URL       string
}

const defaultSolutionTemplate = `#include <bits/stdc++.h>
/*
- Problem: {{.Name}} [{{.ID}}]
- URL: {{.URL}}
 */

using namespace std;

// --- Type Aliases ---
using ll = long long;
using ld = long double;
using pii = pair<int, int>;
using pll = pair<ll, ll>;
using vi = vector<int>;
using vll = vector<ll>;

// --- Constants ---
constexpr int MOD = 1e9 + 7; // or 998244353
constexpr ll INF = 2e18;     // Large enough for max/min, safe from overflow
constexpr ld EPS = 1e-9;

// --- Utility Macros ---
#define all(x) begin(x), end(x)
#define sz(x) static_cast<int>((x).size())

// --- Zero-Cost Debugger ---
template<typename A, typename B>
ostream& operator<<(ostream &os, const pair<A, B> &p) { return os << '(' << p.first << ", " << p.second << ')'; }
template<typename T_container, typename T = typename enable_if<!is_same<T_container, string>::value, typename T_container::value_type>::type>
ostream& operator<<(ostream &os, const T_container &v) { os << '{'; string sep; for (const T &x : v) os << sep << x, sep = ", "; return os << '}'; }

void dbg_out() { cerr << endl; }
template<typename Head, typename... Tail>
void dbg_out(Head H, Tail... T) { cerr << ' ' << H; dbg_out(T...); }

#ifdef LOCAL
#define dbg(...) cerr << "(" << #__VA_ARGS__ << "):", dbg_out(__VA_ARGS__)
#else
#define dbg(...)
#endif

// --- Solution Logic ---
void solve() {
    // Write your logic here

}

int main() {
    // Optimize standard I/O operations for speed
    ios_base::sync_with_stdio(false);
    cin.tie(nullptr);

    int t = 1;
    cin >> t; // Comment out if the problem only has one test case
    while (t--) {
        solve();
    }

    return 0;
}
`

// FindTemplatePath searches workspaceDir and its parent directory for a user C++ template.
func FindTemplatePath(workspaceDir string) string {
	candidates := []string{
		filepath.Join(workspaceDir, ".template.cpp"),
		filepath.Join(filepath.Dir(workspaceDir), "template.cpp"),
		filepath.Join(filepath.Dir(workspaceDir), ".template.cpp"),
	}
	for _, candidate := range candidates {
		info, err := os.Stat(candidate)
		if err == nil && !info.IsDir() {
			return candidate
		}
	}
	return ""
}

// RenderTemplate loads an external template if present, or falls back to the built-in template.
func RenderTemplate(workspaceDir string, data TemplateData) (string, string, error) {
	if data.ID == "" && data.ContestID != "" && data.Index != "" {
		data.ID = data.ContestID + data.Index
	}
	if data.Name == "" {
		data.Name = "Unknown Problem"
	}

	tmplText := defaultSolutionTemplate
	source := ""
	if path := FindTemplatePath(workspaceDir); path != "" {
		raw, err := os.ReadFile(path)
		if err != nil {
			return "", "", fmt.Errorf("read template %s: %w", path, err)
		}
		tmplText = string(raw)
		source = path
	}

	tmpl, err := template.New("solution").Option("missingkey=error").Parse(tmplText)
	if err != nil {
		if source != "" {
			return "", source, fmt.Errorf("parse template %s: %w", source, err)
		}
		return "", source, fmt.Errorf("parse built-in template: %w", err)
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		if source != "" {
			return "", source, fmt.Errorf("render template %s: %w", source, err)
		}
		return "", source, fmt.Errorf("render built-in template: %w", err)
	}
	return buf.String(), source, nil
}

// WriteProblemWorkspace creates the problem directory, writes sample files, and creates solution.cpp if missing.
func WriteProblemWorkspace(workspaceDir, contestID, index, name, problemURL string, samples []codeforces.SampleCase, out io.Writer) error {
	problemDir := filepath.Join(workspaceDir, contestID, index)
	if err := os.MkdirAll(problemDir, 0755); err != nil {
		return fmt.Errorf("create directory %s: %w", problemDir, err)
	}

	if err := SaveSampleFiles(problemDir, samples); err != nil {
		return err
	}

	solutionPath := filepath.Join(problemDir, "solution.cpp")
	if _, err := os.Stat(solutionPath); os.IsNotExist(err) {
		rendered, tmplSource, err := RenderTemplate(workspaceDir, TemplateData{
			Name:      name,
			ID:        contestID + index,
			ContestID: contestID,
			Index:     index,
			URL:       problemURL,
		})
		if err != nil {
			return err
		}
		if err := os.WriteFile(solutionPath, []byte(rendered), 0644); err != nil {
			return fmt.Errorf("create solution file: %w", err)
		}
		if out != nil {
			if tmplSource != "" {
				fmt.Fprintf(out, "created solution file: %s (from %s)\n", solutionPath, tmplSource)
			} else {
				fmt.Fprintf(out, "created solution file: %s\n", solutionPath)
			}
		}
	} else if err != nil {
		return fmt.Errorf("check solution file: %w", err)
	} else if out != nil {
		fmt.Fprintf(out, "solution file already exists at: %s\n", solutionPath)
	}

	return nil
}

// SaveSampleFiles writes inN.txt and outN.txt files into problemDir.
func SaveSampleFiles(problemDir string, samples []codeforces.SampleCase) error {
	for i, sample := range samples {
		inPath := filepath.Join(problemDir, fmt.Sprintf("in%d.txt", i+1))
		outPath := filepath.Join(problemDir, fmt.Sprintf("out%d.txt", i+1))
		if err := os.WriteFile(inPath, []byte(sample.Input), 0644); err != nil {
			return fmt.Errorf("save %s: %w", filepath.Base(inPath), err)
		}
		if err := os.WriteFile(outPath, []byte(sample.Output), 0644); err != nil {
			return fmt.Errorf("save %s: %w", filepath.Base(outPath), err)
		}
	}
	return nil
}

// HasSampleFiles reports whether problemDir already contains any sample input or output files.
func HasSampleFiles(problemDir string) bool {
	for _, pattern := range []string{"in*.txt", "out*.txt", "*.in", "*.out"} {
		matches, _ := filepath.Glob(filepath.Join(problemDir, pattern))
		if len(matches) > 0 {
			return true
		}
	}
	return false
}

// ParseSolutionProblemName extracts a problem name from the header comment in solution.cpp if present.
func ParseSolutionProblemName(solutionPath string) string {
	data, err := os.ReadFile(solutionPath)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "- Problem:") {
			continue
		}
		rest := strings.TrimSpace(strings.TrimPrefix(trimmed, "- Problem:"))
		if idx := strings.LastIndex(rest, "["); idx > 0 && strings.HasSuffix(rest, "]") {
			rest = strings.TrimSpace(rest[:idx])
		}
		if rest != "" && rest != "Unknown Problem" {
			return rest
		}
	}
	return ""
}
