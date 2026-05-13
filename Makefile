CGO_ENABLED ?= 0
GO_ENV := CGO_ENABLED=$(CGO_ENABLED)
TEMPL_VERSION := v0.3.1001

.PHONY: dev stop test fmt lint migrate llm-smoke backlinks search-index templ templ-watch

dev:
	$(GO_ENV) go run ./cmd/threadkeep serve

stop:
	$(GO_ENV) go run ./cmd/threadkeep dev stop $(ADDR)

test:
	$(GO_ENV) go test ./...

fmt:
	gofmt -w $$(find . -name '*.go' -not -path './.git/*')

lint:
	$(GO_ENV) go vet ./...

migrate:
	$(GO_ENV) go run ./cmd/threadkeep migrate

llm-smoke:
	$(GO_ENV) go run ./cmd/threadkeep llm-smoke

backlinks:
	$(GO_ENV) go run ./cmd/threadkeep dev backlinks

search-index:
	$(GO_ENV) go run ./cmd/threadkeep dev search-index

templ:
	$(GO_ENV) go run github.com/a-h/templ/cmd/templ@$(TEMPL_VERSION) generate

templ-watch:
	$(GO_ENV) go run github.com/a-h/templ/cmd/templ@$(TEMPL_VERSION) generate --watch
