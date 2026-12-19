#!/usr/bin/env bash
# Installs the latest stable Go toolchain into /usr/local/go.
# Used by cibuildwheel inside the manylinux build containers.
set -euo pipefail

case "$(uname -m)" in
  x86_64) arch=amd64 ;;
  aarch64 | arm64) arch=arm64 ;;
  *) echo "unsupported architecture: $(uname -m)" >&2; exit 1 ;;
esac

version="$(curl -fsSL 'https://go.dev/VERSION?m=text' | head -n1)"
echo "Installing ${version} (linux-${arch})"
curl -fsSL "https://go.dev/dl/${version}.linux-${arch}.tar.gz" | tar -C /usr/local -xz
/usr/local/go/bin/go version
