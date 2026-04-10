BINARY := zet
CMD    := ./cmd/zet

.PHONY: build install install-win test tidy clean

## build: compile the binary for the current platform
build:
	go build -o $(BINARY) $(CMD)

## install: install zet to ~/.local/bin (Linux/macOS)
install: build
	install -m 755 ./$(BINARY) ~/.local/bin/$(BINARY)

## install-win: on Windows, copy zet.exe to a directory on your PATH
install-win: build
	@echo "Copy $(BINARY).exe to a directory on your PATH"

## test: run all tests
test:
	TEST=true go test ./...

## tidy: update go.sum
tidy:
	go mod tidy

## clean: remove build artifacts
clean:
	rm -f $(BINARY) $(BINARY).exe
