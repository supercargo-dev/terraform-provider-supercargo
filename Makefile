TF_PLUGIN_CACHE_DIR ?= $(HOME)/.terraform.d/plugin-cache
ALLOW_NETWORK ?= 0
MODULES_DIR ?= modules

export GOWORK ?= off
export CHECKPOINT_DISABLE ?= 1

.PHONY: fmt fmt-check lint vet test validate seed-plugin-cache hygiene

fmt:
	gofmt -w .
	terraform fmt -recursive

fmt-check:
	@unformatted="$$(gofmt -l .)"; \
	if [ -n "$$unformatted" ]; then \
		printf '%s\n' "$$unformatted" >&2; \
		printf '%s\n' "Go files are not formatted. Run 'make fmt'." >&2; \
		exit 1; \
	fi

lint: fmt-check
	terraform fmt -check -recursive
	bash -n scripts/*.sh

vet:
	@bash -c 'source ./scripts/go_env.sh && go vet ./...'

test:
	@bash -c 'source ./scripts/go_env.sh && go test -race ./...'
	@if [ -x ./scripts/test_hygiene.sh ]; then TF_PLUGIN_CACHE_DIR="$(TF_PLUGIN_CACHE_DIR)" ALLOW_NETWORK="$(ALLOW_NETWORK)" MODULES_DIR="$(MODULES_DIR)" ./scripts/test_hygiene.sh; fi

validate:
	TF_PLUGIN_CACHE_DIR="$(TF_PLUGIN_CACHE_DIR)" ALLOW_NETWORK="$(ALLOW_NETWORK)" MODULES_DIR="$(MODULES_DIR)" ./scripts/tf_validate.sh

seed-plugin-cache:
	TF_PLUGIN_CACHE_DIR="$(TF_PLUGIN_CACHE_DIR)" ALLOW_NETWORK="$(ALLOW_NETWORK)" ./scripts/tf_seed_mirror.sh

hygiene: lint vet test validate
