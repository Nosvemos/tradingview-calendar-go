# tradingview-calendar-go for Python

TradingView's economic calendar from Python and pandas, from 2008 to today plus scheduled future releases. The wheel bundles the Go engine from [tradingview-calendar-go](https://github.com/Nosvemos/tradingview-calendar-go) as a shared library, so there is nothing else to install.

```bash
pip install "tradingview-calendar-go[pandas]"
```

```python
from datetime import datetime
from tradingview_calendar import TradingViewCalendarClient

with TradingViewCalendarClient(timezone="UTC", impacts=["High"], currencies=["USD"]) as client:
    df = client.fetch_range(datetime(2024, 1, 1), datetime(2024, 12, 31))  # pandas DataFrame
    print(df[["date", "title", "actual", "forecast", "previous"]].head())

    live = client.fetch_live_feed(as_dataframe=False)  # list of dicts
```

Without the `pandas` extra, use `as_dataframe=False` to get plain lists of dicts.

Wheels are built for Linux (x86_64, aarch64), macOS (Intel, Apple Silicon) and Windows (x64).

## License

[MIT](https://github.com/Nosvemos/tradingview-calendar-go/blob/main/LICENSE). Calendar data comes from TradingView and is subject to its terms. Not affiliated with TradingView. Not financial advice.
