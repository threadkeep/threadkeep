CGO_ENABLED ?= 0
GO_ENV := CGO_ENABLED=$(CGO_ENABLED)

.PHONY: dev stop test fmt lint migrate llm-smoke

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
