default: build

.PHONY: build install test testacc lint fmt generate docs-check sync-spec

build:
	go build -v .

install:
	go install -v .

test:
	go test -v -race -cover ./...

testacc:
	TF_ACC=1 go test -v -race -timeout 20m ./...

lint:
	golangci-lint run ./...

fmt:
	gofmt -s -w .

generate:
	go generate ./...

docs-check: generate
	git diff --exit-code docs/

sync-spec:
	curl -fsSL https://docs.keenable.ai/api-reference/openapi.json | jq -S . > specs/openapi.json
