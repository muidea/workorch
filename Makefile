BINARY := ./bin/workorch
CMD := ./cmd/workorch

.PHONY: fmt fmt-check vet test test-race build ci clean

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
	CGO_ENABLED=0 go build -o $(BINARY) $(CMD)

ci: fmt-check vet test-race build

clean:
	rm -f $(BINARY)
