# 个人知识库静态站点

笔记由 AI 在本地生成，放在 `content/` 中。`blog build` 把它们生成为纯静态站点，部署到任意静态托管即可。站点上没有数据库、登录和编辑功能。

- 笔记之间的关联是核心：显式关系（前置、延伸、对比、示例、工具、替代）、正文引用、概念、相似推荐。
- 每次构建都会生成内容体检报告，列出断链、缺字段、孤岛、建议补链等问题。
- 支持 Markdown 和 HTML 两种笔记格式，支持公式、流程图、提示块、代码高亮。

设计见 [docs/DESIGN.md](docs/DESIGN.md)，给 AI 的写作规范见 [docs/WRITING.md](docs/WRITING.md)。

## 准备

需要 Go 1.25+。公式和流程图需要 Node.js 22+，只安装一次即可；不装也能构建，只是公式和流程图以源码显示。

```bash
make vendor    # 安装 KaTeX 和 Mermaid 到 frontend/node_modules（可选）
```

## 使用

```bash
make site      # 编译，并生成 dist/ 和 build/report.md
make serve     # 在 http://127.0.0.1:8080 预览
```

直接调用命令行：

```bash
go run ./cmd/blog build -content content -config site.yaml -out dist -report build/report.md
go run ./cmd/blog serve -dir dist -addr 127.0.0.1:8080
```

每次构建都会清空 `dist/` 再重新生成。`build/report.md` 不会发布，用它检查笔记的问题。

## 站点配置（site.yaml，可选）

```yaml
title: 我的知识库
description: AI 生成的学习笔记
lang: zh-CN
base_url: https://notes.example.com   # 生成 rss.xml 和 sitemap.xml 需要
base_path: ""                         # 挂在子路径时填，如 /notes
```

## 目录

```
content/             笔记（.md / .html）、_meta/ 词表、assets/ 图片
cmd/blog/            命令行：build、serve
internal/content/    读取笔记
internal/markdown/   Markdown 和 HTML 渲染
internal/site/       构建：关联、概念、相似度、页面、feed、体检报告
frontend/            KaTeX、Mermaid（只用于 vendor）
docs/                设计文档、写作规范
```

## 开发

```bash
make test      # Go 单元测试
make check     # 测试 + vet
make chroma-css  # 修改代码高亮主题后重新生成样式
```
