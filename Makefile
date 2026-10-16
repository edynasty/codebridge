VERSION ?= dev
LDFLAGS := -s -w -X main.version=$(VERSION)
PLUGIN_OUT ?= dist/codebridge-plugin.zip
GITLEAKS ?= gitleaks

.PHONY: fmt fmt-check test test-race ci vulncheck staticcheck secrets build build-daemon run-manager run-client run-doctor run-codebridged plugin plugin-web

fmt:
	gofmt -w ./cmd ./internal

fmt-check:
	@files="$$(gofmt -l ./cmd ./internal)"; \
	if [ -n "$$files" ]; then \
		echo "gofmt required:"; \
		echo "$$files"; \
		gofmt -d $$files; \
		exit 1; \
	fi

test:
	go test ./...

# The race detector requires a native cgo toolchain. Never opt into host fixtures.
test-race:
	env -u CODEBRIDGE_RUN_REAL_BROWSER_FIXTURES -u CODEBRIDGE_A20_BRIDGE \
	    -u CODEBRIDGE_RUN_KEYCHAIN_FIXTURES -u CODEBRIDGE_TEST_OMP_NATIVE \
	    -u CODEBRIDGE_RUN_P20_PHASE_C -u CODEBRIDGE_RUN_P20_PHASE_D -u CODEBRIDGE_RUN_P20_NATIVE -u CODEBRIDGE_PHASE_C_NO_KEYCHAIN_TEST_MODE \
	    -u CODEBRIDGE_CODEX_REAL_HOME CGO_ENABLED=1 go test -race ./... -count=1

# Pinned analyzers; inspect source only, never run product capabilities.
vulncheck:
	go run golang.org/x/vuln/cmd/govulncheck@v1.9.0 ./...

staticcheck:
	go run honnef.co/go/tools/cmd/staticcheck@v0.8.2 ./...

secrets:
	@test "$$('$(GITLEAKS)' version)" = "8.30.1" || { echo "gitleaks 8.30.1 is required (GITLEAKS=/path/to/verified/binary)"; exit 1; }
	"$(GITLEAKS)" git --config .gitleaks.toml --ignore-gitleaks-allow --redact=100 --no-banner --log-opts=--all .

# Local-safe, platform-native source gates only: no signing, deployment,
# provider/model execution, real Browser fixtures or external credentials.
ci:
	$(MAKE) fmt-check
	env -u CODEBRIDGE_RUN_REAL_BROWSER_FIXTURES -u CODEBRIDGE_A20_BRIDGE \
	    -u CODEBRIDGE_RUN_KEYCHAIN_FIXTURES -u CODEBRIDGE_TEST_OMP_NATIVE \
	    -u CODEBRIDGE_RUN_P20_PHASE_C -u CODEBRIDGE_RUN_P20_PHASE_D -u CODEBRIDGE_RUN_P20_NATIVE -u CODEBRIDGE_PHASE_C_NO_KEYCHAIN_TEST_MODE \
	    -u CODEBRIDGE_CODEX_REAL_HOME go test ./... -count=1
	go vet ./...
	go build ./...
	$(MAKE) build
	@out="$$(mktemp -d "$${TMPDIR:-/tmp}/codebridge-ci.XXXXXX")"; \
	trap 'rm -rf "$$out"' EXIT; \
	go run ./tools/pluginpack --mcp-url https://codebridge.example.com/mcp --app-id plugin_asdk_app_ci123 --out "$$out/codebridge-plugin.zip"

build:
	mkdir -p bin
	CGO_ENABLED=0 go build -trimpath -ldflags="$(LDFLAGS)" -o bin/codebridge-manager ./cmd/manager
	CGO_ENABLED=0 go build -trimpath -ldflags="$(LDFLAGS)" -o bin/codebridge-client ./cmd/client
	CGO_ENABLED=0 go build -trimpath -ldflags="$(LDFLAGS)" -o bin/codebridge-doctor ./cmd/doctor

# codebridged needs cgo: the Host IPC app role is verified against the live
# peer process with the Security framework (never a path or file-only check).
build-daemon:
	mkdir -p bin
	CGO_ENABLED=1 go build -trimpath -ldflags="$(LDFLAGS)" -o bin/codebridged ./cmd/codebridged

run-manager:
	go run ./cmd/manager

run-codebridged:
	CGO_ENABLED=1 go run ./cmd/codebridged run

run-client:
	go run ./cmd/client

run-doctor:
	go run ./cmd/doctor

plugin:
	@if [ -z "$(MCP_URL)" ]; then echo "MCP_URL is required, e.g. https://codebridge.example.com/mcp"; exit 2; fi
	go run ./tools/pluginpack --mcp-url "$(MCP_URL)" --out "$(PLUGIN_OUT)"

plugin-web:
	@if [ -z "$(MCP_URL)" ]; then echo "MCP_URL is required, e.g. https://codebridge.example.com/mcp"; exit 2; fi
	@if [ -z "$(APP_ID)" ]; then echo "APP_ID is required; copy the plugin_asdk_app... technical ID from ChatGPT developer mode"; exit 2; fi
	go run ./tools/pluginpack --mcp-url "$(MCP_URL)" --app-id "$(APP_ID)" --out "$(PLUGIN_OUT)"
