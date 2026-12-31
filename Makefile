.PHONY: cli-package cli-license-bundles license-bundle build clear test test-contract test-race test-pty test-fuzz-smoke test-e2e test-risk test-fault-injection test-fuzz-deep test-e2e-deep test-pty-deep eval-baseline run debug fmt fmt-check lint lint-new docs-check docs-check-ci verify verify-focused verify-merge verify-deep check-boundaries change-plan change-evidence change-evidence-ready iteration-policy-check iteration-metrics iteration-hook-benchmark worktree-audit force-desktop-build-identity desktop-backend desktop-backend-darwin-amd64 desktop-backend-darwin-arm64 desktop-backend-linux-amd64 desktop-backend-windows-amd64 desktop-stage-host desktop-stage-darwin-amd64 desktop-stage-darwin-arm64 desktop-stage-linux-amd64 desktop-stage-windows-amd64 desktop-install desktop-test desktop-check desktop-dev desktop-package desktop-package-darwin-amd64 desktop-package-darwin-arm64 desktop-package-linux-amd64 desktop-package-windows-amd64 desktop-package-smoke-darwin-amd64 desktop-package-smoke-darwin-arm64 desktop-package-smoke-linux-amd64 desktop-package-smoke-windows-amd64 desktop-unpacked-lifecycle-smoke-darwin-amd64 desktop-unpacked-window-reopen-smoke-darwin-amd64 desktop-unpacked-crash-containment-smoke-darwin-amd64 desktop-unpacked-native-smokes-darwin-amd64 desktop-unpacked-lifecycle-smoke-darwin-arm64 desktop-unpacked-window-reopen-smoke-darwin-arm64 desktop-unpacked-crash-containment-smoke-darwin-arm64 desktop-unpacked-native-smokes-darwin-arm64 desktop-unpacked-lifecycle-smoke-linux-amd64 desktop-unpacked-lifecycle-smoke-linux-amd64-ci desktop-unpacked-crash-containment-smoke-linux-amd64 desktop-unpacked-crash-containment-smoke-linux-amd64-ci desktop-unpacked-active-turn-crash-smoke-linux-amd64 desktop-unpacked-active-turn-crash-smoke-linux-amd64-ci desktop-unpacked-lifecycle-smoke-windows-amd64 desktop-unpacked-crash-containment-smoke-windows-amd64 desktop-unpacked-native-smokes-windows-amd64 publication-inventory publication-check-policy publication-scan-expression publication-materialize publication-check-tree publication-manifest publication-safety prepare-publication-tools prepare-govulncheck prepare-gitleaks prepare-cyclonedx-gomod vuln-check secret-check license-check sbom node-sbom node-license-check desktop-audit verify-publication verify-publication-tree setup-git-hooks prepare-gofumpt prepare-golangci-lint prepare-golangci-lint-v2 prepare-gotestsum prepare-dlv

SHELL := /bin/bash
.SHELLFLAGS := -o pipefail -c

BUILD_DIR := build
GO ?= go
NODE ?= node
GOFM := $(abspath $(BUILD_DIR)/tools/gofumpt)
# Formatting owns source directories, not ignored historical build evidence.
# Keep both formatting targets on this boundary; never pass the repository root.
GO_FORMAT_DIRS := cmd engine internal scripts server tools third_party
GOLINT := $(shell $(GO) env GOPATH)/bin/golangci-lint
GOTEST := $(shell $(GO) env GOPATH)/bin/gotestsum
DLV := $(shell $(GO) env GOPATH)/bin/dlv
GOLINT_V2_DIR := $(abspath $(BUILD_DIR)/tools)
GOLINT_V2 := $(GOLINT_V2_DIR)/golangci-lint-v2
HOST_GOOS := $(shell $(GO) env GOHOSTOS)
HOST_GOARCH := $(shell $(GO) env GOHOSTARCH)
GO_TOOLCHAIN_VERSION := $(shell $(GO) env GOVERSION)
DESKTOP_STAGE_DIR := desktop/resources/bin
DESKTOP_HOST_EXT := $(if $(filter windows,$(HOST_GOOS)),.exe,)
EVAL_OUTPUT_DIR ?= $(BUILD_DIR)/evaluation
EVAL_BINARY ?= $(EVAL_OUTPUT_DIR)/yhc$(if $(filter windows,$(shell $(GO) env GOHOSTOS)),.exe,)
EVAL_REPORT ?= $(EVAL_OUTPUT_DIR)/p43-report.json
EVAL_SCENARIO ?= localized-write-fix/v1
E2E_OUTPUT_DIR ?= $(BUILD_DIR)/e2e
E2E_BINARY ?= $(E2E_OUTPUT_DIR)/yhc$(if $(filter windows,$(shell $(GO) env GOHOSTOS)),.exe,)

GOFUMPT_VERSION ?= v0.12.0
GOLANGCI_LINT_VERSION ?= v1.64.8
GOLANGCI_LINT_V2_VERSION ?= 2.16.0
GOTESTSUM_VERSION ?= v1.13.0
GOVULNCHECK_VERSION := v1.11.0
# v8.30.1 is intentionally not used: its directory scanner can silently miss
# findings. Keep this pin coupled to the canary in secret-check.
GITLEAKS_VERSION := v8.29.1
CYCLONEDX_GOMOD_VERSION := v1.10.0
LINT_NEW_BASE ?= origin/master
# Bound process launch contention in the full suite without changing test
# deadlines or concurrency within a package. CI uses a smaller runner budget.
TEST_PACKAGE_PARALLEL ?= 2
TEST_CONTRACT_TIMEOUT ?= 3m
TEST_RACE_TIMEOUT ?= 5m
TEST_PTY_TIMEOUT ?= 3m
TEST_FUZZ_TIME ?= 5s
TEST_FUZZ_TIMEOUT ?= 2m
TEST_E2E_TIMEOUT ?= 10m
TEST_FUZZ_DEEP_TIME ?= 30s
TEST_DEEP_TIMEOUT ?= 10m
ITERATION_BASE ?= origin/master
ITERATION_FORMAT ?= markdown
ITERATION_SLICE_ID ?=
ITERATION_TEST_TIMEOUT ?=
ITERATION_BUDGET_REASON ?=
ITERATION_RESTART_REASON ?=
TEST_EVENTS_FILE ?= $(BUILD_DIR)/test-events.jsonl
HOOK_BENCHMARK_RUNS ?= 7
WORKTREE_AUDIT_BASE ?= origin/master
WORKTREE_AUDIT_FORMAT ?= text
PUBLICATION_CONFIG ?= quality/publication.yaml
PUBLICATION_ROOT ?=
PUBLICATION_OUTPUT ?=
PUBLICATION_SOURCE_COMMIT ?=
PUBLICATION_MANIFEST_OUTPUT ?= $(PUBLICATION_ROOT)/PUBLICATION_MANIFEST.json
PUBLICATION_TOOLS_DIR := $(abspath $(BUILD_DIR)/tools/publication)
PUBLICATION_REPORT_DIR := $(abspath $(BUILD_DIR)/publication)
GOVULNCHECK := $(PUBLICATION_TOOLS_DIR)/govulncheck
GITLEAKS := $(PUBLICATION_TOOLS_DIR)/gitleaks
CYCLONEDX_GOMOD := $(PUBLICATION_TOOLS_DIR)/cyclonedx-gomod
PUBLICATION_SBOM_GENERATED := $(BUILD_DIR)/publication/sbom.cdx.json
PUBLICATION_LICENSE_REPORT := $(BUILD_DIR)/publication/dependency-licenses.json
NODE_SBOM_GENERATED := $(BUILD_DIR)/publication/sbom.node.cdx.json

SOURCES := $(shell find cmd engine internal server tools -type f -name '*.go')
WEBUI_ASSETS := $(shell find internal/webui/assets -type f 2>/dev/null)

# Default provider config (override via ENV or make args)
PROV ?= agenticdeepseek
PROV_API_KEY ?= $(ANTHROPIC_AUTH_TOKEN)
PROV_MODEL ?= deepseek-flash

# Release flags
VERSION ?= 0.1.0
DESKTOP_VERSION = $(shell $(NODE) -p "require('./desktop/package.json').version")
ifneq ($(wildcard .git),)
BUILD_COMMIT ?= $(shell git rev-parse --verify HEAD 2>/dev/null || printf '%s' unknown)
BUILD_TIME ?= $(shell git show -s --format=%cI HEAD 2>/dev/null || printf '%s' unknown)
BUILD_MODIFIED ?= $(if $(shell git status --porcelain 2>/dev/null),true,false)
else
BUILD_COMMIT ?= unknown
BUILD_TIME ?= unknown
BUILD_MODIFIED ?= false
endif
BUILD_IDENTITY_LDFLAGS := \
	-X github.com/abietic/yhc/internal/buildinfo.Commit=$(BUILD_COMMIT) \
	-X github.com/abietic/yhc/internal/buildinfo.BuildTime=$(BUILD_TIME) \
	-X github.com/abietic/yhc/internal/buildinfo.Modified=$(BUILD_MODIFIED)
LDFLAGS := -s -w \
	-X github.com/abietic/yhc/internal/buildinfo.Version=$(VERSION) \
	$(BUILD_IDENTITY_LDFLAGS)
DESKTOP_LDFLAGS = -s -w \
	-X github.com/abietic/yhc/internal/buildinfo.Version=$(DESKTOP_VERSION) \
	$(BUILD_IDENTITY_LDFLAGS)

# Debug flags: disable inlining and optimizations so breakpoints work correctly
GC_FLAGS_DEBUG := all=-N -l
# Delve server port (compatible with VSCode, GoLand, Trae)
DLV_PORT ?= 2345

# ── Build ──────────────────────────────────────────────
build: build/linux-amd64/yhc build/darwin-amd64/yhc build/darwin-arm64/yhc build/windows-amd64/yhc.exe cli-license-bundles

build/linux-amd64/yhc: $(SOURCES) $(WEBUI_ASSETS) go.mod go.sum
	@mkdir -p $(BUILD_DIR)/linux-amd64
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 $(GO) build -ldflags "$(LDFLAGS)" -o $@ ./cmd/yhc/

build/darwin-amd64/yhc: $(SOURCES) $(WEBUI_ASSETS) go.mod go.sum
	@mkdir -p $(BUILD_DIR)/darwin-amd64
	GOOS=darwin GOARCH=amd64 CGO_ENABLED=0 $(GO) build -ldflags "$(LDFLAGS)" -o $@ ./cmd/yhc/

build/darwin-arm64/yhc: $(SOURCES) $(WEBUI_ASSETS) go.mod go.sum
	@mkdir -p $(BUILD_DIR)/darwin-arm64
	GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 $(GO) build -ldflags "$(LDFLAGS)" -o $@ ./cmd/yhc/

build/windows-amd64/yhc.exe: $(SOURCES) $(WEBUI_ASSETS) go.mod go.sum
	@mkdir -p $(BUILD_DIR)/windows-amd64
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 $(GO) build -ldflags "$(LDFLAGS)" -o $@ ./cmd/yhc/

# ── Clear ──────────────────────────────────────────────
desktop-backend: desktop-stage-host

# Commit and dirty-state build identity are not representable by source mtimes.
# Relink before every Desktop stage/package so a fresh app cannot retain an old
# backend identity while still reusing Go's compilation cache.
force-desktop-build-identity:

build/desktop/darwin-amd64/yhc: force-desktop-build-identity $(SOURCES) $(WEBUI_ASSETS) desktop/package.json go.mod go.sum
	@mkdir -p $(dir $@)
	GOOS=darwin GOARCH=amd64 CGO_ENABLED=0 $(GO) build -trimpath -tags desktop_slim -ldflags "$(DESKTOP_LDFLAGS)" -o $@ ./cmd/yhc/

build/desktop/darwin-arm64/yhc: force-desktop-build-identity $(SOURCES) $(WEBUI_ASSETS) desktop/package.json go.mod go.sum
	@mkdir -p $(dir $@)
	GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 $(GO) build -trimpath -tags desktop_slim -ldflags "$(DESKTOP_LDFLAGS)" -o $@ ./cmd/yhc/

build/desktop/linux-amd64/yhc: force-desktop-build-identity $(SOURCES) $(WEBUI_ASSETS) desktop/package.json go.mod go.sum
	@mkdir -p $(dir $@)
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 $(GO) build -trimpath -tags desktop_slim -ldflags "$(DESKTOP_LDFLAGS)" -o $@ ./cmd/yhc/

build/desktop/windows-amd64/yhc.exe: force-desktop-build-identity $(SOURCES) $(WEBUI_ASSETS) desktop/package.json go.mod go.sum
	@mkdir -p $(dir $@)
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 $(GO) build -trimpath -tags desktop_slim -ldflags "$(DESKTOP_LDFLAGS)" -o $@ ./cmd/yhc/

desktop-backend-darwin-amd64: build/desktop/darwin-amd64/yhc

desktop-backend-darwin-arm64: build/desktop/darwin-arm64/yhc

desktop-backend-linux-amd64: build/desktop/linux-amd64/yhc

desktop-backend-windows-amd64: build/desktop/windows-amd64/yhc.exe

desktop-stage-host:
	$(MAKE) desktop-stage-$(HOST_GOOS)-$(HOST_GOARCH)

build/desktop/darwin-amd64/yhc-textedit: SWIFT_ARCH := x86_64
build/desktop/darwin-arm64/yhc-textedit: SWIFT_ARCH := arm64
build/desktop/darwin-amd64/yhc-textedit build/desktop/darwin-arm64/yhc-textedit: desktop/native-use/TextEditWindow.swift
	@mkdir -p $(dir $@)
	xcrun --sdk macosx swiftc -parse-as-library -O -target $(SWIFT_ARCH)-apple-macosx14.0 $< -o $@

build/desktop/darwin-amd64/yhc-computer: SWIFT_ARCH := x86_64
build/desktop/darwin-arm64/yhc-computer: SWIFT_ARCH := arm64
build/desktop/darwin-amd64/yhc-computer build/desktop/darwin-arm64/yhc-computer: desktop/native-use/ComputerWindow.swift
	@mkdir -p $(dir $@)
	xcrun --sdk macosx swiftc -parse-as-library -O -target $(SWIFT_ARCH)-apple-macosx14.0 $< -o $@

desktop-stage-darwin-amd64: build/desktop/darwin-amd64/yhc build/desktop/darwin-amd64/yhc-textedit build/desktop/darwin-amd64/yhc-computer
	@mkdir -p $(DESKTOP_STAGE_DIR)
	rm -f $(DESKTOP_STAGE_DIR)/yhc $(DESKTOP_STAGE_DIR)/yhc.exe
	install -m 0755 $< $(DESKTOP_STAGE_DIR)/yhc
	install -m 0755 build/desktop/darwin-amd64/yhc-textedit $(DESKTOP_STAGE_DIR)/yhc-textedit
	install -m 0755 build/desktop/darwin-amd64/yhc-computer $(DESKTOP_STAGE_DIR)/yhc-computer

desktop-stage-darwin-arm64: build/desktop/darwin-arm64/yhc build/desktop/darwin-arm64/yhc-textedit build/desktop/darwin-arm64/yhc-computer
	@mkdir -p $(DESKTOP_STAGE_DIR)
	rm -f $(DESKTOP_STAGE_DIR)/yhc $(DESKTOP_STAGE_DIR)/yhc.exe
	install -m 0755 $< $(DESKTOP_STAGE_DIR)/yhc
	install -m 0755 build/desktop/darwin-arm64/yhc-textedit $(DESKTOP_STAGE_DIR)/yhc-textedit
	install -m 0755 build/desktop/darwin-arm64/yhc-computer $(DESKTOP_STAGE_DIR)/yhc-computer

desktop-stage-linux-amd64: build/desktop/linux-amd64/yhc
	@mkdir -p $(DESKTOP_STAGE_DIR)
	rm -f $(DESKTOP_STAGE_DIR)/yhc $(DESKTOP_STAGE_DIR)/yhc.exe
	install -m 0755 $< $(DESKTOP_STAGE_DIR)/yhc

desktop-stage-windows-amd64: build/desktop/windows-amd64/yhc.exe
	@mkdir -p $(DESKTOP_STAGE_DIR)
	rm -f $(DESKTOP_STAGE_DIR)/yhc $(DESKTOP_STAGE_DIR)/yhc.exe
	install -m 0755 $< $(DESKTOP_STAGE_DIR)/yhc.exe

desktop-install: desktop-license-bundle
	npm --prefix desktop ci --no-audit --no-fund
	$(NODE) desktop/node_modules/electron/install.js

desktop-test:
	node --test desktop/test/*.test.mjs

desktop-check: desktop-test
	node --check desktop/bootstrap.cjs
	node --check desktop/lifecycle.cjs
	node --check desktop/provider_setup.cjs
	node --check desktop/request.cjs
	node --check desktop/main.cjs
	node --check desktop/preload.cjs
	node --check desktop/scripts/unpacked_lifecycle_smoke.cjs
	node --check desktop/scripts/verify_packaged_notices.cjs
	node --check desktop/scripts/workbench_ui_acceptance.cjs
	node --check internal/webui/assets/activity.mjs
	node --check internal/webui/assets/app.mjs
	node --check internal/webui/assets/catalog.mjs
	node --check internal/webui/assets/layout.mjs
	node --check internal/webui/assets/markdown.mjs
	node --check internal/webui/assets/vendor/marked.esm.js
	node --check internal/webui/assets/provider_setup.mjs
	node --check internal/webui/assets/session_creation.mjs
	node --check internal/webui/assets/settings_view.mjs
	node --check internal/webui/assets/timeline_view.mjs
	node --check internal/webui/assets/task_explorer.mjs
	node --check internal/webui/assets/agent_execution_detail.mjs
	node --check internal/webui/assets/agent_conversation.mjs
	node --check internal/webui/assets/state.mjs
	node --check internal/webui/assets/transport.mjs
	node --check internal/webui/assets/view_models.mjs

desktop-dev: desktop-backend desktop-install
	YHC_BIN=$(abspath $(DESKTOP_STAGE_DIR)/yhc$(DESKTOP_HOST_EXT)) npm --prefix desktop start

desktop-package: desktop-backend desktop-install desktop-check
	npm --prefix desktop run package

desktop-package-darwin-amd64: desktop-stage-darwin-amd64 desktop-install desktop-check
	npm --prefix desktop run package:mac -- --x64

desktop-package-darwin-arm64: desktop-stage-darwin-arm64 desktop-install desktop-check
	npm --prefix desktop run package:mac -- --arm64

desktop-package-linux-amd64: desktop-stage-linux-amd64 desktop-install desktop-check
	npm --prefix desktop run package:linux -- --x64

desktop-package-windows-amd64: desktop-stage-windows-amd64 desktop-install desktop-check
	npm --prefix desktop run package:win -- --x64

clear:
	rm -rf $(BUILD_DIR)

# ── Test ───────────────────────────────────────────────
test: prepare-gotestsum test-provider-costs
	@mkdir -p $(BUILD_DIR)
	$(GOTEST) --junitfile $(BUILD_DIR)/test-report.xml --jsonfile $(TEST_EVENTS_FILE) -- -p=$(TEST_PACKAGE_PARALLEL) -coverprofile=$(BUILD_DIR)/coverage.out -covermode=atomic -count=1 ./...
	$(GO) tool cover -html=$(BUILD_DIR)/coverage.out -o $(BUILD_DIR)/coverage.html
	@echo "Coverage report: $(BUILD_DIR)/coverage.html"

# Deterministic contract pack for the runtime loop, durable replay, and ACP
# delivery boundaries. These focused packs supplement rather than replace test.
test-contract:
	$(GO) test ./engine -run '^(TestScenarioMultiTurnConversationWithToolCalls|TestScenarioPTLRecoveryTriggersCompactionThenContinues|TestScenarioInterruptionDuringToolExecutionPropagatesCancellation|TestGoldenAbortDuringStreaming|TestGoldenEventOrdering|TestGoldenTerminalEventIsLast|TestQueuedFollowUpStartsAfterPriorTerminalAndPersistsOnce|TestAutoCompactRestartUsesDurableBoundaryNotOriginalHistory)$$' -count=1 -timeout=$(TEST_CONTRACT_TIMEOUT)
	$(GO) test ./engine/session -run '^(TestP234aReplaySnapshotMatchesResumeAndIsMutationIsolated|TestP234aReplaySnapshotFailsClosed|TestTranscriptAtomicReplacePreservesOnCrash)$$' -count=1 -timeout=$(TEST_CONTRACT_TIMEOUT)
	$(GO) test ./server/acp -run '^(TestP234bACPReplayProjectionPreservesOrderBytesAndToolFacts|TestP234bLoadDeliveryFailureAbortsWithoutRegistrationOrPersistence|TestP235ACPStdioLoadResumeAndExactActiveReconnect)$$' -count=1 -timeout=$(TEST_CONTRACT_TIMEOUT)

# Race detector pack for shared-state settlements that have deterministic
# synchronization. Keep this scoped; the ordinary full-suite gate remains test.
test-race:
	$(GO) test -race ./engine -run '^(TestPermissionCoordinatorClassifierWinsUserRaceExactlyOnce|TestP243ClaimPauseRaceHasOnePermanentWinner|TestP234aRestoreStagingCommitAbortRace)$$' -count=1 -timeout=$(TEST_RACE_TIMEOUT)
	$(GO) test -race ./server/acp -run '^(TestP234bACPReplayProjectionPreservesOrderBytesAndToolFacts|TestP235ACPStdioLoadResumeAndExactActiveReconnect)$$' -count=1 -timeout=$(TEST_RACE_TIMEOUT)

# Unix PTY smoke proves terminal bytes, process lifecycle, resize, and mode
# restoration. It is not a visual or physical-terminal oracle.
test-pty:
	@if [[ "$$($(GO) env GOOS)" == "windows" ]]; then \
		echo "test-pty is Unix-only"; \
	else \
		$(GO) test ./cmd/yhc/cmd ./internal/tui -run '^(TestP245aPlainGoalWorkflowPTY|TestTUITerminalRestorationPTY|TestLinkedTerminalApplicationPTY|TestTUITerminalShutdownRestoresTermiosAndKillsOwnedShellTreePTY|TestTUIWorkflowPTY)$$' -count=1 -timeout=$(TEST_PTY_TIMEOUT); \
	fi

# Go runs one fuzz target per invocation. Bound each smoke run so it remains a
# discovery aid instead of an unbounded default gate.
test-fuzz-smoke:
	$(GO) test ./engine/commands -run '^$$' -fuzz '^FuzzParseCommandInput$$' -fuzztime=$(TEST_FUZZ_TIME) -timeout=$(TEST_FUZZ_TIMEOUT)
	$(GO) test ./internal/tui -run '^$$' -fuzz '^FuzzWidthProfileClusterAndControlPreservation$$' -fuzztime=$(TEST_FUZZ_TIME) -timeout=$(TEST_FUZZ_TIMEOUT)
	$(GO) test ./internal/tui -run '^$$' -fuzz '^FuzzP272AnnotationRoundTrip$$' -fuzztime=$(TEST_FUZZ_TIME) -timeout=$(TEST_FUZZ_TIMEOUT)

# Hermetic product-correctness pack: real binary plus exact engine, ACP,
# permission-race, and PTY entrypoint oracles. It uses no external provider.
test-e2e: $(E2E_BINARY)
	EINO_E2E_BINARY=$(abspath $(E2E_BINARY)) $(GO) test ./scripts/e2e -count=1 -timeout=$(TEST_E2E_TIMEOUT)
	$(GO) test ./engine -run '^(TestGoldenEventOrdering|TestGoldenTerminalEventIsLast|TestCanonicalProjectGraphQueryTrace)$$' -count=1 -timeout=$(TEST_CONTRACT_TIMEOUT)
	$(GO) test ./server/acp -run '^(TestP234bACPReplayProjectionPreservesOrderBytesAndToolFacts|TestP235ACPStdioLoadResumeAndExactActiveReconnect)$$' -count=1 -timeout=$(TEST_CONTRACT_TIMEOUT)
	$(GO) test -race ./engine -run '^TestPermissionCoordinatorClassifierWinsUserRaceExactlyOnce$$' -count=1 -timeout=$(TEST_RACE_TIMEOUT)
	$(MAKE) test-pty

$(E2E_BINARY): $(SOURCES) go.mod go.sum
	@mkdir -p $(E2E_OUTPUT_DIR)
	CGO_ENABLED=0 $(GO) build -ldflags "$(LDFLAGS)" -o $@ ./cmd/yhc/

test-risk: test-contract test-race test-pty

# Opt-in discovery packs stop at the first failing target through verify-deep.
# They diagnose risk; they do not promote merge evidence or repair failures.
test-fault-injection:
	$(GO) test ./engine -run '^(TestScenarioInterruptionDuringToolExecutionPropagatesCancellation|TestP234aRestoreStagingCommitAbortRace|TestQueryMalformedToolArgsYieldsErrorToolResult|TestP138ProjectGraphInterruptResumeExecutesToolExactlyOnce)$$' -count=1 -timeout=$(TEST_DEEP_TIMEOUT)

test-fuzz-deep:
	$(GO) test ./engine/commands -run '^$$' -fuzz '^FuzzParseCommandInput$$' -fuzztime=$(TEST_FUZZ_DEEP_TIME) -timeout=$(TEST_DEEP_TIMEOUT)
	$(GO) test ./internal/tui -run '^$$' -fuzz '^FuzzWidthProfileClusterAndControlPreservation$$' -fuzztime=$(TEST_FUZZ_DEEP_TIME) -timeout=$(TEST_DEEP_TIMEOUT)
	$(GO) test ./internal/tui -run '^$$' -fuzz '^FuzzP272AnnotationRoundTrip$$' -fuzztime=$(TEST_FUZZ_DEEP_TIME) -timeout=$(TEST_DEEP_TIMEOUT)

test-e2e-deep: $(E2E_BINARY)
	EINO_E2E_BINARY=$(abspath $(E2E_BINARY)) $(GO) test ./scripts/e2e -count=3 -timeout=$(TEST_DEEP_TIMEOUT)

test-pty-deep:
	@if [[ "$$($(GO) env GOOS)" == "windows" ]]; then \
		echo "test-pty-deep is Unix-only"; \
	else \
		$(GO) test ./cmd/yhc/cmd ./internal/tui -run '^(TestP245aPlainGoalWorkflowPTY|TestTUITerminalRestorationPTY|TestLinkedTerminalApplicationPTY|TestTUIWorkflowPTY)$$' -count=3 -timeout=$(TEST_DEEP_TIMEOUT); \
	fi

# ── Run ────────────────────────────────────────────────
# Keep provider credentials in the child environment, not the shell command text.
run debug: export PROV := $(PROV)
run debug: export PROV_API_KEY := $(PROV_API_KEY)
run debug: export PROV_MODEL := $(PROV_MODEL)

.PHONY: run
run:
	@$(GO) run ./cmd/yhc/

.PHONY: test-deepseek-live
test-deepseek-live:
	@if [[ -z "$$DEEPSEEK_API_KEY" ]]; then echo "DEEPSEEK_API_KEY is required" >&2; exit 1; fi
	DEEPSEEK_LIVE_TEST=1 $(GO) test ./engine/provider/agenticdeepseek -run '^TestLiveDeepSeek(ResponsesAndFilesLifecycle|FlashVisionStream)$$' -count=1 -timeout=6m

.PHONY: test-glm-live
test-glm-live:
	@if [[ -z "$$ZAI_API_KEY" && -z "$$ZHIPUAI_API_KEY" ]]; then echo "ZAI_API_KEY or ZHIPUAI_API_KEY is required" >&2; exit 1; fi
	GLM_LIVE_TEST=1 $(GO) test ./engine/provider/agenticglm -run '^TestLiveGLM53FlashAndFilesLifecycle$$' -v -count=1 -timeout=8m

.PHONY: test-provider-costs
test-provider-costs:
	python3 -m unittest scripts.terminal_bench.test_http_stream scripts.terminal_bench.test_public_dependencies scripts.terminal_bench.test_prepare_dependencies
	python3 -m unittest scripts.terminal_bench.test_history_state scripts.terminal_bench.test_compare_runs scripts.terminal_bench.test_compare_zero_preflight scripts.terminal_bench.test_tool_feedback scripts.terminal_bench.test_prefix_audit scripts.terminal_bench.test_trial_policy scripts.terminal_bench.test_verifier_stall scripts.terminal_bench.test_score_receipt scripts.terminal_bench.test_artifact_closeout
	python3 -m unittest scripts.terminal_bench.test_costs scripts.terminal_bench.test_fresh_budget scripts.terminal_bench.test_budgeted_stream scripts.terminal_bench.test_fresh_gateway scripts.terminal_bench.test_files_transport scripts.terminal_bench.test_dispatch_retirement scripts.terminal_bench.test_recovery scripts.terminal_bench.test_service_clock scripts.terminal_bench.test_service_snapshot scripts.terminal_bench.test_recovery_bundle scripts.terminal_bench.test_native_handoff_fixture scripts.terminal_bench.test_paused_recovery scripts.terminal_bench.test_cold_dispatch scripts.terminal_bench.test_cohort_admission scripts.terminal_bench.test_host_gateway_pipe scripts.terminal_bench.test_host_gateway_transport

# ── Debug ───────────────────────────────────────────────
# Launches the agent under delve in headless mode so any IDE can attach.
# Connect from VSCode / GoLand / Trae via "Go Remote" or "Attach to Process"
# targeting localhost:$(DLV_PORT).
#
# Usage:
#   make debug                            # interactive delve shell
#   make debug DLV_PORT=2345              # headless server on port 2345
#   make debug PROV=claude PROV_API_KEY=sk-ant-...  # with provider config
debug: prepare-dlv build/debug/yhc
	@$(DLV) exec ./build/debug/yhc \
			--headless \
			--listen=:$(DLV_PORT) \
			--api-version=2 \
			--accept-multiclient \
			--log

# Build a debug binary (no stripping, no inlining).
build/debug/yhc: $(SOURCES) go.mod go.sum
	@mkdir -p $(BUILD_DIR)/debug
	$(GO) build -gcflags="$(GC_FLAGS_DEBUG)" -o $@ ./cmd/yhc/

# ── Opt-in evaluation ─────────────────────────────────
# This target is intentionally outside verify, required CI, and release builds.
eval-baseline: $(EVAL_BINARY)
	@mkdir -p $(EVAL_OUTPUT_DIR)
	@chmod 700 $(EVAL_OUTPUT_DIR)
	$(GO) run ./scripts/evaluation \
		--binary $(abspath $(EVAL_BINARY)) \
		--scenario $(EVAL_SCENARIO) \
		--report $(abspath $(EVAL_REPORT))

$(EVAL_BINARY): $(SOURCES) go.mod go.sum
	@mkdir -p $(EVAL_OUTPUT_DIR)
	@chmod 700 $(EVAL_OUTPUT_DIR)
	CGO_ENABLED=0 $(GO) build -ldflags "$(LDFLAGS)" -o $@ ./cmd/yhc/

# ── Fmt ────────────────────────────────────────────────
fmt: prepare-gofumpt
	$(GOFM) -l -w $(GO_FORMAT_DIRS)

fmt-check: prepare-gofumpt
	@files="$$($(GOFM) -l $(GO_FORMAT_DIRS))" || exit $$?; \
	if [[ -n "$$files" ]]; then \
		echo "The following files need gofumpt:" >&2; \
		echo "$$files" >&2; \
		exit 1; \
	fi

# go fix -diff exits 1 for both suggestions and analysis failures.
# Run the same analyzers through vet so suggestions stay informational.
.PHONY: go-fix-preview
go-fix-preview: export GO_FIX_RULES ?= stringsseq mapsloop newexpr errorsastype
go-fix-preview: export GO_FIX_PACKAGES ?= ./...
go-fix-preview:
	@set -ef; flags=(); \
	for rule in $$GO_FIX_RULES; do \
		case "$$rule" in \
			stringsseq|stringscut|stringscutprefix|mapsloop|newexpr|errorsastype|rangeint|minmax|slicescontains|slicessort) flags+=("-$$rule") ;; \
			*) echo "Unsupported preview rule: $$rule" >&2; exit 2 ;; \
		esac; \
	done; \
	set -- $$GO_FIX_PACKAGES; \
	if [[ $${#flags[@]} == 0 || $$# == 0 ]]; then echo "Specify rules and local packages" >&2; exit 2; fi; \
	for pkg; do case "$$pkg" in .|./*) ;; *) echo "Expected a local package: $$pkg" >&2; exit 2 ;; esac; done; \
	tool="$$($(GO) tool -n fix)"; \
	$(GO) vet -mod=readonly -vettool="$$tool" -fix=false -json "$${flags[@]}" "$$@"

# ── Lint ───────────────────────────────────────────────
lint: prepare-golangci-lint-v2
	$(GOLINT_V2) run --config .golangci.v2.yml ./...

# Pull requests additionally scope findings to changes introduced after master.
lint-new: prepare-golangci-lint-v2
	$(GOLINT_V2) run --config .golangci.v2.yml --new-from-merge-base=$(LINT_NEW_BASE) ./...

# ── Required gates ────────────────────────────────────
docs-check:
	$(GO) run ./scripts/docs_check
	$(GO) run ./scripts/migration_queue check
	$(GO) run ./scripts/migration_manifest.go check
	$(GO) run ./scripts/iteration policy-check

docs-check-ci:
	$(GO) run ./scripts/docs_check
	$(GO) run ./scripts/migration_queue check
	$(GO) run ./scripts/migration_manifest.go check-ledger
	$(GO) run ./scripts/iteration policy-check

verify: fmt-check lint test build

# Persist immutable, diff-bound local evidence. Merge verification requires
# current focused evidence for the same digest and begins with a clean-tree gate.
verify-focused:
	$(GO) run ./scripts/iteration --base $(ITERATION_BASE) --format $(ITERATION_FORMAT) $(if $(ITERATION_SLICE_ID),--slice-id $(ITERATION_SLICE_ID),) verify --level focused

verify-merge:
	$(GO) run ./scripts/iteration --base $(ITERATION_BASE) --format $(ITERATION_FORMAT) $(if $(ITERATION_SLICE_ID),--slice-id $(ITERATION_SLICE_ID),) verify --level merge $(if $(ITERATION_TEST_TIMEOUT),--test-timeout $(ITERATION_TEST_TIMEOUT),) $(if $(ITERATION_BUDGET_REASON),--budget-reason $(ITERATION_BUDGET_REASON),)

.PHONY: change-evidence-restart
change-evidence-restart:
	$(GO) run ./scripts/iteration --base $(ITERATION_BASE) --format $(ITERATION_FORMAT) $(if $(ITERATION_SLICE_ID),--slice-id $(ITERATION_SLICE_ID),) restart --reason $(ITERATION_RESTART_REASON)

check-boundaries:
	$(GO) run ./scripts/iteration --base $(ITERATION_BASE) --format $(ITERATION_FORMAT) boundaries

verify-deep:
	$(GO) run ./scripts/iteration --base $(ITERATION_BASE) --format $(ITERATION_FORMAT) deep

# Select quality owners and evidence requirements for the current tracked diff.
# S1 is read-only: these targets do not execute or persist any selected gate.
change-plan:
	$(GO) run ./scripts/iteration --base $(ITERATION_BASE) --format $(ITERATION_FORMAT) $(if $(ITERATION_SLICE_ID),--slice-id $(ITERATION_SLICE_ID),) plan

change-evidence:
	$(GO) run ./scripts/iteration --base $(ITERATION_BASE) --format $(ITERATION_FORMAT) $(if $(ITERATION_SLICE_ID),--slice-id $(ITERATION_SLICE_ID),) evidence

change-evidence-ready:
	$(GO) run ./scripts/iteration --base $(ITERATION_BASE) --head HEAD --format $(ITERATION_FORMAT) $(if $(ITERATION_SLICE_ID),--slice-id $(ITERATION_SLICE_ID),) evidence --require-ready

iteration-policy-check:
	$(GO) run ./scripts/iteration policy-check

# Read-only aggregate of current local gate evidence. It is intentionally
# advisory and is not part of verification, hooks, or CI.
iteration-metrics:
	$(GO) run ./scripts/iteration metrics --format $(ITERATION_FORMAT)

# Explicit advisory fixture benchmark; it does not change hooks, CI, or verification.
iteration-hook-benchmark:
	$(GO) run ./scripts/iteration hook-benchmark --runs $(HOOK_BENCHMARK_RUNS) --format json

# Read-only worktree inventory for preservation and manual cleanup review.
worktree-audit:
	$(GO) run ./scripts/worktree_audit --base $(WORKTREE_AUDIT_BASE) --format $(WORKTREE_AUDIT_FORMAT)

publication-inventory:
	@install -d -m 0700 $(BUILD_DIR)/publication
	$(GO) run ./scripts/publication inventory --config $(PUBLICATION_CONFIG) --output $(BUILD_DIR)/publication/inventory.json

publication-check-policy:
	$(GO) run ./scripts/publication check --config $(PUBLICATION_CONFIG)

publication-scan-expression:
	@test -n "$(PUBLICATION_ROOT)" || { echo "PUBLICATION_ROOT is required" >&2; exit 2; }
	$(GO) run ./scripts/publication scan-expression --config $(PUBLICATION_CONFIG) --root $(PUBLICATION_ROOT)

publication-materialize:
	@test -n "$(PUBLICATION_SOURCE_COMMIT)" || { echo "PUBLICATION_SOURCE_COMMIT is required" >&2; exit 2; }
	@test -n "$(PUBLICATION_OUTPUT)" || { echo "PUBLICATION_OUTPUT is required" >&2; exit 2; }
	$(GO) run ./scripts/publication materialize --config $(PUBLICATION_CONFIG) --source-commit $(PUBLICATION_SOURCE_COMMIT) --output $(PUBLICATION_OUTPUT)

publication-check-tree:
	@test -n "$(PUBLICATION_ROOT)" || { echo "PUBLICATION_ROOT is required" >&2; exit 2; }
	$(GO) run ./scripts/publication check-tree --config $(PUBLICATION_CONFIG) --root $(PUBLICATION_ROOT)

publication-manifest:
	@test -n "$(PUBLICATION_ROOT)" || { echo "PUBLICATION_ROOT is required" >&2; exit 2; }
	$(GO) run ./scripts/publication manifest --config $(PUBLICATION_CONFIG) --root $(PUBLICATION_ROOT) --output $(PUBLICATION_MANIFEST_OUTPUT)

# Publication security tools are installed under ignored build state and are
# accepted only when Go's embedded module metadata matches the exact pin.
prepare-publication-tools: prepare-govulncheck prepare-gitleaks prepare-cyclonedx-gomod

prepare-govulncheck:
	@install -d -m 0700 $(PUBLICATION_TOOLS_DIR)
	@if ! $(GO) version -m $(GOVULNCHECK) 2>/dev/null | awk '$$1 == "mod" && $$2 == "golang.org/x/vuln" && $$3 == "$(GOVULNCHECK_VERSION)" { found = 1 } END { exit !found }'; then \
		GOBIN=$(PUBLICATION_TOOLS_DIR) $(GO) install golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION); \
	fi

prepare-gitleaks:
	@install -d -m 0700 $(PUBLICATION_TOOLS_DIR)
	@if ! $(GO) version -m $(GITLEAKS) 2>/dev/null | awk '$$1 == "mod" && $$2 == "github.com/zricethezav/gitleaks/v8" && $$3 == "$(GITLEAKS_VERSION)" { found = 1 } END { exit !found }'; then \
		GOBIN=$(PUBLICATION_TOOLS_DIR) $(GO) install github.com/zricethezav/gitleaks/v8@$(GITLEAKS_VERSION); \
	fi

prepare-cyclonedx-gomod:
	@install -d -m 0700 $(PUBLICATION_TOOLS_DIR)
	@if ! $(GO) version -m $(CYCLONEDX_GOMOD) 2>/dev/null | awk '$$1 == "mod" && $$2 == "github.com/CycloneDX/cyclonedx-gomod" && $$3 == "$(CYCLONEDX_GOMOD_VERSION)" { found = 1 } END { exit !found }'; then \
		GOBIN=$(PUBLICATION_TOOLS_DIR) $(GO) install github.com/CycloneDX/cyclonedx-gomod/cmd/cyclonedx-gomod@$(CYCLONEDX_GOMOD_VERSION); \
	fi

vuln-check: prepare-govulncheck
	@install -d -m 0700 $(PUBLICATION_REPORT_DIR)
	$(GOVULNCHECK) -json ./... > $(PUBLICATION_REPORT_DIR)/govulncheck.json

# The canary makes a scanner regression fail closed before any candidate tree
# is inspected. Its synthetic token is assembled from short pieces so the
# repository itself never stores a provider-token-shaped value.
secret-check: prepare-gitleaks
	@test -n "$(PUBLICATION_ROOT)" || { echo "PUBLICATION_ROOT is required" >&2; exit 2; }
	@install -d -m 0700 $(PUBLICATION_REPORT_DIR)
	@canary_dir="$$(mktemp -d /tmp/yhc-gitleaks-canary.XXXXXX)"; \
		cleanup() { case "$$canary_dir" in /tmp/yhc-gitleaks-canary.*) rm -rf -- "$$canary_dir" ;; esac; }; \
		trap cleanup EXIT; \
		printf '%s%s%s%s\n' 'gh' 'p_' 'A1b2C3d4E5f6G7h8I9' 'j0K1l2M3n4O5p6Q7r8' > "$$canary_dir/canary.txt"; \
		set +e; \
		$(GITLEAKS) dir --no-banner --no-color --redact=100 --exit-code 23 --report-format json --report-path "$$canary_dir/report.json" "$$canary_dir" >/dev/null 2>&1; \
		canary_status=$$?; \
		set -e; \
		if [[ $$canary_status -ne 23 ]]; then echo "gitleaks canary was not detected" >&2; exit 1; fi
	@task_scan_root="$(PUBLICATION_ROOT)"; \
		task_tree_parent=""; \
		cleanup() { if [[ -n "$$task_tree_parent" ]]; then case "$$task_tree_parent" in /tmp/yhc-gitleaks-tree.*) rm -rf -- "$$task_tree_parent" ;; esac; fi; }; \
		trap cleanup EXIT; \
		if [[ -e "$$task_scan_root/.git" ]]; then \
			if [[ "$$task_scan_root" != "." ]]; then echo "Git source secret-check requires PUBLICATION_ROOT=." >&2; exit 2; fi; \
			task_tree_parent="$$(mktemp -d /tmp/yhc-gitleaks-tree.XXXXXX)"; \
			task_source_commit="$$(git rev-parse HEAD)"; \
			$(GO) run ./scripts/publication materialize --config $(PUBLICATION_CONFIG) --source-commit "$$task_source_commit" --output "$$task_tree_parent/tree"; \
			task_scan_root="$$task_tree_parent/tree"; \
		fi; \
		$(GITLEAKS) dir --no-banner --no-color --redact=100 --exit-code 23 --report-format json --report-path $(PUBLICATION_REPORT_DIR)/gitleaks.json "$$task_scan_root"

sbom: prepare-cyclonedx-gomod
	@install -d -m 0700 $(PUBLICATION_REPORT_DIR)
	@set -e; \
		task_sbom_root="."; \
		task_tree_parent=""; \
		cleanup() { if [[ -n "$$task_tree_parent" ]]; then case "$$task_tree_parent" in /tmp/yhc-sbom-tree.*) rm -rf -- "$$task_tree_parent" ;; esac; fi; }; \
		trap cleanup EXIT; \
		if [[ -e "$$task_sbom_root/.git" ]]; then \
			task_tree_parent="$$(mktemp -d /tmp/yhc-sbom-tree.XXXXXX)"; \
			task_source_commit="$$(git rev-parse HEAD)"; \
			$(GO) run ./scripts/publication materialize --config $(PUBLICATION_CONFIG) --source-commit "$$task_source_commit" --output "$$task_tree_parent/tree"; \
			task_sbom_root="$$task_tree_parent/tree"; \
		fi; \
		cd "$$task_sbom_root"; \
		GOOS=linux GOARCH=amd64 CGO_ENABLED=0 $(CYCLONEDX_GOMOD) mod -licenses -test -json -noserial -notimestamp -output $(abspath $(PUBLICATION_SBOM_GENERATED)) .

license-check: sbom
	$(GO) run ./scripts/publication licenses --config $(PUBLICATION_CONFIG) --root . --sbom $(abspath $(PUBLICATION_SBOM_GENERATED)) --output $(PUBLICATION_LICENSE_REPORT)

node-sbom:
	$(GO) run ./scripts/publication node-sbom --config $(PUBLICATION_CONFIG) --root . --output $(NODE_SBOM_GENERATED)

node-license-check: node-sbom
	@test -s $(NODE_SBOM_GENERATED) || { echo "generated Node SBOM is missing" >&2; exit 1; }

desktop-audit:
	cd desktop && npm ci --ignore-scripts --no-fund --no-audit
	cd desktop && npm audit --audit-level=high

# CI runs each public-release safety check on every change. These commands are
# intentionally separate so a later prerequisite cannot hide a skipped gate.
publication-safety:
	$(MAKE) publication-check-policy
	$(MAKE) publication-scan-expression PUBLICATION_ROOT=.
	$(MAKE) vuln-check
	$(MAKE) license-check
	$(MAKE) node-license-check
	$(MAKE) desktop-audit
	$(MAKE) secret-check PUBLICATION_ROOT=.

verify-publication:
	@git diff --quiet && git diff --cached --quiet && test -z "$$(git status --porcelain --untracked-files=all)" || { echo "verify-publication requires a clean source tree" >&2; exit 1; }
	$(MAKE) publication-inventory
	$(MAKE) publication-check-policy
	$(MAKE) publication-scan-expression PUBLICATION_ROOT=.
	$(MAKE) vuln-check
	$(MAKE) secret-check PUBLICATION_ROOT=.
	$(MAKE) license-check
	$(MAKE) node-license-check
	$(MAKE) desktop-audit

verify-publication-tree:
	@test ! -e .git || { echo "verify-publication-tree requires a tree without .git" >&2; exit 1; }
	$(MAKE) publication-check-tree PUBLICATION_ROOT=.
	$(MAKE) publication-scan-expression PUBLICATION_ROOT=.
	$(MAKE) secret-check PUBLICATION_ROOT=.
	$(MAKE) vuln-check
	$(MAKE) license-check
	$(MAKE) node-license-check

# ── Repository setup ──────────────────────────────────
setup-git-hooks:
	git config core.hooksPath .githooks
	@echo "Git hooks enabled from .githooks"

# ── Prepare tools ──────────────────────────────────────
prepare-gofumpt:
ifeq ($(origin GOFM),command line)
	@command -v "$(GOFM)" >/dev/null
else
	@if ! $(GO) version -m $(GOFM) 2>/dev/null | awk '$$1 == "mod" && $$2 == "mvdan.cc/gofumpt" && $$3 == "$(GOFUMPT_VERSION)" { found = 1 } END { exit !found }'; then \
		GOBIN=$(dir $(GOFM)) $(GO) install mvdan.cc/gofumpt@$(GOFUMPT_VERSION); \
	fi
endif

prepare-golangci-lint:
	@$(GOLINT) version 2>/dev/null | grep -q "version $(GOLANGCI_LINT_VERSION) built with $(GO_TOOLCHAIN_VERSION)" || GOTOOLCHAIN=auto $(GO) install github.com/golangci/golangci-lint/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)

prepare-golangci-lint-v2:
	@mkdir -p $(GOLINT_V2_DIR)
	@if ! $(GOLINT_V2) version 2>/dev/null | grep -q "version $(GOLANGCI_LINT_V2_VERSION) built with $(GO_TOOLCHAIN_VERSION)"; then \
		GOBIN=$(GOLINT_V2_DIR) GOTOOLCHAIN=auto $(GO) install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v$(GOLANGCI_LINT_V2_VERSION); \
		mv $(GOLINT_V2_DIR)/golangci-lint $(GOLINT_V2); \
	fi

prepare-gotestsum:
	@$(GO) version -m $(GOTEST) 2>/dev/null | grep -q "gotest.tools/gotestsum $(GOTESTSUM_VERSION)" || $(GO) install gotest.tools/gotestsum@$(GOTESTSUM_VERSION)

prepare-dlv:
	@command -v $(DLV) >/dev/null 2>&1 || $(GO) install github.com/go-delve/delve/cmd/dlv@latest

# ── Public canonical cutover recovery ──────────────────
.PHONY: cutover-recovery-capture cutover-recovery-verify

CUTOVER_PRIVATE_ROOT ?=
CUTOVER_PUBLIC_ROOT ?=
CUTOVER_ARCHIVE_ROOT ?=
CUTOVER_INPUT ?=
CUTOVER_MANIFEST ?=
CUTOVER_PHASE ?= pre-move

cutover-recovery-capture:
	@test -n "$(CUTOVER_PRIVATE_ROOT)" || { echo "CUTOVER_PRIVATE_ROOT is required" >&2; exit 2; }
	@test -n "$(CUTOVER_PUBLIC_ROOT)" || { echo "CUTOVER_PUBLIC_ROOT is required" >&2; exit 2; }
	@test -n "$(CUTOVER_ARCHIVE_ROOT)" || { echo "CUTOVER_ARCHIVE_ROOT is required" >&2; exit 2; }
	@test -n "$(CUTOVER_INPUT)" || { echo "CUTOVER_INPUT is required" >&2; exit 2; }
	@test -n "$(CUTOVER_MANIFEST)" || { echo "CUTOVER_MANIFEST is required" >&2; exit 2; }
	$(GO) run ./scripts/cutover_recovery capture --private-root "$(CUTOVER_PRIVATE_ROOT)" --public-root "$(CUTOVER_PUBLIC_ROOT)" --archive-root "$(CUTOVER_ARCHIVE_ROOT)" --input "$(CUTOVER_INPUT)" --output "$(CUTOVER_MANIFEST)"

cutover-recovery-verify:
	@test -n "$(CUTOVER_MANIFEST)" || { echo "CUTOVER_MANIFEST is required" >&2; exit 2; }
	@test -n "$(CUTOVER_PHASE)" || { echo "CUTOVER_PHASE is required" >&2; exit 2; }
	$(GO) run ./scripts/cutover_recovery verify --manifest "$(CUTOVER_MANIFEST)" --phase "$(CUTOVER_PHASE)"

# CI smokes: assemble native unpacked apps without producing release media.
desktop-package-smoke-darwin-amd64: desktop-stage-darwin-amd64 desktop-install
	npm --prefix desktop run package -- --mac --x64

desktop-package-smoke-darwin-arm64: desktop-stage-darwin-arm64 desktop-install
	npm --prefix desktop run package -- --mac --arm64

desktop-package-smoke-linux-amd64: desktop-stage-linux-amd64 desktop-install
	npm --prefix desktop run package -- --linux --x64

desktop-package-smoke-windows-amd64: desktop-stage-windows-amd64 desktop-install
	npm --prefix desktop run package -- --win --x64

desktop-unpacked-lifecycle-smoke-windows-amd64: desktop-package-smoke-windows-amd64
	node desktop/scripts/unpacked_lifecycle_smoke.cjs --app desktop/dist/win-unpacked/YHC.exe

desktop-unpacked-crash-containment-smoke-windows-amd64: desktop-package-smoke-windows-amd64
	node desktop/scripts/unpacked_lifecycle_smoke.cjs --app desktop/dist/win-unpacked/YHC.exe --crash-backend

desktop-unpacked-native-smokes-windows-amd64: desktop-package-smoke-windows-amd64
	node desktop/scripts/unpacked_lifecycle_smoke.cjs --app desktop/dist/win-unpacked/YHC.exe
	node desktop/scripts/unpacked_lifecycle_smoke.cjs --app desktop/dist/win-unpacked/YHC.exe --crash-backend

desktop-unpacked-lifecycle-smoke-darwin-amd64: desktop-package-smoke-darwin-amd64
	node desktop/scripts/unpacked_lifecycle_smoke.cjs --app desktop/dist/mac/YHC.app/Contents/MacOS/YHC

desktop-unpacked-window-reopen-smoke-darwin-amd64: desktop-package-smoke-darwin-amd64
	node desktop/scripts/unpacked_lifecycle_smoke.cjs --app desktop/dist/mac/YHC.app/Contents/MacOS/YHC --reopen-window

desktop-unpacked-crash-containment-smoke-darwin-amd64: desktop-package-smoke-darwin-amd64
	node desktop/scripts/unpacked_lifecycle_smoke.cjs --app desktop/dist/mac/YHC.app/Contents/MacOS/YHC --crash-backend

desktop-unpacked-native-smokes-darwin-amd64: desktop-package-smoke-darwin-amd64
	node desktop/scripts/unpacked_lifecycle_smoke.cjs --app desktop/dist/mac/YHC.app/Contents/MacOS/YHC --reopen-window
	node desktop/scripts/unpacked_lifecycle_smoke.cjs --app desktop/dist/mac/YHC.app/Contents/MacOS/YHC --crash-backend

desktop-unpacked-lifecycle-smoke-darwin-arm64: desktop-package-smoke-darwin-arm64
	node desktop/scripts/unpacked_lifecycle_smoke.cjs --app desktop/dist/mac-arm64/YHC.app/Contents/MacOS/YHC

.PHONY: desktop-unpacked-shared-settings-smoke-darwin-arm64
desktop-unpacked-shared-settings-smoke-darwin-arm64: desktop-package-smoke-darwin-arm64
	node desktop/scripts/unpacked_lifecycle_smoke.cjs --app desktop/dist/mac-arm64/YHC.app/Contents/MacOS/YHC --shared-settings

desktop-unpacked-window-reopen-smoke-darwin-arm64: desktop-package-smoke-darwin-arm64
	node desktop/scripts/unpacked_lifecycle_smoke.cjs --app desktop/dist/mac-arm64/YHC.app/Contents/MacOS/YHC --reopen-window

desktop-unpacked-crash-containment-smoke-darwin-arm64: desktop-package-smoke-darwin-arm64
	node desktop/scripts/unpacked_lifecycle_smoke.cjs --app desktop/dist/mac-arm64/YHC.app/Contents/MacOS/YHC --crash-backend

desktop-unpacked-native-smokes-darwin-arm64: desktop-package-smoke-darwin-arm64
	node desktop/scripts/unpacked_lifecycle_smoke.cjs --app desktop/dist/mac-arm64/YHC.app/Contents/MacOS/YHC --reopen-window
	node desktop/scripts/unpacked_lifecycle_smoke.cjs --app desktop/dist/mac-arm64/YHC.app/Contents/MacOS/YHC --crash-backend

desktop-unpacked-lifecycle-smoke-linux-amd64: desktop-package-smoke-linux-amd64
	node desktop/scripts/unpacked_lifecycle_smoke.cjs --app desktop/dist/linux-unpacked/yhc-desktop

desktop-unpacked-lifecycle-smoke-linux-amd64-ci: desktop-package-smoke-linux-amd64
	node desktop/scripts/unpacked_lifecycle_smoke.cjs --app desktop/dist/linux-unpacked/yhc-desktop --no-sandbox

desktop-unpacked-crash-containment-smoke-linux-amd64: desktop-package-smoke-linux-amd64
	node desktop/scripts/unpacked_lifecycle_smoke.cjs --app desktop/dist/linux-unpacked/yhc-desktop --crash-backend

desktop-unpacked-crash-containment-smoke-linux-amd64-ci: desktop-package-smoke-linux-amd64
	node desktop/scripts/unpacked_lifecycle_smoke.cjs --app desktop/dist/linux-unpacked/yhc-desktop --crash-backend --no-sandbox

desktop-unpacked-active-turn-crash-smoke-linux-amd64: desktop-package-smoke-linux-amd64
	node desktop/scripts/unpacked_lifecycle_smoke.cjs --app desktop/dist/linux-unpacked/yhc-desktop --crash-active-turn

desktop-unpacked-active-turn-crash-smoke-linux-amd64-ci: desktop-package-smoke-linux-amd64
	node desktop/scripts/unpacked_lifecycle_smoke.cjs --app desktop/dist/linux-unpacked/yhc-desktop --crash-active-turn --no-sandbox

# desktop_slim omits Chroma. Prime the reviewed dependency before the
# offline license check, including on builders with an empty module cache.
.PHONY: desktop-license-bundle
desktop-license-bundle:
	GOWORK=off $(GO) mod download github.com/alecthomas/chroma/v2
	$(MAKE) license-bundle

# CLI distributions retain readable third-party material beside every executable.
license-bundle:
	$(GO) run ./scripts/publication bundle-licenses --config $(PUBLICATION_CONFIG) --root . --output $(BUILD_DIR)/publication/licenses

cli-license-bundles: build/linux-amd64/yhc build/darwin-amd64/yhc build/darwin-arm64/yhc build/windows-amd64/yhc.exe
	@for target in linux-amd64 darwin-amd64 darwin-arm64 windows-amd64; do \
		$(GO) run ./scripts/publication bundle-licenses --config $(PUBLICATION_CONFIG) --root . --output $(BUILD_DIR)/$$target/licenses || exit $$?; \
	done

cli-package: build
	@for target in linux-amd64 darwin-amd64 darwin-arm64 windows-amd64; do \
		$(GO) run ./scripts/publication package-cli --config $(PUBLICATION_CONFIG) --root . --target $$target --output $(BUILD_DIR)/packages/yhc-$$target.zip || exit $$?; \
	done
