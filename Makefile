BIN := bin/poe2db-mcp
GOLANGCI_LINT := go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0
GOVULNCHECK := go run golang.org/x/vuln/cmd/govulncheck@v1.11.0
GORELEASER := go run github.com/goreleaser/goreleaser/v2@v2.20.6
INSPECTOR := npx -y @modelcontextprotocol/inspector --cli

.PHONY: build test lint check vuln snapshot live fixtures inspect eval golden clean

build: ## Build the server binary
	go build -o $(BIN) ./cmd/poe2db-mcp

test: ## Offline tests: parser goldens, index, fetch, MCP integration, token budgets
	go test ./...

golden: ## Regenerate golden files after an intended output change (review the diff!)
	go test ./internal/render -update

lint: ## go vet and golangci-lint (pinned, built with this module's Go)
	go vet ./...
	go vet -tags live ./...
	$(GOLANGCI_LINT) run ./...

check: lint test ## Everything that runs without the network

vuln: ## Known vulnerabilities in the code paths this module uses (needs the vuln database)
	$(GOVULNCHECK) ./...

snapshot: ## Build the release archives into dist/ without publishing, as the release workflow would
	$(GORELEASER) check
	$(GORELEASER) release --snapshot --clean --skip=publish

live: ## Drift check against the live poe2db.tw
	go test -tags live -count=1 -run TestLiveSite -v ./internal/server

fixtures: ## Refresh testdata/site from the live site, then run tests
	go run ./tools/fixtures
	go test ./... || echo "Fixtures changed: review failures, then 'make golden' if the new output is right."

inspect: build ## List tools through the MCP Inspector, in both protocol eras
	$(INSPECTOR) ./$(BIN) --protocol-era modern --method tools/list
	$(INSPECTOR) ./$(BIN) --protocol-era legacy --method tools/list

eval: build ## End-to-end evals through Claude Code (slow; uses your Claude account)
	go run ./tools/eval $(if $(RUN),-run $(RUN)) $(if $(MODEL),-model $(MODEL))

clean:
	rm -rf bin dist
