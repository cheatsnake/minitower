GO ?= go

.PHONY: build run test lint fmt tidy clean

## build: compile the app into bin/minitower
build:
	$(GO) build -o bin/minitower ./cmd/minitower

## run: run the app from source
run:
	$(GO) run ./cmd/minitower

## test: run all unit tests
test:
	$(GO) test ./...

## lint: run go vet and check the formatting
lint:
	$(GO) vet ./...
	@files=$$(gofmt -l .); if [ -n "$$files" ]; then echo "gofmt needed:"; echo "$$files"; exit 1; fi

## fmt: format all sources
fmt:
	$(GO) fmt ./...

## tidy: clean up go.mod and go.sum
tidy:
	$(GO) mod tidy

## clean: remove the build output
clean:
	rm -rf bin
