GO ?= go
PNPM ?= pnpm
BIN := bin/starm-edge

.PHONY: all build build-web build-backend dev test vet fmt clean

all: build

web/node_modules: web/package.json
	cd web && $(PNPM) install

build-web: web/node_modules
	cd web && $(PNPM) build

build-backend:
	CGO_ENABLED=0 $(GO) build -ldflags="-s -w" -o $(BIN) ./cmd/starm-edge

build: build-web build-backend

dev:
	$(GO) run ./cmd/starm-edge --admin-addr :28080 --http-addr :8081 --https-addr :8443

test:
	CGO_ENABLED=0 $(GO) test ./...

vet:
	$(GO) vet ./...

fmt:
	gofmt -w $$(find . -name '*.go' -not -path './web/*')

clean:
	rm -rf bin web/dist/assets

