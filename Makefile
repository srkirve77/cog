.PHONY: all build run test clean install lint deploy

BINARY := cog-cli
GO := go
INSTALL_DIR := $(HOME)/.local/bin

all: build

build:
	$(GO) build -o $(BINARY) .

deploy: build
	cp $(BINARY) $(INSTALL_DIR)/$(BINARY)
	@echo "✓ Deployed $(BINARY) → $(INSTALL_DIR)/$(BINARY)"

run: build
	./$(BINARY)

test:
	$(GO) test ./...

clean:
	rm -f $(BINARY)
	$(GO) clean

install: deploy

lint:
	$(GO) vet ./...
