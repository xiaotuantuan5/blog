// Command blog builds the personal knowledge base into a static site, and
// serves the result locally for preview.
package main

import (
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/xiaotuantuan5/blog/internal/site"
)

const usage = `用法：blog <命令> [参数]

命令：
  build    读取 content/ 生成静态站点到 dist/，并写出内容体检报告
  serve    在本地预览 dist/（不会生成站点，先运行 build）

运行 blog <命令> -h 查看参数。
`

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "build":
		err = build(os.Args[2:])
	case "serve":
		err = serve(os.Args[2:])
	case "-h", "--help", "help":
		fmt.Print(usage)
		return
	default:
		fmt.Fprintf(os.Stderr, "未知命令 %q\n\n%s", os.Args[1], usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "错误：", err)
		os.Exit(1)
	}
}

func build(args []string) error {
	fs := flag.NewFlagSet("build", flag.ExitOnError)
	contentDir := fs.String("content", "content", "笔记目录")
	configPath := fs.String("config", "site.yaml", "站点配置文件（不存在时使用默认值）")
	outDir := fs.String("out", "dist", "输出目录，每次构建会先清空")
	reportPath := fs.String("report", "build/report.md", "内容体检报告（不会发布）")
	vendorDir := fs.String("vendor", "frontend/node_modules", "KaTeX 和 Mermaid 所在目录，没有则公式和图表以源码显示")
	_ = fs.Parse(args)

	start := time.Now()
	problems, err := site.Build(site.Options{
		ContentDir: *contentDir,
		ConfigPath: *configPath,
		OutDir:     *outDir,
		ReportPath: *reportPath,
		VendorDir:  *vendorDir,
	})
	if err != nil {
		return err
	}
	fmt.Printf("已生成 %s（%s）\n", *outDir, time.Since(start).Round(time.Millisecond))
	fmt.Printf("体检报告：%s，共 %d 条提示\n", *reportPath, len(problems))
	return nil
}

func serve(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fs.String("addr", "127.0.0.1:8080", "监听地址")
	dir := fs.String("dir", "dist", "要预览的目录")
	_ = fs.Parse(args)

	root, err := filepath.Abs(*dir)
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(root, "index.html")); err != nil {
		return fmt.Errorf("%s 里没有 index.html，请先运行 blog build", *dir)
	}
	slog.Info("预览已启动", "url", "http://"+*addr, "dir", root)
	return http.ListenAndServe(*addr, staticHandler(root))
}

// staticHandler serves files from root. Directory URLs resolve to index.html,
// and unknown paths get 404.html.
func staticHandler(root string) http.Handler {
	files := http.FileServer(http.Dir(root))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		clean := filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(p, "/")))
		if !strings.HasPrefix(clean, root) {
			http.NotFound(w, r)
			return
		}
		if info, err := os.Stat(clean); err == nil && !info.IsDir() {
			files.ServeHTTP(w, r)
			return
		}
		if info, err := os.Stat(filepath.Join(clean, "index.html")); err == nil && !info.IsDir() {
			files.ServeHTTP(w, r)
			return
		}
		w.WriteHeader(http.StatusNotFound)
		if b, err := os.ReadFile(filepath.Join(root, "404.html")); err == nil {
			_, _ = w.Write(b)
			return
		}
		http.NotFound(w, r)
	})
}
