package bridge

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Nosvemos/tradingview-calendar-go/pkg/tvcalendar"
)

// BridgeConfig holds parameters for syncing TradingView calendar news with MT4/MT5 terminals.
type BridgeConfig struct {
	// OutputDir is the MetaTrader "MQL4/Files" or "MQL5/Files" directory.
	OutputDir string
	// MinImpact is the lowest impact level written to the filter files (default High).
	MinImpact tvcalendar.Impact
	// Interval is the polling frequency (default 1 minute).
	Interval time.Duration
	// Timezone is applied to fetched events (default UTC). Exported timestamps are always UTC.
	Timezone *time.Location
	// Currencies optionally restricts output to these currency codes.
	Currencies []string
	// Client overrides the upstream calendar client (useful for tests and custom transports).
	Client *tvcalendar.Client

	// Deprecated: unused, kept for source compatibility.
	Cookie string
	// Deprecated: unused, kept for source compatibility.
	Headless bool
}

// NewsFilterPayload represents the JSON contract ingested by MetaTrader Expert Advisors.
type NewsFilterPayload struct {
	LastUpdatedUTC string          `json:"last_updated_utc"`
	NextEvent      *UpcomingEvent  `json:"next_event,omitempty"`
	Events         []UpcomingEvent `json:"events"`
}

// UpcomingEvent represents a lightweight event item formatted for MT4/MT5 EA parsing.
type UpcomingEvent struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Currency    string `json:"currency"`
	DateUTC     string `json:"date_utc"`
	Timestamp   int64  `json:"timestamp"`
	MinutesLeft int    `json:"minutes_left"`
	Impact      string `json:"impact"`
	Forecast    string `json:"forecast"`
	Previous    string `json:"previous"`
}

// Bridge periodically fetches live economic events and publishes atomic news filter files for MT4/MT5.
type Bridge struct {
	cfg    BridgeConfig
	client *tvcalendar.Client
}

// NewBridge creates a new MetaTrader news filter bridge instance.
func NewBridge(cfg BridgeConfig) *Bridge {
	if cfg.Interval <= 0 {
		cfg.Interval = 1 * time.Minute
	}
	if cfg.MinImpact == "" {
		cfg.MinImpact = tvcalendar.ImpactHigh
	}
	if cfg.Timezone == nil {
		cfg.Timezone = time.UTC
	}

	client := cfg.Client
	if client == nil {
		client = tvcalendar.NewClient(tvcalendar.WithTimeLocation(cfg.Timezone))
	}

	return &Bridge{
		cfg:    cfg,
		client: client,
	}
}

// SyncOnce fetches live feed events, filters them, and atomically writes json and csv files.
func (b *Bridge) SyncOnce(ctx context.Context) error {
	events, err := b.client.FetchLiveFeed(ctx)
	if err != nil {
		return fmt.Errorf("failed to fetch live feed for MT4/MT5 bridge: %w", err)
	}

	now := time.Now().UTC()
	var upcoming []UpcomingEvent
	var nextEvt *UpcomingEvent

	currFilter := make(map[string]bool)
	for _, c := range b.cfg.Currencies {
		currFilter[strings.ToUpper(strings.TrimSpace(c))] = true
	}

	for _, e := range events {
		// Filter currency
		if len(currFilter) > 0 && !currFilter[strings.ToUpper(e.Currency)] {
			continue
		}

		// Filter impact
		if !isImpactEligible(e.Impact, b.cfg.MinImpact) {
			continue
		}

		evtTime := e.Date.UTC()
		diff := evtTime.Sub(now)
		mins := int(diff.Minutes())

		// Only include events occurring between -60 minutes (recent) to +7 days ahead
		if mins < -60 || mins > 7*24*60 {
			continue
		}

		ue := UpcomingEvent{
			ID:          e.ID,
			Title:       e.Title,
			Currency:    e.Currency,
			DateUTC:     evtTime.Format("2006-01-02 15:04:05"),
			Timestamp:   evtTime.Unix(),
			MinutesLeft: mins,
			Impact:      string(e.Impact),
			Forecast:    e.Forecast,
			Previous:    e.Previous,
		}

		upcoming = append(upcoming, ue)

		if mins >= 0 {
			if nextEvt == nil || ue.Timestamp < nextEvt.Timestamp {
				copyNext := ue
				nextEvt = &copyNext
			}
		}
	}

	payload := NewsFilterPayload{
		LastUpdatedUTC: now.Format("2006-01-02 15:04:05"),
		NextEvent:      nextEvt,
		Events:         upcoming,
	}

	if err := b.writeAtomicFiles(payload); err != nil {
		return fmt.Errorf("failed to write MT4/MT5 news files: %w", err)
	}

	return nil
}

// Start runs the periodic synchronization loop until the context is canceled.
func (b *Bridge) Start(ctx context.Context) error {
	if err := b.SyncOnce(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "[Bridge Warning] Initial sync failed: %v\n", err)
	}

	interval := b.cfg.Interval
	if interval <= 0 {
		interval = 1 * time.Minute
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			_ = b.client.Close()
			return ctx.Err()
		case <-ticker.C:
			if err := b.SyncOnce(ctx); err != nil {
				fmt.Fprintf(os.Stderr, "[Bridge Warning] Periodic sync failed: %v\n", err)
			}
		}
	}
}

func (b *Bridge) writeAtomicFiles(payload NewsFilterPayload) error {
	if b.cfg.OutputDir == "" {
		b.cfg.OutputDir = "."
	}
	if err := os.MkdirAll(b.cfg.OutputDir, 0o755); err != nil {
		return err
	}

	// 1. JSON file
	jsonData, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	if err := writeFileAtomic(filepath.Join(b.cfg.OutputDir, "ff_news_filter.json"), jsonData); err != nil {
		return err
	}

	// 2. CSV file (for MT4 EAs that lack a native JSON parser)
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"Currency", "MinutesLeft", "Impact", "Timestamp", "Title", "Forecast", "Previous"})
	for _, e := range payload.Events {
		_ = w.Write([]string{
			e.Currency,
			strconv.Itoa(e.MinutesLeft),
			e.Impact,
			strconv.FormatInt(e.Timestamp, 10),
			e.Title,
			e.Forecast,
			e.Previous,
		})
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(b.cfg.OutputDir, "ff_news_filter.csv"), buf.Bytes())
}

// writeFileAtomic writes data to a temp file in the same directory and renames it
// over path, so readers (the EA) never observe a half-written file. os.Rename
// replaces an existing destination atomically on both POSIX and Windows.
func writeFileAtomic(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func isImpactEligible(actual, target tvcalendar.Impact) bool {
	weight := map[tvcalendar.Impact]int{
		tvcalendar.ImpactHigh:   3,
		tvcalendar.ImpactMedium: 2,
		tvcalendar.ImpactLow:    1,
		tvcalendar.ImpactNone:   0,
	}
	return weight[actual] >= weight[target]
}
