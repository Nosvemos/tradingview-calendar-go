"""Offline smoke test for a built wheel: loads the bundled library and creates a client."""

import tradingview_calendar
from tradingview_calendar import TradingViewCalendarClient

with TradingViewCalendarClient(rate_limit=5, concurrency=2, timezone="UTC", impacts=["High"]) as client:
    assert client.handle > 0, "InitClient returned an invalid handle"

print("tradingview_calendar", tradingview_calendar.__version__, "OK")
