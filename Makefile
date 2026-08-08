.PHONY: build test lint install clean

BIN_EXT := $(if $(filter windows,$(shell go env GOOS)),.exe,)

build:
	go build -o bin/wcl-cli$(BIN_EXT) ./cmd/wcl-cli

test:
	go test ./...

lint:
	golangci-lint run

install:
	go install ./cmd/wcl-cli

clean:
	rm -rf bin/

build-mcp:
	go build -o bin/wcl-mcp$(BIN_EXT) ./cmd/wcl-mcp

install-mcp:
	go install ./cmd/wcl-mcp

build-all: build build-mcp
