# factcli 工程任务集合。要求 Go 1.22+，仅标准库。

# 版本号唯一来源：internal/version/version.go 中的 const Version。
VERSION ?= $(shell sed -n 's/^const Version = "\(.*\)"/\1/p' internal/version/version.go)
GO      ?= go
LDFLAGS := -s -w -X main.version=$(VERSION)
TARGETS := darwin-arm64 darwin-amd64 linux-amd64 linux-arm64

.PHONY: all build vet test race fuzz cover bench arch facts-check facts-sync example-large-check cross verify version clean

all: vet test build

# 构建本机单文件二进制。
build:
	mkdir -p dist
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o dist/facts ./cmd/facts

vet:
	$(GO) vet ./...

test:
	$(GO) test ./...

# 竞态检测。
race:
	$(GO) test -race ./...

# 模糊测试冒烟（各 10 秒）。
fuzz:
	$(GO) test -run '^$$' -fuzz=FuzzNormalize -fuzztime=10s ./internal/json5
	$(GO) test -run '^$$' -fuzz=FuzzLocateMarker -fuzztime=10s ./internal/locate

# 复杂度基线（不做硬性阈值，避免 CI 抖动）。
bench:
	$(GO) test -run '^$$' -bench . -benchmem ./internal/check ./internal/locate

# 依赖方向核查。
arch:
	$(GO) test ./internal/archtest

# 覆盖率报告。
cover:
	$(GO) test -coverprofile=coverage.out ./...
	$(GO) tool cover -func=coverage.out | tail -1

# 四平台交叉编译（CGO_ENABLED=0 静态单文件）。
cross:
	mkdir -p dist
	@set -e; for target in $(TARGETS); do \
		os=$${target%-*}; arch=$${target#*-}; \
		echo "build $$os/$$arch"; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch $(GO) build -trimpath \
			-ldflags "$(LDFLAGS)" -o dist/facts-$$os-$$arch ./cmd/facts; \
	done

# 校验本仓库文档事实一致性（facts.json5 管理文档中的版本号等）。
facts-check: build
	./dist/facts check

# 按 facts.json5 同步文档与构建版本源。
# sync 在有 drift 时按约定退出 1（表示已写入修复），只有 0/1 视为成功。
facts-sync: build
	@./dist/facts sync; code=$$?; [ $$code -le 1 ]

# 校验大规模多格式示例（100 文件 / 100 事实）。
example-large-check: build
	cd examples/large-multiformat && ../../dist/facts check

# 校验 describe 版本与注入版本一致，并检查仓库文档事实。
verify: build
	./dist/facts check
	@./dist/facts describe --json | grep -q "\"version\":\"$(VERSION)\"" \
		|| { echo "版本注入不一致（期望 $(VERSION)）"; exit 1; }
	@echo "版本注入校验通过: $(VERSION)"

# 打印当前版本号（供脚本使用）。
version:
	@echo $(VERSION)

clean:
	rm -rf dist coverage.out
