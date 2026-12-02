package site

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// problemOrder is the order kinds appear in report.md, most actionable first.
var problemOrder = []string{"断链", "成环", "缺字段", "词表外", "草稿引用", "孤岛", "建议补链", "疑似重复", "其他"}

// writeReport writes the problem report to ReportPath. The report stays out
// of the published output.
func (s *site) writeReport() error {
	var b strings.Builder
	fmt.Fprintf(&b, "# 内容体检报告\n\n")
	fmt.Fprintf(&b, "生成时间：%s\n\n", time.Now().Format("2006-01-02 15:04"))
	fmt.Fprintf(&b, "- 已发布笔记：%d 篇（草稿 %d 篇未计入）\n", len(s.entries), len(s.drafts))
	fmt.Fprintf(&b, "- 概念：%d 个\n", len(s.concepts))
	fmt.Fprintf(&b, "- 关联：%d 条（显式 links 与正文引用）\n", len(s.edges))
	fmt.Fprintf(&b, "- 问题：%d 条\n\n", len(s.problems))
	fmt.Fprintf(&b, "问题只做提示，不影响构建。把本报告交给 AI 即可按提示修改笔记的元数据。\n\n")

	byKind := map[string][]Problem{}
	for _, p := range s.problems {
		byKind[p.Kind] = append(byKind[p.Kind], p)
	}
	if len(s.problems) == 0 {
		b.WriteString("没有发现问题。\n")
	}
	for _, kind := range problemOrder {
		list := byKind[kind]
		if len(list) == 0 {
			continue
		}
		fmt.Fprintf(&b, "## %s（%d）\n\n", kind, len(list))
		for _, p := range list {
			fmt.Fprintf(&b, "- `%s`：%s\n", p.Where, p.Msg)
		}
		b.WriteString("\n")
	}

	if err := os.MkdirAll(filepath.Dir(s.opt.ReportPath), 0o755); err != nil {
		return err
	}
	return os.WriteFile(s.opt.ReportPath, []byte(b.String()), 0o644)
}
