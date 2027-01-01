SHELL := /bin/sh
RELEASE_GO := $(shell cat .go-version)
VENDOR ?= openbao
VERSION ?= dev
COMMIT ?= $(shell git rev-parse HEAD 2>/dev/null || echo unknown)
IMAGE ?= pandokos:dev
RECOGNIZER_IMAGE ?= pandokos-recognizer:local
RECOGNIZER_BUILD_ARGS ?=
RECOGNIZER_LOCAL := local/recognizer
# The recognizer that speaks contract version 2, beside the one Pandokos uses (recognizer2/).
RECOGNIZER2_IMAGE ?= pandokos-recognizer:next
RECOGNIZER2_BUILD_ARGS ?=
RECOGNIZER2_LOCAL := local/recognizer2
RECOGNIZER2_TEXTS ?= $(or $(TMPDIR),/tmp)/pandokos-texts
# The Python of the recognizer's image; the model and the packages made on the host are made with it.
PYTHON ?= python3.13
PKG := github.com/pandokos/pandokos
LDFLAGS := -s -w -buildid= -X $(PKG)/internal/buildinfo.Version=$(VERSION) -X $(PKG)/internal/buildinfo.Commit=$(COMMIT)
GOVULNCHECK := golang.org/x/vuln/cmd/govulncheck@v1.9.0
GITLEAKS := github.com/zricethezav/gitleaks/v8@v8.30.1
SQLC := github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.1
GENERATED := internal/kernel/adminapi internal/kernel/store/queries internal/modules/llmgateway/queries internal/modules/credentialbroker/queries internal/modules/pseudonymization/queries docs/reference/permissions.md docs/reference/tenant-export.v1.schema.json internal/kernel/tenantexport docs/reference/events
FUZZTIME ?= 30s

# Loads local/testdb/env (written by make db-up) unless the variable is already set.
DBENV = set -a; if [ -z "$$PANDOKOS_TEST_DATABASE_URL" ] && [ -f local/testdb/env ]; then . ./local/testdb/env; fi; set +a;
# Loads local/testvalkey/env (written by make valkey-up) unless the variable is already set.
VKENV = set -a; if [ -z "$$PANDOKOS_TEST_VALKEY_ADDR" ] && [ -f local/testvalkey/env ]; then . ./local/testvalkey/env; fi; set +a;

.PHONY: help build test test-sdk test-sdk-python sdk-python-env test-sdk-ts test-compose test-container test-browser fuzz bench fmt fmt-check vet lint tidy vuln image check clean db-up db-down valkey-up valkey-down test-sentinel idp-up idp-down test-idp transit-up transit-down test-transit test-nodb test-failures previous-binary test-upgrade test-drill chart-tools chart-lint test-kind next-binary next-image load-smoke load-up load-down load load-data migrations-sum generate generate-check secrets recognizer-model recognizer-deps recognizer-image test-recognizer recognizer-measure recognizer2-model recognizer2-deps recognizer2-image recognizer2-texts test-recognizer2 recognizer2-measure recognizer2-budget names-raw names common-passwords budget live

help: ## Show the targets
	@grep -E '^[a-z0-9-]+:.*## ' $(MAKEFILE_LIST) | sed 's/:.*## /\t/'

build: ## Build bin/pandokos
	CGO_ENABLED=0 go build -trimpath -ldflags '$(LDFLAGS)' -o bin/pandokos ./cmd/pandokos

test: ## All tests of the root module, with the race detector (needs make db-up); internal/modules/llmgateway/limits on its own, as in CI
	@$(DBENV) $(VKENV) go test -race -count=1 -timeout 30m $$(go list ./... | grep -vx github.com/pandokos/pandokos/internal/modules/llmgateway/limits)
	@$(DBENV) $(VKENV) go test -race -count=1 -timeout 45m ./internal/modules/llmgateway/limits/

test-nodb: ## The same without the tests that need PostgreSQL (local use only, refused in CI)
	PANDOKOS_TEST_NO_DATABASE=1 PANDOKOS_TEST_NO_POOLER=1 PANDOKOS_TEST_NO_DATABASE_TLS=1 PANDOKOS_TEST_NO_VALKEY=1 go test -race -count=1 ./...

test-sdk: ## Official SDK suite (nested module, release toolchain; needs make db-up)
	@$(DBENV) $(VKENV) cd test/sdk && GOTOOLCHAIN=go$(RELEASE_GO) go test -race -count=1 ./...

test-sdk-python: ## Python SDK suite (needs python3.13 and the locked packages: make sdk-python-env)
	cd test/sdk && PANDOKOS_SDK_PYTHON=$(CURDIR)/local/sdk-venv/bin/python GOTOOLCHAIN=go$(RELEASE_GO) \
		go test -tags sdkexternal -count=1 -run '^TestPythonSDK$$' ./...

sdk-python-env: ## Create local/sdk-venv from the hash-locked requirements
	python3.13 -m venv local/sdk-venv
	local/sdk-venv/bin/pip install --require-hashes --no-deps --only-binary :all: -r test/sdk/python/requirements.txt

test-sdk-ts: ## TypeScript SDK suite (needs node 22: npm ci runs first)
	cd test/sdk/ts && npm ci --ignore-scripts --no-audit --no-fund
	cd test/sdk && PANDOKOS_SDK_NODE=$$(command -v node) GOTOOLCHAIN=go$(RELEASE_GO) \
		go test -tags sdkexternal -count=1 -run '^TestTypeScriptSDK$$' ./...

test-compose: ## The Compose quick-start against a built image (not the replicas reference or the tests of the recognizer, which CI runs on their own): make image first
	PANDOKOS_TEST_IMAGE=$(IMAGE) go test -tags compose -count=1 -timeout 25m -skip '^TestReplicas|^TestRecognizer' ./test/compose/

test-container: ## Tests against a built image: make image and make db-up first
	@$(DBENV) PANDOKOS_TEST_IMAGE=$(IMAGE) go test -tags container -count=1 ./test/container/

test-browser: ## Browser tests with headless Chrome against the binary: make build and make db-up first (fails without Chrome)
	@$(DBENV) $(VKENV) go test -tags browser -count=1 ./test/browser/...

db-up: ## Start the test PostgreSQL and PgBouncer (Docker; the floor, or PANDOKOS_TEST_PG=latest, 17 or 18)
	sh test/db/up.sh

db-down: ## Stop them and discard the data
	docker compose -f test/db/compose.yaml down -v

valkey-up: ## Start the test Valkey (Docker; the latest, or PANDOKOS_TEST_VALKEY=floor)
	sh test/valkey/up.sh

valkey-down: ## Stop it and discard the data
	sh test/valkey/down.sh

test-sentinel: ## Discovery and failover of the counter store through Sentinel: starts and destroys its own Compose project (needs Docker)
	go test -tags sentinel -count=1 -timeout 20m ./test/valkey/...

idp-up: ## Start Keycloak, Ory Hydra and Authentik for the issuer tests (Docker)
	sh test/idp/up.sh

idp-down: ## Stop them and discard their data
	sh test/idp/down.sh

test-idp: ## Trusted issuer tests against Keycloak, Hydra and Authentik (needs make db-up and make idp-up)
	@$(DBENV) set -a; . ./local/idp/env; set +a; GOTOOLCHAIN=go$(RELEASE_GO) go test -tags idp -count=1 ./test/idp/...

transit-up: ## Start OpenBao or HashiCorp Vault for the key service tests (Docker; VENDOR=openbao|vault)
	sh test/transit/up.sh $(VENDOR)

transit-down: ## Stop it and discard its data
	sh test/transit/down.sh

test-transit: ## Key service conformance and exit tests against the running service (needs make db-up and make transit-up)
	@$(DBENV) set -a; . ./local/transit/env; set +a; go test -tags transit -count=1 -timeout 20m ./test/transit/...

previous-binary: ## Build the previous release named by test/upgrade/PREVIOUS into local/previous, with the version of its newest migration in local/previous/schema-version (for make test-upgrade and T-R140)
	@set -eu; . ./test/upgrade/PREVIOUS; rm -rf local/previous; mkdir -p local/previous/src; \
	git fetch --quiet origin "$$commit"; git archive "$$commit" | tar -x -C local/previous/src; \
	cd local/previous/src && CGO_ENABLED=0 GOFLAGS=-mod=readonly go build -trimpath \
	  -ldflags "-s -w -buildid= -X $(PKG)/internal/buildinfo.Version=$${version#v} -X $(PKG)/internal/buildinfo.Commit=$$commit" \
	  -o ../pandokos ./cmd/pandokos; \
	find internal -path '*/migrations/sql/*.sql' -printf '%f\n' | sed -n 's/^\([0-9][0-9]*\)_.*/\1/p' | sort -n | tail -1 | sed 's/^0*//' > ../schema-version; \
	cd ../.. && rm -rf previous/src

test-failures: ## Each dependency of the product fails, against the built binary behind a proxy (needs make db-up valkey-up)
	@$(DBENV) $(VKENV) go test -tags failures -count=1 -timeout 15m ./test/failures/...

test-upgrade: ## Upgrade from the previous release, with traffic (needs make db-up and make previous-binary)
	@$(DBENV) $(VKENV) go test -tags upgrade -count=1 -timeout 20m ./test/upgrade/...

chart-tools: ## Download the chart and cluster tools pinned in test/kind/tools.lock into local/tools (checksums verified)
	sh test/kind/tools.sh

chart-lint: ## Render and lint tests of the Helm chart with Helm 4 and with Helm 3 (needs make chart-tools)
	PATH="$(CURDIR)/local/tools:$$PATH" PANDOKOS_CHART_HELM=helm go test -tags chart -count=1 ./test/chart/...
	PATH="$(CURDIR)/local/tools:$$PATH" PANDOKOS_CHART_HELM=helm3 go test -tags chart -count=1 ./test/chart/...

test-kind: ## Cluster suite on kind (K8S=oldest|newest, default newest): needs make chart-tools and the PANDOKOS_TEST_IMAGE* images (make image next-image)
	PATH="$(CURDIR)/local/tools:$$PATH" PANDOKOS_TEST_K8S=$(or $(K8S),newest) go test -tags kind -count=1 -timeout 60m ./test/kind/...

next-binary: ## Build this tree plus one synthetic migration into local/next/pandokos (NEXT=incompatible: local/next-incompatible; NEXT=module: local/next-module, the migration in the gateway's directory)
	@set -eu; \
	owner=internal/kernel/store/migrations; \
	case "$(or $(NEXT),compatible)" in \
	  compatible) dir=local/next; bump=0; rm -rf local/next/src local/next/pandokos ;; \
	  incompatible) dir=local/next-incompatible; bump=1; rm -rf local/next-incompatible/src local/next-incompatible/pandokos ;; \
	  module) dir=local/next-module; bump=0; owner=internal/modules/llmgateway/migrations; rm -rf local/next-module/src local/next-module/pandokos ;; \
	  *) echo "NEXT must be compatible, incompatible or module"; exit 1 ;; \
	esac; \
	mkdir -p "$$dir/src"; \
	cp -r cmd internal go.mod go.sum Dockerfile "$$dir/src/"; \
	n=$$(ls "$$dir"/src/internal/kernel/store/migrations/sql "$$dir"/src/internal/modules/*/migrations/sql 2>/dev/null | sed -n 's/^\([0-9][0-9]*\)_.*/\1/p' | sort -n | tail -1 | sed 's/^0*//'); \
	next=$$(printf '%04d' $$((n + 1))); from=$$((n + bump)); \
	sqld="$$dir/src/$$owner/sql"; mkdir -p "$$sqld"; \
	{ printf -- '-- pandokos:compatible-from %s\n' "$$from"; cat test/upgrade/next/probe.sql; } > "$$sqld/$${next}_next_probe.sql"; \
	( cd "$$sqld" && for f in *.sql; do printf '%s %s\n' "$$f" "$$(sha256sum "$$f" | cut -d' ' -f1)"; done > ../migrations.sum ); \
	( cd "$$dir/src" && CGO_ENABLED=0 go build -trimpath \
	  -ldflags "-s -w -buildid= -X $(PKG)/internal/buildinfo.Version=next -X $(PKG)/internal/buildinfo.Commit=$(COMMIT)" \
	  -o ../pandokos ./cmd/pandokos )

next-image: ## Build the images of the two next-schema builds (after make next-binary and make next-binary NEXT=incompatible)
	docker build --build-arg VERSION=next -t pandokos:ci-next local/next/src
	docker build --build-arg VERSION=next -t pandokos:ci-next-incompatible local/next-incompatible/src

test-drill: ## The restore drill: starts and destroys its own PostgreSQL and key service (needs Docker)
	go test -tags drill -count=1 -timeout 30m -parallel 4 ./test/drill/...

load-smoke: ## Smoke test of the load harness: a few calls and streams through the built binary and direct, counts only, no time (needs make db-up)
	@$(DBENV) go test -tags loadsmoke -count=1 -timeout 5m ./test/load/

load-up: ## Start the services of the installation that is measured (PostgreSQL that commits durably, PgBouncer, Valkey)
	sh test/load/up.sh

load-down: ## Stop them and discard their data (the reports in local/load stay)
	sh test/load/down.sh

load: ## The measured experiments, alone on the machine (needs make load-up). X=name,name picks some; SHORT=1: a short form, not a figure; PROFILE=1: the profile build; FORCE=1: on a machine at work, not a figure
	@load=$$(cut -d' ' -f1 /proc/loadavg) || exit 1; \
	if [ "$(FORCE)" != 1 ] && awk -v load="$$load" 'BEGIN { exit !(load > 0.5) }'; then \
	  echo "load: the load of the last minute is $$load, over 0.5: nothing was run (FORCE=1 runs anyway and the reports say so)" >&2; exit 1; fi; \
	if [ ! -f local/load/env ]; then echo "load: run make load-up first" >&2; exit 1; fi; \
	set -a; . ./local/load/env; set +a; \
	X="$(X)" SHORT="$(SHORT)" FORCE="$(FORCE)" PROFILE="$(PROFILE)" go test -tags load -count=1 -timeout 0 -v -run '^TestLoad$$' ./test/load/

load-data: ## The experiments on large data sets, alone on the machine (needs make load-up). X=name,name; ROWS=n; SHORT=1: 100,000 rows at most, not a figure; FORCE=1
	@load=$$(cut -d' ' -f1 /proc/loadavg) || exit 1; \
	if [ "$(FORCE)" != 1 ] && awk -v load="$$load" 'BEGIN { exit !(load > 0.5) }'; then \
	  echo "load-data: the load of the last minute is $$load, over 0.5: nothing was run (FORCE=1 runs anyway and the reports say so)" >&2; exit 1; fi; \
	if [ ! -f local/load/env ]; then echo "load-data: run make load-up first" >&2; exit 1; fi; \
	set -a; . ./local/load/env; set +a; \
	X="$(X)" ROWS="$(ROWS)" SHORT="$(SHORT)" FORCE="$(FORCE)" go test -tags load -count=1 -timeout 0 -v -run '^TestLoadData$$' ./test/load/

migrations-sum: ## Rewrite the checksum file of each directory of migrations that holds SQL (the kernel's and each module's)
	@for d in internal/kernel/store/migrations/sql internal/modules/*/migrations/sql; do \
	  ls "$$d"/*.sql >/dev/null 2>&1 || continue; \
	  ( cd "$$d" && for f in *.sql; do printf '%s %s\n' "$$f" "$$(sha256sum "$$f" | cut -d' ' -f1)"; done > ../migrations.sum ); \
	done

generate: ## Regenerate internal/kernel/adminapi and the export schema (apigen), docs/reference/permissions.md (permdoc), docs/reference/events (the event schemas) and internal/kernel/store/queries, internal/modules/llmgateway/queries, internal/modules/credentialbroker/queries and internal/modules/pseudonymization/queries (sqlc)
	go run ./internal/apigen -spec api/openapi/admin.v1.yaml -out internal/kernel/adminapi/adminapi.gen.go -export-schema docs/reference/tenant-export.v1.schema.json
	cp docs/reference/tenant-export.v1.schema.json internal/kernel/tenantexport/tenant-export.v1.schema.json
	mkdir -p docs/reference/events && rm -f docs/reference/events/*.schema.json && cp internal/kernel/outbox/schema/*.schema.json internal/modules/llmgateway/events/*.schema.json internal/modules/credentialbroker/events/*.schema.json docs/reference/events/
	go run ./internal/permdoc -out docs/reference/permissions.md
	CGO_ENABLED=0 GOTOOLCHAIN=go$(RELEASE_GO) go run $(SQLC) generate

generate-check: generate ## Fail if the generated code is not what is committed
	@test -z "$$(git status --porcelain -- $(GENERATED))" || { git status --porcelain -- $(GENERATED); echo "generated code is not current: run make generate and commit the result"; exit 1; }

fuzz: ## Run each fuzz target for FUZZTIME
	go test ./internal/modules/llmgateway/family/openai/ -run '^$$' -fuzz '^FuzzParseRequest$$' -fuzztime $(FUZZTIME)
	go test ./internal/modules/llmgateway/family/openai/ -run '^$$' -fuzz '^FuzzPrepareRequest$$' -fuzztime $(FUZZTIME)
	go test ./internal/modules/llmgateway/family/openai/ -run '^$$' -fuzz '^FuzzReadUsage$$' -fuzztime $(FUZZTIME)
	go test ./internal/modules/llmgateway/family/openai/ -run '^$$' -fuzz '^FuzzStreamReader$$' -fuzztime $(FUZZTIME)
	go test ./internal/modules/llmgateway/family/openai/ -run '^$$' -fuzz '^FuzzResponsesStreamReader$$' -fuzztime $(FUZZTIME)
	go test ./internal/modules/llmgateway/family/ -run '^$$' -fuzz '^FuzzFlattenUsage$$' -fuzztime $(FUZZTIME)
	go test ./internal/modules/llmgateway/usage/ -run '^$$' -fuzz '^FuzzParseMetadata$$' -fuzztime $(FUZZTIME)
	go test ./internal/modules/llmgateway/pricing/ -run '^$$' -fuzz '^FuzzParseDecimal$$' -fuzztime $(FUZZTIME)
	go test ./internal/kernel/authn/ -run '^$$' -fuzz '^FuzzParse$$' -fuzztime $(FUZZTIME)
	go test ./internal/kernel/authn/ -run '^$$' -fuzz '^FuzzParseToken$$' -fuzztime $(FUZZTIME)
	go test ./internal/modules/llmgateway/family/anthropic/ -run '^$$' -fuzz '^FuzzAnthropicStreamReader$$' -fuzztime $(FUZZTIME)
	go test ./internal/modules/llmgateway/family/anthropic/ -run '^$$' -fuzz '^FuzzAnthropicReadUsage$$' -fuzztime $(FUZZTIME)
	go test ./internal/modules/llmgateway/family/anthropic/ -run '^$$' -fuzz '^FuzzAnthropicParseRequest$$' -fuzztime $(FUZZTIME)
	go test ./internal/modules/llmgateway/family/sse/ -run '^$$' -fuzz '^FuzzFraming$$' -fuzztime $(FUZZTIME)
	go test ./internal/modules/llmgateway/family/openai/ -run '^$$' -fuzz '^FuzzOutputBound$$' -fuzztime $(FUZZTIME)
	go test ./internal/modules/llmgateway/family/anthropic/ -run '^$$' -fuzz '^FuzzOutputBound$$' -fuzztime $(FUZZTIME)
	go test ./internal/kernel/password/ -run '^$$' -fuzz '^FuzzParsePHC$$' -fuzztime $(FUZZTIME)
	go test ./internal/kernel/session/ -run '^$$' -fuzz '^FuzzParseToken$$' -fuzztime $(FUZZTIME)
	go test ./internal/kernel/oidc/ -run '^$$' -fuzz '^FuzzGroups$$' -fuzztime $(FUZZTIME)
	go test ./internal/kernel/authz/ -run '^$$' -fuzz '^FuzzEffective$$' -fuzztime $(FUZZTIME)
	go test ./internal/modules/credentialbroker/call/ -run '^$$' -fuzz '^FuzzTarget$$' -fuzztime $(FUZZTIME)
	go test ./internal/modules/credentialbroker/call/ -run '^$$' -fuzz '^FuzzParseReturn$$' -fuzztime $(FUZZTIME)
	go test ./internal/modules/pseudonymization/policy/ -run '^$$' -fuzz '^FuzzExpression$$' -fuzztime $(FUZZTIME)
	go test ./internal/kernel/vault/ -run '^$$' -fuzz '^FuzzTransitAnswer$$' -fuzztime $(FUZZTIME)
	go test ./internal/modules/llmgateway/limits/ -run '^$$' -fuzz '^FuzzDecodeStoreReply$$' -fuzztime $(FUZZTIME)
	go test ./internal/modules/llmgateway/limits/ -run '^$$' -fuzz '^FuzzDecodeLoadRequest$$' -fuzztime $(FUZZTIME)
	go test ./internal/kernel/jwks/ -run '^$$' -fuzz '^FuzzParseKeySet$$' -fuzztime $(FUZZTIME)
	go test ./internal/kernel/jwks/ -run '^$$' -fuzz '^FuzzMetadata$$' -fuzztime $(FUZZTIME)
	go test ./internal/kernel/oidc/ -run '^$$' -fuzz '^FuzzProviderAnswers$$' -fuzztime $(FUZZTIME)
	go test ./internal/modules/llmgateway/pricing/genaiprices/ -run '^$$' -fuzz '^FuzzParse$$' -fuzztime $(FUZZTIME)
	go test ./internal/kernel/admin/ -run '^$$' -fuzz '^FuzzDecodeCursor$$' -fuzztime $(FUZZTIME)
	go test ./internal/kernel/adminapi/ -run '^$$' -fuzz '^FuzzDecodeBody$$' -fuzztime $(FUZZTIME)
	go test ./internal/kernel/move/ -run '^$$' -fuzz '^FuzzReadManifest$$' -fuzztime $(FUZZTIME)
	go test ./internal/kernel/move/ -run '^$$' -fuzz '^FuzzCopyText$$' -fuzztime $(FUZZTIME)
	go test ./internal/kernel/authn/ -run '^$$' -fuzz '^FuzzConfirmationClaim$$' -fuzztime $(FUZZTIME)
	go test ./internal/kernel/authn/ -run '^$$' -fuzz '^FuzzParseAuthorities$$' -fuzztime $(FUZZTIME)
	go test ./internal/kernel/adminapi/ -run '^$$' -fuzz '^FuzzMatch$$' -fuzztime $(FUZZTIME)
	go test ./internal/kernel/admin/ -run '^$$' -fuzz '^FuzzOrigin$$' -fuzztime $(FUZZTIME)
	go test ./internal/modules/pseudonymization/rules/ -run '^$$' -fuzz '^FuzzFind$$' -fuzztime $(FUZZTIME)
	go test ./internal/modules/pseudonymization/recognizer/ -run '^$$' -fuzz '^FuzzDecode$$' -fuzztime $(FUZZTIME)
	go test ./internal/modules/pseudonymization/detect/ -run '^$$' -fuzz '^FuzzFind$$' -fuzztime $(FUZZTIME)
	go test ./internal/modules/pseudonymization/psgateway/ -run '^$$' -fuzz '^FuzzRestoreInPieces$$' -fuzztime $(FUZZTIME)
	go test ./internal/modules/pseudonymization/psgateway/ -run '^$$' -fuzz '^FuzzCutAndJoin$$' -fuzztime $(FUZZTIME)
	go test ./internal/modules/pseudonymization/token/ -run '^$$' -fuzz '^FuzzScan$$' -fuzztime $(FUZZTIME)
	go test ./internal/modules/pseudonymization/jsontext/ -run '^$$' -fuzz '^FuzzDocument$$' -fuzztime $(FUZZTIME)
	go test ./internal/modules/pseudonymization/pattern/ -run '^$$' -fuzz '^FuzzFind$$' -fuzztime $(FUZZTIME)
	go test ./internal/kernel/outbox/ -run '^$$' -fuzz '^FuzzValidateURL$$' -fuzztime $(FUZZTIME)
	go test ./internal/kernel/egress/ -run '^$$' -fuzz '^FuzzClassify$$' -fuzztime $(FUZZTIME)
	go test ./internal/kernel/auditchain/ -run '^$$' -fuzz '^FuzzCanonical$$' -fuzztime $(FUZZTIME)
	go test ./internal/modules/llmgateway/family/openai/ -run '^$$' -fuzz '^FuzzInboundCredential$$' -fuzztime $(FUZZTIME)
	go test ./internal/modules/llmgateway/family/anthropic/ -run '^$$' -fuzz '^FuzzInboundCredential$$' -fuzztime $(FUZZTIME)
	go test ./internal/modules/credentialbroker/connection/ -run '^$$' -fuzz '^FuzzCanonicalBaseURL$$' -fuzztime $(FUZZTIME)
	go test ./internal/modules/credentialbroker/connection/ -run '^$$' -fuzz '^FuzzHeaderName$$' -fuzztime $(FUZZTIME)
	go test ./internal/modules/credentialbroker/connection/ -run '^$$' -fuzz '^FuzzEndpointURL$$' -fuzztime $(FUZZTIME)
	go test ./internal/modules/credentialbroker/call/ -run '^$$' -fuzz '^FuzzHeaderFilter$$' -fuzztime $(FUZZTIME)
	go test ./internal/modules/credentialbroker/oauth/ -run '^$$' -fuzz '^FuzzTokenAnswer$$' -fuzztime $(FUZZTIME)
	go test ./internal/modules/credentialbroker/oauth/ -run '^$$' -fuzz '^FuzzParseState$$' -fuzztime $(FUZZTIME)
	go test ./test/wire/ -run '^$$' -fuzz '^FuzzStreamRestorers$$' -fuzztime $(FUZZTIME)

bench: ## Usage reader, limits, gateway metrics, event-trigger and audit load benchmarks (the last two need make db-up, the limits make valkey-up)
	go test ./internal/modules/llmgateway/family/openai/ -run '^$$' -bench . -benchmem
	@$(VKENV) go test ./internal/modules/llmgateway/limits/ -run '^$$' -bench . -benchmem
	go test ./internal/modules/llmgateway/resolver/ -run '^$$' -bench . -benchmem
	go test ./internal/modules/llmgateway/gateway/ -run '^$$' -bench BenchmarkRequestWithMetrics -benchmem
	go test ./internal/modules/llmgateway/ledger/ -run '^$$' -bench BenchmarkLedgerBatchOutbox -benchmem
	go test ./test/pseudonymization/ -run '^$$' -bench . -benchtime 1x

fmt: ## Format the code
	gofmt -w cmd internal test

fmt-check: ## Fail if a file is not formatted
	@test -z "$$(gofmt -l cmd internal test)" || { gofmt -l cmd internal test; exit 1; }

vet: ## go vet
	go vet ./...

lint: ## golangci-lint
	golangci-lint run

tidy: ## Check that go.mod and go.sum are tidy
	go mod tidy -diff

vuln: ## govulncheck with the release toolchain
	GOTOOLCHAIN=go$(RELEASE_GO) go run $(GOVULNCHECK) -test ./...
	cd test/sdk && GOTOOLCHAIN=go$(RELEASE_GO) go run $(GOVULNCHECK) -test ./...

image: ## Build the container image for the local platform
	docker build --build-arg VERSION=$(VERSION) --build-arg COMMIT=$(COMMIT) -t $(IMAGE) .

recognizer-model: ## Build the recognizer's model on the host into local/recognizer/model, every file checked against recognizer/model.lock
	$(PYTHON) -m venv $(RECOGNIZER_LOCAL)/venv
	$(RECOGNIZER_LOCAL)/venv/bin/pip install -q --require-hashes --no-deps --only-binary :all: -r recognizer/build/requirements.txt
	@set -eu; src=$(RECOGNIZER_LOCAL)/src; \
	base=https://$$(awk '$$1 == "source" {print $$2}' recognizer/model.lock)/resolve/$$(awk '$$1 == "revision" {print $$2}' recognizer/model.lock); \
	awk '$$1 == "input" {print $$2, $$4}' recognizer/model.lock | while read -r sum file; do \
		echo "$$sum  $$src/$$file" | sha256sum -c --status 2>/dev/null && continue; \
		mkdir -p "$$src/$$(dirname "$$file")"; \
		curl -fsSL -A pandokos-build -o "$$src/$$file" "$$base/$$file"; \
		echo "$$sum  $$src/$$file" | sha256sum -c --quiet; \
	done
	$(RECOGNIZER_LOCAL)/venv/bin/python -I recognizer/build/shrink.py $(RECOGNIZER_LOCAL)/src recognizer/vocabulary.txt $(RECOGNIZER_LOCAL)/model
	awk '$$1 == "output" {print $$2 "  $(RECOGNIZER_LOCAL)/model/" $$3}' recognizer/model.lock | sha256sum -c

recognizer-deps: ## Install the recognizer's packages into local/recognizer/deps, for a build that cannot download
	$(PYTHON) -m pip install --require-hashes --no-deps --only-binary :all: --upgrade --target $(RECOGNIZER_LOCAL)/deps -r recognizer/requirements.txt

recognizer-image: ## Run the recognizer's unit tests and build its image (RECOGNIZER_BUILD_ARGS: further arguments of docker buildx build)
	docker buildx build -f recognizer/Dockerfile --target test $(RECOGNIZER_BUILD_ARGS) .
	docker buildx build -f recognizer/Dockerfile $(RECOGNIZER_BUILD_ARGS) --load -t $(RECOGNIZER_IMAGE) .

test-recognizer: ## Tests against the built recognizer image, the Compose tests included: make image and make recognizer-image first
	PANDOKOS_TEST_IMAGE=$(IMAGE) PANDOKOS_TEST_RECOGNIZER_IMAGE=$(RECOGNIZER_IMAGE) go test -tags recognizer -count=1 -timeout 50m ./test/recognizer/
	PANDOKOS_TEST_IMAGE=$(IMAGE) PANDOKOS_TEST_RECOGNIZER_IMAGE=$(RECOGNIZER_IMAGE) go test -tags compose -count=1 -timeout 15m -run '^TestRecognizer' ./test/compose/

recognizer-measure: ## Coverage, memory and times of the built recognizer image, reported in local/recognizer
	PANDOKOS_TEST_BUDGET=report PANDOKOS_TEST_IMAGE=$(IMAGE) PANDOKOS_TEST_RECOGNIZER_IMAGE=$(RECOGNIZER_IMAGE) go test -tags recognizer -count=1 -timeout 60m -v -run 'T189[5-9]|T1903' ./test/recognizer/

recognizer2-model: ## Build the next recognizer's model on the host into local/recognizer2/model, every file checked against recognizer2/model.lock
	$(PYTHON) -m venv $(RECOGNIZER2_LOCAL)/venv
	$(RECOGNIZER2_LOCAL)/venv/bin/pip install -q --require-hashes --no-deps --only-binary :all: -r recognizer2/build/requirements.txt
	@set -eu; src=$(RECOGNIZER2_LOCAL)/src; \
	base=https://$$(awk '$$1 == "source" {print $$2}' recognizer2/model.lock)/resolve/$$(awk '$$1 == "revision" {print $$2}' recognizer2/model.lock); \
	awk '$$1 == "input" {print $$2, $$4}' recognizer2/model.lock | while read -r sum file; do \
		echo "$$sum  $$src/$$file" | sha256sum -c --status 2>/dev/null && continue; \
		mkdir -p "$$src/$$(dirname "$$file")"; \
		curl -fsSL -A pandokos-build -o "$$src/$$file" "$$base/$$file"; \
		echo "$$sum  $$src/$$file" | sha256sum -c --quiet; \
	done
	$(RECOGNIZER2_LOCAL)/venv/bin/python -I recognizer2/build/quantize.py $(RECOGNIZER2_LOCAL)/src $(RECOGNIZER2_LOCAL)/model
	awk '$$1 == "output" {print $$2 "  $(RECOGNIZER2_LOCAL)/model/" $$3}' recognizer2/model.lock | sha256sum -c

recognizer2-deps: ## Install the next recognizer's packages into local/recognizer2/deps, for a build that cannot download
	$(PYTHON) -m pip install --require-hashes --no-deps --only-binary :all: --upgrade --target $(RECOGNIZER2_LOCAL)/deps -r recognizer2/requirements.txt

recognizer2-image: ## Run the next recognizer's unit tests and build its image (RECOGNIZER2_BUILD_ARGS: further arguments of docker buildx build)
	docker buildx build -f recognizer2/Dockerfile --target test $(RECOGNIZER2_BUILD_ARGS) .
	docker buildx build -f recognizer2/Dockerfile $(RECOGNIZER2_BUILD_ARGS) --load -t $(RECOGNIZER2_IMAGE) .

recognizer2-texts: ## Make the texts of the next recognizer's measures into RECOGNIZER2_TEXTS, outside the repository, and check them
	docker buildx build -f recognizer2/Dockerfile --target texts $(RECOGNIZER2_BUILD_ARGS) --output type=local,dest=$(RECOGNIZER2_TEXTS) .
	cd $(RECOGNIZER2_TEXTS) && sha256sum -c $(CURDIR)/test/recognizer2/texts.lock

test-recognizer2: ## Tests against the next recognizer's image: make recognizer2-image and recognizer2-texts first
	PANDOKOS_TEST_RECOGNIZER2_IMAGE=$(RECOGNIZER2_IMAGE) PANDOKOS_TEST_TEXTS=$(RECOGNIZER2_TEXTS) go test -tags recognizer2 -count=1 -timeout 120m ./test/recognizer2/...

recognizer2-measure: ## Quality of the built next recognizer on the texts and the Italian sets, reported in local/recognizer2
	PANDOKOS_TEST_RECOGNIZER2_IMAGE=$(RECOGNIZER2_IMAGE) PANDOKOS_TEST_TEXTS=$(RECOGNIZER2_TEXTS) go test -tags recognizer2 -count=1 -timeout 90m -v -run 'TestT2733|TestT2734' ./test/recognizer2/
	PANDOKOS_TEST_KINDS=all PANDOKOS_TEST_RECOGNIZER2_IMAGE=$(RECOGNIZER2_IMAGE) PANDOKOS_TEST_TEXTS=$(RECOGNIZER2_TEXTS) go test -tags recognizer2 -count=1 -timeout 90m -v -run 'TestT2733' ./test/recognizer2/

recognizer2-budget: ## Times and memory of the built next recognizer (PANDOKOS_TEST_BUDGET=assert on the reference server)
	PANDOKOS_TEST_BUDGET=$${PANDOKOS_TEST_BUDGET:-report} PANDOKOS_TEST_RECOGNIZER2_IMAGE=$(RECOGNIZER2_IMAGE) PANDOKOS_TEST_TEXTS=$(RECOGNIZER2_TEXTS) go test -tags recognizer2 -count=1 -timeout 60m -v -run 'TestT2741|TestT2742' ./test/recognizer2/

live: ## Altered tokens with real models: SPENDS MONEY; needs make db-up, both API keys, PRICE_ANTHROPIC="IN OUT" PRICE_OPENAI="IN OUT" CAP_ANTHROPIC=5 CAP_OPENAI=3 (LIVE_CASES=8 for a small run; LIVE_CORPUS=2 or 3 for a later corpus; LIVE_REPLAY=1 judges the stored answers again and needs no key; PANDOKOS_LIVE_PROVIDER=fake spends nothing; about 75 min at the default pace; RPM_ ITPM_ OTPM_ TPM_ PARALLEL_ for a higher tier)
	@$(DBENV) go test -tags live -count=1 -timeout 8h -v -run '^TestLive$$' ./test/live/

budget: ## The budgets of pseudonymization, five runs on a quiet machine, kept in local/budget/ (needs make db-up, image and recognizer-image; BUDGET_FORCE=1 runs on a busy one)
	@load=$$(cut -d' ' -f1 /proc/loadavg) || exit 1; \
	first="budget: the load of the last minute is $$load"; \
	if awk -v load="$$load" 'BEGIN { exit !(load > 0.3) }'; then \
	  if [ "$(BUDGET_FORCE)" != 1 ]; then echo "$$first, over 0.3: nothing was run (BUDGET_FORCE=1 runs anyway)" >&2; exit 1; fi; \
	  first="budget: forced by BUDGET_FORCE=1 at a load of $$load, over 0.3: these figures count for nothing"; \
	fi; \
	dir=local/budget/$$(date -u +%Y%m%dT%H%M%SZ); mkdir -p $$dir || exit 1; echo "$$first"; \
	$(DBENV) export PANDOKOS_TEST_BUDGET=enforce; failed=0; \
	for run in 1 2 3 4 5; do \
	  out=$$dir/run-$$run.txt; echo "$$first" > $$out; ok=passed; \
	  PANDOKOS_TEST_IMAGE=$(IMAGE) PANDOKOS_TEST_RECOGNIZER_IMAGE=$(RECOGNIZER_IMAGE) \
	    go test -tags recognizer -count=1 -timeout 50m -v -run '^TestT1899Budget$$' ./test/recognizer/ >> $$out 2>&1 || ok=failed; \
	  go test -count=1 -timeout 30m -v -run '^(TestCallBudget|TestPolicyBudget)$$' ./test/pseudonymization/ >> $$out 2>&1 || ok=failed; \
	  go test -count=1 -timeout 30m -v -run '^$$' -bench '^BenchmarkAuditedRestoreLoad$$' -benchtime 1x ./test/pseudonymization/ >> $$out 2>&1 || ok=failed; \
	  echo "budget: run $$run of 5 $$ok: $$out (the benchmark of the audited load asserts nothing)"; [ $$ok = passed ] || failed=1; \
	done; \
	exit $$failed

names-raw: ## Download the sources of the recognizer's lists of names into local/names-raw
	sh internal/modules/pseudonymization/names/fetch.sh

names: ## Write the lists of names from local/names-raw (make names-raw first)
	go run ./internal/modules/pseudonymization/names/namesgen -raw local/names-raw

common-passwords: ## Write the embedded list of common passwords from a local copy of its source (SRC=<file>; internal/kernel/password/common.source names it)
	go run ./internal/kernel/password/commongen -src "$(SRC)"

secrets: ## Scan the repository and its whole history for keys and other secrets (gitleaks)
	go run $(GITLEAKS) git --config .gitleaks.toml --redact --no-banner .

check: fmt-check vet lint tidy generate-check secrets test test-sdk vuln ## Everything a pull request must pass, except the image

clean: ## Remove build output
	rm -rf bin dist
