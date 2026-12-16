.PHONY: help makehelp web-dev web-prod collab-dev env-exec api-dev desktop-dev install-daemon landing landing-stop dev dev-full server daemon cli agent-pack catalog-build delegora build test migrate-up migrate-down sqlc seed clean setup start stop check worktree-env setup-main start-main stop-main check-main setup-worktree start-worktree stop-worktree check-worktree remove-worktree db-up db-down db-drop db-reset selfhost selfhost-start selfhost-build selfhost-build-start selfhost-stop deploy build-all stack-start up down status list destroy gc env-exe

MAIN_ENV_FILE ?= .env
WORKTREE_ENV_FILE ?= .env.worktree
ENV_FILE ?= $(if $(wildcard $(MAIN_ENV_FILE)),$(MAIN_ENV_FILE),$(if $(wildcard $(WORKTREE_ENV_FILE)),$(WORKTREE_ENV_FILE),$(MAIN_ENV_FILE)))

ifneq ($(wildcard $(ENV_FILE)),)
include $(ENV_FILE)
endif

POSTGRES_DB ?= delegora
POSTGRES_USER ?= delegora
POSTGRES_PASSWORD ?= multica
POSTGRES_PORT ?= 5432
PORT := $(or $(BACKEND_PORT),$(API_PORT),$(SERVER_PORT),$(PORT),8080)
ifeq ($(origin DELEGORA_PUBLIC_URL), undefined)
DELEGORA_PUBLIC_URL := http://localhost:$(PORT)
endif
FRONTEND_PORT ?= 3000
FRONTEND_ORIGIN ?= http://localhost:$(FRONTEND_PORT)
DELEGORA_APP_URL ?= $(FRONTEND_ORIGIN)
DATABASE_URL ?= postgres://$(POSTGRES_USER):$(POSTGRES_PASSWORD)@localhost:$(POSTGRES_PORT)/$(POSTGRES_DB)?sslmode=disable
NEXT_PUBLIC_API_URL ?= http://localhost:$(PORT)
NEXT_PUBLIC_WS_URL ?= ws://localhost:$(PORT)/ws
GOOGLE_REDIRECT_URI ?= $(FRONTEND_ORIGIN)/auth/callback
DELEGORA_SERVER_URL ?= ws://localhost:$(PORT)/ws
# Local dev defaults only. Compose passes LOCAL_UPLOAD_BASE_URL and APP_ENV to
# the self-host backend (where APP_ENV defaults to production); matching on the
# goal (not the variable's origin) also covers nested selfhost-*start.
ifeq ($(filter selfhost%,$(MAKECMDGOALS)),)
LOCAL_UPLOAD_BASE_URL ?= http://localhost:$(PORT)
ifeq ($(strip $(APP_ENV)),)
APP_ENV := development
endif
endif

export

# Not `?=`: the bare export above hands every recipe DELEGORA_ARGS= (defined, empty). A nested
# `make cli ARGS=...` (scripts/dev-full.sh start_daemon) would see it defined, keep it empty and run the
# CLI with no arguments, which prints the help.
ifeq ($(strip $(DELEGORA_ARGS)),)
DELEGORA_ARGS := $(ARGS)
endif

COMPOSE := docker compose

define REQUIRE_ENV
	@if [ ! -f "$(ENV_FILE)" ]; then \
		echo "Missing env file: $(ENV_FILE)"; \
		echo "Create .env from .env.example, or run 'make worktree-env' and use .env.worktree."; \
		exit 1; \
	fi
endef

# Self-hosting requires the Docker Compose CLI plugin (`docker compose`).
# The self-host compose files use compose-spec syntax (top-level `name:`, no
# `version:`) that the legacy v1 `docker-compose` standalone cannot parse, so we
# fail early with an actionable message instead of a cryptic CLI parse error
# (e.g. "unknown shorthand flag: 'f' in -f") when the plugin is missing or v1.
# Keep the message short and OS-agnostic: per-OS install steps belong in docs.
define REQUIRE_COMPOSE
	@if ! compose_version=$$($(COMPOSE) version --short 2>/dev/null); then \
		echo "Docker Compose ('docker compose') was not found."; \
		echo "Self-hosting requires the Compose CLI plugin; legacy 'docker-compose' v1 is not supported."; \
		echo "Install Docker Compose from https://docs.docker.com/compose/install/ and verify with: docker compose version"; \
		exit 1; \
	fi; \
	case "$$compose_version" in \
		1.*|v1.*) \
			echo "'$(COMPOSE)' is legacy Docker Compose v1 ($$compose_version)."; \
			echo "Self-hosting requires the Compose CLI plugin; legacy 'docker-compose' v1 is not supported."; \
			echo "Install Docker Compose from https://docs.docker.com/compose/install/ and verify with: docker compose version"; \
			exit 1; \
			;; \
	esac
endef

# Default target changed from selfhost to help: bare `make` now prints this help
# instead of launching a full Docker Compose build, which is safer for onboarding.
.DEFAULT_GOAL := help

##@ Help

help: ## Show available make targets and common local workflows
	@awk 'BEGIN {FS = ":.*## "; printf "\nUsage:\n  make \033[36m<target>\033[0m\n\nQuick start:\n  \033[36mmake up\033[0m           Start this checkout'"'"'s environment (C=api,collab,web,daemon,desktop)\n  \033[36mmake status\033[0m       Show what is running, and prove it is yours\n  \033[36mmake down\033[0m         Stop it again, keeping the database (C=daemon stops just that)\n  \033[36mmake check\033[0m        Run the full local verification pipeline\n\nCheckout modes:\n  Main checkout uses \033[36m.env\033[0m\n  Worktrees use \033[36m.env.worktree\033[0m (generate with \033[36mmake worktree-env\033[0m)\n\n"} \
		/^##@/ {printf "\n\033[1m%s\033[0m\n", substr($$0, 5); next} \
		/^[a-zA-Z0-9_.-]+:.*## / {printf "  \033[36m%-18s\033[0m %s\n", $$1, $$2}' $(MAKEFILE_LIST)

makehelp: help ## Alias for `make help`

# ---------- Landing page only (Docker Compose) ----------
##@ Landing page

# Runs apps/landing and apps/fde-landing alone, published on all interfaces (0.0.0.0) on LANDING_PORT (default 30002) and FDE_LANDING_PORT (default 30004).
landing: ## Build and start only the landing pages, reachable from other machines
	$(COMPOSE) -f docker-compose.landing.yml up -d --build
	@echo "==> Landing page on port $(or $(LANDING_PORT),30002), all interfaces:"
	@echo "    http://localhost:$(or $(LANDING_PORT),30002)"
	@echo "    http://$$(hostname -I 2>/dev/null | awk '{print $$1}'):$(or $(LANDING_PORT),30002)"
	@echo "==> FDE landing page on port $(or $(FDE_LANDING_PORT),30004), all interfaces:"
	@echo "    http://localhost:$(or $(FDE_LANDING_PORT),30004)"
	@echo "    http://$$(hostname -I 2>/dev/null | awk '{print $$1}'):$(or $(FDE_LANDING_PORT),30004)"

landing-stop: ## Stop the landing page container (keeps the image)
	$(COMPOSE) -f docker-compose.landing.yml down

# ---------- Self-hosting (Docker Compose) ----------
##@ Self-hosting

selfhost: ## Create .env if needed, then pull and start the official self-hosted images
	$(REQUIRE_COMPOSE)
	@if [ ! -f .env ]; then \
		echo "==> Creating .env from .env.example..."; \
		cp .env.example .env; \
		JWT=$$(openssl rand -hex 32); \
		PGPASS=$$(openssl rand -hex 24); \
		VCSKEY=$$(openssl rand -base64 32); \
		HUBS3=$$(openssl rand -hex 24); \
		MFA=$$(openssl rand -base64 32); \
		SESS=$$(openssl rand -hex 32); \
		if [ "$$(uname)" = "Darwin" ]; then \
			sed -i '' "s/^JWT_SECRET=.*/JWT_SECRET=$$JWT/" .env; \
			sed -i '' "s/^POSTGRES_PASSWORD=.*/POSTGRES_PASSWORD=$$PGPASS/" .env; \
			sed -i '' -E "s#^(DATABASE_URL=postgres://[^:]+:)[^@]*(@.*)#\1$$PGPASS\2#" .env; \
			sed -i '' "s#^DELEGORA_VCS_SECRET_KEY=.*#DELEGORA_VCS_SECRET_KEY=$$VCSKEY#" .env; \
			sed -i '' "s/^HUB_S3_SECRET_KEY=.*/HUB_S3_SECRET_KEY=$$HUBS3/" .env; \
			sed -i '' "s#^DELEGORA_MFA_SECRET_KEY=.*#DELEGORA_MFA_SECRET_KEY=$$MFA#" .env; \
			sed -i '' "s/^PLATFORM_SESSION_SECRET=.*/PLATFORM_SESSION_SECRET=$$SESS/" .env; \
		else \
			sed -i "s/^JWT_SECRET=.*/JWT_SECRET=$$JWT/" .env; \
			sed -i "s/^POSTGRES_PASSWORD=.*/POSTGRES_PASSWORD=$$PGPASS/" .env; \
			sed -i -E "s#^(DATABASE_URL=postgres://[^:]+:)[^@]*(@.*)#\1$$PGPASS\2#" .env; \
			sed -i "s#^DELEGORA_VCS_SECRET_KEY=.*#DELEGORA_VCS_SECRET_KEY=$$VCSKEY#" .env; \
			sed -i "s/^HUB_S3_SECRET_KEY=.*/HUB_S3_SECRET_KEY=$$HUBS3/" .env; \
			sed -i "s#^DELEGORA_MFA_SECRET_KEY=.*#DELEGORA_MFA_SECRET_KEY=$$MFA#" .env; \
			sed -i "s/^PLATFORM_SESSION_SECRET=.*/PLATFORM_SESSION_SECRET=$$SESS/" .env; \
		fi; \
		echo "==> Generated random JWT_SECRET, POSTGRES_PASSWORD, DELEGORA_VCS_SECRET_KEY, HUB_S3_SECRET_KEY, DELEGORA_MFA_SECRET_KEY, and PLATFORM_SESSION_SECRET"; \
	fi
	@$(MAKE) --no-print-directory selfhost-start ENV_FILE=.env

# Internal: runs in a second make so that a .env the recipe above just created
# is included before Compose reads POSTGRES_PASSWORD from the environment.
# ENV_FILE is pinned because Compose reads .env even when .env.worktree exists.
selfhost-start:
	@echo "==> Pulling official Delegora images..."
	@if ! $(COMPOSE) -f docker-compose.selfhost.yml pull --ignore-buildable; then \
		echo ""; \
		echo "Official images for tag '$${DELEGORA_IMAGE_TAG:-latest}' are not published yet."; \
		echo "If this is before the first GHCR release, build from the current checkout:"; \
		echo "  make selfhost-build"; \
		exit 1; \
	fi
	@echo "==> Starting Delegora via Docker Compose..."
	$(COMPOSE) -f docker-compose.selfhost.yml up -d
	@bash scripts/selfhost-wait.sh official

selfhost-build: ## Build backend/web from the current checkout and start the self-hosted stack
	$(REQUIRE_COMPOSE)
	@if [ ! -f .env ]; then \
		echo "==> Creating .env from .env.example..."; \
		cp .env.example .env; \
		JWT=$$(openssl rand -hex 32); \
		PGPASS=$$(openssl rand -hex 24); \
		VCSKEY=$$(openssl rand -base64 32); \
		HUBS3=$$(openssl rand -hex 24); \
		MFA=$$(openssl rand -base64 32); \
		SESS=$$(openssl rand -hex 32); \
		if [ "$$(uname)" = "Darwin" ]; then \
			sed -i '' "s/^JWT_SECRET=.*/JWT_SECRET=$$JWT/" .env; \
			sed -i '' "s/^POSTGRES_PASSWORD=.*/POSTGRES_PASSWORD=$$PGPASS/" .env; \
			sed -i '' -E "s#^(DATABASE_URL=postgres://[^:]+:)[^@]*(@.*)#\1$$PGPASS\2#" .env; \
			sed -i '' "s#^DELEGORA_VCS_SECRET_KEY=.*#DELEGORA_VCS_SECRET_KEY=$$VCSKEY#" .env; \
			sed -i '' "s/^HUB_S3_SECRET_KEY=.*/HUB_S3_SECRET_KEY=$$HUBS3/" .env; \
			sed -i '' "s#^DELEGORA_MFA_SECRET_KEY=.*#DELEGORA_MFA_SECRET_KEY=$$MFA#" .env; \
			sed -i '' "s/^PLATFORM_SESSION_SECRET=.*/PLATFORM_SESSION_SECRET=$$SESS/" .env; \
		else \
			sed -i "s/^JWT_SECRET=.*/JWT_SECRET=$$JWT/" .env; \
			sed -i "s/^POSTGRES_PASSWORD=.*/POSTGRES_PASSWORD=$$PGPASS/" .env; \
			sed -i -E "s#^(DATABASE_URL=postgres://[^:]+:)[^@]*(@.*)#\1$$PGPASS\2#" .env; \
			sed -i "s#^DELEGORA_VCS_SECRET_KEY=.*#DELEGORA_VCS_SECRET_KEY=$$VCSKEY#" .env; \
			sed -i "s/^HUB_S3_SECRET_KEY=.*/HUB_S3_SECRET_KEY=$$HUBS3/" .env; \
			sed -i "s#^DELEGORA_MFA_SECRET_KEY=.*#DELEGORA_MFA_SECRET_KEY=$$MFA#" .env; \
			sed -i "s/^PLATFORM_SESSION_SECRET=.*/PLATFORM_SESSION_SECRET=$$SESS/" .env; \
		fi; \
		echo "==> Generated random JWT_SECRET, POSTGRES_PASSWORD, DELEGORA_VCS_SECRET_KEY, HUB_S3_SECRET_KEY, DELEGORA_MFA_SECRET_KEY, and PLATFORM_SESSION_SECRET"; \
	fi
	@$(MAKE) --no-print-directory selfhost-build-start ENV_FILE=.env

# Internal: see selfhost-start.
selfhost-build-start:
	@echo "==> Building Delegora from the current checkout..."
	$(COMPOSE) -f docker-compose.selfhost.yml -f docker-compose.selfhost.build.yml up -d --build
	@bash scripts/selfhost-wait.sh build

stack-start: ## Start the self-hosted stack from the images make build-all built, without rebuilding them
	$(REQUIRE_COMPOSE)
	@if [ ! -f .env ]; then \
		echo "No .env yet. Run 'make selfhost' once to create it with generated secrets, then run make stack-start again."; \
		exit 1; \
	fi
	@echo "==> Starting Delegora from local images (delegora-*:local)..."
	DELEGORA_IMAGE_TAG=local \
	DELEGORA_BACKEND_IMAGE=delegora-backend \
	DELEGORA_WEB_IMAGE=delegora-web \
	DELEGORA_COLLAB_IMAGE=delegora-collab \
	DELEGORA_LANDING_IMAGE=delegora-landing \
	DELEGORA_FDE_LANDING_IMAGE=delegora-fde-landing \
	DELEGORA_DOCS_IMAGE=delegora-docs \
	DELEGORA_PLATFORM_IMAGE=delegora-platform \
	$(COMPOSE) -f docker-compose.selfhost.yml up -d --pull missing
	@bash scripts/selfhost-wait.sh official

build-all: ## Build the self-hosted stack's custom images for this machine, tagged delegora-<name>:local
	@bash scripts/build-images.sh local

deploy: ## Build and push the production images to Docker Hub, then pull and start the stack on the server ENV=<ip> [SERVICES="backend web ..."]
	@test -n "$(ENV)" || { echo "usage: make deploy ENV=<server-ip> [SERVICES=\"backend web collab landing fde-landing platform\"]"; exit 1; }
	@bash scripts/deploy.sh "$(ENV)" $(SERVICES)

selfhost-stop: ## Stop the self-hosted Docker Compose stack
	$(REQUIRE_COMPOSE)
	@echo "==> Stopping Delegora services..."
	$(COMPOSE) -f docker-compose.selfhost.yml down
	@echo "✓ All services stopped."

# ---------- Environments ----------
##@ Environments

# One verb per lifecycle step, shared by humans and agents. C= picks the
# components; ARGS= forwards anything else to the script.
#
#   make up                     api + collab + web
#   make up C=api,collab,web,daemon  add the agent daemon
#   make up C=desktop           Electron against this environment's backend
#   make up C=desktop ARGS=--cdp  ...signed in, with a DevTools port for Playwright
#   make up ARGS=--ephemeral    agent-owned, expires, collected by `make gc`
#   make down C=daemon          stop only the daemon; everything else keeps running

up: ## Start this checkout's environment (C=api,collab,web,daemon,desktop; default api,collab,web)
	@bash scripts/dev-env.sh up $(if $(C),--components $(C)) $(ARGS)

down: ## Stop this environment's processes, keeping its database and profile (C=daemon,...; default all)
	@bash scripts/dev-env.sh down $(if $(C),--components $(C)) $(ARGS)

status: ## Show what is running for this environment, with proof of identity
	@bash scripts/dev-env.sh status $(ARGS)

list: ## List every registered development environment on this machine
	@bash scripts/dev-env.sh list $(ARGS)

destroy: ## Stop this environment, drop its database and profile, free its slot
	$(if $(C),$(error destroy always removes the whole environment and does not take C=; use `make down C=$(C)` to stop components))
	@bash scripts/dev-env.sh destroy $(ARGS)

gc: ## Collect environments whose directory is gone or whose TTL expired
	@bash scripts/dev-env.sh gc $(ARGS)

env-exec: ## Run a command with this environment's variables (ARGS="-- pnpm dev:desktop")
	@bash scripts/dev-env.sh exec $(ARGS)

web-prod: ## Serve this environment's web port from a production build, then restore dev (ARGS="-- <command>")
	@bash scripts/dev-env.sh exec -- node scripts/web-prod.mjs $(ARGS)

# Single-component entry points. No database preflight: `up` has already proven
# the database is reachable before it launches anything, and repeating the
# check here would make each component slower to restart on its own.
# The commit ldflag is what makes /health's identity useful: without it every
# environment reports "unknown" and cannot prove which revision it is serving.
api-dev: catalog-build ## Run only the Go backend for the current env file
	cd server && go run -ldflags "-X main.commit=$(COMMIT)" ./cmd/server

web-dev: ## Run only the Next.js dev server for the current env file
	pnpm dev:web

collab-dev: ## Run only the live doc co-editing service (needs COLLAB_SECRET, DELEGORA_API_URL = the api's COLLAB_CALLBACK_ADDR)
	pnpm dev:collab

desktop-dev: ## Run only the Electron desktop app for the current env file
	pnpm dev:desktop

# ---------- One-click commands ----------
##@ One-click

setup: ## Prepare the current checkout from its env file: install deps, ensure DB, run migrations
	$(REQUIRE_ENV)
	@echo "==> Using env file: $(ENV_FILE)"
	@echo "==> Installing dependencies..."
	pnpm install
	@bash scripts/ensure-postgres.sh "$(ENV_FILE)"
	@echo "==> Running migrations..."
	cd server && go run ./cmd/migrate up
	@echo ""
	@echo "✓ Setup complete! Run 'make start' to launch the app."

start: catalog-build ## Start backend and frontend for the current checkout and run migrations first
	$(REQUIRE_ENV)
	@echo "Using env file: $(ENV_FILE)"
	@echo "Backend: http://localhost:$(PORT)"
	@echo "Frontend: http://localhost:$(FRONTEND_PORT)"
	@bash scripts/ensure-postgres.sh "$(ENV_FILE)"
	@echo "Running migrations..."
	cd server && go run ./cmd/migrate up
	@echo "Starting backend and frontend..."
	@trap 'kill 0' EXIT; \
		(cd server && go run ./cmd/server) & \
		pnpm dev:web & \
		wait

stop: ## Stop every process of this checkout's stack (app ports, go/next/turbo, installed daemon) for a clean make dev-full
	$(REQUIRE_ENV)
	@echo "Stopping services..."
	@bash scripts/stop-stack.sh "$(CURDIR)" "$(DELEGORA_INSTALL_PATH)" "$(PORT)" "$(FRONTEND_PORT)"
	@case "$(DATABASE_URL)" in \
		""|*@localhost:*|*@localhost/*|*@127.0.0.1:*|*@127.0.0.1/*|*@\[::1\]:*|*@\[::1\]/*) \
			echo "✓ App processes stopped. Shared PostgreSQL is still running on localhost:$(POSTGRES_PORT)." ;; \
		*) \
			echo "✓ App processes stopped. Remote PostgreSQL was not affected." ;; \
	esac

check: ## Run typecheck, TS tests, Go tests, and Playwright E2E for the current checkout
	$(REQUIRE_ENV)
	@ENV_FILE="$(ENV_FILE)" bash scripts/check.sh

db-up: ## Start the shared PostgreSQL container used by main and worktrees
	@$(COMPOSE) up -d postgres

db-down: ## Stop the shared PostgreSQL container without removing its Docker volume
	@$(COMPOSE) down

db-drop: ## Permanently drop the current env's local database after confirmation
	$(REQUIRE_ENV)
	@status=0; bash scripts/drop-database.sh "$(ENV_FILE)" || status=$$?; \
		if [ "$$status" -eq 2 ]; then exit 0; fi; \
		exit "$$status"

# Drop + recreate the current env's database, then run all migrations.
# Use for a clean slate in local dev. Only affects the DB named in
# ENV_FILE (POSTGRES_DB); the shared postgres container and other
# worktree DBs are untouched. Refuses to run against a remote host.
db-reset: ## Drop and recreate the current env's database, then re-run all migrations
	$(REQUIRE_ENV)
	@case "$(DATABASE_URL)" in \
		""|*@localhost:*|*@localhost/*|*@127.0.0.1:*|*@127.0.0.1/*|*@\[::1\]:*|*@\[::1\]/*) ;; \
		*) echo "Refusing to reset: DATABASE_URL points at a remote host."; exit 1 ;; \
	esac
	@bash scripts/ensure-postgres.sh "$(ENV_FILE)"
	@echo "==> Dropping and recreating database '$(POSTGRES_DB)'..."
	@$(COMPOSE) exec -T postgres psql -U $(POSTGRES_USER) -d postgres -v ON_ERROR_STOP=1 \
		-c "DROP DATABASE IF EXISTS \"$(POSTGRES_DB)\" WITH (FORCE);" \
		-c "CREATE DATABASE \"$(POSTGRES_DB)\";"
	@echo "==> Running migrations..."
	cd server && go run ./cmd/migrate up
	@echo ""
	@echo "✓ Database '$(POSTGRES_DB)' reset. Run 'make start' to launch the app."

worktree-env: ## Generate .env.worktree with a unique DB name and app ports for this worktree
	@bash scripts/init-worktree-env.sh .env.worktree

setup-main: ## Prepare the main checkout using .env
	@$(MAKE) setup ENV_FILE=$(MAIN_ENV_FILE)

start-main: ## Start the main checkout using .env
	@$(MAKE) start ENV_FILE=$(MAIN_ENV_FILE)

stop-main: ## Stop the main checkout processes defined by .env
	@$(MAKE) stop ENV_FILE=$(MAIN_ENV_FILE)

check-main: ## Run the full verification pipeline for the main checkout
	@ENV_FILE=$(MAIN_ENV_FILE) bash scripts/check.sh

setup-worktree: ## Ensure .env.worktree exists, then prepare this worktree
	@if [ ! -f "$(WORKTREE_ENV_FILE)" ]; then \
		echo "==> Generating $(WORKTREE_ENV_FILE) with unique ports..."; \
		bash scripts/init-worktree-env.sh $(WORKTREE_ENV_FILE); \
	else \
		echo "==> Using existing $(WORKTREE_ENV_FILE)"; \
	fi
	@$(MAKE) setup ENV_FILE=$(WORKTREE_ENV_FILE)

start-worktree: ## Start this worktree using .env.worktree
	@$(MAKE) start ENV_FILE=$(WORKTREE_ENV_FILE)

stop-worktree: ## Stop this worktree's backend and frontend processes
	@$(MAKE) stop ENV_FILE=$(WORKTREE_ENV_FILE)

check-worktree: ## Run the full verification pipeline for this worktree
	@ENV_FILE=$(WORKTREE_ENV_FILE) bash scripts/check.sh

remove-worktree: ## Drop a linked worktree's database, then remove it (WORKTREE=path)
	@bash scripts/remove-worktree.sh "$(WORKTREE)"

# ---------- Individual commands ----------
##@ Individual commands

dev: ## Bootstrap this checkout end-to-end: create env if needed, ensure DB, migrate, start services
	@bash scripts/dev.sh

# WEB_MODE=build serves a built web app instead of the hot-reloading dev server (see scripts/dev.sh).
WEB_MODE ?= build

dev-full: ## Fresh machine: start the WeKnora knowledge services and the Hub object store, fill their secrets, then make dev. WEB_MODE=build serves the built web app
	@$(MAKE) -s build
	@WEB_MODE=$(WEB_MODE) bash scripts/dev-full.sh

server: catalog-build ## Run only the Go server for the current checkout
	$(REQUIRE_ENV)
	@bash scripts/ensure-postgres.sh "$(ENV_FILE)"
	cd server && go run ./cmd/server

# Built, never `go run`: the daemon re-execs its own binary as the
# execution-environment helper, and go run deletes that binary on exit.
daemon: catalog-build ## Restart the local agent daemon using the CLI's stored auth/session
	cd server && go build -ldflags "-X main.version=$(VERSION) -X main.commit=$(COMMIT) -X main.buildCommit=$(BUILD_COMMIT) -X main.date=$(DATE)" -o bin/delegora ./cmd/delegora
	server/bin/delegora daemon restart --profile local

cli: ## Run the delegora CLI with ARGS or DELEGORA_ARGS from source
	@$(MAKE) delegora DELEGORA_ARGS="$(DELEGORA_ARGS)"

agent-pack: ## Install an agent pack into the current workspace (PACK=market-strategist ARGS=--dry-run)
	@test -n "$(PACK)" || { echo "Usage: make agent-pack PACK=<name> [ARGS=--dry-run]"; ls catalog/packs; exit 2; }
	@bash scripts/install-agent-pack.sh catalog/packs/$(PACK) $(ARGS)

catalog-build: ## Generate the code built from catalog/ (not committed); the Go and web builds need it
	@node scripts/catalog/cli.mjs build

# `daemon start|restart|autostart` must run a built binary: the daemon re-execs its own executable as
# the execution-environment helper (and autostart records it), and go run deletes that binary on exit,
# so tasks fail with "fork/exec /tmp/go-build...". Those subcommands build server/bin/delegora first.
# Other subcommands keep go run, which never replaces a binary a running daemon may be watching.
DELEGORA_NEEDS_BUILT_BINARY := $(and $(filter daemon,$(word 1,$(DELEGORA_ARGS))),$(filter start restart autostart,$(word 2,$(DELEGORA_ARGS))))

delegora: catalog-build ## Run the delegora CLI entrypoint directly from the Go source tree (daemon start/restart/autostart run the built server/bin/delegora)
ifneq ($(DELEGORA_NEEDS_BUILT_BINARY),)
	cd server && go build -ldflags "-X main.version=$(VERSION) -X main.commit=$(COMMIT) -X main.buildCommit=$(BUILD_COMMIT) -X main.date=$(DATE)" -o bin/delegora ./cmd/delegora
	cd server && ./bin/delegora $(DELEGORA_ARGS)
else
	cd server && go run -ldflags "-X main.version=$(VERSION) -X main.commit=$(COMMIT) -X main.buildCommit=$(BUILD_COMMIT) -X main.date=$(DATE)" ./cmd/delegora $(DELEGORA_ARGS)
endif

VERSION ?= $(shell git describe --tags --match 'v[0-9]*' --always --dirty 2>/dev/null || echo dev)
# Release version of the daemon downloads (1.YYMMDD.M, see scripts/release/version.sh).
CLIENT_VERSION ?= $(shell bash scripts/release/version.sh 2>/dev/null || echo dev)
export CLIENT_VERSION
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
BUILD_COMMIT ?= $(shell git rev-parse HEAD 2>/dev/null || echo unknown)
DATE    ?= $(shell date -u '+%Y-%m-%dT%H:%M:%SZ')
# Windows will not execute an extensionless binary, so a source build there has
# to name its outputs the way the target platform expects — otherwise the CLI
# builds fine and then fails to re-exec itself as a daemon (#7255). GOOS reaches
# a build two ways: as an environment variable (`GOOS=windows make build`) and
# as a Make variable (`make build GOOS=windows`). The top-level `export` sends
# both forms to the recipe, so `go build` honors both and the suffix has to as
# well; `$(GOOS)` covers the Make-variable form, which a parse-time
# `go env GOOS` cannot see. Target-specific so only `build` pays for the probe:
# a global assignment runs `go env` on every target — `export` expands even a
# recursive one — which prints `go: Command not found` on frontend-only
# checkouts with no Go toolchain installed.
build: EXE = $(if $(filter windows,$(or $(GOOS),$(shell go env GOOS))),.exe,)
build: catalog-build ## Build the server, CLI, and migrate binaries into server/bin, then install the daemon binary
	cd server && go build -ldflags "-X main.version=$(VERSION) -X main.commit=$(COMMIT)" -o bin/server$(EXE) ./cmd/server
	cd server && go build -ldflags "-X main.version=$(VERSION) -X main.commit=$(COMMIT) -X main.buildCommit=$(BUILD_COMMIT) -X main.date=$(DATE)" -o bin/delegora$(EXE) ./cmd/delegora
	cd server && go build -o bin/migrate$(EXE) ./cmd/migrate
	@$(MAKE) -s install-daemon

# Installs the binary built into server/bin on this machine, so `delegora` on PATH runs this checkout's code.
# Uses sudo because the default path is root-owned; the password prompt needs a terminal.
DELEGORA_INSTALL_PATH ?= /usr/local/bin/delegora

install-daemon: ## Install server/bin/delegora to DELEGORA_INSTALL_PATH (default /usr/local/bin/delegora, uses sudo)
	sudo install -m 755 server/bin/delegora $(DELEGORA_INSTALL_PATH)
	@echo "✓ Installed $(DELEGORA_INSTALL_PATH) from this checkout ($(VERSION))"

test: catalog-build ## Run Go tests against the <name>_test database (migrations applied there)
	$(REQUIRE_ENV)
	@bash scripts/ensure-postgres.sh "$(ENV_FILE)"
	DATABASE_URL="$(DATABASE_URL)" bash scripts/test-go.sh --race

# Database
##@ Database

migrate-up: ## Create the target DB if needed, then apply database migrations
	$(REQUIRE_ENV)
	@bash scripts/ensure-postgres.sh "$(ENV_FILE)"
	cd server && go run ./cmd/migrate up

migrate-down: ## Create the target DB if needed, then roll back database migrations
	$(REQUIRE_ENV)
	@bash scripts/ensure-postgres.sh "$(ENV_FILE)"
	cd server && go run ./cmd/migrate down

sqlc: ## Regenerate sqlc code
	cd server && go run github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.1 generate

# Cleanup
##@ Cleanup

clean: ## Remove build caches, generated binaries, and temp files
	rm -rf server/bin server/tmp
	rm -rf apps/*/.next apps/*/.source apps/*/.expo
	rm -rf apps/*/out apps/*/dist apps/*/dist-electron packages/*/dist
	rm -rf .turbo apps/*/.turbo packages/*/.turbo
	rm -rf apps/*/*.tsbuildinfo packages/*/*.tsbuildinfo
	@echo "✓ Clean complete."
