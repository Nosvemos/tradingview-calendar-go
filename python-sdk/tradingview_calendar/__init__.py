"""Python / pandas bindings for the tradingview-calendar-go shared library."""

from .client import TradingViewCalendarClient

try:
    from importlib.metadata import PackageNotFoundError, version

    try:
        __version__ = version("tradingview-calendar-go")
    except PackageNotFoundError:  # running from a source checkout
        __version__ = "0.0.0+source"
except ImportError:  # pragma: no cover - Python < 3.8
    __version__ = "0.0.0+source"

__all__ = ["TradingViewCalendarClient", "__version__"]
