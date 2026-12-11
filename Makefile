# factcli build tasks. Go 1.22+, standard library only.

VERSION ?= 0.0.1.a
GO      ?= go
LDFLAGS := -s -w -X main.version=$(VERSION)
TARGETS := darwin-arm64 darwin-amd64 linux-amd64 linux-arm64

.PHONY: all build vet test cross verify clean

all: vet test build

build:
	mkdir -p dist
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o dist/facts ./cmd/facts

vet:
	$(GO) vet ./...

test:
	$(GO) test ./...

cross:
	mkdir -p dist
	@set -e; for target in $(TARGETS); do \
		os=$${target%-*}; arch=$${target#*-}; \
		echo "build $$os/$$arch"; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch $(GO) build -trimpath \
			-ldflags "$(LDFLAGS)" -o dist/facts-$$os-$$arch ./cmd/facts; \
	done

verify: build
	@./dist/facts describe --json | grep -q "\"version\":\"$(VERSION)\"" \
		|| { echo "version injection mismatch (want $(VERSION))"; exit 1; }
	@echo "version injection ok: $(VERSION)"

clean:
	rm -rf dist
