VERSION := $(shell cat VERSION)
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: all web build linux run test test-short test-vcan rpm docs clean

all: build

web/node_modules: web/package.json
	cd web && npm install --no-audit --no-fund
	@touch web/node_modules

# Front end into web/dist, which the binary embeds.
web: web/node_modules
	cd web && npm run build

# Native binary (on macOS it runs on the bus simulator).
build: web
	go build -trimpath -ldflags "$(LDFLAGS)" -o bin/candy ./cmd/candy

# Static binary for the Fedora box.
linux: web
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/candy-linux-amd64 ./cmd/candy

# Run locally on the simulator with can0 and can1 cabled together.
run: build
	./bin/candy -driver sim -sim-wire -data data

test:
	go test ./... -count=1

test-short:
	go test ./... -count=1 -short

# Same acceptance checks on real vcan interfaces (Linux, root).
test-vcan:
	sudo modprobe vcan
	sudo env "PATH=$$PATH" CANDY_TEST_VCAN=1 go test ./... -count=1 -p 1

rpm:
	scripts/build-rpm.sh

# Render docs/specification.md to docs/specification.pdf (needs Node and Chrome).
docs:
	scripts/build-docs.sh

clean:
	rm -rf bin dist
