# Confabulous — one-stop shop for local development.
#
# Quick start:  make setup && make dev
#
# `make dev` runs the whole stack in one terminal; or run the pieces (make up,
# make backend, make frontend) in separate terminals. `make help` lists targets.

.DEFAULT_GOAL := help
.PHONY: help setup dev up down logs backend frontend test check check-full coverage build clean

help: ## List available targets
	@awk 'BEGIN {FS = ":.*?## "} /^[a-zA-Z_-]+:.*?## / {printf "  \033[36m%-10s\033[0m %s\n", $$1, $$2}' $(MAKEFILE_LIST)

setup: ## First-time setup: create backend/.env and install frontend + docs deps
	@cp -n backend/.env.example backend/.env 2>/dev/null && echo "created backend/.env" || echo "backend/.env already exists"
	cd frontend && npm install
	cd docs && npm install

dev: up ## Run the full stack (infra + backend + frontend) in one terminal
	@cp -n backend/.env.example backend/.env 2>/dev/null || true
	@echo "Backend → http://localhost:8080   Frontend → http://localhost:5173   ·   Ctrl-C stops both"
	@echo "(Postgres + MinIO keep running in Docker — 'make down' stops them)"
	@trap 'kill 0' EXIT; \
		( cd backend && set -a && . ./.env && set +a && go run ./cmd/server ) & \
		( cd frontend && npm install && npm run dev ) & \
		wait

up: ## Start local infra (Postgres + MinIO) and apply migrations
	docker compose -f docker-compose.infra.yml up -d --build

down: ## Stop and remove infra containers
	docker compose -f docker-compose.infra.yml down

logs: ## Tail infra logs
	docker compose -f docker-compose.infra.yml logs -f

backend: ## Run the backend, hot-compiled (http://localhost:8080)
	@cp -n backend/.env.example backend/.env 2>/dev/null || true
	cd backend && set -a && . ./.env && set +a && go run ./cmd/server

frontend: ## Run the frontend with hot reload (http://localhost:5173)
	cd frontend && npm install && npm run dev

test: ## Run backend + frontend tests (fast; not the full pre-PR gate)
	$(MAKE) -C backend test
	cd frontend && npm test

# Mirrors the PR gates in .github/workflows/ci.yml. Backend integration tests
# start Postgres + MinIO containers, so Docker must be running.
check: ## Run the CI gates locally (fmt-check, vet, tests, builds, lint, docs)
	$(MAKE) -C backend fmt-check
	cd backend && go vet ./... && go test ./...
	cd frontend && npm run build && npm run lint && npm test
	cd docs && npm run build

# check:mobile builds Storybook itself, then scans every story at 375px (needs
# the Playwright Chromium headless shell). govulncheck scans the same target as CI.
check-full: check ## check + Storybook build, mobile overflow scan, govulncheck
	cd frontend && npm run check:mobile
	@if command -v govulncheck >/dev/null; then \
		cd backend && govulncheck ./cmd/server; \
	else \
		echo "govulncheck not installed; skipping (go install golang.org/x/vuln/cmd/govulncheck@latest)"; \
	fi

coverage: ## Backend test coverage (sharded)
	$(MAKE) -C backend coverage

build: ## Build the backend binary
	$(MAKE) -C backend build

clean: ## Remove build artifacts
	$(MAKE) -C backend clean
