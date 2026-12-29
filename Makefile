.PHONY: build build-all prepare-build ui clean tag

LINKER_FLAGS := -s -w -X ekken/internal/config.mode=production

# BEGIN Telegram build configuration
-include nodes/telegram/.telegram.mk
export EKKEN_TELEGRAM_API_ID ?= $(TELEGRAM_API_ID)
export EKKEN_TELEGRAM_API_HASH ?= $(TELEGRAM_API_HASH)
LINKER_FLAGS += -X ekken/nodes/telegram.telegramAppID=$${EKKEN_TELEGRAM_API_ID:-} \
	-X ekken/nodes/telegram.telegramAppHash=$${EKKEN_TELEGRAM_API_HASH:-}
# END Telegram build configuration

BINARY_NAME=ekken
GOOS := $(shell go env GOOS)
GOARCH := $(shell go env GOARCH)

LDFLAGS := -ldflags="$(LINKER_FLAGS)"

VERSION := $(shell grep -E 'var buildVersion =' internal/config/config.go | awk -F'"' '{print $$2}')

clean:
	rm -rf dist/ ui/dist/

ui:
	cd ui && npm ci && npm run build

prepare-build:
# BEGIN Telegram credential check
	@if [ -z "$$EKKEN_TELEGRAM_API_ID" ] || [ -z "$$EKKEN_TELEGRAM_API_HASH" ]; then \
		printf '%s\n' 'Telegram app credentials are missing. Fill both values in nodes/telegram/.telegram.mk or configure the release secrets.' >&2; \
		exit 1; \
	fi
# END Telegram credential check
	$(MAKE) clean
	$(MAKE) ui

build: prepare-build
	mkdir -p dist
	GOOS=$(GOOS) GOARCH=$(GOARCH) go build -tags production $(LDFLAGS) -o dist/$(BINARY_NAME) .

build-all: prepare-build
	mkdir -p dist
	GOOS=windows GOARCH=amd64 go build -tags production $(LDFLAGS) -o dist/$(BINARY_NAME)-windows.exe .
	GOOS=linux   GOARCH=amd64 go build -tags production $(LDFLAGS) -o dist/$(BINARY_NAME)-linux .
	GOOS=darwin  GOARCH=amd64 go build -tags production $(LDFLAGS) -o dist/$(BINARY_NAME)-mac-intel .
	GOOS=darwin  GOARCH=arm64 go build -tags production $(LDFLAGS) -o dist/$(BINARY_NAME)-mac-silicon .

tag:
	@echo "Reading version from internal/config/config.go..."
	@echo "Current version: $(VERSION)"
	@if git show-ref --tags --verify --quiet "refs/tags/$(VERSION)"; then \
		echo "❌ Error: Tag $(VERSION) already exists!"; \
		exit 1; \
	else \
		git tag $(VERSION); \
		echo "✅ Tag $(VERSION) created successfully!"; \
		echo "👉 Next, run this command to push to remote:"; \
		echo "   git push origin $(VERSION)"; \
	fi
