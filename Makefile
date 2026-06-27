.PHONY: all build run test clean install lint

make: BINARY := cog-cli
GO := go
BUILD_DIR := build

all: build

build:
	$(GO) build -o $(BUILD_DIR)/$(BINARY) .

run: build
	./$(BUILD_DIR)/$(BINARY)

test:
	$(GO) test ./...

clean:
	rm -rf $(BUILD_DIR)
	$(GO) clean

install:
	$(GO) install -o $(BUILD_DIR)/$(BINARY) .

lint:
	$(GO) vet ./...
