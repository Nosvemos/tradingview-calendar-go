<div align="center">
  <h1>📅 tradingview-calendar-go</h1>
  <p><b>Every CPI, NFP, FOMC and PMI release since 2008, in one command.</b></p>
  <p>The TradingView economic calendar as a Go library, CLI, REST/SSE/WebSocket service, MetaTrader news filter and Python package.<br>No browser, no API key, no subscription.</p>
  <p>
    <a href="https://github.com/Nosvemos/tradingview-calendar-go/actions/workflows/ci.yml"><img src="https://github.com/Nosvemos/tradingview-calendar-go/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
    <a href="https://github.com/Nosvemos/tradingview-calendar-go/actions/workflows/ci.yml"><img src="https://img.shields.io/endpoint?url=https://raw.githubusercontent.com/Nosvemos/tradingview-calendar-go/badges/coverage.json" alt="Test coverage"></a>
    <a href="https://pkg.go.dev/github.com/Nosvemos/tradingview-calendar-go"><img src="https://pkg.go.dev/badge/github.com/Nosvemos/tradingview-calendar-go.svg" alt="Go Reference"></a>
    <a href="https://goreportcard.com/report/github.com/Nosvemos/tradingview-calendar-go"><img src="https://goreportcard.com/badge/github.com/Nosvemos/tradingview-calendar-go" alt="Go Report Card"></a>
    <a href="https://github.com/Nosvemos/tradingview-calendar-go/releases"><img src="https://img.shields.io/github/v/release/Nosvemos/tradingview-calendar-go" alt="Latest release"></a>
    <img src="https://img.shields.io/github/go-mod/go-version/Nosvemos/tradingview-calendar-go" alt="Go version">
    <a href="https://github.com/Nosvemos/tradingview-calendar-go/pkgs/container/tradingview-calendar-go"><img src="https://img.shields.io/badge/docker-ghcr.io-2496ED?logo=docker&logoColor=white" alt="Docker image"></a>
    <a href="LICENSE"><img src="https://img.shields.io/badge/license-NCSA%201.0%20(non--commercial)-orange.svg" alt="License"></a>
  </p>
  <p>
    <a href="#-quick-start">Quick start</a> ·
    <a href="#-cli">CLI</a> ·
    <a href="#-rest-sse--websocket-api">API</a> ·
    <a href="#-go-library">Go library</a> ·
    <a href="#-metatrader-4--5-news-filter">MetaTrader</a> ·
    <a href="#-python--pandas">Python</a> ·
    <a href="#-faq">FAQ</a>
  </p>
</div>

---

<p align="center">
  <img src="assets/demo.svg" alt="tvcalendar downloads 173,169 events in 13.6 seconds, then the Python package loads US high-impact releases into pandas" width="720">
</p>

<p align="center"><sub>Real output: eight years, every country and impact level, downloaded in 13.6 s on a home connection.</sub></p>

```bash
go install github.com/Nosvemos/tradingview-calendar-go/cmd/tvcalendar@latest   # CLI
docker run --rm -p 8080:8080 ghcr.io/nosvemos/tradingview-calendar-go          # REST / SSE / WebSocket API
pip install ./python-sdk                                                       # Python + pandas (from a clone, needs Go)
```

## ✨ Why this project

Most economic-calendar tools scrape HTML, need a headless browser, or hide the data behind a paid API. This one talks directly to the JSON endpoint behind TradingView's calendar page and gives you clean, typed data wherever you need it:

| You want to… | Use |
| --- | --- |
| Backtest around CPI, NFP, rate decisions | `tvcalendar download` → Parquet / CSV / JSON / Excel |
| Keep an EA out of the market during high-impact news | `tvcalendar bridge` + [`TradingViewNewsFilter.mqh`](include/TradingViewNewsFilter.mqh) |
| Get pinged on Discord / Telegram / Slack before a release | `tv-notifier` |
| Feed a dashboard or bot with live data | `tvcalendar serve` (REST + SSE + WebSocket + Prometheus metrics) |
| Store history in a database | `storage` package: SQLite, PostgreSQL, ClickHouse, InfluxDB |
| Work in pandas | CGO shared library + Python wrapper |
| Build your own thing in Go | `pkg/tvcalendar` client |

### Highlights

- **Pure HTTP.** A single static binary, with no Chrome, Selenium or Playwright.
- **Concurrent and polite.** Downloads run in parallel monthly chunks behind a shared rate limiter. Network errors, `429` and `5xx` responses are retried with jittered backoff. A `429` pauses every worker, and `Retry-After` is honoured.
- **Rich events.** Each event has `id`, `title`, `country`, `currency`, `date`, `impact`, `actual`, `forecast`, `previous`, `unit`, `indicator`, `category`, `period`, `source`, `ticker` and more, plus helpers for numeric parsing, deviation, surprise % and market bias.
- **Exports.** Snappy-compressed Apache Parquet, colour-coded Excel (with deviation and market-bias columns), CSV and JSON.
- **Live streaming.** The server polls the live feed only while clients are connected and pushes changed snapshots over Server-Sent Events and WebSocket.
- **Runs anywhere.** Prebuilt binaries for Linux, macOS and Windows (amd64/arm64), a multi-arch image on GHCR and a `docker compose` setup.

---

## 🚀 Quick start

```bash
# Install (Go 1.26+), or grab a prebuilt binary from the Releases page
go install github.com/Nosvemos/tradingview-calendar-go/cmd/tvcalendar@latest

# This week's calendar in your terminal
tvcalendar live --timezone Europe/London

# All high-impact USD & EUR events of 2024 as a styled Excel sheet
tvcalendar download -s 2024-01-01 -e 2024-12-31 --currency USD,EUR --impact High -f xlsx -o 2024.xlsx
```

Or run the API with Docker (multi-arch image: `linux/amd64`, `linux/arm64`):

```bash
docker run -d --name tvcalendar -p 8080:8080 ghcr.io/nosvemos/tradingview-calendar-go
curl "http://localhost:8080/api/v1/calendar?start=2025-01-01&end=2025-01-31&impact=high&currency=USD"

# The same image runs every command
docker run --rm ghcr.io/nosvemos/tradingview-calendar-go live --timezone UTC
```

For the API plus the alert daemon together, clone the repo and run `docker compose up -d`.

---

## 🧭 How it works

```mermaid
flowchart LR
    TV[(TradingView<br/>calendar endpoint)] -->|JSON over HTTPS| C[tvcalendar.Client<br/>rate limit · retries · monthly chunks]
    C --> CLI[tvcalendar CLI<br/>download · live · dbload]
    C --> S[REST / SSE / WebSocket server]
    C --> B[MetaTrader bridge<br/>ff_news_filter.json / .csv]
    C --> N[tv-notifier<br/>Discord · Telegram · Slack · webhook]
    C --> L[CGO shared library<br/>Python / pandas]
    CLI --> F[(Parquet · Excel · CSV · JSON · SQLite)]
    B --> EA[MT4 / MT5 Expert Advisor]
```

---

## 💻 CLI

### `download`: historical and future data

```bash
tvcalendar download --start 2017-01-01 --end 2025-01-01 --format parquet --output calendar.parquet
tvcalendar download -s 2024-01-01 -e 2025-01-01 --currency USD,EUR --impact High -f xlsx -o calendar.xlsx
tvcalendar download -s 2020-01-01 -e 2025-01-01 -f csv -o calendar.csv --concurrency 8 --timezone UTC
tvcalendar download -s 2025-01-01 -e 2025-01-31 --country US -q | jq '.[] | select(.impact=="High") | .title'
```

| Flag | Default | Description |
| --- | --- | --- |
| `-s, --start` / `-e, --end` | (required) | Date range, `YYYY-MM-DD` |
| `-f, --format` | `json` | `json`, `csv`, `parquet`, `xlsx` |
| `-o, --output` | stdout | Output file (required for Parquet and Excel) |
| `-t, --timezone` | UTC | IANA zone for event times, e.g. `America/New_York` |
| `--currency`, `--country`, `--impact` | all | Comma-separated filters, e.g. `USD,EUR`, `US,EU`, `High,Medium` |
| `-c, --concurrency` / `-r, --rate-limit` | `5` / `10` | Parallel workers / max requests per second |
| `-q, --silent` | `false` | No progress output |

### `live`: terminal dashboard

```bash
tvcalendar live                                          # print once
tvcalendar live --interval 30s --timezone America/New_York   # refresh every 30s, with a countdown to the next big release
```

### `serve`: REST / SSE / WebSocket microservice

```bash
tvcalendar serve --port 8080
```

### `dbload`: bulk import into SQLite

```bash
tvcalendar dbload --start 2020-01-01 --end 2025-01-01 --db calendar.db
```

### `tv-notifier`: alerts before releases

```bash
go install github.com/Nosvemos/tradingview-calendar-go/cmd/tv-notifier@latest

tv-notifier --discord-webhook "https://discord.com/api/webhooks/..." --min-impact High --lead-time 15m
tv-notifier --telegram-token "BOT_TOKEN" --telegram-chat "CHAT_ID" --min-impact Medium
tv-notifier --slack-webhook "https://hooks.slack.com/services/..." --generic-webhook "https://example.com/hook"
```

Alerts are de-duplicated and the cache survives restarts.

All long-running commands (`serve`, `live`, `bridge`, `download`) shut down cleanly on <kbd>Ctrl</kbd>+<kbd>C</kbd>.

---

## 🌐 REST, SSE & WebSocket API

| Endpoint | Description |
| --- | --- |
| `GET /api/v1/calendar` | Events in a date range (alias: `/api/v1/events`) |
| `GET /api/v1/live` | Current week's events |
| `GET /api/v1/stream` | Server-Sent Events: `connected`, then `update` with a snapshot whenever the live feed changes |
| `GET /api/v1/ws` | WebSocket with the same snapshots as SSE |
| `GET /api/v1/stats` | Uptime, request counters, connected clients |
| `GET /health` | Liveness and version |
| `GET /metrics` | Prometheus text format |

**`/api/v1/calendar` query parameters:** `start`, `end` (required, `YYYY-MM-DD`), `currency`, `country`, `impact` (comma-separated, case-insensitive), `offset`, `limit`.

```bash
curl "http://localhost:8080/api/v1/calendar?start=2025-01-01&end=2025-01-31&currency=USD&impact=high&limit=2"
```

```json
{
  "total": 18, "count": 2, "offset": 0, "limit": 2,
  "start": "2025-01-01", "end": "2025-01-31",
  "events": [
    { "id": "1001621109804", "title": "ISM Manufacturing PMI", "country": "US", "currency": "USD",
      "date": "2025-01-03T15:00:00Z", "impact": "High",
      "forecast": "48.4", "previous": "48.4", "actual": "49.2",
      "indicator": "ISM Manufacturing PMI", "category": "bsnss", "period": "Dec. 2024",
      "comment": "The Manufacturing ISM Report On Business is based on…", "is_all_day": false, "is_tentative": false },
    "…"
  ]
}
```

**Live updates in the browser:**

```js
const es = new EventSource("http://localhost:8080/api/v1/stream");
es.addEventListener("update", (e) => {
  const { count, events } = JSON.parse(e.data);   // { type: "snapshot", time, count, events }
  console.log(`${count} events this week`, events);
});
```

---

## 🧩 Go library

```bash
go get github.com/Nosvemos/tradingview-calendar-go
```

```go
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/Nosvemos/tradingview-calendar-go/pkg/tvcalendar"
)

func main() {
	client := tvcalendar.NewClient(
		tvcalendar.WithConcurrency(5),
		tvcalendar.WithTimeLocation(time.UTC),
		tvcalendar.WithImpactFilter(tvcalendar.ImpactHigh),
		tvcalendar.WithCurrencyFilter("USD"),
	)
	defer client.Close()

	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2024, 12, 31, 23, 59, 59, 0, time.UTC)

	events, err := client.FetchRange(context.Background(), start, end)
	if err != nil {
		log.Fatal(err)
	}

	for _, e := range events[:min(5, len(events))] {
		surprise, _ := e.Surprise() // (actual - forecast) / |forecast| * 100
		fmt.Printf("%s  %-35s actual=%-7s forecast=%-7s surprise=%+.1f%%  %s\n",
			e.Date.Format("2006-01-02 15:04"), e.Title, e.Actual, e.Forecast, surprise, e.MarketBias())
	}
}
```

**Other entry points:** `FetchDay`, `FetchWeek`, `FetchMonth`, `FetchTimeRange`, `FetchLiveFeed`, and `StreamLive(ctx, interval)`, which returns `<-chan []Event`.
**Options:** `WithRateLimit`, `WithMaxRetries`, `WithProxy` (HTTP/SOCKS5), `WithUserAgent`, `WithHTTPClient`, `WithCountryFilter`, `WithProgressCallback`.
**Helpers:** `ParseFloat("1.2M")`, `Event.ParseActual()`, `Deviation()`, `Surprise()`, `MarketBias()`, `WriteParquet`, `WriteExcel`.

More runnable programs live in [`examples/`](examples).

### Storage drivers

```go
store := storage.NewSQLiteStorage("calendar.db")
// storage.NewPostgresStorage("postgres://user:pass@localhost:5432/macro?sslmode=disable")
// storage.NewClickHouseStorage("localhost:9000", "default", "default", "")
// storage.NewInfluxDBStorage("http://localhost:8086", "TOKEN", "ORG", "BUCKET")

_ = store.Init(ctx)
_ = store.SaveEvents(ctx, events) // idempotent upserts
usd, _ := store.QueryEvents(ctx, storage.QueryFilter{Currencies: []string{"USD"}})
```

---

## 📈 MetaTrader 4 / 5 news filter

```bash
tvcalendar bridge --mt4-dir "C:/Users/<you>/AppData/Roaming/MetaQuotes/Terminal/<ID>/MQL4/Files" --min-impact High --interval 60s
```

The bridge rewrites `ff_news_filter.json` and `ff_news_filter.csv` atomically, so the EA never reads a half-written file. The include file computes time-to-release from the UTC timestamp with `TimeGMT()`, so stale data is never trusted, even if the bridge stops. Drop [`include/TradingViewNewsFilter.mqh`](include/TradingViewNewsFilter.mqh) into `MQL4/Include` or `MQL5/Include`:

```cpp
#include <TradingViewNewsFilter.mqh>
CTradingViewNewsFilter newsFilter;

void OnTick() {
    // Block trading 30 min before and 15 min after any high-impact release for this symbol's currencies
    if (newsFilter.IsNewsRestricted(_Symbol, 30, 15, "High")) return;
    // ... your trade logic
}
```

Complete sample EAs: [`examples/mql4`](examples/mql4) and [`examples/mql5`](examples/mql5).

---

## 🐍 Python / pandas

The Python package bundles the Go engine as a shared library and loads it with `ctypes`, so Python needs no Go runtime once it is installed. CI builds wheels for Linux (x86_64, aarch64), macOS (Intel, Apple Silicon) and Windows (x64).

```bash
# From a clone (needs Go 1.26+ and a C compiler for cgo)
pip install "./python-sdk[pandas]"
```

```python
from datetime import datetime
from tradingview_calendar import TradingViewCalendarClient

with TradingViewCalendarClient(timezone="UTC", impacts=["High"]) as client:
    df = client.fetch_range(datetime(2020, 1, 1), datetime(2025, 1, 1))  # pandas DataFrame
    print(df.groupby("currency").size().sort_values(ascending=False).head())
    df.to_parquet("calendar.parquet")
```

---

## ❓ FAQ

<details>
<summary><b>Do I need a TradingView account or API key?</b></summary>

No. The client uses the same public JSON endpoint that the calendar page on tradingview.com uses.
</details>

<details>
<summary><b>How far back does the data go?</b></summary>

To about 2008, and forward to every release TradingView has already scheduled.
</details>

<details>
<summary><b>I'm getting <code>429 Too Many Requests</code>.</b></summary>

The client backs off and retries automatically. If you still hit limits on very large downloads, lower `--rate-limit` or `--concurrency`, or route through a proxy with `WithProxy`.
</details>

<details>
<summary><b>Which timezone are dates in?</b></summary>

UTC by default. Pass `--timezone` / `WithTimeLocation` to convert. All-day events (holidays) are detected from the UTC timestamp, so the conversion never changes which events count as all-day.
</details>

---

## 🤝 Contributing

Issues and pull requests are welcome. See [CONTRIBUTING.md](CONTRIBUTING.md). Run `make lint test` before you open a PR.

If this project saves you time, **please ⭐ star the repo**. It helps other traders and developers find it.

[![Star History Chart](https://api.star-history.com/svg?repos=Nosvemos/tradingview-calendar-go&type=Date)](https://star-history.com/#Nosvemos/tradingview-calendar-go&Date)

---

## ⚖️ License & disclaimer

Licensed under the **Non-Commercial Source-Available License (NCSA 1.0)**. See [LICENSE](LICENSE).

- ✅ **Allowed:** personal and educational use, research, local modifications, free non-commercial redistribution.
- ❌ **Needs written permission:** commercial use, resale, SaaS/hosted APIs, bundling into commercial EAs or products.

This project is **not affiliated with, endorsed by, or sponsored by TradingView**. Calendar data belongs to its respective owners. Make sure your usage complies with TradingView's terms. Nothing here is financial advice. Trading involves risk.
