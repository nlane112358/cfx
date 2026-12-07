package codeforces

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"golang.org/x/net/html"
)

const maxPageBytes = 5 << 20

// ScrapeSampleCases fetches a Codeforces problem page and extracts sample inputs/outputs.
func ScrapeSampleCases(url string) ([]SampleCase, error) {
	return ScrapeSampleCasesWithClient(url, &http.Client{Timeout: 15 * time.Second})
}

// ScrapeSampleCasesWithClient fetches a Codeforces problem page using the supplied HTTP client.
func ScrapeSampleCasesWithClient(url string, client *http.Client) ([]SampleCase, error) {
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxPageBytes))
	if err != nil {
		return nil, err
	}

	if isCloudflareChallenge(resp.StatusCode, bodyBytes) {
		return nil, fmt.Errorf("blocked by Cloudflare/anti-bot check (HTTP %d); use 'cfx listen' with Competitive Companion instead", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP error %d when fetching problem page", resp.StatusCode)
	}

	return ParseSampleCases(bytes.NewReader(bodyBytes))
}

func isCloudflareChallenge(statusCode int, body []byte) bool {
	if statusCode == http.StatusForbidden || statusCode == http.StatusServiceUnavailable {
		return true
	}
	lower := strings.ToLower(string(body))
	return strings.Contains(lower, "cf-browser-verification") ||
		strings.Contains(lower, "challenge-platform") ||
		(strings.Contains(lower, "just a moment...") && strings.Contains(lower, "cloudflare"))
}

// ParseSampleCases parses sample input/output blocks from Codeforces problem HTML.
func ParseSampleCases(r io.Reader) ([]SampleCase, error) {
	doc, err := html.Parse(r)
	if err != nil {
		return nil, err
	}

	var samples []SampleCase
	var traverseHTML func(*html.Node)
	traverseHTML = func(n *html.Node) {
		if hasClass(n, "sample-test") {
			samples = append(samples, parseSampleTestBlock(n)...)
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			traverseHTML(c)
		}
	}

	traverseHTML(doc)
	return samples, nil
}

func hasClass(n *html.Node, className string) bool {
	if n == nil || n.Type != html.ElementNode {
		return false
	}
	for _, attr := range n.Attr {
		if attr.Key == "class" {
			for _, tok := range strings.Fields(attr.Val) {
				if tok == className {
					return true
				}
			}
		}
	}
	return false
}

func parseSampleTestBlock(sampleTestNode *html.Node) []SampleCase {
	var inputs []string
	var outputs []string

	var collectAll func(*html.Node)
	collectAll = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "div" {
			if hasClass(n, "input") {
				inputs = append(inputs, extractPreText(n))
				return
			}
			if hasClass(n, "output") {
				outputs = append(outputs, extractPreText(n))
				return
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			collectAll(c)
		}
	}

	collectAll(sampleTestNode)

	limit := min(len(inputs), len(outputs))
	cases := make([]SampleCase, 0, limit)
	for i := 0; i < limit; i++ {
		cases = append(cases, SampleCase{
			Input:  inputs[i],
			Output: outputs[i],
		})
	}
	return cases
}

func extractPreText(n *html.Node) string {
	pre := findPreTag(n)
	if pre == nil {
		return ""
	}

	var raw string
	if hasDirectDivChild(pre) {
		raw = extractDivLines(pre)
	} else {
		raw = extractInlineText(pre)
	}

	return normalizeSampleText(raw)
}

func findPreTag(node *html.Node) *html.Node {
	if node.Type == html.ElementNode && node.Data == "pre" {
		return node
	}
	for c := node.FirstChild; c != nil; c = c.NextSibling {
		if res := findPreTag(c); res != nil {
			return res
		}
	}
	return nil
}

func hasDirectDivChild(pre *html.Node) bool {
	for c := pre.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && c.Data == "div" {
			return true
		}
	}
	return false
}

func extractDivLines(pre *html.Node) string {
	var lines []string
	for c := pre.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && c.Data == "div" {
			line := strings.ReplaceAll(extractInlineText(c), "\r\n", "\n")
			line = strings.TrimRight(line, "\n")
			lines = append(lines, line)
		} else if c.Type == html.ElementNode && c.Data == "br" {
			lines = append(lines, "")
		} else if c.Type == html.TextNode && strings.TrimSpace(c.Data) != "" {
			lines = append(lines, strings.Trim(c.Data, "\r\n"))
		}
	}
	return strings.Join(lines, "\n")
}

func extractInlineText(node *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "br" {
			b.WriteByte('\n')
			return
		}
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	for c := node.FirstChild; c != nil; c = c.NextSibling {
		walk(c)
	}
	return b.String()
}

func normalizeSampleText(raw string) string {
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
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}

