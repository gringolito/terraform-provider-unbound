default: fmt lint install generate

build:
	go build -v ./...

install: build
	go install -v ./...

lint:
	golangci-lint run
	terraform fmt -check -recursive examples/

generate:
	go tool tfplugindocs generate --provider-name unbound

# docs/agents is written by hand; tfplugindocs generates the rest of docs/.
check-generate: generate
	git diff --exit-code -- docs ':!docs/agents'
	@untracked=$$(git ls-files --others --exclude-standard -- docs ':!docs/agents'); \
		test -z "$$untracked" || { echo "Untracked generated files:" $$untracked; exit 1; }

fmt:
	golangci-lint fmt
	terraform fmt -recursive examples/

unit-tests:
	go test -race -timeout=120s ./...

testacc:
	TF_ACC=1 go test -v -race -count=1 -timeout=20m ./...

.PHONY: default build install lint generate check-generate fmt unit-tests testacc
