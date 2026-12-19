package tvcalendar

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func jsonResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Status:     http.StatusText(status),
		Body:       io.NopCloser(bytes.NewBufferString(body)),
		Header:     make(http.Header),
	}
}

func TestClientDoesNotRetryClientErrors(t *testing.T) {
	var attempts atomic.Int32
	client := NewClient(
		WithHTTPClient(newMockHTTPClient(func(*http.Request) (*http.Response, error) {
			attempts.Add(1)
			return jsonResponse(http.StatusNotFound, "not found"), nil
		})),
		WithMaxRetries(5),
		WithRateLimit(1000),
	)

	_, err := client.FetchDay(context.Background(), time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC))
	if err == nil {
		t.Fatal("expected error for 404 response")
	}
	var statusErr *StatusError
	if !errors.As(err, &statusErr) || statusErr.StatusCode != http.StatusNotFound {
		t.Fatalf("expected *StatusError with 404, got %v", err)
	}
	if got := attempts.Load(); got != 1 {
		t.Fatalf("expected exactly 1 attempt for a non-retryable status, got %d", got)
	}
}

func TestClientRetriesTooManyRequests(t *testing.T) {
	var attempts atomic.Int32
	client := NewClient(
		WithHTTPClient(newMockHTTPClient(func(*http.Request) (*http.Response, error) {
			if attempts.Add(1) == 1 {
				resp := jsonResponse(http.StatusTooManyRequests, "")
				resp.Header.Set("Retry-After", "1")
				return resp, nil
			}
			return jsonResponse(http.StatusOK, `{"status":"ok","result":[]}`), nil
		})),
		WithRateLimit(1000),
	)

	if _, err := client.FetchDay(context.Background(), time.Now()); err != nil {
		t.Fatalf("expected retry after 429 to succeed, got %v", err)
	}
	if got := attempts.Load(); got != 2 {
		t.Fatalf("expected 2 attempts, got %d", got)
	}
}

func TestFetchRangeReportsProgressAndStopsOnError(t *testing.T) {
	var calls atomic.Int32
	client := NewClient(
		WithHTTPClient(newMockHTTPClient(func(req *http.Request) (*http.Response, error) {
			calls.Add(1)
			return jsonResponse(http.StatusBadRequest, "bad"), nil
		})),
		WithConcurrency(1),
		WithRateLimit(100), // 10ms between requests leaves time for cancellation to land
	)

	start := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2024, 12, 31, 0, 0, 0, 0, time.UTC) // 60 monthly chunks
	if _, err := client.FetchRange(context.Background(), start, end); err == nil {
		t.Fatal("expected FetchRange to fail")
	}
	if got := calls.Load(); got > 2 {
		t.Fatalf("expected remaining chunks to be cancelled after the first failure, got %d requests", got)
	}
}

func TestFetchRangeProgressCallback(t *testing.T) {
	var mu sync.Mutex
	var progress []int
	client := NewClient(
		WithHTTPClient(newMockHTTPClient(func(*http.Request) (*http.Response, error) {
			return jsonResponse(http.StatusOK, `{"status":"ok","result":[]}`), nil
		})),
		WithConcurrency(3),
		WithRateLimit(1000),
		WithProgressCallback(func(current, total int) {
			mu.Lock()
			defer mu.Unlock()
			if total != 6 {
				t.Errorf("expected total 6, got %d", total)
			}
			progress = append(progress, current)
		}),
	)

	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2024, 6, 30, 0, 0, 0, 0, time.UTC)
	if _, err := client.FetchRange(context.Background(), start, end); err != nil {
		t.Fatal(err)
	}
	if len(progress) != 6 {
		t.Fatalf("expected 6 progress callbacks, got %v", progress)
	}
	for i, p := range progress {
		if p != i+1 {
			t.Fatalf("expected monotonically increasing progress, got %v", progress)
		}
	}
}

func TestRateLimitHonoursContext(t *testing.T) {
	client := NewClient(WithRateLimit(1))
	// Consume the first slot, so the next one is ~1s away.
	if err := client.waitRateLimit(context.Background()); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	began := time.Now()
	if err := client.waitRateLimit(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context deadline error, got %v", err)
	}
	if elapsed := time.Since(began); elapsed > 500*time.Millisecond {
		t.Fatalf("rate limiter ignored context cancellation (waited %v)", elapsed)
	}
}

func TestStreamLiveStopsWhenAbandoned(t *testing.T) {
	client := NewClient(
		WithHTTPClient(newMockHTTPClient(func(*http.Request) (*http.Response, error) {
			return jsonResponse(http.StatusOK, `{"status":"ok","result":[]}`), nil
		})),
		WithRateLimit(1000),
	)

	ctx, cancel := context.WithCancel(context.Background())
	events, _ := client.StreamLive(ctx, 10*time.Millisecond)
	// Never read from events: the goroutine is blocked on send and must exit on cancel.
	time.Sleep(30 * time.Millisecond)
	cancel()

	select {
	case _, ok := <-events:
		if ok {
			// A pending value may still be delivered; the channel must close right after.
			if _, ok := <-events; ok {
				t.Fatal("expected events channel to close after cancellation")
			}
		}
	case <-time.After(time.Second):
		t.Fatal("StreamLive goroutine did not exit after cancellation")
	}
}

func TestParseJSONAllDayIndependentOfTimezone(t *testing.T) {
	payload := []byte(`{"status":"ok","result":[
		{"id":"1","title":"Bank Holiday","country":"GB","currency":"GBP","importance":-1,"category":"gov","date":"2025-05-05T00:00:00Z"},
		{"id":"2","title":"Retail Sales","country":"US","currency":"USD","importance":0,"date":"2025-05-05T04:00:00Z"}
	]}`)

	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skip("tzdata not available")
	}
	events, err := ParseJSON(payload, ny)
	if err != nil {
		t.Fatal(err)
	}
	if !events[0].IsAllDay {
		t.Error("midnight-UTC holiday should be all-day regardless of display timezone")
	}
	if events[1].IsAllDay {
		t.Error("an event at local midnight (04:00 UTC) must not be flagged all-day")
	}
}
