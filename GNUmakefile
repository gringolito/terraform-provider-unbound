OPENAPI_COMMIT := 5a484146797c1cdcefc2a7660f1d4a95119d2873
OPENAPI_URL := https://raw.githubusercontent.com/gringolito/unbound-manager/$(OPENAPI_COMMIT)/api/openapi.yaml

UNBOUND_VERSION := 1.26.3
UNBOUND_SHA256 := 9a5d920d9bfbfda561a9e14fad286f3d76906d037c5a152c75c895539da5df04

UNBOUND ?= packaged
RESOLVER_IMAGE = terraform-provider-unbound-resolver:$(UNBOUND)
CHECK_VERSION_packaged = grep -m 1 '^Version'
CHECK_VERSION_latest = grep -Fx 'Version $(UNBOUND_VERSION)'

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

testacc-real:
	docker build --target $(UNBOUND) --tag $(RESOLVER_IMAGE) --build-arg SERVICE_COMMIT=$(OPENAPI_COMMIT) \
		--build-arg UNBOUND_VERSION=$(UNBOUND_VERSION) --build-arg UNBOUND_SHA256=$(UNBOUND_SHA256) integration
	docker run --rm $(RESOLVER_IMAGE) unbound -V | $(CHECK_VERSION_$(UNBOUND))
	TF_ACC=1 TEST_RESOLVER_IMAGE=$(RESOLVER_IMAGE) TF_ACC_TERRAFORM_PATH=$(CURDIR)/integration/terraform-serial.sh \
		go test -v -race -count=1 -timeout=20m ./provider/...

check-unbound:
	@latest=$$(git ls-remote --refs --tags https://github.com/NLnetLabs/unbound 'release-*' \
		| sed -n 's|.*refs/tags/release-\([0-9.]*\)$$|\1|p' | sort -V | tail -n 1); \
	if [ "$$latest" != "$(UNBOUND_VERSION)" ]; then \
		echo "UNBOUND_VERSION is $(UNBOUND_VERSION), but the latest Unbound release is '$$latest'."; \
		echo "Update it in GNUmakefile, as the README describes."; \
		exit 1; \
	fi

update-openapi:
	curl -fsSL -o testserver/openapi.yaml $(OPENAPI_URL)

check-openapi:
	curl -fsSL $(OPENAPI_URL) | diff testserver/openapi.yaml -

.PHONY: default build install lint generate check-generate fmt unit-tests testacc testacc-real check-unbound update-openapi check-openapi
