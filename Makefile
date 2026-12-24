.PHONY: bundle build-lite build run test check race i18n-check clean-test-artifacts package
record = python3 -B scripts/test_artifacts.py
packages = ./... github.com/charmbracelet/ultraviolet/...
RACE_TIMEOUT ?= 40m

GOARCH ?= $(shell go env GOARCH)

# The packaged client embeds Rain Core and the GEO databases.
bundle:
	python3 -B scripts/fetch-bundle.py $(GOARCH)
build: bundle
	./scripts/project-go build -tags=bundle -o bin/lazyclash .
# Without the bundle the first installation downloads the core.
build-lite:
	./scripts/project-go build -o bin/lazyclash .
run: build
	./bin/lazyclash
test:
	$(record) test -- ./scripts/project-go test $(packages)
check: test
	$(record) vet -- ./scripts/project-go vet $(packages)
race:
	$(record) race -- ./scripts/project-go test -race -timeout=$(RACE_TIMEOUT) $(packages)
i18n-check:
	$(record) i18n-check -- ./scripts/project-go test ./internal/i18n

clean-test-artifacts:
	python3 scripts/test_artifacts.py prune

package: export SNAPSHOT_VERSION := $(or $(VERSION),dev)
package:
	python3 scripts/build_storage.py goreleaser release --snapshot --clean --skip=homebrew
