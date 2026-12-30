VERSION ?= dev
LDFLAGS := -s -w -X main.version=$(VERSION)
PLUGIN_OUT ?= dist/codebridge-plugin.zip
PLUGIN_V1_OUT ?= dist/codebridge-plugin-v1-1.0.5.zip
PLUGIN_V2_OUT ?= dist/codebridge-plugin-v2-1.0.17.zip
UNIFIED_VERSION ?= 1.0.24
UNIFIED_APP_ID ?= asdk_app_6aebba6fa8c88191bcaec58a39ff7bcf
PLUGIN_UNIFIED_OUT ?= dist/codebridge-unified-$(UNIFIED_VERSION).tar.gz
GEMINI_SKILLS_OUT ?= dist/codebridge-gemini-skills-$(UNIFIED_VERSION).zip
GITLEAKS ?= gitleaks

.PHONY: fmt fmt-check test test-race ci vulncheck staticcheck secrets build build-hub build-daemon build-daemon-linux-amd64 build-daemon-linux-arm64 build-hub-all run-manager run-client run-doctor run-codebridged plugin plugin-web plugin-v1 plugin-v2 plugin-unified gemini-skills release-packages verify-plugin-v1 verify-plugin-v2 apps-status apps-cleanup deploy-macos prune-macos-history test-chrome-ext pack-chrome-ext deploy-chrome-ext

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
	CGO_ENABLED=0 go build -trimpath -ldflags="$(LDFLAGS)" -o bin/codebridge-hub ./cmd/hub

build-hub:
	mkdir -p bin
	CGO_ENABLED=0 go build -trimpath -ldflags="$(LDFLAGS)" -o bin/codebridge-hub ./cmd/hub

# codebridged needs cgo: the Host IPC app role is verified against the live
# peer process with the Security framework (never a path or file-only check).
build-daemon:
	mkdir -p bin
	CGO_ENABLED=1 go build -trimpath -ldflags="$(LDFLAGS)" -o bin/codebridged ./cmd/codebridged

# Cross-compile static headless Linux daemons (no CGO required).
build-daemon-linux-amd64:
	mkdir -p dist
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="$(LDFLAGS)" -o dist/codebridged-linux-amd64 ./cmd/codebridged

build-daemon-linux-arm64:
	mkdir -p dist
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags="$(LDFLAGS)" -o dist/codebridged-linux-arm64 ./cmd/codebridged

# Cross-compile static standalone codebridge-hub binaries for Linux, Windows, and macOS.
build-hub-all:
	mkdir -p dist/hub
	CGO_ENABLED=0 GOOS=linux   GOARCH=amd64 go build -trimpath -ldflags="$(LDFLAGS)" -o dist/hub/codebridge-hub-linux-amd64       ./cmd/hub
	CGO_ENABLED=0 GOOS=linux   GOARCH=arm64 go build -trimpath -ldflags="$(LDFLAGS)" -o dist/hub/codebridge-hub-linux-arm64       ./cmd/hub
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="$(LDFLAGS)" -o dist/hub/codebridge-hub-windows-amd64.exe ./cmd/hub
	CGO_ENABLED=0 GOOS=darwin  GOARCH=arm64 go build -trimpath -ldflags="$(LDFLAGS)" -o dist/hub/codebridge-hub-darwin-arm64      ./cmd/hub
	CGO_ENABLED=0 GOOS=darwin  GOARCH=amd64 go build -trimpath -ldflags="$(LDFLAGS)" -o dist/hub/codebridge-hub-darwin-amd64      ./cmd/hub
	@cd dist/hub && (shasum -a 256 codebridge-hub-* > SHA256SUMS.txt 2>/dev/null || sha256sum codebridge-hub-* > SHA256SUMS.txt)
	@ls -lh dist/hub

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

plugin-v1:
	@if [ "$(APP_ID)" != "asdk_app_6ab63d167fbc819180d2386919fa3370" ] && [ "$(APP_ID)" != "plugin_asdk_app_6ab63d167fbc819180d2386919fa3370" ]; then echo "APP_ID must be the registered V1 app ID"; exit 2; fi
	@if [ -z "$(MCP_URL)" ]; then echo "MCP_URL is required, e.g. https://mcp.example.com/mcp"; exit 2; fi
	go run ./tools/pluginpack --package-dir deploy/agent-plugin --mcp-url "$(MCP_URL)" --app-id "$(APP_ID)" --out "$(PLUGIN_V1_OUT)"

plugin-v2:
	@if [ "$(APP_ID)" != "asdk_app_6acecc3b5d488191912cbdf8414eacf2" ] && [ "$(APP_ID)" != "plugin_asdk_app_6acecc3b5d488191912cbdf8414eacf2" ]; then echo "APP_ID must be the registered V2 app ID"; exit 2; fi
	@if [ -z "$(MCP_URL)" ]; then echo "MCP_URL is required, e.g. https://mcp.example.com/mcp"; exit 2; fi
	go run ./tools/pluginpack --package-dir deploy/agent-plugin-v2 --mcp-url "$(MCP_URL)" --app-id "$(APP_ID)" --out "$(PLUGIN_V2_OUT)"

plugin-unified:
	go run ./tools/pluginpack --mode unified --package-dir deploy/agent-plugin-v2 --app-id "$(UNIFIED_APP_ID)" --version "$(UNIFIED_VERSION)" --out "$(PLUGIN_UNIFIED_OUT)"

gemini-skills:
	go run ./tools/pluginpack --mode gemini-skills --package-dir deploy/agent-plugin-v2 --version "$(UNIFIED_VERSION)" --out "$(GEMINI_SKILLS_OUT)"

release-packages: plugin-unified gemini-skills
	@ls -lh "$(PLUGIN_UNIFIED_OUT)" "$(GEMINI_SKILLS_OUT)"

verify-plugin-v1:
	go test ./tools/pluginpack
	bash deploy/agent-plugin/scripts/verify-plugin.sh

verify-plugin-v2:
	go test ./tools/pluginpack
	bash deploy/agent-plugin-v2/scripts/verify-plugin.sh "$(PLUGIN_V2_OUT)"

# Read-only: lists explicit stale bundles, their signatures/versions, running
# state and operational references. Never moves files.
apps-status:
	bash desktop/macos/Building/cleanup-stale-apps.sh

# Quarantines only the reviewed explicit list, re-verifies the formal app and
# daemon, then purges that batch. Requires APPLY=1.
apps-cleanup:
	@if [ "$(APPLY)" != "1" ]; then echo "set APPLY=1 to quarantine and purge the reviewed stale bundles"; exit 2; fi
	bash desktop/macos/Building/cleanup-stale-apps.sh --apply

# Canonical zero-residue macOS local build + atomic overwrite + daemon sync + verify.
deploy-macos:
	bash desktop/macos/Building/deploy-local.sh

# Inspect (default) or prune (APPLY=1) historical macOS deploy/build/DB-backup residues.
prune-macos-history:
	@if [ "$(APPLY)" = "1" ]; then \
		bash desktop/macos/Building/deploy-local.sh --prune-only; \
	else \
		bash desktop/macos/Building/deploy-local.sh --prune-only --dry-run; \
	fi

# Test, package, and one-click deploy the Gemini Web auto-allow Chrome extension.
test-chrome-ext:
	node --check extensions/gemini-auto-allow/shared/config.js
	node --check extensions/gemini-auto-allow/shared/matcher.js
	node --check extensions/gemini-auto-allow/background/service-worker.js
	node --check extensions/gemini-auto-allow/content/guardian.js
	node --check extensions/gemini-auto-allow/popup/popup.js
	node --test extensions/gemini-auto-allow/tests/matcher.test.mjs

pack-chrome-ext:
	bash deploy/install-chrome-extension.sh --pack "dist/codebridge-gemini-guardian_$(VERSION).zip"

deploy-chrome-ext:
	bash deploy/install-chrome-extension.sh
