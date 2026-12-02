// Package site builds the static site from the notes in content/. It works
// out how notes relate to each other (explicit links, body references,
// shared concepts, text similarity), writes the HTML pages and feeds into the
// output directory, and reports problems in the content.
package site

import (
	"errors"
	"fmt"
	"html"
	"html/template"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/xiaotuantuan5/blog/internal/content"
	"github.com/xiaotuantuan5/blog/internal/markdown"
)

// Options are the inputs of Build.
type Options struct {
	ContentDir string // directory of notes
	ConfigPath string // site.yaml, optional
	OutDir     string // generated site (dist/)
	ReportPath string // problem report, kept out of the published output
	VendorDir  string // frontend/node_modules, optional: KaTeX and Mermaid
}

// Problem is one finding in report.md. Problems never stop the build, except
// for errors that would make the output wrong (bad YAML, duplicate ids).
type Problem struct {
	Kind  string // 断链、成环、孤岛、建议补链、疑似重复、词表外、缺字段、草稿引用
	Where string // note file, or "全站"
	Msg   string
}

// Edge kinds. The first six are the explicit relation types from
// content.LinkTypes; 引用 is a reference from the body text.
const kindRef = "引用"

// edge is a directed relation: from's page points at to.
type edge struct {
	from, to int
	kind     string
	source   string // "links" or "正文"
	why      string
}

type scored struct {
	idx int
	sim float64
}

// entry is one published note with everything derived from it.
type entry struct {
	note       *content.Note
	idx        int
	id         string
	title      string
	url        string
	date       time.Time
	rawHTML    string // rendered body before wikilinks are resolved
	html       template.HTML
	toc        []markdown.Heading
	text       string
	noteRefs   []string
	wikiTitles []string
	wikiTo     map[string]int // resolved [[wikilink]] titles
	primary    []int          // concepts the note itself covers
	mentioned  []int          // concepts the text mentions
	math       bool
	mermaid    bool
	vec        map[string]float64
	norm       float64
	similar    []scored
}

type site struct {
	cfg    Config
	opt    Options
	corpus *content.Corpus

	problems []Problem

	entries     []*entry // published notes, newest first
	drafts      map[string]bool
	draftTitles map[string]bool
	byID        map[string]int
	byTitle     map[string][]int
	byAlias     map[string][]int
	linked      map[[2]int]bool

	concepts    []content.Concept
	conceptOf   map[string]int // lower-cased name or alias -> concept index
	conceptKeys [][]string

	edges []edge
	out   [][]edge // edges leaving each entry
	in    [][]edge // edges arriving at each entry

	aboutHTML template.HTML
	hasAbout  bool

	vendorKatex   bool
	vendorMermaid bool
}

// Build loads the content, renders every published note, writes the site and
// the report, and returns the problems found.
func Build(opt Options) ([]Problem, error) {
	cfg, err := loadConfig(opt.ConfigPath)
	if err != nil {
		return nil, err
	}
	corpus, err := content.Load(opt.ContentDir)
	if err != nil {
		return nil, err
	}
	s := &site{
		cfg:         cfg,
		opt:         opt,
		corpus:      corpus,
		drafts:      map[string]bool{},
		draftTitles: map[string]bool{},
		byID:        map[string]int{},
		byTitle:     map[string][]int{},
		byAlias:     map[string][]int{},
		linked:      map[[2]int]bool{},
	}
	if err := s.collect(); err != nil {
		return nil, err
	}
	if err := s.loadConcepts(); err != nil {
		return nil, err
	}
	if err := s.renderAbout(); err != nil {
		return nil, err
	}
	s.detectConcepts()
	s.resolveWikilinks()
	s.buildEdges()
	s.indexEdges()
	s.findCycles()
	s.computeSimilar()
	s.checkOrphans()

	if err := s.write(); err != nil {
		return nil, err
	}
	if err := s.writeReport(); err != nil {
		return nil, err
	}
	return s.problems, nil
}

// warn records a problem for the report.
func (s *site) warn(kind, where, format string, args ...any) {
	s.problems = append(s.problems, Problem{Kind: kind, Where: where, Msg: fmt.Sprintf(format, args...)})
}

// collect renders every non-draft note and sorts the result newest first.
func (s *site) collect() error {
	seen := map[string]string{}
	var list []*entry
	for _, n := range s.corpus.Notes {
		if prev, dup := seen[n.ID]; dup {
			return fmt.Errorf("id 重复：%q 同时出现在 %s 和 %s", n.ID, prev, n.File)
		}
		seen[n.ID] = n.File
		if n.Draft {
			s.drafts[n.ID] = true
			s.draftTitles[n.Title] = true
			continue
		}
		s.checkMeta(n)

		var res markdown.Result
		var err error
		if n.Format == "html" {
			res, err = markdown.RenderHTML(n.Body)
		} else {
			res, err = markdown.Render(n.Body)
		}
		if err != nil {
			return fmt.Errorf("%s：渲染失败：%w", n.File, err)
		}
		list = append(list, &entry{
			note:       n,
			id:         n.ID,
			title:      n.Title,
			date:       n.Date,
			rawHTML:    stripTitleH1(res.HTML, n.Title),
			toc:        res.TOC,
			text:       res.Text,
			noteRefs:   res.NoteRefs,
			wikiTitles: res.Wikilinks,
			math:       strings.Contains(res.HTML, `class="math `),
			mermaid:    strings.Contains(res.HTML, `class="mermaid"`),
		})
	}

	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if a.date.Equal(b.date) {
			return a.id < b.id
		}
		return a.date.After(b.date)
	})
	s.entries = list
	for i, e := range s.entries {
		e.idx = i
		e.url = s.url("n", e.id)
		s.byID[e.id] = i
		s.byTitle[e.title] = append(s.byTitle[e.title], i)
		for _, a := range e.note.Aliases {
			if a = strings.TrimSpace(a); a != "" {
				s.byAlias[a] = append(s.byAlias[a], i)
			}
		}
	}
	return nil
}

// checkMeta reports missing metadata and values outside the vocabulary.
func (s *site) checkMeta(n *content.Note) {
	if n.IDInferred {
		s.warn("缺字段", n.File, "没有写 id，已由文件名生成 %q。笔记之间的链接依赖 id，建议固定下来。", n.ID)
	}
	if n.Date.IsZero() {
		s.warn("缺字段", n.File, "缺少 date")
	}
	if strings.TrimSpace(n.Summary) == "" {
		s.warn("缺字段", n.File, "缺少 summary")
	}
	if n.Topic == "" {
		s.warn("缺字段", n.File, "缺少 topic")
	}
	if n.Type == "" {
		s.warn("缺字段", n.File, "缺少 type")
	} else if v := s.corpus.Vocab.Types; len(v) > 0 && !contains(v, n.Type) {
		s.warn("词表外", n.File, "type %q 不在 vocab.yaml 的 types 中", n.Type)
	}
	if v := s.corpus.Vocab.Tags; len(v) > 0 {
		for _, t := range n.Tags {
			if !contains(v, t) {
				s.warn("词表外", n.File, "标签 %q 不在 vocab.yaml 的 tags 中", t)
			}
		}
	}
}

// loadConcepts builds the lookup from concept names and aliases.
func (s *site) loadConcepts() error {
	s.concepts = s.corpus.Concepts
	s.conceptOf = map[string]int{}
	s.conceptKeys = make([][]string, len(s.concepts))
	for i, c := range s.concepts {
		name := strings.TrimSpace(c.Name)
		if name == "" {
			return fmt.Errorf("_meta/concepts.yaml 第 %d 个概念缺少 name", i+1)
		}
		if strings.ContainsAny(name, `/\:*?"<>|`) || strings.HasPrefix(name, ".") {
			return fmt.Errorf("_meta/concepts.yaml 中的概念名 %q 含有不允许的字符", name)
		}
		keys := []string{strings.ToLower(name)}
		for _, a := range c.Aliases {
			if a = strings.ToLower(strings.TrimSpace(a)); a != "" && !contains(keys, a) {
				keys = append(keys, a)
			}
		}
		for _, k := range keys {
			if prev, ok := s.conceptOf[k]; ok && prev != i {
				return fmt.Errorf("概念名或别名 %q 同时属于 %q 和 %q", k, s.concepts[prev].Name, name)
			}
			s.conceptOf[k] = i
		}
		s.conceptKeys[i] = keys
	}
	return nil
}

func (s *site) renderAbout() error {
	b, err := readOptional(filepath.Join(s.opt.ContentDir, "_meta", "about.md"))
	if err != nil || b == "" {
		return err
	}
	res, err := markdown.Render(b)
	if err != nil {
		return fmt.Errorf("_meta/about.md：%w", err)
	}
	s.aboutHTML = template.HTML(s.rebase(res.HTML))
	s.hasAbout = true
	return nil
}

// detectConcepts finds the concepts each note covers (front matter) and the
// ones its text mentions. Mentions need no manual tagging.
func (s *site) detectConcepts() {
	for _, e := range s.entries {
		lower := strings.ToLower(e.title + "\n" + e.text)
		primary := map[int]bool{}
		for _, name := range e.note.Concepts {
			idx, ok := s.conceptOf[strings.ToLower(strings.TrimSpace(name))]
			if !ok {
				s.warn("词表外", e.note.File, "概念 %q 不在 _meta/concepts.yaml 中", name)
				continue
			}
			if !primary[idx] {
				primary[idx] = true
				e.primary = append(e.primary, idx)
			}
		}
		for i := range s.concepts {
			if primary[i] {
				continue
			}
			for _, k := range s.conceptKeys[i] {
				if hasTerm(lower, k) {
					e.mentioned = append(e.mentioned, i)
					break
				}
			}
		}
	}
}

// hasTerm reports whether term occurs in text. A term that starts or ends
// with an ASCII letter or digit must not touch another such character, so
// "go" does not match "golang".
func hasTerm(text, term string) bool {
	if term == "" {
		return false
	}
	startWord := isASCIIWord(term[0])
	endWord := isASCIIWord(term[len(term)-1])
	for off := 0; off <= len(text); {
		i := strings.Index(text[off:], term)
		if i < 0 {
			return false
		}
		start := off + i
		end := start + len(term)
		okStart := !startWord || start == 0 || !isASCIIWord(text[start-1])
		okEnd := !endWord || end == len(text) || !isASCIIWord(text[end])
		if okStart && okEnd {
			return true
		}
		off = start + 1
	}
	return false
}

func isASCIIWord(c byte) bool {
	return c == '_' || (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

var wikiAnchorRe = regexp.MustCompile(`<a class="wikilink" data-wikilink="([^"]*)">([^<]*)</a>`)

var (
	leadingH1 = regexp.MustCompile(`^\s*<h1[^>]*>(.*?)</h1>`)
	tagRe     = regexp.MustCompile(`<[^>]+>`)
)

// stripTitleH1 removes a leading <h1> that repeats the note title. The page
// template already shows the title.
func stripTitleH1(h, title string) string {
	m := leadingH1.FindStringSubmatchIndex(h)
	if m == nil {
		return h
	}
	inner := h[m[2]:m[3]]
	text := strings.TrimSpace(html.UnescapeString(tagRe.ReplaceAllString(inner, "")))
	if text != strings.TrimSpace(title) {
		return h
	}
	return h[m[1]:]
}

// lookupTitle resolves a [[wikilink]] by title, then id, then alias.
func (s *site) lookupTitle(raw string) (int, string) {
	t := strings.TrimSpace(raw)
	if idxs := s.byTitle[t]; len(idxs) > 0 {
		if len(idxs) > 1 {
			s.warn("断链", s.entries[idxs[0]].note.File, "标题 %q 对应多篇笔记，已链接到最新的一篇", t)
		}
		return idxs[0], ""
	}
	if idx, ok := s.byID[t]; ok {
		return idx, ""
	}
	if idxs := s.byAlias[t]; len(idxs) > 0 {
		return idxs[0], ""
	}
	if s.drafts[t] || s.draftTitles[t] {
		return -1, "draft"
	}
	return -1, "missing"
}

// resolveWikilinks maps [[title]] to notes and rewrites the placeholder
// anchors the markdown renderer emitted.
func (s *site) resolveWikilinks() {
	for _, e := range s.entries {
		e.wikiTo = map[string]int{}
		for _, title := range e.wikiTitles {
			idx, status := s.lookupTitle(title)
			switch status {
			case "":
				e.wikiTo[strings.TrimSpace(title)] = idx
			case "draft":
				s.warn("草稿引用", e.note.File, "[[%s]] 指向草稿，发布前需要处理", title)
			default:
				s.warn("断链", e.note.File, "[[%s]] 找不到对应笔记", title)
			}
		}
		body := wikiAnchorRe.ReplaceAllStringFunc(e.rawHTML, func(m string) string {
			sub := wikiAnchorRe.FindStringSubmatch(m)
			title := strings.TrimSpace(html.UnescapeString(sub[1]))
			if idx, ok := e.wikiTo[title]; ok {
				return fmt.Sprintf(`<a class="wikilink" href="%s">%s</a>`, html.EscapeString(s.entries[idx].url), sub[2])
			}
			return fmt.Sprintf(`<span class="wikilink wikilink-missing" title="找不到笔记：%s">%s</span>`,
				html.EscapeString(title), sub[2])
		})
		// Links to /n/<id>/ and /assets/ written in the note body get the base
		// path. Wikilink URLs above already include it.
		e.html = template.HTML(s.rebase(body))
	}
}

// buildEdges turns explicit links, body references and wikilinks into edges.
func (s *site) buildEdges() {
	seen := map[string]bool{}
	explicit := map[[2]int]bool{}
	add := func(from, to int, kind, source, why string) {
		key := fmt.Sprintf("%d|%d|%s|%s", from, to, kind, source)
		if seen[key] {
			return
		}
		// A body reference to a note that is already related by links adds
		// nothing new; the explicit relation is shown instead.
		if source == "正文" && explicit[[2]int{from, to}] {
			return
		}
		if source == "links" {
			explicit[[2]int{from, to}] = true
		}
		seen[key] = true
		s.edges = append(s.edges, edge{from: from, to: to, kind: kind, source: source, why: why})
		s.linked[[2]int{from, to}] = true
		s.linked[[2]int{to, from}] = true
	}
	for _, e := range s.entries {
		file := e.note.File
		for _, l := range e.note.Links {
			to, ok := s.byID[l.To]
			if !ok {
				if s.drafts[l.To] {
					s.warn("草稿引用", file, "links 指向草稿 %q", l.To)
				} else {
					s.warn("断链", file, "links 指向不存在的笔记 %q（类型：%s）", l.To, l.Type)
				}
				continue
			}
			if to == e.idx {
				s.warn("断链", file, "links 指向笔记自己（%q）", l.To)
				continue
			}
			why := strings.TrimSpace(l.Why)
			if (l.Type == "前置" || l.Type == "对比") && why == "" {
				s.warn("缺字段", file, "%s 关联到 %q 缺少 why，说明为什么要读它", l.Type, l.To)
			}
			add(e.idx, to, l.Type, "links", why)
		}
		for _, id := range e.noteRefs {
			to, ok := s.byID[id]
			if !ok {
				s.warn("断链", file, "正文链接 note:%s 找不到对应笔记", id)
				continue
			}
			if to != e.idx {
				add(e.idx, to, kindRef, "正文", "")
			}
		}
		for _, title := range e.wikiTitles {
			if idx, ok := e.wikiTo[strings.TrimSpace(title)]; ok && idx != e.idx {
				add(e.idx, idx, kindRef, "正文", "")
			}
		}
	}
}

func (s *site) indexEdges() {
	s.out = make([][]edge, len(s.entries))
	s.in = make([][]edge, len(s.entries))
	for _, ed := range s.edges {
		s.out[ed.from] = append(s.out[ed.from], ed)
		s.in[ed.to] = append(s.in[ed.to], ed)
	}
}

// findCycles reports prerequisite loops: A needs B and B needs A.
func (s *site) findCycles() {
	adj := make([][]int, len(s.entries))
	for _, ed := range s.edges {
		if ed.kind == "前置" {
			adj[ed.from] = append(adj[ed.from], ed.to)
		}
	}
	state := make([]int, len(s.entries)) // 0 unvisited, 1 on stack, 2 done
	var stack []int
	var visit func(v int)
	visit = func(v int) {
		state[v] = 1
		stack = append(stack, v)
		for _, w := range adj[v] {
			switch state[w] {
			case 0:
				visit(w)
			case 1:
				var names []string
				for i := len(stack) - 1; i >= 0; i-- {
					names = append([]string{s.entries[stack[i]].id}, names...)
					if stack[i] == w {
						break
					}
				}
				names = append(names, s.entries[w].id)
				s.warn("成环", s.entries[v].note.File, "前置关系成环：%s", strings.Join(names, " → "))
			}
		}
		stack = stack[:len(stack)-1]
		state[v] = 2
	}
	for i := range adj {
		if state[i] == 0 {
			visit(i)
		}
	}
}

// checkOrphans reports notes with no link in or out.
func (s *site) checkOrphans() {
	for _, e := range s.entries {
		if len(s.out[e.idx]) == 0 && len(s.in[e.idx]) == 0 {
			s.warn("孤岛", e.note.File, "没有任何链接，既没有链出也没有被链入")
		}
	}
}

// ---- helpers ----

// url builds a site path from segments, applying the base path. Each segment
// is escaped; callers pass topic levels as separate segments.
func (s *site) url(segs ...string) string {
	parts := []string{s.cfg.BasePath}
	for _, seg := range segs {
		parts = append(parts, url.PathEscape(seg))
	}
	return strings.Join(parts, "/") + "/"
}

// rebase adds the base path to root-relative URLs in generated HTML.
func (s *site) rebase(h string) string {
	if s.cfg.BasePath == "" {
		return h
	}
	h = strings.ReplaceAll(h, `href="/n/`, `href="`+s.cfg.BasePath+`/n/`)
	h = strings.ReplaceAll(h, `src="/assets/`, `src="`+s.cfg.BasePath+`/assets/`)
	return h
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func isHan(r rune) bool { return unicode.Is(unicode.Han, r) }

// readOptional returns the file's text, or "" when the file does not exist.
func readOptional(path string) (string, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	return string(b), err
}
