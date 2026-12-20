# Changelog

All notable changes to this project are documented here.

## [Unreleased]

### Packaging

- The Python package is on PyPI: `pip install "tradingview-calendar-go[pandas]"`. Its metadata now declares the MIT license.

### Security

- Apache Thrift, which the Parquet export uses, is updated from 0.14.2 to 0.24.0. This fixes GHSA-wf45-q9ch-q8gh, GHSA-8wv5-x4w7-5gww and GHSA-6h9h-5c4r-fqgf.

## [0.2.0] - 2026-12-20

### Changed

- **License: the project is now MIT licensed.** v0.1.x and earlier releases were published under NCSA 1.0, which restricted commercial use. MIT applies from the next release onwards.
- The client retries 429/5xx responses with `Retry-After` support and a shared cooldown. `FetchRange` stops at the first error.
- The server streams live snapshots over SSE and WebSocket.
- CLIs gain `version`, graceful shutdown, and atomic bridge writes.
- Go dependencies updated; table output now uses tablewriter v1.

### Added

- Python wheels with the Go library bundled, built for Linux, macOS and Windows.
- Multi-arch Docker images on GHCR.
- CI with lint and a coverage report.

## [0.1.0]

- First release.

[Unreleased]: https://github.com/Nosvemos/tradingview-calendar-go/compare/v0.2.0...HEAD
[0.2.0]: https://github.com/Nosvemos/tradingview-calendar-go/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/Nosvemos/tradingview-calendar-go/releases/tag/v0.1.0
