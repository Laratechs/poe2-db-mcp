BIN := bin/poe2db-mcp
GOLANGCI_LINT := go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0
INSPECTOR := npx -y @modelcontextprotocol/inspector --cli

.PHONY: build test lint check live fixtures inspect eval golden clean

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
	rm -rf bin
