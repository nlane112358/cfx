package codeforces

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseCompanionProblem(t *testing.T) {
	payload := `{
		"name": "A. Perfect Sandwiches",
		"url": "https://codeforces.com/contest/2276/problem/A",
		"timeLimit": 1000,
		"tests": [{"input": "1 2\r\n", "output": "3"}],
		"batch": {"id": "b1", "size": 1}
	}`
	cp, cID, idx, err := ParseCompanionProblem(strings.NewReader(payload))
	if err != nil {
		t.Fatalf("ParseCompanionProblem error: %v", err)
	}
	if cID != "2276" || idx != "A" {
		t.Fatalf("got ID %s%s, want 2276A", cID, idx)
	}
	if cp.Name != "Perfect Sandwiches" {
		t.Fatalf("got cleaned name %q, want %q", cp.Name, "Perfect Sandwiches")
	}
	if len(cp.Tests) != 1 || cp.Tests[0].Input != "1 2\n" || cp.Tests[0].Output != "3\n" {
		t.Fatalf("unexpected normalized tests: %+v", cp.Tests)
	}
}

func TestCompanionHandlerOnceBatch(t *testing.T) {
	var received []string
	doneCount := 0
	var errOut bytes.Buffer
	h := NewCompanionHandler(true, func() { doneCount++ }, func(cp CompanionProblem, contestID, index string) error {
		received = append(received, contestID+index)
		return nil
	}, &errOut)

	post := func(body string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (%s)", rec.Code, rec.Body.String())
		}
	}

	post(`{"name":"A. One","url":"https://codeforces.com/contest/2276/problem/A","tests":[],"batch":{"id":"b","size":2}}`)
	if doneCount != 0 {
		t.Fatalf("doneCount = %d after 1/2 batch items, want 0", doneCount)
	}
	post(`{"name":"B. Two","url":"https://codeforces.com/contest/2276/problem/B","tests":[],"batch":{"id":"b","size":2}}`)
	if doneCount != 1 {
		t.Fatalf("doneCount = %d after 2/2 batch items, want 1", doneCount)
	}
	if len(received) != 2 || received[0] != "2276A" || received[1] != "2276B" {
		t.Fatalf("received = %v, want [2276A 2276B]", received)
	}
}
