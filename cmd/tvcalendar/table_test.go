package main

import (
	"bytes"
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Nosvemos/tradingview-calendar-go/pkg/tvcalendar"
)

var ansiPattern = regexp.MustCompile("\x1b\\[[0-9;]*m")

// renderLiveTable runs fetchAndPrintLive against a fixed feed and returns what
// it printed, with colours forced on or off.
func renderLiveTable(t *testing.T, color bool) string {
	t.Helper()
	feed := `{"status":"ok","result":[
		{"id":"1","title":"Non Farm Payrolls","country":"US","currency":"USD","actual":256,"forecast":160,"previous":212,"unit":"K","importance":1,"date":"2025-01-10T13:30:00Z"},
		{"id":"2","title":"Electronic Retail Card Spending MoM","country":"NZ","currency":"NZD","actual":-0.5,"forecast":0.1,"previous":-0.7,"unit":"%","importance":-1,"date":"2025-01-10T21:45:00Z"},
		{"id":"3","title":"ECB Speech","country":"EU","currency":"EUR","importance":0,"date":"2025-01-11T09:00:00Z"}
	]}`
	client := tvcalendar.NewClient(
		tvcalendar.WithHTTPClient(&http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(feed)), Header: make(http.Header)}, nil
		})}),
		tvcalendar.WithTimeLocation(time.UTC),
	)
	defer client.Close()

	var buf bytes.Buffer
	prevOut, prevColor := liveOut, colorEnabled
	liveOut, colorEnabled = &buf, func() bool { return color }
	defer func() { liveOut, colorEnabled = prevOut, prevColor }()

	fetchAndPrintLive(client)
	return buf.String()
}

// tableLines returns the bordered lines of the rendered table.
func tableLines(out string) []string {
	var lines []string
	for _, line := range strings.Split(out, "\n") {
		if strings.ContainsAny(line, "│┌├└") {
			lines = append(lines, line)
		}
	}
	return lines
}

func TestLiveTablePlainOutput(t *testing.T) {
	out := renderLiveTable(t, false)
	if strings.Contains(out, "\x1b") {
		t.Fatalf("plain output contains escape codes:\n%q", out)
	}
	for _, want := range []string{"DATE & TIME", "EVENT TITLE", "Non Farm Payrolls", "🔴 HIGH", "🟢 LOW", "┌", "┼", "└"} {
		if !strings.Contains(out, want) {
			t.Errorf("output is missing %q:\n%s", want, out)
		}
	}
	// The 35-character title is wrapped instead of widening the column.
	if strings.Contains(out, "Electronic Retail Card Spending MoM") {
		t.Errorf("long title was not wrapped:\n%s", out)
	}
}

func TestLiveTableColorOutputStaysAligned(t *testing.T) {
	out := renderLiveTable(t, true)
	for _, want := range []string{
		"\x1b[1;36mDATE & TIME\x1b[0m", // header
		"\x1b[1;32m256K\x1b[0m",        // actual beat the forecast
		"\x1b[1;31m-0.5%\x1b[0m",       // actual missed the forecast
		"\x1b[1;31m🔴 HIGH\x1b[0m",      // impact
	} {
		if !strings.Contains(out, want) {
			t.Errorf("colour output is missing %q:\n%q", want, out)
		}
	}

	// Every table line has the same visible width once colours are stripped.
	lines := tableLines(ansiPattern.ReplaceAllString(out, ""))
	if len(lines) < 5 {
		t.Fatalf("expected a rendered table, got:\n%s", out)
	}
	plain := tableLines(renderLiveTable(t, false))
	if len(plain) != len(lines) {
		t.Fatalf("colour table has %d lines, plain has %d", len(lines), len(plain))
	}
	for i := range lines {
		if lines[i] != plain[i] {
			t.Errorf("line %d differs once colours are stripped:\ncolour: %s\nplain:  %s", i, lines[i], plain[i])
		}
	}
	width := utf8.RuneCountInString(lines[0])
	if got := utf8.RuneCountInString(lines[len(lines)-1]); got != width {
		t.Errorf("bottom border has %d runes, top has %d", got, width)
	}
}

func TestUseColorHonoursNoColor(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	if useColor() {
		t.Error("useColor() = true with NO_COLOR set")
	}
	t.Setenv("NO_COLOR", "")
	// Test output is never a terminal.
	if useColor() {
		t.Error("useColor() = true when stdout is not a terminal")
	}
}
