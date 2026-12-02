package site

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

//go:embed templates/*.html static/*
var assets embed.FS

var pageTemplates = []string{
	"home", "note", "topics", "topic", "concepts", "concept",
	"tags", "tag", "archive", "about", "notfound",
}

type pageSpec struct {
	rel     string // path under the output directory
	tmpl    string
	data    *page
	math    bool
	mermaid bool
}

// write renders every page and copies the static files, assets and
// vendored libraries into the output directory.
func (s *site) write() error {
	out := s.opt.OutDir
	if err := checkOutDir(out, s.opt.ContentDir); err != nil {
		return err
	}
	// Remove the previous build so pages of deleted notes do not survive.
	if err := os.RemoveAll(out); err != nil {
		return err
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}

	s.copyVendor()
	if err := copyTree(filepath.Join(s.opt.ContentDir, "assets"), filepath.Join(out, "assets")); err != nil {
		return fmt.Errorf("复制 assets：%w", err)
	}
	if err := s.copyStatic(filepath.Join(out, "static")); err != nil {
		return err
	}

	tmpls, err := parseTemplates()
	if err != nil {
		return fmt.Errorf("模板：%w", err)
	}
	for _, p := range s.pages() {
		p.data.Site = s.siteView()
		p.data.HasAbout = s.hasAbout
		p.data.HasMath = p.math && s.vendorKatex
		p.data.HasMermaid = p.mermaid && s.vendorMermaid

		var buf bytes.Buffer
		if err := tmpls[p.tmpl].ExecuteTemplate(&buf, "base", p.data); err != nil {
			return fmt.Errorf("渲染 %s：%w", p.rel, err)
		}
		dst := filepath.Join(out, p.rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(dst, buf.Bytes(), 0o644); err != nil {
			return err
		}
	}
	return s.writeFeeds(out)
}

// pages lists every page the site contains.
func (s *site) pages() []pageSpec {
	var ps []pageSpec
	add := func(tmpl string, segs []string, p *page, math, mermaid bool) {
		rel := filepath.Join(append(append([]string{}, segs...), "index.html")...)
		ps = append(ps, pageSpec{rel: rel, tmpl: tmpl, data: p, math: math, mermaid: mermaid})
	}

	var recent []ref
	for i, e := range s.entries {
		if i >= 12 {
			break
		}
		recent = append(recent, s.refOf(e))
	}
	var top []topicNode
	for _, t := range s.topicTree() {
		if t.Depth == 0 {
			top = append(top, t)
		}
	}
	add("home", nil, &page{Desc: s.cfg.Description, Recent: recent, Topics: top, NoteCount: len(s.entries)}, false, false)

	for _, e := range s.entries {
		add("note", []string{"n", e.id}, &page{
			Title:  e.title,
			Desc:   e.note.Summary,
			Note:   s.noteView(e),
			Crumbs: nil,
		}, e.math, e.mermaid)
	}

	add("topics", []string{"topics"}, &page{Title: "主题", Topics: s.topicTree()}, false, false)
	for _, t := range s.topicTree() {
		tp := s.topicPage(t)
		add("topic", append([]string{"topics"}, strings.Split(t.Path, "/")...), tp, false, false)
	}

	var concepts []link
	for i, c := range s.concepts {
		n := 0
		for _, e := range s.entries {
			if contains2(e.primary, i) || contains2(e.mentioned, i) {
				n++
			}
		}
		concepts = append(concepts, link{Name: c.Name, URL: s.url("c", c.Name), Count: n})
		add("concept", []string{"c", c.Name}, s.conceptPage(i), false, false)
	}
	add("concepts", []string{"c"}, &page{Title: "概念", Links: concepts}, false, false)

	add("tags", []string{"tags"}, &page{Title: "标签", Links: s.tagCounts()}, false, false)
	for _, t := range s.tagCounts() {
		add("tag", []string{"tags", t.Name}, &page{Title: "标签：" + t.Name, Refs: s.tagRefs(t.Name)}, false, false)
	}

	add("archive", []string{"archive"}, &page{Title: "归档", Years: s.yearGroups()}, false, false)
	if s.hasAbout {
		add("about", []string{"about"}, &page{Title: "关于", Body: s.aboutHTML}, false, false)
	}

	// 404.html sits at the root, not in a directory.
	ps = append(ps, pageSpec{rel: "404.html", tmpl: "notfound", data: &page{Title: "页面不存在"}})
	return ps
}

func parseTemplates() (map[string]*template.Template, error) {
	out := make(map[string]*template.Template, len(pageTemplates))
	for _, name := range pageTemplates {
		t, err := template.New("base").ParseFS(assets,
			"templates/base.html", "templates/partials.html", "templates/"+name+".html")
		if err != nil {
			return nil, err
		}
		out[name] = t
	}
	return out, nil
}

// copyVendor copies KaTeX and Mermaid from frontend/node_modules. Without
// them, formulas and diagrams stay as their source text.
func (s *site) copyVendor() {
	if s.opt.VendorDir == "" {
		return
	}
	out := filepath.Join(s.opt.OutDir, "vendor")
	katex := filepath.Join(s.opt.VendorDir, "katex", "dist")
	if _, err := os.Stat(filepath.Join(katex, "katex.min.js")); err == nil {
		for _, f := range []string{"katex.min.css", "katex.min.js"} {
			if err := copyFile(filepath.Join(katex, f), filepath.Join(out, "katex", f)); err != nil {
				s.warn("其他", "全站", "复制 KaTeX 失败：%v", err)
				break
			}
		}
		if err := copyTree(filepath.Join(katex, "fonts"), filepath.Join(out, "katex", "fonts")); err == nil {
			s.vendorKatex = true
		}
	}
	mermaid := filepath.Join(s.opt.VendorDir, "mermaid", "dist", "mermaid.min.js")
	if err := copyFile(mermaid, filepath.Join(out, "mermaid.min.js")); err == nil {
		s.vendorMermaid = true
	}
	if !s.vendorKatex || !s.vendorMermaid {
		s.warn("其他", "全站", "未找到 KaTeX 或 Mermaid（请先在 frontend/ 下运行 npm install），相关公式和图表会以源码显示")
	}
}

func (s *site) copyStatic(dst string) error {
	return fs.WalkDir(assets, "static", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := assets.ReadFile(p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, strings.TrimPrefix(p, "static/"))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, b, 0o644)
	})
}

// checkOutDir refuses output paths that would delete the notes or the
// working directory.
func checkOutDir(out, content string) error {
	absOut, err := filepath.Abs(out)
	if err != nil {
		return err
	}
	absContent, err := filepath.Abs(content)
	if err != nil {
		return err
	}
	cwd, _ := os.Getwd()
	if absOut == filepath.VolumeName(absOut)+string(filepath.Separator) || absOut == cwd {
		return fmt.Errorf("输出目录 %s 不能是根目录或当前目录", out)
	}
	if absOut == absContent || strings.HasPrefix(absContent, absOut+string(filepath.Separator)) ||
		strings.HasPrefix(absOut, absContent+string(filepath.Separator)) {
		return fmt.Errorf("输出目录 %s 与内容目录 %s 重叠", out, content)
	}
	return nil
}

func copyTree(src, dst string) error {
	if _, err := os.Stat(src); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		return copyFile(p, target)
	})
}

func copyFile(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	return os.WriteFile(dst, b, 0o644)
}
