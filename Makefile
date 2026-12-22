BINARY := zet$(shell go env GOEXE)
CMD    := ./cmd/zet

.PHONY: build install test lint tidy clean

## build: compile the binary for the current platform
build:
	go build -o $(BINARY) $(CMD)

## install: install zet to the Go bin directory (go env GOBIN, or GOPATH/bin)
install:
	go install $(CMD)

## test: run all tests
test:
	go test ./...

## lint: the static checks CI runs
lint:
	gofmt -l .
	go vet ./...
	go run honnef.co/go/tools/cmd/staticcheck@v0.8.2 ./...
	go run golang.org/x/vuln/cmd/govulncheck@latest ./...

## tidy: update go.sum
tidy:
	go mod tidy

## clean: remove build artifacts
clean:
	rm -f zet zet.exe
