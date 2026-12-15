.PHONY: build install upgrade test example docs docs-serve clean

# 注入源码目录，gt upgrade 据此定位仓库位置（用户手动 go install 时会走自动查找）。
SRC_DIR := $(shell pwd)
COMMIT := $(shell git rev-parse --short HEAD 2>/dev/null)
COMMIT_TIME := $(shell git log -1 --format=%cI 2>/dev/null)
LDFLAGS := -X github.com/pdxrlj/gt.SourceDir=$(SRC_DIR) -X github.com/pdxrlj/gt.Commit=$(COMMIT) -X github.com/pdxrlj/gt.CommitTime=$(COMMIT_TIME)

build:
	go build -ldflags "$(LDFLAGS)" -o gt.exe ./cmd/gt

# 安装到 GOPATH/bin（若不在 PATH，请手动加入 C:\Users\pdxjun\go\bin）
install:
	go install -ldflags "$(LDFLAGS)" ./cmd/gt

test:
	go test ./...

# 单文件特性总览：启动服务并自检全部特性
example:
	go run ./examples/tour

# 构建文档站到 docs/public（与 GitHub Actions 一致）
docs:
	hugo --source docs --minify --gc

# 本地预览文档站：http://127.0.0.1:1313/gt/
docs-serve:
	hugo server --source docs --port 1313 --bind 127.0.0.1

clean:
	rm -f gt.exe tour.exe
