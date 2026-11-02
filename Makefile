.PHONY: all build generate swagger proto-lint proto-generate proto-fixtures sync-python-protocol check-python-protocol test-fixtures test test-unit test-integration test-protocol test-race e2e-uploader e2e-uploader-edf e2e-uploader-fif package-uploader package-uploader-linux package-uploader-windows bench clean fmt vet \
	script-build script-package script-server script-test script-clean script-build-windows script-package-windows script-server-windows script-test-windows script-generate-windows script-test-protocol-windows script-clean-windows

BINARY_NAME=eegdb
BUILD_DIR=bin
DATA_DIR=data
PYTHON_CLIENT_DIR?=../eegdb_client_py

ifeq ($(OS),Windows_NT)
BINARY_EXT=.exe
PS=powershell -NoProfile -ExecutionPolicy Bypass
CLEAN_CMD=$(PS) -Command "Remove-Item -Recurse -Force -ErrorAction SilentlyContinue '$(BUILD_DIR)','$(DATA_DIR)','coverage.out'"
PACKAGE_UPLOADER_TARGET=package-uploader-windows
else
BINARY_EXT=
PS=pwsh -NoProfile
CLEAN_CMD=rm -rf $(BUILD_DIR) $(DATA_DIR) coverage.out
PACKAGE_UPLOADER_TARGET=package-uploader-linux
endif

# swag version should match github.com/swaggo/swag in go.mod
SWAG_PKG := github.com/swaggo/swag/cmd/swag@v1.16.6
SWAG_DIRS := cmd/eegdb,internal/transport/httpapi,internal/application,eegdb-storage/pkg/domain,eegdb-storage/pkg/db,eegdb-storage/pkg/maintenance,eegdb-storage/pkg/quality,eegdb-storage/pkg/query
SWAG_INIT := go run $(SWAG_PKG) init -g main.go -d $(SWAG_DIRS) -o docs --parseInternal

# Default target
all: build

# Regenerate all committed generated sources.
generate: swagger proto-generate proto-fixtures

proto-lint:
	go run github.com/bufbuild/buf/cmd/buf@v1.72.0 lint

proto-generate: proto-lint
	go run github.com/bufbuild/buf/cmd/buf@v1.72.0 generate

proto-fixtures:
	go run ./cmd/gentcpfixtures

# Copy the generated Python binding and golden TCP frames to eegdb_client_py.
sync-python-protocol: proto-generate proto-fixtures
	python scripts/sync_python_protocol.py --client-dir "$(PYTHON_CLIENT_DIR)"

# Verify that the sibling Python client has the same committed artifacts.
check-python-protocol:
	python scripts/sync_python_protocol.py --client-dir "$(PYTHON_CLIENT_DIR)" --check

# Regenerate docs/docs.go, docs/swagger.json, docs/swagger.yaml from handler annotations.
swagger:
	$(SWAG_INIT)

# Build the binary from the checked-in generated sources (requires gcc for EDFlib/cgo).
build:
ifeq ($(OS),Windows_NT)
	$(PS) -Command "New-Item -ItemType Directory -Force -Path '$(BUILD_DIR)' | Out-Null; $$env:CGO_ENABLED='1'; go build -o '$(BUILD_DIR)/$(BINARY_NAME)$(BINARY_EXT)' ./cmd/eegdb"
else
	mkdir -p $(BUILD_DIR)
	CGO_ENABLED=1 go build -o $(BUILD_DIR)/$(BINARY_NAME)$(BINARY_EXT) ./cmd/eegdb
endif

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

script-build-windows:
	$(PS) -File scripts/eegdb.ps1 build

script-package-windows:
	$(PS) -File scripts/eegdb.ps1 package

script-server-windows:
	$(PS) -File scripts/eegdb.ps1 run server

script-test-windows:
	$(PS) -File scripts/eegdb.ps1 test

script-generate-windows:
	$(PS) -File scripts/eegdb.ps1 generate

script-test-protocol-windows:
	$(PS) -File scripts/eegdb.ps1 test-protocol

script-clean-windows:
	$(PS) -File scripts/eegdb.ps1 clean

# Generate testdata/*.edf and testdata/*.bdf (gitignored; required before test)
test-fixtures:
ifeq ($(OS),Windows_NT)
	$(PS) -Command "$$env:CGO_ENABLED='1'; go run ./cmd/gentestfixtures"
else
	CGO_ENABLED=1 go run ./cmd/gentestfixtures
endif

# Run all tests (requires gcc for EDFlib/cgo).
test: test-fixtures test-unit test-integration

# Run package-level unit tests without regenerating fixtures.
test-unit:
ifeq ($(OS),Windows_NT)
	$(PS) -Command "$$env:CGO_ENABLED='1'; go test -v ./cmd/... ./internal/... ./pkg/..."
else
	CGO_ENABLED=1 go test -v ./cmd/... ./internal/... ./pkg/...
endif

# Run black-box transport integration tests.
test-integration: test-fixtures
ifeq ($(OS),Windows_NT)
	$(PS) -Command "$$env:CGO_ENABLED='1'; go test -v ./tests/integration/..."
else
	CGO_ENABLED=1 go test -v ./tests/integration/...
endif

# Run the server-side TCP framing and payload tests.
test-protocol:
	go test ./internal/transport/httpapi ./internal/transport/tcpapi

# Run tests with race detector
test-race: test-fixtures
ifeq ($(OS),Windows_NT)
	$(PS) -Command "$$env:CGO_ENABLED='1'; go test -race -v ./..."
else
	CGO_ENABLED=1 go test -race -v ./...
endif

# TCP uploader round-trip (Go server + Python client; EDF + FIF)
e2e-uploader: test-fixtures
ifeq ($(OS),Windows_NT)
	$(PS) -File scripts/e2e_uploader.ps1 all
else
	./scripts/e2e_uploader.sh all
endif

e2e-uploader-edf: test-fixtures
ifeq ($(OS),Windows_NT)
	$(PS) -File scripts/e2e_uploader.ps1 edf
else
	./scripts/e2e_uploader.sh edf
endif

e2e-uploader-fif:
ifeq ($(OS),Windows_NT)
	$(PS) -File scripts/e2e_uploader.ps1 fif
else
	./scripts/e2e_uploader.sh fif
endif

# PyInstaller bundle (Linux/macOS)
package-uploader-linux:
	cd ../eegdb_client_py && chmod +x scripts/build_linux.sh && ./scripts/build_linux.sh

package-uploader: $(PACKAGE_UPLOADER_TARGET)

package-uploader-windows:
	$(PS) -File ../eegdb_client_py/scripts/build_windows.ps1

# Run benchmarks
bench:
ifeq ($(OS),Windows_NT)
	$(PS) -Command "$$env:CGO_ENABLED='1'; Push-Location eegdb-storage; try { go test -bench=. -benchmem ./pkg/sstable ./pkg/db } finally { Pop-Location }"
else
	cd eegdb-storage && CGO_ENABLED=1 go test -bench=. -benchmem ./pkg/sstable ./pkg/db
endif

bench-compression:
	@echo "usage: go run ./cmd/compare-compression /path/to/recording.edf"

# Run fuzzing (short)
fuzz:
	cd eegdb-storage && go test -fuzz=FuzzSSTable -fuzztime=1m ./pkg/sstable/

# Clean build artifacts
clean:
	$(CLEAN_CMD)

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
	@echo "Place an EDF at /path/to/file.edf and run: $(BUILD_DIR)/$(BINARY_NAME) import /path/to/file.edf --config eegdb.yaml"

run-query: build
	$(BUILD_DIR)/$(BINARY_NAME) query --study test_study --channel EEG_F3 --config eegdb.yaml

# Development helpers
dev-setup:
ifeq ($(OS),Windows_NT)
	$(PS) -Command "New-Item -ItemType Directory -Force -Path 'testdata/edf' | Out-Null"
else
	mkdir -p testdata/edf
endif
	@echo "Place EDF files in testdata/edf/ for testing"
