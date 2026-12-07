package codeforces

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func httpResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Body:       io.NopCloser(strings.NewReader(body)),
		Header:     make(http.Header),
	}
}

func TestScrapeSampleCases(t *testing.T) {
	tests := []struct {
		name string
		html string
		want []SampleCase
	}{
		{
			name: "modern div lines",
			html: `<html><body>
				<div class="sample-tests">
				  <div class="sample-test">
					<div class="input">
					  <div class="title">Input</div>
					  <pre><div class="test-example-line">2</div>
<div class="test-example-line">abc</div></pre>
					</div>
					<div class="output">
					  <div class="title">Output</div>
					  <pre><div class="test-example-line">YES</div>
<div class="test-example-line">NO</div></pre>
					</div>
				  </div>
				</div>
				<script src="/cdn-cgi/challenge-platform/scripts/jsd/main.js"></script>
			</body></html>`,
			want: []SampleCase{
				{
					Input:  "2\nabc\n",
					Output: "YES\nNO\n",
				},
			},
		},
		{
			name: "classic br tags and multiple samples",
			html: `<html><body>
				<div class="sample-test">
					<div class="input"><pre>3<br />1 2<br />4</pre></div>
					<div class="output"><pre>7<br/></pre></div>
					<div class="input"><pre>hello<br/>world</pre></div>
					<div class="output"><pre>ok</pre></div>
				</div>
			</body></html>`,
			want: []SampleCase{
				{Input: "3\n1 2\n4\n", Output: "7\n"},
				{Input: "hello\nworld\n", Output: "ok\n"},
			},
		},
		{
			name: "no sample test block",
			html: `<html><body><div>nothing here</div></body></html>`,
			want: nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{
				Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
					return httpResponse(http.StatusOK, tc.html), nil
				}),
			}
			got, err := scrapeSampleCases("https://example.test/problem", client)
			if err != nil {
				t.Fatalf("scrapeSampleCases error: %v", err)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("got %d samples %#v, want %d %#v", len(got), got, len(tc.want), tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Errorf("sample[%d] = %#v, want %#v", i, got[i], tc.want[i])
				}
			}
		})
	}

	errClient := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return httpResponse(http.StatusInternalServerError, ""), nil
		}),
	}
	if _, err := scrapeSampleCases("https://example.test/err", errClient); err == nil || !strings.Contains(err.Error(), "HTTP error 500") {
		t.Fatalf("expected HTTP error 500, got: %v", err)
	}
}
