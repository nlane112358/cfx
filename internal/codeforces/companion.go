package codeforces

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"cfx/internal/problem"
)

const DefaultCompanionPort = 10043

type CompanionTest struct {
	Input  string `json:"input"`
	Output string `json:"output"`
}

type CompanionBatch struct {
	ID   string `json:"id"`
	Size int    `json:"size"`
}

// CompanionProblem represents the JSON payload sent by the Competitive Companion browser extension.
type CompanionProblem struct {
	Name        string          `json:"name"`
	Group       string          `json:"group"`
	URL         string          `json:"url"`
	Interactive bool            `json:"interactive"`
	MemoryLimit int             `json:"memoryLimit"`
	TimeLimit   int             `json:"timeLimit"`
	Tests       []CompanionTest `json:"tests"`
	Batch       CompanionBatch  `json:"batch"`
}

// ParseCompanionProblem decodes a Competitive Companion payload and extracts the Codeforces contest ID and index.
func ParseCompanionProblem(r io.Reader) (CompanionProblem, string, string, error) {
	var cp CompanionProblem
	if err := json.NewDecoder(io.LimitReader(r, 10<<20)).Decode(&cp); err != nil {
		return CompanionProblem{}, "", "", fmt.Errorf("decode Competitive Companion JSON: %w", err)
	}
	contestID, index, ok := problem.ParseProblemURL(cp.URL)
	if !ok {
		return CompanionProblem{}, "", "", fmt.Errorf("could not extract Codeforces problem ID from URL %q", cp.URL)
	}
	cp.Name = CleanCompanionName(cp.Name, index)
	for i := range cp.Tests {
		cp.Tests[i].Input = ensureTrailingNewline(normalizeNewlines(cp.Tests[i].Input))
		cp.Tests[i].Output = ensureTrailingNewline(normalizeNewlines(cp.Tests[i].Output))
	}
	return cp, contestID, index, nil
}

// CleanCompanionName strips a leading "<index>. " prefix added by Codeforces problem titles.
func CleanCompanionName(rawName, index string) string {
	trimmed := strings.TrimSpace(rawName)
	if trimmed == "" {
		return "Unknown Problem"
	}
	prefix := strings.ToUpper(strings.TrimSpace(index)) + ". "
	if len(trimmed) > len(prefix) && strings.EqualFold(trimmed[:len(prefix)], prefix) {
		return strings.TrimSpace(trimmed[len(prefix):])
	}
	return trimmed
}

func normalizeNewlines(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}

func ensureTrailingNewline(s string) string {
	if s == "" || strings.HasSuffix(s, "\n") {
		return s
	}
	return s + "\n"
}

// SampleCases converts Competitive Companion tests to SampleCase slices.
func (cp CompanionProblem) SampleCases() []SampleCase {
	cases := make([]SampleCase, 0, len(cp.Tests))
	for _, t := range cp.Tests {
		cases = append(cases, SampleCase{
			Input:  t.Input,
			Output: t.Output,
		})
	}
	return cases
}

// Listen starts an HTTP server for Competitive Companion payloads on addr (for example "127.0.0.1:10043").
// When once is true, Listen shuts down after receiving one problem (or one complete batch when batch.size > 1).
func Listen(ctx context.Context, addr string, once bool, handler func(CompanionProblem, string, string) error, out, errOut io.Writer) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", addr, err)
	}
	return ServeCompanion(ctx, ln, once, handler, out, errOut)
}

// NewCompanionHandler builds an HTTP handler for Competitive Companion payloads.
func NewCompanionHandler(once bool, onDone func(), handler func(CompanionProblem, string, string) error, errOut io.Writer) http.Handler {
	var mu sync.Mutex
	batches := make(map[string]int)

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		cp, contestID, index, err := ParseCompanionProblem(r.Body)
		if err != nil {
			if errOut != nil {
				fmt.Fprintf(errOut, "warning: ignoring payload: %v\n", err)
			}
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		mu.Lock()
		handleErr := handler(cp, contestID, index)
		batchDone := false
		if once {
			if cp.Batch.ID != "" && cp.Batch.Size > 1 {
				batches[cp.Batch.ID]++
				if batches[cp.Batch.ID] >= cp.Batch.Size {
					batchDone = true
				}
			} else {
				batchDone = true
			}
		}
		mu.Unlock()

		if handleErr != nil {
			if errOut != nil {
				fmt.Fprintf(errOut, "error setting up [%s%s]: %v\n", contestID, index, handleErr)
			}
			http.Error(w, handleErr.Error(), http.StatusInternalServerError)
			return
		}

		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
		if batchDone && onDone != nil {
			onDone()
		}
	})
	return mux
}

// ServeCompanion serves Competitive Companion payloads on an existing listener.
func ServeCompanion(ctx context.Context, ln net.Listener, once bool, handler func(CompanionProblem, string, string) error, out, errOut io.Writer) error {
	doneCh := make(chan struct{})
	var closeOnce sync.Once
	signalDone := func() {
		closeOnce.Do(func() { close(doneCh) })
	}

	srv := &http.Server{
		Handler:           NewCompanionHandler(once, signalDone, handler, errOut),
		ReadHeaderTimeout: 5 * time.Second,
	}

	if out != nil {
		fmt.Fprintf(out, "listening for Competitive Companion on http://%s ...\n", ln.Addr().String())
	}

	errCh := make(chan error, 1)
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		errCh <- nil
	}()

	select {
	case <-ctx.Done():
	case <-doneCh:
	case err := <-errCh:
		return err
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
	return <-errCh
}
