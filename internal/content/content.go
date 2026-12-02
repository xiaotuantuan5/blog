// Package content loads the notes under content/. Each note is one .md or
// .html file that starts with a YAML front matter block. Vocabulary files
// live in content/_meta/.
package content

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// LinkTypes are the allowed values of Link.Type.
var LinkTypes = []string{"前置", "延伸", "对比", "示例", "工具", "替代"}

// Link is an explicit relation from the note that declares it to another note.
type Link struct {
	To   string `yaml:"to"`
	Type string `yaml:"type"`
	Why  string `yaml:"why,omitempty"`
}

// Meta is the YAML front matter of a note.
type Meta struct {
	ID       string    `yaml:"id"`
	Title    string    `yaml:"title"`
	Type     string    `yaml:"type"`
	Topic    string    `yaml:"topic"`
	Concepts []string  `yaml:"concepts"`
	Tags     []string  `yaml:"tags"`
	Aliases  []string  `yaml:"aliases"`
	Summary  string    `yaml:"summary"`
	Date     time.Time `yaml:"date"`
	Draft    bool      `yaml:"draft"`
	Links    []Link    `yaml:"links"`
}

// Note is one source file.
type Note struct {
	Meta
	File   string // path relative to the content directory, slash separated
	Format string // "md" or "html"
	Body   string // source after the front matter block
	// IDInferred is true when the front matter had no id and the id was
	// derived from the file path.
	IDInferred bool
}

// Concept is one entry of content/_meta/concepts.yaml.
type Concept struct {
	Name       string   `yaml:"name"`
	Aliases    []string `yaml:"aliases"`
	Definition string   `yaml:"definition"`
}

// Vocab is content/_meta/vocab.yaml. An empty list disables that check.
type Vocab struct {
	Types []string `yaml:"types"`
	Tags  []string `yaml:"tags"`
}

// Corpus is everything loaded from the content directory.
type Corpus struct {
	Notes    []*Note // sorted by File
	Concepts []Concept
	Vocab    Vocab
}

var (
	idRe      = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N}_-]*$`)
	badNameRe = regexp.MustCompile(`[/\\:*?"<>|\x00-\x1f]`)
	nonSlugRe = regexp.MustCompile(`[^\p{L}\p{N}]+`)
)

// Load reads every note and the _meta files under dir. Any malformed note
// fails the whole load, with the file name in the error.
func Load(dir string) (*Corpus, error) {
	c := &Corpus{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			// _meta holds vocabulary, assets/ holds images; neither is a note.
			if p != dir && (strings.HasPrefix(name, "_") || strings.HasPrefix(name, ".") || name == "assets") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(name, "_") || strings.HasPrefix(name, ".") {
			return nil
		}
		switch strings.ToLower(filepath.Ext(name)) {
		case ".md", ".html", ".htm":
		default:
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		n, err := loadNote(p, filepath.ToSlash(rel))
		if err != nil {
			return err
		}
		c.Notes = append(c.Notes, n)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(c.Notes, func(i, j int) bool { return c.Notes[i].File < c.Notes[j].File })

	if err := loadYAML(filepath.Join(dir, "_meta", "concepts.yaml"), &c.Concepts); err != nil {
		return nil, err
	}
	if err := loadYAML(filepath.Join(dir, "_meta", "vocab.yaml"), &c.Vocab); err != nil {
		return nil, err
	}
	return c, nil
}

func loadYAML(path string, out any) error {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(out); err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("%s：%w", path, err)
	}
	return nil
}

func loadNote(full, rel string) (*Note, error) {
	raw, err := os.ReadFile(full)
	if err != nil {
		return nil, err
	}
	src := strings.TrimPrefix(string(raw), "\ufeff")
	src = strings.ReplaceAll(src, "\r\n", "\n")

	fm, body, ok := splitFrontMatter(src)
	if !ok {
		return nil, fmt.Errorf("%s：文件开头缺少 YAML 头（以 --- 开始和结束的块）", rel)
	}
	var m Meta
	dec := yaml.NewDecoder(strings.NewReader(fm))
	dec.KnownFields(true) // catch misspelled keys instead of silently dropping them
	if err := dec.Decode(&m); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%s：YAML 头解析失败：%w", rel, err)
	}

	n := &Note{Meta: m, File: rel, Body: body, Format: "md"}
	if ext := strings.ToLower(filepath.Ext(rel)); ext == ".html" || ext == ".htm" {
		n.Format = "html"
	}
	if strings.TrimSpace(n.Title) == "" {
		return nil, fmt.Errorf("%s：缺少 title", rel)
	}
	if n.ID == "" {
		n.ID = slugFromPath(rel)
		n.IDInferred = true
	}
	if !idRe.MatchString(n.ID) {
		return nil, fmt.Errorf("%s：id %q 只能包含字母、数字、_ 和 -", rel, n.ID)
	}
	if n.Topic != "" {
		for _, seg := range strings.Split(n.Topic, "/") {
			if !validName(seg) {
				return nil, fmt.Errorf("%s：topic %q 的层级名不合法", rel, n.Topic)
			}
		}
	}
	for _, name := range append(append([]string{}, n.Tags...), n.Concepts...) {
		if !validName(name) {
			return nil, fmt.Errorf("%s：标签或概念名 %q 不合法", rel, name)
		}
	}
	for _, l := range n.Links {
		if !validLinkType(l.Type) {
			return nil, fmt.Errorf("%s：links 中的类型 %q 不在允许列表 %v 中", rel, l.Type, LinkTypes)
		}
		if l.To == "" {
			return nil, fmt.Errorf("%s：links 中缺少 to", rel)
		}
	}
	return n, nil
}

// splitFrontMatter separates a leading "---" block from the body.
func splitFrontMatter(src string) (front, body string, ok bool) {
	if !strings.HasPrefix(src, "---\n") {
		return "", src, false
	}
	rest := src[4:]
	if strings.HasPrefix(rest, "---\n") {
		return "", rest[4:], true
	}
	if i := strings.Index(rest, "\n---\n"); i >= 0 {
		return rest[:i+1], rest[i+5:], true
	}
	if strings.HasSuffix(rest, "\n---") {
		return rest[:len(rest)-4], "", true
	}
	return "", src, false
}

// slugFromPath turns "Go/goroutine-leak.md" into "go-goroutine-leak".
func slugFromPath(rel string) string {
	base := strings.TrimSuffix(rel, filepath.Ext(rel))
	s := strings.ToLower(base)
	s = nonSlugRe.ReplaceAllString(s, "-")
	return strings.Trim(s, "-")
}

func validName(s string) bool {
	s = strings.TrimSpace(s)
	return s != "" && !strings.HasPrefix(s, ".") && !badNameRe.MatchString(s)
}

func validLinkType(t string) bool {
	for _, lt := range LinkTypes {
		if t == lt {
			return true
		}
	}
	return false
}
