# Security Policy

## Supported versions

Security fixes go into the latest release. Please upgrade before you report an issue.

## Reporting a vulnerability

**Do not open a public issue for security problems.**

Report vulnerabilities privately through GitHub's [private vulnerability reporting](https://github.com/Nosvemos/tradingview-calendar-go/security/advisories/new). Please include:

- the affected component (library, `tvcalendar serve`, `tv-notifier`, bridge, bindings),
- steps to reproduce or a proof of concept,
- the impact you expect.

You should get an acknowledgement within a few days.

## Deployment notes

`tvcalendar serve` sends permissive CORS headers and has no authentication. It is meant for local or trusted networks. Put it behind a reverse proxy with authentication before you expose it publicly.
