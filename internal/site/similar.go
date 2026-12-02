package site

import (
	"math"
	"sort"
	"strings"
)

// Thresholds for TF-IDF cosine similarity between notes.
const (
	similarMin = 0.15 // shown as "可能相关"
	suggestMin = 0.30 // reported as a suggested link when the notes are not linked
	dupMin     = 0.60 // reported as possible duplicates
	similarTop = 5
)

type posting struct {
	idx int
	w   float64
}

// computeSimilar fills each entry's similar list with the closest notes that
// are not already linked, and reports strongly similar pairs that are not
// linked as suggestions or possible duplicates.
func (s *site) computeSimilar() {
	n := len(s.entries)
	counts := make([]map[string]float64, n)
	df := map[string]int{}
	for i, e := range s.entries {
		c := tokenize(e.text)
		// Title, tags and concept names carry more weight than body text.
		for t, v := range tokenize(e.title) {
			c[t] += 3 * v
		}
		for _, tag := range e.note.Tags {
			c[strings.ToLower(strings.TrimSpace(tag))] += 3
		}
		for _, ci := range e.primary {
			for _, k := range s.conceptKeys[ci] {
				c[k] += 3
			}
		}
		counts[i] = c
		for t := range c {
			df[t]++
		}
	}

	post := map[string][]posting{}
	for i, c := range counts {
		var sumSq float64
		vec := make(map[string]float64, len(c))
		for t, tf := range c {
			idf := math.Log(float64(n+1)/float64(df[t]+1)) + 1
			w := (1 + math.Log(tf)) * idf
			vec[t] = w
			sumSq += w * w
		}
		s.entries[i].vec = vec
		s.entries[i].norm = math.Sqrt(sumSq)
		for t, w := range vec {
			post[t] = append(post[t], posting{idx: i, w: w})
		}
	}

	type pair struct {
		a, b int
		sim  float64
	}
	var pairs []pair
	for i, e := range s.entries {
		if e.norm == 0 {
			continue
		}
		acc := map[int]float64{}
		for t, w := range e.vec {
			for _, p := range post[t] {
				if p.idx > i {
					acc[p.idx] += w * p.w
				}
			}
		}
		for j, dot := range acc {
			other := s.entries[j]
			if other.norm == 0 {
				continue
			}
			sim := dot / (e.norm * other.norm)
			if sim >= similarMin {
				pairs = append(pairs, pair{a: i, b: j, sim: sim})
			}
		}
	}

	for _, p := range pairs {
		if s.linked[[2]int{p.a, p.b}] {
			continue
		}
		s.entries[p.a].similar = append(s.entries[p.a].similar, scored{idx: p.b, sim: p.sim})
		s.entries[p.b].similar = append(s.entries[p.b].similar, scored{idx: p.a, sim: p.sim})
	}
	for _, e := range s.entries {
		sort.SliceStable(e.similar, func(i, j int) bool { return e.similar[i].sim > e.similar[j].sim })
		if len(e.similar) > similarTop {
			e.similar = e.similar[:similarTop]
		}
	}

	sort.Slice(pairs, func(i, j int) bool { return pairs[i].sim > pairs[j].sim })
	for _, p := range pairs {
		if s.linked[[2]int{p.a, p.b}] {
			continue
		}
		a, b := s.entries[p.a], s.entries[p.b]
		switch {
		case p.sim >= dupMin:
			s.warn("疑似重复", a.note.File, "与 %s（%s）内容相似度 %.2f，且没有任何链接。若是重复生成的新旧版本，建议用「替代」关系标明", b.id, b.note.File, p.sim)
		case p.sim >= suggestMin:
			s.warn("建议补链", a.note.File, "与 %s（%s）相似度 %.2f，且没有任何链接，建议补充 links", b.id, b.note.File, p.sim)
		}
	}
}

// tokenize counts terms: runs of ASCII letters/digits as words (two or more
// characters), and overlapping character pairs for Han text.
func tokenize(text string) map[string]float64 {
	counts := map[string]float64{}
	runes := []rune(strings.ToLower(text))
	for i := 0; i < len(runes); {
		r := runes[i]
		switch {
		case isHan(r):
			if i+1 < len(runes) && isHan(runes[i+1]) {
				counts[string(runes[i:i+2])]++
			}
			i++
		case isWordRune(r):
			j := i
			for j < len(runes) && isWordRune(runes[j]) {
				j++
			}
			if j-i >= 2 {
				counts[string(runes[i:j])]++
			}
			i = j
		default:
			i++
		}
	}
	return counts
}

func isWordRune(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
}
