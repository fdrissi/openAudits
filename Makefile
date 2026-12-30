.PHONY: setup dev build client test test-go test-web e2e check check-vet check-format check-web check-licences types licences

# Node is the version in .nvmrc, from nvm when it is there, otherwise whatever is on the PATH.
NODE_BIN := $(HOME)/.nvm/versions/node/v$(shell cat .nvmrc)/bin
export PATH := $(NODE_BIN):$(PATH)
export GOFLAGS := -trimpath

PACKAGES := web/node_modules/.modules.yaml

# Everything needed for a first run: packages, a .env with its own secrets, the owner and the sample data.
setup: $(PACKAGES) .env
	go mod download
	@test -f data/audit.db || go run ./cmd/audit seed

# Never overwrites a .env that exists.
.env:
	@umask 077 && printf 'ADDR=127.0.0.1:8080\nDATA_DIR=data\nAPP_ENV=development\nAPP_SECRET=%s\nSEED_PASSWORD=%s\n' \
		"$$(openssl rand -hex 32)" "$$(openssl rand -hex 12)" > .env
	@echo "Wrote .env with new secrets. The owner's password is SEED_PASSWORD in it."

$(PACKAGES): web/package.json web/pnpm-lock.yaml
	cd web && pnpm install --frozen-lockfile
	@touch $@

# The client on http://127.0.0.1:5173, reloading as it changes, with the server behind it. Ctrl-C stops both.
dev: $(PACKAGES)
	@go build -o bin/audit-dev ./cmd/audit
	@APP_URL=http://127.0.0.1:5173 ./bin/audit-dev serve & server=$$!; trap "kill $$server 2>/dev/null" EXIT; cd web && pnpm exec vite

build: client
	go build -o bin/audit ./cmd/audit

client: $(PACKAGES)
	cd web && pnpm build

test: $(PACKAGES)
	@$(MAKE) --no-print-directory -j2 test-go test-web

# The large sample, the long exports and the large photos are smaller with the race detector, so their tests run once more
# without it. Three packages at once leave each its share of the computer: none takes longer than 60 s.
test-go:
	go test -race -p 3 ./...
	go test -run 'TestBulk|TestExportOfMany|TestListsWhile' ./internal/seed ./internal/audits ./internal/actions ./internal/httpapi

test-web:
	cd web && pnpm test

e2e: build
	cd web && pnpm exec playwright install chromium webkit && pnpm e2e

check: $(PACKAGES)
	@$(MAKE) --no-print-directory -j4 check-vet check-format check-web check-licences

check-vet:
	go vet ./...

check-format:
	@files="$$(gofmt -l cmd internal migrations web/embed.go)"; test -z "$$files" || { echo "Run gofmt on:"; echo "$$files"; exit 1; }

check-web:
	cd web && pnpm check

check-licences:
	@go run ./cmd/licences -check

# The TypeScript types of the API, from the Go structs.
types:
	go tool tygo generate

# What the app is made of, in LICENCES.md, from the packages on this computer.
licences: $(PACKAGES)
	go run ./cmd/licences
