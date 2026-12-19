package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"testing"
	"time"
)

// TestMain routes every client the CLI builds through http.DefaultClient's
// transport, which individual tests replace with a mock. Without a mock the
// request fails instead of reaching the real TradingView endpoint.
func TestMain(m *testing.M) {
	httpClientOverride = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if rt := http.DefaultClient.Transport; rt != nil {
			return rt.RoundTrip(req)
		}
		return nil, errors.New("test made a network request without a mock transport")
	})}
	os.Exit(m.Run())
}

// withAppContext swaps the global application context for the duration of a
// test and cancels it after d, emulating Ctrl+C.
func withAppContext(t *testing.T, d time.Duration) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(d, cancel)
	prev := appCtx
	appCtx = ctx
	t.Cleanup(func() {
		cancel()
		appCtx = prev
	})
}

func mockLiveTransport() {
	mockJSON := `{"status":"ok","result":[{"id":"1","title":"NFP","country":"US","currency":"USD","importance":1,"date":"2025-01-10T13:30:00Z"}]}`
	http.DefaultClient.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(bytes.NewBufferString(mockJSON)),
			Header:     make(http.Header),
		}, nil
	})
}

func runWithDeadline(t *testing.T, name string, d time.Duration, fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn()
	}()
	select {
	case <-done:
	case <-time.After(d):
		t.Fatalf("%s did not return after the application context was cancelled", name)
	}
}

func TestExecuteServeShutsDownOnCancel(t *testing.T) {
	withAppContext(t, 300*time.Millisecond)
	prev := portFlag
	portFlag = "127.0.0.1:0"
	t.Cleanup(func() { portFlag = prev })

	runWithDeadline(t, "executeServe", 15*time.Second, executeServe)
}

func TestExecuteBridgeStopsOnCancel(t *testing.T) {
	mockLiveTransport()
	withAppContext(t, 200*time.Millisecond)

	mt4DirFlag = t.TempDir()
	bridgeIntervalFlag = 50 * time.Millisecond
	timezoneFlag = "UTC"
	t.Cleanup(func() {
		mt4DirFlag = ""
		timezoneFlag = ""
	})

	runWithDeadline(t, "executeBridge", 10*time.Second, executeBridge)
}

func TestExecuteBridgeRejectsBadTimezone(t *testing.T) {
	mt4DirFlag = t.TempDir()
	timezoneFlag = "Not/AZone"
	t.Cleanup(func() {
		mt4DirFlag = ""
		timezoneFlag = ""
	})

	if err := executeBridgeWithContext(context.Background()); err == nil {
		t.Fatal("expected an error for an invalid timezone")
	}
}

func TestExecuteLiveWatchLoopStopsOnCancel(t *testing.T) {
	mockLiveTransport()
	withAppContext(t, 250*time.Millisecond)

	intervalFlag = 50 * time.Millisecond
	liveTimeLoc = "UTC"
	t.Cleanup(func() { intervalFlag = 0 })

	runWithDeadline(t, "executeLive", 10*time.Second, executeLive)
}
