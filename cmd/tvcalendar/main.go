package main

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"github.com/Nosvemos/tradingview-calendar-go/pkg/bridge"
	"github.com/Nosvemos/tradingview-calendar-go/pkg/server"
	"github.com/Nosvemos/tradingview-calendar-go/pkg/storage"
	"github.com/Nosvemos/tradingview-calendar-go/pkg/tvcalendar"
	"github.com/mattn/go-isatty"
	"github.com/olekukonko/tablewriter"
	"github.com/olekukonko/tablewriter/tw"
	"github.com/spf13/cobra"
)

var (
	// Flags for download command
	startFlag       string
	endFlag         string
	formatFlag      string
	outputFlag      string
	timezoneFlag    string
	rateLimitFlag   int
	concurrencyFlag int
	currenciesFlag  string
	countriesFlag   string
	impactsFlag     string

	// Flags for serve command
	portFlag string

	// Flags for bridge command
	mt4DirFlag         string
	minImpactFlag      string
	bridgeIntervalFlag time.Duration

	// Flags for live command
	intervalFlag time.Duration
	liveTimeLoc  string

	// Flags for dbload command
	dbFlag string

	// Global silent flag
	silentFlag bool
)

// Build metadata, injected by GoReleaser via -ldflags "-X main.version=... -X main.commit=... -X main.date=...".
var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

// appCtx is cancelled on SIGINT/SIGTERM so long-running commands shut down cleanly.
var appCtx = context.Background()

// httpClientOverride lets tests route every TradingView request through a mock
// transport. It is nil in production.
var httpClientOverride *http.Client

// newClient builds a library client, applying the test override when set.
func newClient(opts ...tvcalendar.Option) *tvcalendar.Client {
	if httpClientOverride != nil {
		opts = append([]tvcalendar.Option{tvcalendar.WithHTTPClient(httpClientOverride)}, opts...)
	}
	return tvcalendar.NewClient(opts...)
}

// resolveVersion falls back to the module version embedded by `go install ...@vX.Y.Z`.
func resolveVersion() string {
	if version != "dev" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return strings.TrimPrefix(info.Main.Version, "v")
	}
	return version
}

var rootCmd = &cobra.Command{
	Use:   "tvcalendar",
	Short: "Fast, pure-HTTP TradingView economic calendar CLI and microservice",
	Long: `tvcalendar fetches, streams and exports the TradingView economic calendar:
years of macroeconomic history, live releases, REST/SSE/WebSocket APIs and a MetaTrader news-filter bridge.
No browser, no API key.`,
	SilenceUsage: true,
}

var downloadCmd = &cobra.Command{
	Use:   "download",
	Short: "Download historical and upcoming economic calendar data",
	Long: `Concurrently downloads historical economic calendar data across any date range (e.g. 10+ years)
and exports it to compact, chronologically sorted CSV, JSON, Parquet, or Excel (XLSX) files.`,
	Run: func(cmd *cobra.Command, args []string) {
		executeDownload()
	},
}

var serveCmd = &cobra.Command{
	Use:   "serve",
	Short: "Launch high-performance REST API and SSE streaming microservice",
	Long:  `Starts an embedded HTTP server exposing RESTful endpoints (/api/v1/calendar, /api/v1/live, /api/v1/stream) and live Server-Sent Events.`,
	Run: func(cmd *cobra.Command, args []string) {
		executeServe()
	},
}

var bridgeCmd = &cobra.Command{
	Use:   "bridge",
	Short: "Synchronize live news filter files for MetaTrader 4 / 5 Expert Advisors",
	Long:  `Periodically polls live economic events and publishes atomic ff_news_filter.json & ff_news_filter.csv files into your MT4/MT5 MQL Files directory for algorithmic EA news filtering.`,
	Run: func(cmd *cobra.Command, args []string) {
		executeBridge()
	},
}

var dbloadCmd = &cobra.Command{
	Use:   "dbload",
	Short: "Concurrently fetch economic events and bulk-insert into a SQLite database",
	Long:  `Downloads calendar events across a date range and inserts/updates them inside a local SQLite database using WAL mode and high-speed batch transactions.`,
	Run: func(cmd *cobra.Command, args []string) {
		executeDbLoad()
	},
}

var liveCmd = &cobra.Command{
	Use:   "live",
	Short: "Watch live economic calendar events with continuous updates",
	Long:  `Displays an interactive, real-time terminal dashboard of the current week's upcoming and recently published economic events.`,
	Run: func(cmd *cobra.Command, args []string) {
		executeLive()
	},
}

var versionCmd = &cobra.Command{
	Use:   "version",
	Short: "Print the application version",
	Run: func(cmd *cobra.Command, args []string) {
		fmt.Printf("tvcalendar %s (commit %s, built %s)\n", resolveVersion(), commit, date)
	},
}

func init() {
	// Download flags
	downloadCmd.Flags().StringVarP(&startFlag, "start", "s", "", "Start date in YYYY-MM-DD format (Required)")
	downloadCmd.Flags().StringVarP(&endFlag, "end", "e", "", "End date in YYYY-MM-DD format (Required)")
	downloadCmd.Flags().StringVarP(&formatFlag, "format", "f", "json", "Output format: 'json', 'csv', 'parquet', or 'xlsx'")
	downloadCmd.Flags().StringVarP(&outputFlag, "output", "o", "", "Output file path (defaults to stdout)")
	downloadCmd.Flags().StringVarP(&timezoneFlag, "timezone", "t", "", "Target timezone for event times (e.g. 'UTC', 'America/New_York')")
	downloadCmd.Flags().IntVarP(&rateLimitFlag, "rate-limit", "r", 10, "Maximum HTTP requests per second allowed")
	downloadCmd.Flags().IntVarP(&concurrencyFlag, "concurrency", "c", 5, "Number of concurrent downloading worker threads")
	downloadCmd.Flags().StringVar(&currenciesFlag, "currency", "", "Comma-separated currency filter (e.g. 'USD,EUR,GBP')")
	downloadCmd.Flags().StringVar(&countriesFlag, "country", "", "Comma-separated ISO country filter (e.g. 'US,EU,GB')")
	downloadCmd.Flags().StringVar(&impactsFlag, "impact", "", "Comma-separated impact filter: 'High,Medium,Low'")
	downloadCmd.Flags().BoolVarP(&silentFlag, "silent", "q", false, "Mute all logging and progress outputs")
	_ = downloadCmd.MarkFlagRequired("start")
	_ = downloadCmd.MarkFlagRequired("end")

	// Serve flags
	serveCmd.Flags().StringVarP(&portFlag, "port", "p", "8080", "Port or address to bind HTTP API server")
	serveCmd.Flags().IntVarP(&rateLimitFlag, "rate-limit", "r", 10, "Maximum requests per second allowed")
	serveCmd.Flags().IntVarP(&concurrencyFlag, "concurrency", "c", 5, "Internal worker concurrency")

	// Bridge flags
	bridgeCmd.Flags().StringVar(&mt4DirFlag, "mt4-dir", "", "Path to MetaTrader MQL4/MQL5 Files folder (Required)")
	bridgeCmd.Flags().StringVar(&minImpactFlag, "min-impact", "High", "Minimum impact level to filter ('High', 'Medium', 'Low')")
	bridgeCmd.Flags().StringVar(&currenciesFlag, "currencies", "", "Comma-separated currencies to include (e.g. 'USD,EUR,GBP')")
	bridgeCmd.Flags().DurationVar(&bridgeIntervalFlag, "interval", 1*time.Minute, "Polling synchronization frequency")
	bridgeCmd.Flags().StringVarP(&timezoneFlag, "timezone", "t", "UTC", "Timezone for exported timestamp fields")
	_ = bridgeCmd.MarkFlagRequired("mt4-dir")

	// DBLoad flags
	dbloadCmd.Flags().StringVarP(&startFlag, "start", "s", "", "Start date in YYYY-MM-DD format (Required)")
	dbloadCmd.Flags().StringVarP(&endFlag, "end", "e", "", "End date in YYYY-MM-DD format (Required)")
	dbloadCmd.Flags().StringVar(&dbFlag, "db", "tvcalendar.db", "Target SQLite database file path")
	dbloadCmd.Flags().StringVarP(&timezoneFlag, "timezone", "t", "", "Target timezone for events")
	dbloadCmd.Flags().IntVarP(&rateLimitFlag, "rate-limit", "r", 10, "Maximum HTTP requests per second allowed")
	dbloadCmd.Flags().IntVarP(&concurrencyFlag, "concurrency", "c", 5, "Number of concurrent downloading worker threads")
	dbloadCmd.Flags().BoolVarP(&silentFlag, "silent", "q", false, "Mute all logging and progress outputs")
	_ = dbloadCmd.MarkFlagRequired("start")
	_ = dbloadCmd.MarkFlagRequired("end")

	// Live flags
	liveCmd.Flags().DurationVarP(&intervalFlag, "interval", "i", 0, "Polling interval for updates (e.g., '10s', '1m'). If 0, fetches once and exits")
	liveCmd.Flags().StringVarP(&liveTimeLoc, "timezone", "t", "UTC", "Display timezone for event times")

	rootCmd.AddCommand(downloadCmd)
	rootCmd.AddCommand(serveCmd)
	rootCmd.AddCommand(bridgeCmd)
	rootCmd.AddCommand(dbloadCmd)
	rootCmd.AddCommand(liveCmd)
	rootCmd.AddCommand(versionCmd)
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	appCtx = ctx

	rootCmd.Version = resolveVersion()
	server.Version = resolveVersion()

	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func parseFilters() ([]tvcalendar.Impact, []string, []string) {
	var impacts []tvcalendar.Impact
	if impactsFlag != "" {
		for _, imp := range strings.Split(impactsFlag, ",") {
			switch strings.ToLower(strings.TrimSpace(imp)) {
			case "high":
				impacts = append(impacts, tvcalendar.ImpactHigh)
			case "medium":
				impacts = append(impacts, tvcalendar.ImpactMedium)
			case "low":
				impacts = append(impacts, tvcalendar.ImpactLow)
			case "none":
				impacts = append(impacts, tvcalendar.ImpactNone)
			}
		}
	}

	var currencies []string
	if currenciesFlag != "" {
		for _, c := range strings.Split(currenciesFlag, ",") {
			if trimmed := strings.ToUpper(strings.TrimSpace(c)); trimmed != "" {
				currencies = append(currencies, trimmed)
			}
		}
	}

	var countries []string
	if countriesFlag != "" {
		for _, cnt := range strings.Split(countriesFlag, ",") {
			if trimmed := strings.ToUpper(strings.TrimSpace(cnt)); trimmed != "" {
				countries = append(countries, trimmed)
			}
		}
	}

	return impacts, currencies, countries
}

func fetchEventsConcurrently(startDate, endDate time.Time, targetLoc *time.Location) []tvcalendar.Event {
	var clientOpts []tvcalendar.Option

	if timezoneFlag != "" && targetLoc != nil {
		clientOpts = append(clientOpts, tvcalendar.WithTimeLocation(targetLoc))
	}
	if rateLimitFlag > 0 {
		clientOpts = append(clientOpts, tvcalendar.WithRateLimit(rateLimitFlag))
	}
	if concurrencyFlag > 0 {
		clientOpts = append(clientOpts, tvcalendar.WithConcurrency(concurrencyFlag))
	}

	impacts, currencies, countries := parseFilters()
	if len(impacts) > 0 {
		clientOpts = append(clientOpts, tvcalendar.WithImpactFilter(impacts...))
	}
	if len(currencies) > 0 {
		clientOpts = append(clientOpts, tvcalendar.WithCurrencyFilter(currencies...))
	}
	if len(countries) > 0 {
		clientOpts = append(clientOpts, tvcalendar.WithCountryFilter(countries...))
	}

	if !silentFlag {
		fmt.Fprintf(os.Stderr, "Downloading calendar data via %d concurrent workers...\n", concurrencyFlag)
		clientOpts = append(clientOpts, tvcalendar.WithProgressCallback(func(current, total int) {
			if total <= 0 {
				return
			}
			pct := current * 100 / total
			barLen := 30
			filledLen := current * barLen / total
			bar := strings.Repeat("█", filledLen) + strings.Repeat("░", barLen-filledLen)
			fmt.Fprintf(os.Stderr, "\r[%s] %d%% Completed (%d/%d months)", bar, pct, current, total)
		}))
	}

	client := newClient(clientOpts...)
	defer client.Close()

	began := time.Now()
	events, err := client.FetchRange(appCtx, startDate, endDate)
	if err != nil {
		if !silentFlag {
			fmt.Fprintln(os.Stderr)
		}
		if errors.Is(err, context.Canceled) {
			log.Fatalf("Download cancelled.")
		}
		log.Fatalf("Error downloading events: %v", err)
	}

	if !silentFlag {
		fmt.Fprintf(os.Stderr, "\nFetched %d events in %s.\n", len(events), time.Since(began).Round(time.Millisecond))
	}

	return events
}

// parseDatesAndLocation validates and parses the start date, end date, and timezone location.
func parseDatesAndLocation(startStr, endStr, tzStr string) (time.Time, time.Time, *time.Location, error) {
	startDate, err := time.Parse("2006-01-02", startStr)
	if err != nil {
		return time.Time{}, time.Time{}, nil, fmt.Errorf("invalid start date %q: must be YYYY-MM-DD", startStr)
	}

	endDate, err := time.Parse("2006-01-02", endStr)
	if err != nil {
		return time.Time{}, time.Time{}, nil, fmt.Errorf("invalid end date %q: must be YYYY-MM-DD", endStr)
	}

	if startDate.After(endDate) {
		return time.Time{}, time.Time{}, nil, fmt.Errorf("error: start date cannot be after end date")
	}

	var targetLoc *time.Location
	if tzStr != "" {
		targetLoc, err = time.LoadLocation(tzStr)
		if err != nil {
			return time.Time{}, time.Time{}, nil, fmt.Errorf("failed to load timezone %q: %w", tzStr, err)
		}
	}

	return startDate, endDate, targetLoc, nil
}

// exportEvents writes the given event slice to the target output format or destination.
func exportEvents(format string, output string, events []tvcalendar.Event) error {
	format = strings.ToLower(strings.TrimSpace(format))
	if format == "parquet" {
		if output == "" {
			return fmt.Errorf("error: --output file path is required when exporting to parquet format")
		}
		return tvcalendar.WriteParquet(output, events)
	}

	if format == "xlsx" || format == "excel" {
		if output == "" {
			return fmt.Errorf("error: --output file path is required when exporting to xlsx format")
		}
		return tvcalendar.WriteExcel(events, output)
	}

	var out io.Writer = os.Stdout
	if output != "" {
		f, err := os.Create(output)
		if err != nil {
			return fmt.Errorf("failed to create output file %q: %w", output, err)
		}
		defer func() {
			_ = f.Close()
		}()
		out = f
	}

	switch format {
	case "csv":
		return writeCSV(out, events)
	case "json":
		return writeJSON(out, events)
	default:
		return fmt.Errorf("unknown output format %q: use 'json', 'csv', 'parquet', or 'xlsx'", format)
	}
}

func executeDownload() {
	startDate, endDate, targetLoc, err := parseDatesAndLocation(startFlag, endFlag, timezoneFlag)
	if err != nil {
		log.Fatalf("Parameter error: %v", err)
	}

	filteredEvents := fetchEventsConcurrently(startDate, endDate, targetLoc)

	if err := exportEvents(formatFlag, outputFlag, filteredEvents); err != nil {
		log.Fatalf("Export error: %v", err)
	}

	if !silentFlag {
		fmt.Fprintf(os.Stderr, "Successfully exported %d events.\n", len(filteredEvents))
	}
}

// createServerFromFlags builds a server instance configured with the current CLI flags.
func createServerFromFlags() *server.Server {
	addr := ":" + portFlag
	if strings.Contains(portFlag, ":") {
		addr = portFlag
	}

	cfg := server.Config{
		Addr:        addr,
		RateLimit:   rateLimitFlag,
		Concurrency: concurrencyFlag,
	}
	if httpClientOverride != nil {
		var opts []tvcalendar.Option
		if rateLimitFlag > 0 {
			opts = append(opts, tvcalendar.WithRateLimit(rateLimitFlag))
		}
		if concurrencyFlag > 0 {
			opts = append(opts, tvcalendar.WithConcurrency(concurrencyFlag))
		}
		cfg.Client = newClient(opts...)
	}
	return server.NewServer(cfg)
}

func executeServe() {
	srv := createServerFromFlags()

	addr := ":" + portFlag
	if strings.Contains(portFlag, ":") {
		addr = portFlag
	}
	base := "http://localhost" + addr
	if !strings.HasPrefix(addr, ":") {
		base = "http://" + addr
	}

	fmt.Printf("\033[1;36m================================================================================\033[0m\n")
	fmt.Printf("\033[1;32m  TRADINGVIEW-CALENDAR REST, SSE & WEBSOCKET SERVER  (v%s)\033[0m\n", resolveVersion())
	fmt.Printf("\033[1;36m================================================================================\033[0m\n")
	fmt.Printf("  • Listening on        : %s\n", base)
	fmt.Printf("  • Health Check        : GET  %s/health\n", base)
	fmt.Printf("  • Calendar API        : GET  %s/api/v1/calendar?start=YYYY-MM-DD&end=YYYY-MM-DD\n", base)
	fmt.Printf("  • Live Feed API       : GET  %s/api/v1/live\n", base)
	fmt.Printf("  • SSE Live Stream     : GET  %s/api/v1/stream\n", base)
	fmt.Printf("  • WebSocket Stream    : WS   %s/api/v1/ws\n", strings.Replace(base, "http", "ws", 1))
	fmt.Printf("  • Prometheus Metrics  : GET  %s/metrics\n", base)
	fmt.Printf("\033[1;36m================================================================================\033[0m\n")
	fmt.Println("Ready to serve requests... Press Ctrl+C to terminate.")

	errCh := make(chan error, 1)
	go func() { errCh <- srv.Start() }()

	select {
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("Server error: %v", err)
		}
	case <-appCtx.Done():
		fmt.Println("\nShutting down gracefully...")
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(ctx); err != nil {
			log.Fatalf("Shutdown error: %v", err)
		}
	}
}

// executeBridgeWithContext starts the MT4/MT5 bridge with the given context.
func executeBridgeWithContext(ctx context.Context) error {
	var currs []string
	if currenciesFlag != "" {
		for _, c := range strings.Split(currenciesFlag, ",") {
			if trimmed := strings.ToUpper(strings.TrimSpace(c)); trimmed != "" {
				currs = append(currs, trimmed)
			}
		}
	}

	imp := tvcalendar.ImpactHigh
	switch strings.ToLower(minImpactFlag) {
	case "medium":
		imp = tvcalendar.ImpactMedium
	case "low":
		imp = tvcalendar.ImpactLow
	}

	fmt.Printf("\033[1;36m================================================================================\033[0m\n")
	fmt.Printf("\033[1;32m  TRADINGVIEW-CALENDAR METATRADER 4 / 5 NEWS FILTER BRIDGE\033[0m\n")
	fmt.Printf("\033[1;36m================================================================================\033[0m\n")
	fmt.Printf("  • Target Directory    : %s\n", mt4DirFlag)
	fmt.Printf("  • Minimum Impact      : %s\n", imp)
	fmt.Printf("  • Sync Interval       : %v\n", bridgeIntervalFlag)
	if len(currs) > 0 {
		fmt.Printf("  • Currency Filter     : %s\n", strings.Join(currs, ", "))
	} else {
		fmt.Printf("  • Currency Filter     : ALL\n")
	}
	fmt.Printf("  • Published Files     : ff_news_filter.json & ff_news_filter.csv\n")
	fmt.Printf("\033[1;36m================================================================================\033[0m\n")
	fmt.Println("Bridge active and synchronizing with MT4/MT5... Press Ctrl+C to terminate.")

	var loc *time.Location
	if timezoneFlag != "" {
		l, err := time.LoadLocation(timezoneFlag)
		if err != nil {
			return fmt.Errorf("failed to load timezone %q: %w", timezoneFlag, err)
		}
		loc = l
	}

	cfg := bridge.BridgeConfig{
		OutputDir:  mt4DirFlag,
		MinImpact:  imp,
		Interval:   bridgeIntervalFlag,
		Timezone:   loc,
		Currencies: currs,
	}
	if httpClientOverride != nil {
		tz := loc
		if tz == nil {
			tz = time.UTC
		}
		cfg.Client = newClient(tvcalendar.WithTimeLocation(tz))
	}
	b := bridge.NewBridge(cfg)

	return b.Start(ctx)
}

func executeBridge() {
	if err := executeBridgeWithContext(appCtx); err != nil && !errors.Is(err, context.Canceled) {
		log.Fatalf("Bridge error: %v", err)
	}
}

func executeDbLoad() {
	startDate, endDate, targetLoc, err := parseDatesAndLocation(startFlag, endFlag, timezoneFlag)
	if err != nil {
		log.Fatalf("Parameter error: %v", err)
	}

	filteredEvents := fetchEventsConcurrently(startDate, endDate, targetLoc)

	store := storage.NewSQLiteStorage(dbFlag)
	ctx := appCtx

	if err := store.Init(ctx); err != nil {
		log.Fatalf("Failed to initialize database: %v", err)
	}
	defer store.Close()

	if err := store.SaveEvents(ctx, filteredEvents); err != nil {
		log.Fatalf("Failed to load events into database: %v", err)
	}

	if !silentFlag {
		fmt.Fprintf(os.Stderr, "Successfully imported %d events into SQLite database %q via storage SDK.\n", len(filteredEvents), dbFlag)
	}
}

func executeLive() {
	var targetLoc *time.Location
	var err error
	if liveTimeLoc != "" {
		targetLoc, err = time.LoadLocation(liveTimeLoc)
		if err != nil {
			log.Fatalf("Failed to load timezone %q: %v", liveTimeLoc, err)
		}
	}

	client := newClient(
		tvcalendar.WithTimeLocation(targetLoc),
	)
	defer client.Close()

	if intervalFlag <= 0 {
		fetchAndPrintLive(client)
		return
	}

	ticker := time.NewTicker(intervalFlag)
	defer ticker.Stop()

	fetchAndPrintLive(client)
	fmt.Printf("\nWatching economic feed every %v. Press Ctrl+C to stop...\n", intervalFlag)

	for {
		select {
		case <-appCtx.Done():
			return
		case <-ticker.C:
			fmt.Println("\n--- Updating Live Calendar ---")
			fetchAndPrintLive(client)
		}
	}
}

func fetchAndPrintLive(client *tvcalendar.Client) {
	events, err := client.FetchLiveFeed(appCtx)
	if err != nil {
		log.Printf("Error: failed to fetch live feed: %v\n", err)
		return
	}

	tzName := "UTC"
	if len(events) > 0 {
		_, offset := events[0].Date.Zone()
		tzName = fmt.Sprintf("Offset UTC%+d", offset/3600)
	}

	now := time.Now().UTC()
	var nextUpcoming *tvcalendar.Event
	var shortestDiff time.Duration

	for _, e := range events {
		if e.Impact == tvcalendar.ImpactHigh || e.Impact == tvcalendar.ImpactMedium {
			diff := e.Date.UTC().Sub(now)
			if diff > 0 {
				if nextUpcoming == nil || diff < shortestDiff {
					copyEvt := e
					nextUpcoming = &copyEvt
					shortestDiff = diff
				}
			}
		}
	}

	color := colorEnabled()
	paint := func(text string, codes ...string) string {
		if !color || len(codes) == 0 {
			return text
		}
		return "\033[" + strings.Join(codes, ";") + "m" + text + "\033[0m"
	}

	fmt.Fprintln(liveOut)
	fmt.Fprintln(liveOut, paint(fmt.Sprintf("=== TRADINGVIEW ECONOMIC CALENDAR LIVE FEED (%s) ===", tzName), ansiBold, ansiCyan))

	if nextUpcoming != nil {
		hours := int(shortestDiff.Hours())
		mins := int(shortestDiff.Minutes()) % 60
		secs := int(shortestDiff.Seconds()) % 60
		emoji := "🔴"
		if nextUpcoming.Impact == tvcalendar.ImpactMedium {
			emoji = "🟡"
		}
		fmt.Fprintf(liveOut, "%s %s %s %s in %s (at %s)\n",
			paint("  ⏳ NEXT EVENT:", ansiBold, ansiYellow),
			emoji,
			paint("["+nextUpcoming.Currency+"]", ansiBold),
			paint(nextUpcoming.Title, ansiBold, ansiWhite),
			paint(fmt.Sprintf("%02dh %02dm %02ds", hours, mins, secs), ansiBold, ansiRed),
			nextUpcoming.Date.UTC().Format("15:04 UTC"),
		)
	}

	headers := []string{"Date & Time", "Country", "Currency", "Impact", "Event Title", "Actual", "Forecast", "Previous"}
	header := make([]any, len(headers))
	for i, h := range headers {
		header[i] = paint(strings.ToUpper(h), ansiBold, ansiCyan)
	}

	table := tablewriter.NewTable(liveOut,
		// Long titles wrap onto several lines instead of stretching the table.
		tablewriter.WithRowAutoWrap(tw.WrapNormal),
		tablewriter.WithRowMaxWidth(liveTitleWidth),
		// Headers are upper-cased above; auto-formatting would also touch the
		// colour escape codes.
		tablewriter.WithHeaderAutoFormat(tw.Off),
		tablewriter.WithRendition(tw.Rendition{
			Symbols: tw.NewSymbols(tw.StyleLight),
			Borders: tw.Border{Left: tw.On, Right: tw.On, Top: tw.On, Bottom: tw.On},
			Settings: tw.Settings{
				Separators: tw.Separators{BetweenRows: tw.On, BetweenColumns: tw.On},
			},
		}),
	)
	table.Header(header...)

	for _, e := range events {
		timeStr := e.Date.Format("2006-01-02 15:04")
		if e.IsAllDay {
			timeStr = e.Date.Format("2006-01-02") + " (All Day)"
		}

		var impactStr string
		var impactCodes []string
		switch e.Impact {
		case tvcalendar.ImpactHigh:
			impactStr = "🔴 HIGH"
			impactCodes = []string{ansiBold, ansiRed}
		case tvcalendar.ImpactMedium:
			impactStr = "🟡 MEDIUM"
			impactCodes = []string{ansiBold, ansiYellow}
		case tvcalendar.ImpactLow:
			impactStr = "🟢 LOW"
			impactCodes = []string{ansiBold, ansiGreen}
		default:
			impactStr = "⚪ NONE"
			impactCodes = []string{ansiGray}
		}

		act := e.Actual
		if act == "" {
			act = "-"
		}
		forc := e.Forecast
		if forc == "" {
			forc = "-"
		}
		prev := e.Previous
		if prev == "" {
			prev = "-"
		}

		// Actual is green when it beats the forecast and red when it misses.
		var actCodes []string
		if act != "-" && forc != "-" {
			actualVal, err1 := tvcalendar.ParseFloat(act)
			forecastVal, err2 := tvcalendar.ParseFloat(forc)
			if err1 == nil && err2 == nil {
				if actualVal > forecastVal {
					actCodes = []string{ansiBold, ansiGreen}
				} else if actualVal < forecastVal {
					actCodes = []string{ansiBold, ansiRed}
				}
			}
		}

		if err := table.Append(
			timeStr,
			paint(e.Country, ansiBold),
			paint(e.Currency, ansiBold, ansiHiCyan),
			paint(impactStr, impactCodes...),
			paint(e.Title, ansiBold),
			paint(act, actCodes...),
			forc,
			prev,
		); err != nil {
			log.Printf("Error: failed to add table row: %v\n", err)
			return
		}
	}

	if err := table.Render(); err != nil {
		log.Printf("Error: failed to render table: %v\n", err)
	}
	fmt.Fprintln(liveOut)
}

// liveTitleWidth is the widest a live table cell may grow before wrapping.
const liveTitleWidth = 30

// SGR codes used by the live table.
const (
	ansiBold   = "1"
	ansiRed    = "31"
	ansiGreen  = "32"
	ansiYellow = "33"
	ansiCyan   = "36"
	ansiWhite  = "37"
	ansiGray   = "90"
	ansiHiCyan = "96"
)

// liveOut is where the live dashboard is written; tests swap it for a buffer.
var liveOut io.Writer = os.Stdout

// colorEnabled decides whether the live dashboard uses colours; tests override it.
var colorEnabled = useColor

// useColor reports whether the live table should use terminal colours: stdout
// must be a terminal and NO_COLOR (https://no-color.org) must be unset or empty.
func useColor() bool {
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	fd := os.Stdout.Fd()
	return isatty.IsTerminal(fd) || isatty.IsCygwinTerminal(fd)
}

func writeCSV(w io.Writer, events []tvcalendar.Event) error {
	writer := csv.NewWriter(w)
	defer writer.Flush()

	err := writer.Write([]string{"id", "title", "country", "currency", "date", "impact", "forecast", "previous", "actual", "unit", "category", "indicator", "source"})
	if err != nil {
		return err
	}

	for _, e := range events {
		err = writer.Write([]string{
			e.ID,
			e.Title,
			e.Country,
			e.Currency,
			e.Date.Format(time.RFC3339),
			string(e.Impact),
			e.Forecast,
			e.Previous,
			e.Actual,
			e.Unit,
			e.Category,
			e.Indicator,
			e.Source,
		})
		if err != nil {
			return err
		}
	}
	writer.Flush()
	return writer.Error()
}

func writeJSON(w io.Writer, events []tvcalendar.Event) error {
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	return encoder.Encode(events)
}
