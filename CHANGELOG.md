# Changelog

All notable changes to this project are documented here.

## [Unreleased]

### Changed

- **License: the project is now MIT licensed.** v0.1.x and earlier releases were published under NCSA 1.0, which restricted commercial use. MIT applies from the next release onwards.
- The client retries 429/5xx responses with `Retry-After` support and a shared cooldown. `FetchRange` stops at the first error.
- The server streams live snapshots over SSE and WebSocket.
- CLIs gain `version`, graceful shutdown, and atomic bridge writes.

### Added

- Python wheels with the Go library bundled, built for Linux, macOS and Windows.
- Multi-arch Docker images on GHCR.
- CI with lint and a coverage report.

## [0.1.0]

- First release.

[Unreleased]: https://github.com/Nosvemos/tradingview-calendar-go/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/Nosvemos/tradingview-calendar-go/releases/tag/v0.1.0
