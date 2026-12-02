package site

import (
	"fmt"
	"html/template"
	"math"
	"sort"
	"strings"
	"unicode/utf8"
)

// Labels for each relation, seen from the note that declares it (out) and
// from the note it points at (in).
var outLabel = map[string]string{
	"前置": "建议先读",
	"延伸": "基础阅读",
	"对比": "对比阅读",
	"示例": "对应理论",
	"工具": "用到的工具",
	"替代": "替代了",
	"引用": "正文引用",
}

var inLabel = map[string]string{
	"前置": "后续阅读",
	"延伸": "深入阅读",
	"对比": "对比阅读",
	"示例": "示例",
	"工具": "被这些笔记用到",
	"替代": "已被替代",
	"引用": "被引用",
}

// relationOrder is the order groups appear in on a note page.
var relationOrder = []string{"前置", "延伸", "对比", "示例", "工具", "替代", "引用"}

var graphClass = map[string]string{
	"前置": "k-prereq",
	"延伸": "k-extend",
	"对比": "k-contrast",
	"示例": "k-example",
	"工具": "k-tool",
	"替代": "k-replace",
	"引用": "k-ref",
}

type siteView struct {
	Title       string
	Description string
	Lang        string
	Base        string
}

type link struct {
	Name  string
	URL   string
	Count int
}

type ref struct {
	Title   string
	URL     string
	Summary string
	Why     string
	Date    string
	Type    string
	Topic   string
}

type group struct {
	Label string
	Refs  []ref
}

type tocItem struct {
	Level int
	ID    string
	Text  string
}

type crumb struct {
	Name string
	URL  string
}

type graphNode struct {
	X, Y   float64
	LabelX float64
	LabelY float64
	Label  string
	URL    string
	Center bool
}

type graphEdge struct {
	X1, Y1, X2, Y2 float64
	Class          string
}

type localGraph struct {
	Width, Height float64
	Nodes         []graphNode
	Edges         []graphEdge
}

type noteView struct {
	Title       string
	URL         string
	Summary     string
	Type        string
	Topic       string
	TopicURL    string
	Date        string
	Format      string
	Body        template.HTML
	TOC         []tocItem
	Tags        []link
	Concepts    []link
	Mentioned   []link
	Replacement *ref
	Outgoing    []group
	Incoming    []group
	Similar     []ref
	Prev        *ref
	Next        *ref
	Graph       *localGraph
	Crumbs      []crumb
	Source      string
}

type topicNode struct {
	Name  string
	Path  string
	URL   string
	Count int
	Depth int
}

type conceptView struct {
	Name       string
	Aliases    string
	Definition string
	Primary    []ref
	Mentioned  []ref
	Related    []link
	Crumbs     []crumb
}

type yearGroup struct {
	Year string
	Refs []ref
}

// page is the data passed to every template. Only the fields a template
// needs are set.
type page struct {
	Site       siteView
	Title      string
	Desc       string
	HasMath    bool
	HasMermaid bool
	HasAbout   bool
	Note       *noteView
	Concept    *conceptView
	Topic      *topicNode
	Crumbs     []crumb
	Refs       []ref
	Recent     []ref
	Links      []link
	Topics     []topicNode
	Years      []yearGroup
	Body       template.HTML
	NoteCount  int
	Lead       string
}

func (s *site) siteView() siteView {
	return siteView{
		Title:       s.cfg.Title,
		Description: s.cfg.Description,
		Lang:        s.cfg.Lang,
		Base:        s.cfg.BasePath,
	}
}

func (s *site) refOf(e *entry) ref {
	return ref{
		Title:   e.title,
		URL:     e.url,
		Summary: e.note.Summary,
		Date:    dateString(e),
		Type:    e.note.Type,
		Topic:   e.note.Topic,
	}
}

func dateString(e *entry) string {
	if e.date.IsZero() {
		return ""
	}
	return e.date.Format("2006-01-02")
}

// noteView builds the note page model.
func (s *site) noteView(e *entry) *noteView {
	v := &noteView{
		Title:   e.title,
		URL:     e.url,
		Summary: e.note.Summary,
		Type:    e.note.Type,
		Topic:   e.note.Topic,
		Date:    dateString(e),
		Format:  e.note.Format,
		Body:    e.html,
		TOC:     tocItems(e),
		Source:  e.note.File,
	}
	if e.note.Topic != "" {
		v.TopicURL = s.url(append([]string{"topics"}, strings.Split(e.note.Topic, "/")...)...)
	}
	v.Crumbs = []crumb{{Name: "首页", URL: s.url()}}
	if e.note.Topic != "" {
		v.Crumbs = append(v.Crumbs, crumb{Name: e.note.Topic, URL: v.TopicURL})
	}
	for _, t := range e.note.Tags {
		v.Tags = append(v.Tags, link{Name: t, URL: s.url("tags", t)})
	}
	for _, ci := range e.primary {
		v.Concepts = append(v.Concepts, s.conceptLink(ci))
	}
	for _, ci := range e.mentioned {
		v.Mentioned = append(v.Mentioned, s.conceptLink(ci))
	}

	// Outgoing groups: what this note points at.
	// Incoming groups: what points at this note. 替代 incoming becomes the banner.
	for _, kind := range relationOrder {
		var refs []ref
		for _, ed := range s.out[e.idx] {
			if ed.kind == kind {
				r := s.refOf(s.entries[ed.to])
				r.Why = ed.why
				refs = append(refs, r)
			}
		}
		if len(refs) > 0 {
			v.Outgoing = append(v.Outgoing, group{Label: outLabel[kind], Refs: refs})
		}
	}
	for _, kind := range relationOrder {
		var refs []ref
		for _, ed := range s.in[e.idx] {
			if ed.kind != kind {
				continue
			}
			src := s.entries[ed.from]
			if kind == "替代" {
				if v.Replacement == nil {
					r := s.refOf(src)
					v.Replacement = &r
				}
				continue
			}
			r := s.refOf(src)
			r.Why = ed.why
			refs = append(refs, r)
		}
		if len(refs) > 0 {
			v.Incoming = append(v.Incoming, group{Label: inLabel[kind], Refs: refs})
		}
	}

	for _, sc := range e.similar {
		v.Similar = append(v.Similar, s.refOf(s.entries[sc.idx]))
	}
	if e.idx > 0 {
		r := s.refOf(s.entries[e.idx-1])
		v.Next = &r
	}
	if e.idx+1 < len(s.entries) {
		r := s.refOf(s.entries[e.idx+1])
		v.Prev = &r
	}
	v.Graph = s.localGraph(e)
	return v
}

func tocItems(e *entry) []tocItem {
	var out []tocItem
	for _, h := range e.toc {
		out = append(out, tocItem{Level: h.Level, ID: h.ID, Text: h.Text})
	}
	return out
}

// localGraph lays out the notes directly linked to e on a ring around it.
func (s *site) localGraph(e *entry) *localGraph {
	const maxNodes = 12
	var nbrs []int
	edgeKind := map[int]string{}
	add := func(idx int, kind string) {
		if idx == e.idx || len(nbrs) >= maxNodes {
			return
		}
		if _, ok := edgeKind[idx]; ok {
			return
		}
		edgeKind[idx] = kind
		nbrs = append(nbrs, idx)
	}
	for _, ed := range s.out[e.idx] {
		add(ed.to, ed.kind)
	}
	for _, ed := range s.in[e.idx] {
		add(ed.from, ed.kind)
	}
	if len(nbrs) == 0 {
		return nil
	}
	const w, h, r = 340.0, 340.0, 125.0
	cx, cy := w/2, h/2
	g := &localGraph{Width: w, Height: h}
	g.Nodes = append(g.Nodes, graphNode{
		X: cx, Y: cy,
		LabelX: cx, LabelY: cy + 24,
		Label: clip(e.title, 9), URL: e.url, Center: true,
	})
	for i, idx := range nbrs {
		theta := -math.Pi/2 + 2*math.Pi*float64(i)/float64(len(nbrs))
		x := cx + r*math.Cos(theta)
		y := cy + r*math.Sin(theta)
		// Labels sit just outside the ring, on the same radial line.
		lx := cx + (r+22)*math.Cos(theta)
		ly := cy + (r+22)*math.Sin(theta) + 4
		nb := s.entries[idx]
		g.Nodes = append(g.Nodes, graphNode{
			X: x, Y: y,
			LabelX: lx, LabelY: ly,
			Label: clip(nb.title, 9),
			URL:   nb.url,
		})
		g.Edges = append(g.Edges, graphEdge{
			X1: cx, Y1: cy, X2: x, Y2: y,
			Class: graphClass[edgeKind[idx]],
		})
	}
	return g
}

// clip shortens a label to n runes.
func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}

func (s *site) conceptLink(ci int) link {
	c := s.concepts[ci]
	return link{Name: c.Name, URL: s.url("c", c.Name)}
}

// topicEntries returns the notes under topic path (including subtopics),
// in reading order: oldest first, with 前置 relations respected.
func (s *site) topicEntries(path string) []*entry {
	var idxs []int
	for _, e := range s.entries {
		if e.note.Topic == path || strings.HasPrefix(e.note.Topic, path+"/") {
			idxs = append(idxs, e.idx)
		}
	}
	// s.entries is newest first, so reverse for oldest first.
	for i, j := 0, len(idxs)-1; i < j; i, j = i+1, j-1 {
		idxs[i], idxs[j] = idxs[j], idxs[i]
	}
	in := map[int]bool{}
	for _, i := range idxs {
		in[i] = true
	}
	// needs[a] lists notes that must be read before a.
	needs := map[int][]int{}
	for _, ed := range s.edges {
		if ed.kind == "前置" && in[ed.from] && in[ed.to] {
			needs[ed.from] = append(needs[ed.from], ed.to)
		}
	}
	done := map[int]bool{}
	var order []int
	for len(order) < len(idxs) {
		progressed := false
		for _, i := range idxs {
			if done[i] {
				continue
			}
			ready := true
			for _, p := range needs[i] {
				if !done[p] {
					ready = false
					break
				}
			}
			if ready {
				done[i] = true
				order = append(order, i)
				progressed = true
				break
			}
		}
		if !progressed {
			// Only a prerequisite cycle is left; the report lists it. Append the rest in date order.
			for _, i := range idxs {
				if !done[i] {
					done[i] = true
					order = append(order, i)
				}
			}
		}
	}
	out := make([]*entry, len(order))
	for k, i := range order {
		out[k] = s.entries[i]
	}
	return out
}

// topicTree lists every topic path (and its parents) with the number of
// notes under it.
func (s *site) topicTree() []topicNode {
	set := map[string]bool{}
	for _, e := range s.entries {
		if e.note.Topic == "" {
			continue
		}
		parts := strings.Split(e.note.Topic, "/")
		for i := range parts {
			set[strings.Join(parts[:i+1], "/")] = true
		}
	}
	var paths []string
	for p := range set {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	var out []topicNode
	for _, p := range paths {
		count := 0
		for _, e := range s.entries {
			if e.note.Topic == p || strings.HasPrefix(e.note.Topic, p+"/") {
				count++
			}
		}
		parts := strings.Split(p, "/")
		out = append(out, topicNode{
			Name:  parts[len(parts)-1],
			Path:  p,
			URL:   s.url(append([]string{"topics"}, parts...)...),
			Count: count,
			Depth: len(parts) - 1,
		})
	}
	return out
}

func (s *site) topicPage(t topicNode) *page {
	parts := strings.Split(t.Path, "/")
	crumbs := []crumb{{Name: "首页", URL: s.url()}, {Name: "主题", URL: s.url("topics")}}
	for i, p := range parts {
		crumbs = append(crumbs, crumb{Name: p, URL: s.url(append([]string{"topics"}, parts[:i+1]...)...)})
	}
	var refs []ref
	for _, e := range s.topicEntries(t.Path) {
		refs = append(refs, s.refOf(e))
	}
	var subs []topicNode
	for _, sub := range s.topicTree() {
		if sub.Depth == t.Depth+1 && strings.HasPrefix(sub.Path, t.Path+"/") {
			subs = append(subs, sub)
		}
	}
	return &page{
		Title:  t.Path,
		Desc:   "主题：" + t.Path,
		Topic:  &t,
		Crumbs: crumbs,
		Refs:   refs,
		Topics: subs,
	}
}

func (s *site) conceptPage(ci int) *page {
	c := s.concepts[ci]
	cv := &conceptView{
		Name:       c.Name,
		Aliases:    strings.Join(c.Aliases, "、"),
		Definition: c.Definition,
		Crumbs:     []crumb{{Name: "首页", URL: s.url()}, {Name: "概念", URL: s.url("c")}},
	}
	related := map[int]int{}
	for _, e := range s.entries {
		has := contains2(e.primary, ci) || contains2(e.mentioned, ci)
		if contains2(e.primary, ci) {
			cv.Primary = append(cv.Primary, s.refOf(e))
		} else if contains2(e.mentioned, ci) {
			cv.Mentioned = append(cv.Mentioned, s.refOf(e))
		}
		if !has {
			continue
		}
		for _, o := range append(append([]int{}, e.primary...), e.mentioned...) {
			if o != ci {
				related[o]++
			}
		}
	}
	var order []int
	for o := range related {
		order = append(order, o)
	}
	sort.Slice(order, func(i, j int) bool {
		if related[order[i]] != related[order[j]] {
			return related[order[i]] > related[order[j]]
		}
		return order[i] < order[j]
	})
	for k, o := range order {
		if k >= 8 {
			break
		}
		l := s.conceptLink(o)
		l.Count = related[o]
		cv.Related = append(cv.Related, l)
	}
	return &page{Title: c.Name, Desc: c.Definition, Concept: cv, Crumbs: cv.Crumbs}
}

// tagCounts lists every tag with its number of notes.
func (s *site) tagCounts() []link {
	count := map[string]int{}
	for _, e := range s.entries {
		for _, t := range e.note.Tags {
			count[t]++
		}
	}
	var names []string
	for t := range count {
		names = append(names, t)
	}
	sort.Strings(names)
	var out []link
	for _, t := range names {
		out = append(out, link{Name: t, URL: s.url("tags", t), Count: count[t]})
	}
	return out
}

func (s *site) tagRefs(tag string) []ref {
	var refs []ref
	for _, e := range s.entries {
		for _, t := range e.note.Tags {
			if t == tag {
				refs = append(refs, s.refOf(e))
				break
			}
		}
	}
	return refs
}

// yearGroups groups notes by year, newest year first.
func (s *site) yearGroups() []yearGroup {
	var out []yearGroup
	idx := map[string]int{}
	for _, e := range s.entries {
		y := "未标日期"
		if !e.date.IsZero() {
			y = fmt.Sprintf("%d", e.date.Year())
		}
		k, ok := idx[y]
		if !ok {
			k = len(out)
			idx[y] = k
			out = append(out, yearGroup{Year: y})
		}
		out[k].Refs = append(out[k].Refs, s.refOf(e))
	}
	return out
}

func contains2(list []int, v int) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
