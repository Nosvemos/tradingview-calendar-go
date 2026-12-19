# Contributing

Thanks for helping improve **tradingview-calendar-go**! Bug reports, docs fixes, new exporters/storage drivers and EA improvements are all welcome.

## Development setup

```bash
git clone https://github.com/Nosvemos/tradingview-calendar-go.git
cd tradingview-calendar-go
go test ./...
```

Requirements: Go 1.26+. The race detector (`make race`) and the CGO bindings (`make build-so` / `make build-dll`) need a C compiler.

## Before opening a pull request

```bash
make fmt     # gofmt -w .
make lint    # gofmt check + go vet + staticcheck
make test    # go test ./...
make race    # optional, needs CGO
```

- Keep changes focused: one fix or feature per PR.
- Add or update tests for behaviour changes. Tests must not depend on the live TradingView endpoint. Use a mock `http.RoundTripper` via `tvcalendar.WithHTTPClient` (see `pkg/tvcalendar/client_test.go`).
- Update `README.md` when you change flags, endpoints or public APIs.
- Use clear, imperative commit messages (`Add ClickHouse batch size option`).

## Reporting bugs

Please use the bug report template and include the command you ran, the version (`tvcalendar version`), your OS, and the full error output.

## License of contributions

By contributing, you agree that your contributions are licensed under the project's [NCSA 1.0 license](LICENSE).
