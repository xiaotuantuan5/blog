package site

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// writeFeeds writes the files that other tools read: feeds, the search index,
// the relation graph, and a catalog for AI assistants.
func (s *site) writeFeeds(out string) error {
	if err := s.writeSearch(out); err != nil {
		return err
	}
	if err := s.writeGraph(out); err != nil {
		return err
	}
	if err := s.writeCatalog(out); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(out, "llms.txt"), []byte(s.llmsText()), 0o644); err != nil {
		return err
	}
	if s.cfg.BaseURL == "" {
		s.warn("其他", "全站", "未设置 base_url（site.yaml），没有生成 rss.xml 和 sitemap.xml，因为它们需要绝对地址")
		return nil
	}
	if err := os.WriteFile(filepath.Join(out, "rss.xml"), []byte(s.rssXML()), 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(out, "sitemap.xml"), []byte(s.sitemapXML()), 0o644)
}

// searchItem is one entry of search.json. Short keys keep the file small.
type searchItem struct {
	T string `json:"t"` // title or name
	A string `json:"a"` // aliases and concept names, searched too
	U string `json:"u"` // site path
	K string `json:"k"` // 笔记、概念、主题
	S string `json:"s,omitempty"`
}

func (s *site) writeSearch(out string) error {
	items := []searchItem{}
	for _, e := range s.entries {
		var names []string
		names = append(names, e.note.Aliases...)
		for _, ci := range append(append([]int{}, e.primary...), e.mentioned...) {
			names = append(names, s.concepts[ci].Name)
		}
		items = append(items, searchItem{T: e.title, A: strings.Join(names, " "), U: e.url, K: "笔记", S: e.note.Summary})
	}
	for _, c := range s.concepts {
		items = append(items, searchItem{T: c.Name, A: strings.Join(c.Aliases, " "), U: s.url("c", c.Name), K: "概念", S: c.Definition})
	}
	for _, t := range s.topicTree() {
		items = append(items, searchItem{T: t.Path, U: t.URL, K: "主题"})
	}
	return writeJSON(filepath.Join(out, "search.json"), items)
}

type relNode struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"` // 笔记、概念、主题
	Label string `json:"label"`
	URL   string `json:"url"`
}

type relEdge struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Kind   string `json:"kind"`   // 前置、延伸、对比、示例、工具、替代、引用、主讲、提及、归属
	Source string `json:"source"` // links、正文、概念、主题
	Why    string `json:"why,omitempty"`
}

func (s *site) writeGraph(out string) error {
	var nodes []relNode
	var edges []relEdge
	for _, e := range s.entries {
		nodes = append(nodes, relNode{ID: e.id, Kind: "笔记", Label: e.title, URL: e.url})
		if e.note.Topic != "" {
			topicID := "topic:" + e.note.Topic
			edges = append(edges, relEdge{From: e.id, To: topicID, Kind: "归属", Source: "主题"})
		}
		for _, ci := range e.primary {
			edges = append(edges, relEdge{From: e.id, To: "concept:" + s.concepts[ci].Name, Kind: "主讲", Source: "概念"})
		}
		for _, ci := range e.mentioned {
			edges = append(edges, relEdge{From: e.id, To: "concept:" + s.concepts[ci].Name, Kind: "提及", Source: "概念"})
		}
	}
	for _, c := range s.concepts {
		nodes = append(nodes, relNode{ID: "concept:" + c.Name, Kind: "概念", Label: c.Name, URL: s.url("c", c.Name)})
	}
	for _, t := range s.topicTree() {
		nodes = append(nodes, relNode{ID: "topic:" + t.Path, Kind: "主题", Label: t.Path, URL: t.URL})
	}
	for _, ed := range s.edges {
		edges = append(edges, relEdge{
			From: s.entries[ed.from].id, To: s.entries[ed.to].id,
			Kind: ed.kind, Source: ed.source, Why: ed.why,
		})
	}
	return writeJSON(filepath.Join(out, "graph.json"), map[string]any{"nodes": nodes, "edges": edges})
}

// catalogItem is one note as an AI assistant should see it: enough to choose
// a note to link to, and the relations it already has.
type catalogItem struct {
	ID       string        `json:"id"`
	Title    string        `json:"title"`
	URL      string        `json:"url"`
	Type     string        `json:"type,omitempty"`
	Topic    string        `json:"topic,omitempty"`
	Tags     []string      `json:"tags,omitempty"`
	Concepts []string      `json:"concepts,omitempty"`
	Summary  string        `json:"summary,omitempty"`
	Date     string        `json:"date,omitempty"`
	Links    []catalogLink `json:"links,omitempty"`
}

type catalogLink struct {
	To   string `json:"to"`
	Kind string `json:"kind"`
	Why  string `json:"why,omitempty"`
}

func (s *site) writeCatalog(out string) error {
	items := []catalogItem{}
	for _, e := range s.entries {
		it := catalogItem{
			ID: e.id, Title: e.title, URL: e.url, Type: e.note.Type, Topic: e.note.Topic,
			Tags: e.note.Tags, Summary: e.note.Summary, Date: dateString(e),
		}
		for _, ci := range e.primary {
			it.Concepts = append(it.Concepts, s.concepts[ci].Name)
		}
		for _, ed := range s.out[e.idx] {
			it.Links = append(it.Links, catalogLink{To: s.entries[ed.to].id, Kind: ed.kind, Why: ed.why})
		}
		items = append(items, it)
	}
	return writeJSON(filepath.Join(out, "catalog.json"), items)
}

func (s *site) llmsText() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", s.cfg.Title)
	if s.cfg.Description != "" {
		fmt.Fprintf(&b, "> %s\n\n", s.cfg.Description)
	}
	b.WriteString("以下是全部笔记。catalog.json 包含每篇笔记的 id、概念、标签和关联关系，graph.json 是完整关系图。\n\n")
	b.WriteString("## 笔记\n\n")
	for _, e := range s.entries {
		fmt.Fprintf(&b, "- [%s](%s)", e.title, s.absURL(e.url))
		if e.note.Summary != "" {
			fmt.Fprintf(&b, "：%s", e.note.Summary)
		}
		b.WriteString("\n")
	}
	return b.String()
}

func (s *site) absURL(p string) string {
	return s.cfg.BaseURL + p
}

func (s *site) rssXML() string {
	type item struct {
		Title       string `xml:"title"`
		Link        string `xml:"link"`
		GUID        string `xml:"guid"`
		Description string `xml:"description"`
		PubDate     string `xml:"pubDate,omitempty"`
	}
	type channel struct {
		Title       string `xml:"title"`
		Link        string `xml:"link"`
		Description string `xml:"description"`
		Language    string `xml:"language"`
		Items       []item `xml:"item"`
	}
	ch := channel{
		Title:       s.cfg.Title,
		Link:        s.absURL(s.url()),
		Description: s.cfg.Description,
		Language:    s.cfg.Lang,
	}
	for i, e := range s.entries {
		if i >= 30 {
			break
		}
		it := item{Title: e.title, Link: s.absURL(e.url), GUID: s.absURL(e.url), Description: e.note.Summary}
		if !e.date.IsZero() {
			it.PubDate = e.date.UTC().Format(time.RFC1123Z)
		}
		ch.Items = append(ch.Items, it)
	}
	var buf bytes.Buffer
	buf.WriteString(xml.Header)
	buf.WriteString(`<rss version="2.0">`)
	enc := xml.NewEncoder(&buf)
	_ = enc.Encode(ch) // writes <channel>…</channel>
	buf.WriteString(`</rss>`)
	return buf.String()
}

func (s *site) sitemapXML() string {
	var b strings.Builder
	b.WriteString(xml.Header)
	b.WriteString(`<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` + "\n")
	add := func(p string) {
		fmt.Fprintf(&b, "  <url><loc>%s</loc></url>\n", xmlEscape(s.absURL(p)))
	}
	add(s.url())
	add(s.url("topics"))
	add(s.url("c"))
	add(s.url("tags"))
	add(s.url("archive"))
	for _, e := range s.entries {
		add(e.url)
	}
	b.WriteString("</urlset>\n")
	return b.String()
}

func xmlEscape(s string) string {
	var buf bytes.Buffer
	_ = xml.EscapeText(&buf, []byte(s))
	return buf.String()
}

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}
