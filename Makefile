.PHONY: all build build-dll build-so wheel test race cover lint fmt clean

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

all: lint test build

build:
	go build -trimpath -ldflags "$(LDFLAGS)" -o tvcalendar ./cmd/tvcalendar
	go build -trimpath -ldflags "$(LDFLAGS)" -o tv-notifier ./cmd/tv-notifier

build-dll:
	go build -buildmode=c-shared -o libtvcalendar.dll ./pkg/bindings

build-so:
	go build -buildmode=c-shared -o libtvcalendar.so ./pkg/bindings

# Python wheel with the Go library bundled (needs Go + a C compiler)
wheel:
	python -m pip wheel ./python-sdk --no-deps -w dist

test:
	go test ./...

race:
	go test -race ./...

cover:
	go test -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out | tail -n 1

lint:
	@test -z "$$(gofmt -l .)" || (echo "Run 'make fmt' on:" && gofmt -l . && exit 1)
	go vet ./...
	go run honnef.co/go/tools/cmd/staticcheck@v0.8.2 ./...

fmt:
	gofmt -w .

clean:
	rm -f tvcalendar tvcalendar.exe tv-notifier tv-notifier.exe libtvcalendar.dll libtvcalendar.h libtvcalendar.so coverage.out
