BIN ?= bin/blog
CONTENT ?= content
OUT ?= dist

.PHONY: build site serve test check vendor chroma-css clean

## build: 编译命令行工具 bin/blog
build:
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o $(BIN) ./cmd/blog

## vendor: 安装 KaTeX 和 Mermaid（生成公式和流程图需要，只需运行一次）
vendor:
	cd frontend && npm ci

## site: 根据 content/ 生成 dist/，并写出 build/report.md
site: build
	./$(BIN) build -content $(CONTENT) -out $(OUT)

## serve: 在 http://127.0.0.1:8080 预览 dist/
serve:
	./$(BIN) serve -dir $(OUT)

## test: 运行 Go 单元测试
test:
	go test ./...

## check: 测试 + vet
check: test
	go vet ./...

## chroma-css: 重新生成代码高亮样式（修改高亮主题后运行）
chroma-css:
	go run ./tools/chromacss internal/site/static/chroma.css

clean:
	rm -rf bin dist build
