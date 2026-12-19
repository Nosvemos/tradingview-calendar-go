package tvcalendar

import (
	"context"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultEndpoint  = "https://economic-calendar.tradingview.com/events"
	defaultUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0.0.0 Safari/537.36"
)

// Client is a concurrent, rate-limited HTTP client for the TradingView economic calendar.
// A Client is safe for concurrent use by multiple goroutines.
type Client struct {
	httpClient       *http.Client
	userAgent        string
	proxyURL         string
	maxRetries       int
	rateLimit        int // Requests per second
	concurrency      int
	timeLoc          *time.Location
	impactFilter     map[Impact]bool
	currencyFilter   map[string]bool
	countryFilter    map[string]bool
	progressCallback func(current, total int)

	mu       sync.Mutex
	nextSlot time.Time // next free rate-limit slot
}

// NewClient creates and initializes a new Client with the provided options.
func NewClient(opts ...Option) *Client {
	transport := &http.Transport{
		MaxIdleConns:          100,
		MaxIdleConnsPerHost:   25,
		MaxConnsPerHost:       100,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		ForceAttemptHTTP2:     true,
	}

	c := &Client{
		httpClient: &http.Client{
			Transport: transport,
			Timeout:   15 * time.Second,
		},
		userAgent:   defaultUserAgent,
		maxRetries:  5,
		rateLimit:   10, // Default 10 req/s
		concurrency: 5,  // Default 5 concurrent workers
	}

	for _, opt := range opts {
		opt(c)
	}

	if c.proxyURL != "" {
		if parsedURL, err := url.Parse(c.proxyURL); err == nil {
			transport.Proxy = http.ProxyURL(parsedURL)
		}
	}

	return c
}

// Close gracefully releases any client resources.
func (c *Client) Close() error {
	if c.httpClient != nil {
		c.httpClient.CloseIdleConnections()
	}
	return nil
}

// waitRateLimit blocks until the next request slot is available or ctx is done.
// Slots are reserved under the lock but waited on outside of it, so concurrent
// workers queue up fairly without serialising on a sleeping mutex holder.
func (c *Client) waitRateLimit(ctx context.Context) error {
	if c.rateLimit <= 0 {
		return nil
	}
	interval := time.Second / time.Duration(c.rateLimit)

	c.mu.Lock()
	now := time.Now()
	slot := c.nextSlot
	if slot.Before(now) {
		slot = now
	}
	c.nextSlot = slot.Add(interval)
	c.mu.Unlock()

	wait := time.Until(slot)
	if wait <= 0 {
		return nil
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// cooldown pushes the shared rate-limit schedule back so that all concurrent
// workers pause after the upstream signals throttling.
func (c *Client) cooldown(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if until := time.Now().Add(d); c.nextSlot.Before(until) {
		c.nextSlot = until
	}
}

// StatusError is returned when the calendar endpoint answers with a non-200 status.
type StatusError struct {
	StatusCode int
	Status     string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("calendar endpoint responded with %s", e.Status)
}

// retryable reports whether a request that failed with this status is worth retrying.
func retryable(code int) bool {
	return code == http.StatusTooManyRequests || code == http.StatusRequestTimeout || code >= 500
}

// backoffDelay returns an exponential backoff with jitter for the given attempt (1-based).
func backoffDelay(attempt int) time.Duration {
	base := time.Duration(1<<attempt) * 150 * time.Millisecond
	return base/2 + time.Duration(rand.Int64N(int64(base/2)+1))
}

// retryAfter parses a Retry-After header expressed in seconds, capped at 30s.
func retryAfter(h http.Header) time.Duration {
	secs, err := strconv.Atoi(strings.TrimSpace(h.Get("Retry-After")))
	if err != nil || secs <= 0 {
		return 0
	}
	if secs > 30 {
		secs = 30
	}
	return time.Duration(secs) * time.Second
}

// executeRequest performs an HTTP GET request with retries and rate limiting.
// Network errors, 429 and 5xx responses are retried with jittered exponential
// backoff; other 4xx responses fail immediately.
func (c *Client) executeRequest(ctx context.Context, targetURL string) ([]byte, error) {
	maxAttempts := c.maxRetries
	if maxAttempts <= 0 {
		maxAttempts = 5
	}

	var lastErr error
	var wait time.Duration
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if attempt > 0 {
			if wait <= 0 {
				wait = backoffDelay(attempt)
			}
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil, ctx.Err()
			case <-timer.C:
			}
			wait = 0
		}

		if err := c.waitRateLimit(ctx); err != nil {
			return nil, err
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
		if err != nil {
			return nil, fmt.Errorf("failed to create request: %w", err)
		}

		req.Header.Set("User-Agent", c.userAgent)
		req.Header.Set("Origin", "https://www.tradingview.com")
		req.Header.Set("Referer", "https://www.tradingview.com/")
		req.Header.Set("Accept", "application/json, text/plain, */*")
		req.Header.Set("Accept-Language", "en-US,en;q=0.9")

		resp, err := c.httpClient.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			lastErr = fmt.Errorf("request failed (attempt %d/%d): %w", attempt+1, maxAttempts, err)
			continue
		}

		if resp.StatusCode != http.StatusOK {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
			_ = resp.Body.Close()
			statusErr := &StatusError{StatusCode: resp.StatusCode, Status: resp.Status}
			if statusErr.Status == "" {
				statusErr.Status = strconv.Itoa(resp.StatusCode)
			}
			if !retryable(resp.StatusCode) {
				return nil, statusErr
			}
			lastErr = statusErr
			wait = retryAfter(resp.Header)
			if resp.StatusCode == http.StatusTooManyRequests {
				// Throttled: back off harder and pause every worker sharing this client.
				if wait <= 0 {
					wait = time.Duration(attempt+1) * 2 * time.Second
				}
				c.cooldown(wait)
			}
			continue
		}

		body, errRead := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if errRead != nil {
			lastErr = fmt.Errorf("failed to read response body: %w", errRead)
			continue
		}

		return body, nil
	}

	return nil, fmt.Errorf("all %d attempts failed: %w", maxAttempts, lastErr)
}

// FetchTimeRange retrieves events within the specified time window in a single HTTP request.
func (c *Client) FetchTimeRange(ctx context.Context, from, to time.Time) ([]Event, error) {
	fromStr := from.UTC().Format("2006-01-02T15:04:05.000Z")
	toStr := to.UTC().Format("2006-01-02T15:04:05.000Z")

	targetURL := fmt.Sprintf("%s?from=%s&to=%s", defaultEndpoint, url.QueryEscape(fromStr), url.QueryEscape(toStr))

	data, err := c.executeRequest(ctx, targetURL)
	if err != nil {
		return nil, err
	}

	events, err := ParseJSON(data, c.timeLoc)
	if err != nil {
		return nil, err
	}

	return c.filterEvents(events), nil
}

// FetchRange downloads calendar events concurrently across any historical or future date range (e.g. 10+ years).
// It slices the range into monthly chunks, downloads them in parallel, and merges them chronologically.
func (c *Client) FetchRange(ctx context.Context, start, end time.Time) ([]Event, error) {
	if start.After(end) {
		return nil, fmt.Errorf("start date cannot be after end date")
	}

	type chunk struct {
		from time.Time
		to   time.Time
	}

	var chunks []chunk
	curr := time.Date(start.Year(), start.Month(), 1, 0, 0, 0, 0, time.UTC)
	for curr.Before(end) || curr.Equal(end) {
		chunkFrom := curr
		if chunkFrom.Before(start) {
			chunkFrom = start
		}

		nextMonth := curr.AddDate(0, 1, 0)
		chunkTo := nextMonth.Add(-time.Millisecond)
		if chunkTo.After(end) {
			chunkTo = end
		}

		chunks = append(chunks, chunk{from: chunkFrom, to: chunkTo})
		curr = nextMonth
	}

	totalChunks := len(chunks)
	if totalChunks == 0 {
		return nil, nil
	}

	type jobResult struct {
		events []Event
		err    error
	}

	// Cancel outstanding chunks as soon as one fails.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	jobsChan := make(chan chunk, totalChunks)
	resultsChan := make(chan jobResult, totalChunks)

	for _, ch := range chunks {
		jobsChan <- ch
	}
	close(jobsChan)

	workers := min(max(c.concurrency, 1), totalChunks)

	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ch := range jobsChan {
				if ctx.Err() != nil {
					return
				}
				evs, err := c.FetchTimeRange(ctx, ch.from, ch.to)
				resultsChan <- jobResult{events: evs, err: err}
			}
		}()
	}

	go func() {
		wg.Wait()
		close(resultsChan)
	}()

	// Consume results as they arrive so progress is reported in real time.
	var allEvents []Event
	seenIDs := make(map[string]struct{})
	completed := 0
	var firstErr error

	for res := range resultsChan {
		if res.err != nil {
			if firstErr == nil {
				firstErr = res.err
				cancel()
			}
			continue
		}
		if firstErr != nil {
			continue
		}
		completed++
		if c.progressCallback != nil {
			c.progressCallback(completed, totalChunks)
		}
		for _, e := range res.events {
			if e.ID != "" {
				if _, dup := seenIDs[e.ID]; dup {
					continue
				}
				seenIDs[e.ID] = struct{}{}
			}
			allEvents = append(allEvents, e)
		}
	}

	if firstErr != nil {
		return nil, fmt.Errorf("failed fetching chunk (%d/%d completed): %w", completed, totalChunks, firstErr)
	}

	sort.Slice(allEvents, func(i, j int) bool {
		if allEvents[i].Date.Equal(allEvents[j].Date) {
			return allEvents[i].Title < allEvents[j].Title
		}
		return allEvents[i].Date.Before(allEvents[j].Date)
	})

	return allEvents, nil
}

// FetchMonth retrieves all events for a given calendar month.
func (c *Client) FetchMonth(ctx context.Context, year int, month time.Month) ([]Event, error) {
	start := time.Date(year, month, 1, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 1, 0).Add(-time.Millisecond)
	return c.FetchTimeRange(ctx, start, end)
}

// FetchWeek retrieves all events for the week containing the specified date (Sunday to Saturday).
func (c *Client) FetchWeek(ctx context.Context, date time.Time) ([]Event, error) {
	daysToSunday := int(date.Weekday())
	sunday := time.Date(date.Year(), date.Month(), date.Day()-daysToSunday, 0, 0, 0, 0, time.UTC)
	saturday := sunday.AddDate(0, 0, 7).Add(-time.Millisecond)
	return c.FetchTimeRange(ctx, sunday, saturday)
}

// FetchDay retrieves all events for a single 24-hour day.
func (c *Client) FetchDay(ctx context.Context, date time.Time) ([]Event, error) {
	start := time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 0, 1).Add(-time.Millisecond)
	return c.FetchTimeRange(ctx, start, end)
}

// FetchLiveFeed retrieves the current week's upcoming and recently released events.
func (c *Client) FetchLiveFeed(ctx context.Context) ([]Event, error) {
	now := time.Now().UTC()
	return c.FetchWeek(ctx, now)
}

// StreamLive polls for live calendar events at the specified interval.
// Both channels are closed once ctx is cancelled. Sends never block past
// cancellation, so abandoning the channels after cancelling ctx does not leak
// the polling goroutine.
func (c *Client) StreamLive(ctx context.Context, interval time.Duration) (<-chan []Event, <-chan error) {
	eventsChan := make(chan []Event)
	errChan := make(chan error, 1)

	if interval <= 0 {
		interval = 30 * time.Second
	}

	go func() {
		defer close(eventsChan)
		defer close(errChan)

		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		poll := func() bool {
			events, err := c.FetchLiveFeed(ctx)
			if err != nil {
				if ctx.Err() != nil {
					return false
				}
				select {
				case errChan <- err:
				case <-ctx.Done():
					return false
				default: // drop the error if the previous one has not been read yet
				}
				return true
			}
			select {
			case eventsChan <- events:
				return true
			case <-ctx.Done():
				return false
			}
		}

		if !poll() {
			return
		}
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if !poll() {
					return
				}
			}
		}
	}()

	return eventsChan, errChan
}

func (c *Client) filterEvents(events []Event) []Event {
	if len(c.impactFilter) == 0 && len(c.currencyFilter) == 0 && len(c.countryFilter) == 0 {
		return events
	}

	filtered := make([]Event, 0, len(events))
	for _, e := range events {
		if len(c.impactFilter) > 0 && !c.impactFilter[e.Impact] {
			continue
		}
		if len(c.currencyFilter) > 0 && !c.currencyFilter[e.Currency] {
			continue
		}
		if len(c.countryFilter) > 0 && !c.countryFilter[e.Country] {
			continue
		}
		filtered = append(filtered, e)
	}

	return filtered
}
