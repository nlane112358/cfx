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

func TestParseSampleCases(t *testing.T) {
	tests := []struct {
		name string
		html string
		want []SampleCase
	}{
		{
			name: "modern div lines preserve blank lines and indentation",
			html: `<html><body>
				<div class="sample-tests">
				  <div class="sample-test extra-class">
					<div class="input foo">
					  <div class="title">Input</div>
					  <pre><div class="test-example-line">2</div>
<div class="test-example-line"></div>
<div class="test-example-line">  abc</div></pre>
					</div>
					<div class="output bar">
					  <div class="title">Output</div>
					  <pre><div class="test-example-line">  YES</div>
<div class="test-example-line"></div>
<div class="test-example-line">NO</div></pre>
					</div>
				  </div>
				</div>
			</body></html>`,
			want: []SampleCase{
				{
					Input:  "2\n\n  abc\n",
					Output: "  YES\n\nNO\n",
				},
			},
		},
		{
			name: "classic br tags preserve double blank line and multiple samples",
			html: `<html><body>
				<div class="sample-test">
					<div class="input"><pre>3<br />1 2<br /><br />4</pre></div>
					<div class="output"><pre>7<br/></pre></div>
					<div class="input"><pre>
  hello
  world
</pre></div>
					<div class="output"><pre>ok</pre></div>
				</div>
			</body></html>`,
			want: []SampleCase{
				{Input: "3\n1 2\n\n4\n", Output: "7\n"},
				{Input: "  hello\n  world\n", Output: "ok\n"},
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
			got, err := ParseSampleCases(strings.NewReader(tc.html))
			if err != nil {
				t.Fatalf("ParseSampleCases error: %v", err)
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
}

func TestScrapeSampleCasesWithClient(t *testing.T) {
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			switch r.URL.Path {
			case "/ok":
				return httpResponse(http.StatusOK, `<div class="sample-test"><div class="input"><pre>1</pre></div><div class="output"><pre>2</pre></div></div>`), nil
			case "/cf":
				return httpResponse(http.StatusForbidden, `<html><title>Just a moment...</title></html>`), nil
			default:
				return httpResponse(http.StatusInternalServerError, ""), nil
			}
		}),
	}

	samples, err := ScrapeSampleCasesWithClient("https://example.test/ok", client)
	if err != nil || len(samples) != 1 || samples[0].Input != "1\n" || samples[0].Output != "2\n" {
		t.Fatalf("unexpected /ok result: samples=%#v err=%v", samples, err)
	}

	_, err = ScrapeSampleCasesWithClient("https://example.test/cf", client)
	if err == nil || !strings.Contains(err.Error(), "cfx listen") {
		t.Fatalf("expected Cloudflare hint for /cf, got: %v", err)
	}

	_, err = ScrapeSampleCasesWithClient("https://example.test/err", client)
	if err == nil || !strings.Contains(err.Error(), "HTTP error 500") {
		t.Fatalf("expected HTTP error 500, got: %v", err)
	}
}
