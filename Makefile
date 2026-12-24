BINARY    := ./bin/workorch
CMD       := ./cmd/workorch
DIST      := ./dist
VERSION   ?= $(shell git describe --tags --exact-match 2>/dev/null || echo v0.1.0)
COMMIT    ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
DATE      ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS   := -s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT) -X main.buildDate=$(DATE)
PLATFORMS := linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64

.PHONY: fmt fmt-check vet test test-race build install release ci clean

fmt:
	gofmt -w cmd internal

fmt-check:
	@out=$$(gofmt -l cmd internal); \
	if [ -n "$$out" ]; then \
		echo "Unformatted files:"; \
		echo "$$out"; \
		exit 1; \
	fi

vet:
	go vet ./...

test:
	go test -count=1 ./...

test-race:
	go test -race -count=1 ./...

build:
	@mkdir -p ./bin
	CGO_ENABLED=0 go build -ldflags="$(LDFLAGS)" -o $(BINARY) $(CMD)

install:
	CGO_ENABLED=0 go install -ldflags="$(LDFLAGS)" $(CMD)

release:
	@rm -rf $(DIST)
	@mkdir -p $(DIST)
	@set -e; \
	for target in $(PLATFORMS); do \
		os=$${target%/*}; \
		arch=$${target#*/}; \
		stage="$(DIST)/stage_$${os}_$${arch}"; \
		mkdir -p "$$stage"; \
		bin_name="workorch"; \
		if [ "$$os" = "windows" ]; then bin_name="workorch.exe"; fi; \
		echo "Building workorch $(VERSION) ($${os}/$${arch})..."; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath -ldflags="$(LDFLAGS)" -o "$$stage/$$bin_name" $(CMD); \
		cp LICENSE README.md "$$stage/"; \
		if [ "$$os" = "windows" ]; then \
			if command -v zip >/dev/null 2>&1; then \
				(cd "$$stage" && zip -q "../workorch_$(VERSION)_$${os}_$${arch}.zip" "$$bin_name" LICENSE README.md); \
			else \
				python3 -m zipfile -c "$(DIST)/workorch_$(VERSION)_$${os}_$${arch}.zip" "$$stage/$$bin_name" "$$stage/LICENSE" "$$stage/README.md"; \
			fi; \
		else \
			tar -C "$$stage" -czf "$(DIST)/workorch_$(VERSION)_$${os}_$${arch}.tar.gz" "$$bin_name" LICENSE README.md; \
		fi; \
		rm -rf "$$stage"; \
	done; \
	if command -v sha256sum >/dev/null 2>&1; then \
		(cd $(DIST) && sha256sum workorch_*.tar.gz workorch_*.zip > SHA256SUMS); \
	else \
		(cd $(DIST) && shasum -a 256 workorch_*.tar.gz workorch_*.zip > SHA256SUMS); \
	fi; \
	echo "Release artifacts ready in $(DIST)/ (version=$(VERSION))"

ci: fmt-check vet test-race build

clean:
	rm -rf $(BINARY) $(DIST)
