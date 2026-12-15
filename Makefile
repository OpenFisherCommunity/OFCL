# Windows 构建与测试目标（GNU Make）。

GO ?= go
BIN := bin
VERSION ?= $(shell date +%Y%m%d%H%M%S)
BUILDTS ?= $(shell date -u +%Y%m%d%H%M%S)
# 检出目录也编进二进制：多个 worktree 共用同一个 bin/，只靠时间戳版本号
# 无法回答"这份 exe 是哪个检出构建的、是不是我部署的那份"。
SOURCEDIR ?= $(subst \,/,$(CURDIR))
# 提交短码也编进二进制：同一检出目录在不同提交上构建出的 exe 要靠 commit 区分。
GITCOMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
LDFLAGS := -s -w -X 'github.com/OpenFisherCommunity/OFCL/internal/buildinfo.Version=$(VERSION)' -X 'github.com/OpenFisherCommunity/OFCL/internal/buildinfo.BuildTs=$(BUILDTS)' -X 'github.com/OpenFisherCommunity/OFCL/internal/buildinfo.GitCommit=$(GITCOMMIT)' -X 'github.com/OpenFisherCommunity/OFCL/internal/buildinfo.SourceDir=$(SOURCEDIR)'

.PHONY: build test ui-test vet clean hooks

build:
	@mkdir -p $(BIN)
	$(GO) build -trimpath -ldflags "$(LDFLAGS) -H=windowsgui" -o $(BIN)/launcher.exe ./cmd/launcher
	$(GO) build -trimpath -ldflags "$(LDFLAGS) -H=windowsgui" -o "$(BIN)/RF4 开源版启动器.exe" ./cmd/join
	$(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN)/join-config-key.exe ./tools/join-config-key
	@echo "build -> $(BIN)/"

test: vet
	$(GO) test ./...

# Panel JS/browser tests require Node 24, playwright and RF4_TEST_BROWSER pointing at Chromium/Edge.
# 串行执行：多文件并行时浏览器实例与 CPU 抖动会让 2–3 秒级等待偶发超时。
ui-test:
	node --test --test-concurrency=1 cmd/launcher/*_test.cjs

vet:
	$(GO) vet ./...

hooks:
	git config core.hooksPath .githooks
	@chmod +x .githooks/pre-commit .githooks/pre-push 2>/dev/null || true
	@echo "hooks -> .githooks（pre-push: test + build）"

clean:
	rm -rf $(BIN)
