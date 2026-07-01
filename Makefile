.PHONY: all build codec-shared swagger vendor-wavpack test test-race e2e-uploader e2e-uploader-edf e2e-uploader-fif package-uploader-linux bench clean fmt vet \
	script-build script-package script-server script-test script-clean

BINARY_NAME=eegdb
BUILD_DIR=bin
DATA_DIR=data

ifeq ($(OS),Windows_NT)
CODEC_SHARED=$(BUILD_DIR)/eegdbcodec.dll
else
UNAME_S := $(shell uname -s)
ifeq ($(UNAME_S),Darwin)
CODEC_SHARED=$(BUILD_DIR)/libeegdbcodec.dylib
else
CODEC_SHARED=$(BUILD_DIR)/libeegdbcodec.so
endif
endif

# swag version should match github.com/swaggo/swag in go.mod
SWAG_PKG := github.com/swaggo/swag/cmd/swag@v1.16.6
SWAG_INIT := go run $(SWAG_PKG) init -g cmd/eegdb/main.go -o docs --parseDependency --parseInternal

# Default target
all: build

# Regenerate docs/docs.go, docs/swagger.json, docs/swagger.yaml from handler annotations
swagger:
	$(SWAG_INIT)

# Fetch WavPack C headers (gitignored under pkg/compress/wavpacknative/vendor/)
vendor-wavpack:
	@chmod +x scripts/setup-wavpack-vendor.sh
	@./scripts/setup-wavpack-vendor.sh

# Build the binary (refreshes Swagger docs first; requires gcc for EDFlib/cgo)
build: vendor-wavpack swagger
	@mkdir -p $(BUILD_DIR)
	CGO_ENABLED=1 go build -o $(BUILD_DIR)/$(BINARY_NAME) ./cmd/eegdb

# Build the optional Go codec shared library used by the Python downloader.
codec-shared:
	@mkdir -p $(BUILD_DIR)
	CGO_ENABLED=1 go build -buildmode=c-shared -o $(CODEC_SHARED) ./cmd/eegdb-codec

# Build / package / run via scripts/eegdb.sh
script-build:
	./scripts/eegdb.sh build

script-package:
	./scripts/eegdb.sh package

script-server:
	./scripts/eegdb.sh run server

script-test:
	./scripts/eegdb.sh test

script-clean:
	./scripts/eegdb.sh clean

# Generate testdata/*.edf and testdata/*.bdf (gitignored; required before test)
test-fixtures:
	CGO_ENABLED=1 go run ./cmd/gentestfixtures

# Run tests (requires gcc for EDFlib/cgo)
test: test-fixtures
	CGO_ENABLED=1 go test -v ./...

# Run tests with race detector
test-race: test-fixtures
	CGO_ENABLED=1 go test -race -v ./...

# TCP uploader round-trip (Go server + Python client; EDF + FIF)
e2e-uploader: test-fixtures
	./scripts/e2e_uploader.sh all

e2e-uploader-edf: test-fixtures
	./scripts/e2e_uploader.sh edf

e2e-uploader-fif:
	./scripts/e2e_uploader.sh fif

# PyInstaller bundle (Linux/macOS)
package-uploader-linux:
	cd python_client/eegdb_uploader && chmod +x scripts/build_linux.sh && ./scripts/build_linux.sh

# Run benchmarks
bench:
	CGO_ENABLED=1 go test -bench=. -benchmem ./pkg/compress ./pkg/sstable ./pkg/db

bench-compression:
	@echo "usage: go run ./cmd/compare-compression /path/to/recording.edf"

# Run fuzzing (short)
fuzz:
	go test -fuzz=FuzzSSTable -fuzztime=1m ./pkg/sstable/

# Clean build artifacts
clean:
	rm -rf $(BUILD_DIR) $(DATA_DIR) coverage.out

# Format code
fmt:
	go fmt ./...

# Run linter
vet:
	go vet ./...

# Generate coverage report
coverage:
	go test -coverprofile=coverage.out ./...
	go tool cover -html=coverage.out -o coverage.html

# Install dependencies
deps:
	go mod tidy
	go mod download

# Run the CLI (example)
run-import: build
	@echo "Place an EDF at /path/to/file.edf and run: $(BUILD_DIR)/$(BINARY_NAME) -config eegdb.yaml -import-edf /path/to/file.edf"

run-query: build
	$(BUILD_DIR)/$(BINARY_NAME) -config eegdb.yaml -query -study test_study -channel EEG_F3

# Development helpers
dev-setup:
	mkdir -p testdata/edf
	@echo "Place EDF files in testdata/edf/ for testing"
