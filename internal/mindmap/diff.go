package mindmap

import (
	"fmt"
	"strings"
	"time"
)

// Change kinds.
const (
	KindNodeAdded      = "node_added"
	KindNodeRemoved    = "node_removed"
	KindNodeMoved      = "node_moved"
	KindTextChanged    = "text_changed"
	KindTypeChanged    = "type_changed"
	KindNoteChanged    = "note_changed"
	KindOptionsChanged = "options_changed"
	KindAnswerSet      = "answer_set"
	KindAnswerChanged  = "answer_changed"
)

// Change is one difference between two snapshots.
type Change struct {
	Kind     string   `json:"kind"`
	NodeID   string   `json:"node_id"`
	NodeType NodeType `json:"node_type"`
	Text     string   `json:"text"`
	Path     []string `json:"path"`
	OldPath  []string `json:"old_path,omitempty"`
	NewPath  []string `json:"new_path,omitempty"`
	Old      any      `json:"old"`
	New      any      `json:"new"`
}

// Summary counts the changes of a diff.
type Summary struct {
	Added         int `json:"added"`
	Removed       int `json:"removed"`
	Moved         int `json:"moved"`
	TextChanged   int `json:"text_changed"`
	OtherChanged  int `json:"other_changed"`
	Answered      int `json:"answered"`
	NewQuestions  int `json:"new_questions"`
	OpenQuestions int `json:"open_questions"`
}

// Diff is the result of comparing two snapshots.
type Diff struct {
	Changes       []Change   `json:"changes"`
	Summary       Summary    `json:"summary"`
	OpenQuestions []Question `json:"open_questions"`
	Initial       bool       `json:"initial"`
}

type entry struct {
	node     *Node
	parentID string
	path     []string
}

func indexTree(t *Tree) (map[string]*entry, []string) {
	idx := map[string]*entry{}
	var order []string
	t.Walk(func(n *Node, parent *Node, path []string) {
		parentID := ""
		if parent != nil {
			parentID = parent.ID
		}
		idx[n.ID] = &entry{node: n, parentID: parentID, path: append([]string{}, path...)}
		order = append(order, n.ID)
	})
	return idx, order
}

func optionsEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// rankChanged reports whether the node's relative order among the siblings it
// shares with the old snapshot changed. Siblings that were added or removed do
// not count as a move.
func rankChanged(oldIdx, newIdx map[string]*entry, id string) bool {
	ne := newIdx[id]
	oldParent := oldIdx[ne.parentID]
	newParent := newIdx[ne.parentID]
	if oldParent == nil || newParent == nil {
		return false
	}
	oldRank, newRank := -1, -1
	oc, nc := 0, 0
	for _, c := range oldParent.node.Children {
		if e, ok := newIdx[c.ID]; ok && e.parentID == ne.parentID {
			if c.ID == id {
				oldRank = oc
			}
			oc++
		}
	}
	for _, c := range newParent.node.Children {
		if e, ok := oldIdx[c.ID]; ok && e.parentID == ne.parentID {
			if c.ID == id {
				newRank = nc
			}
			nc++
		}
	}
	return oldRank != newRank
}

// DiffTrees compares two snapshots by node ID. A nil or empty old tree marks
// the diff as the initial version of a map.
func DiffTrees(old, next *Tree) Diff {
	d := Diff{Changes: []Change{}, OpenQuestions: []Question{}}
	if next == nil || next.Root == nil {
		return d
	}
	d.OpenQuestions = next.OpenQuestions()
	d.Summary.OpenQuestions = len(d.OpenQuestions)
	if old == nil || old.Root == nil {
		d.Initial = true
		if n := next.CountNodes() - 1; n > 0 {
			d.Summary.Added = n
		}
		return d
	}
	oldIdx, oldOrder := indexTree(old)
	newIdx, newOrder := indexTree(next)

	for _, id := range newOrder {
		ne := newIdx[id]
		oe, ok := oldIdx[id]
		if !ok {
			d.Changes = append(d.Changes, Change{
				Kind: KindNodeAdded, NodeID: id, NodeType: ne.node.Type, Text: ne.node.Text,
				Path: ne.path, New: ne.node.Text,
			})
			d.Summary.Added++
			if ne.node.Type == TypeQuestion {
				d.Summary.NewQuestions++
			}
			continue
		}
		if oe.parentID != ne.parentID || rankChanged(oldIdx, newIdx, id) {
			d.Changes = append(d.Changes, Change{
				Kind: KindNodeMoved, NodeID: id, NodeType: ne.node.Type, Text: ne.node.Text,
				Path: ne.path, OldPath: oe.path, NewPath: ne.path,
			})
			d.Summary.Moved++
		}
		if oe.node.Text != ne.node.Text {
			d.Changes = append(d.Changes, Change{
				Kind: KindTextChanged, NodeID: id, NodeType: ne.node.Type, Text: ne.node.Text,
				Path: ne.path, Old: oe.node.Text, New: ne.node.Text,
			})
			d.Summary.TextChanged++
		}
		if oe.node.Type != ne.node.Type {
			d.Changes = append(d.Changes, Change{
				Kind: KindTypeChanged, NodeID: id, NodeType: ne.node.Type, Text: ne.node.Text,
				Path: ne.path, Old: string(oe.node.Type), New: string(ne.node.Type),
			})
			d.Summary.OtherChanged++
		}
		if oe.node.Note != ne.node.Note {
			d.Changes = append(d.Changes, Change{
				Kind: KindNoteChanged, NodeID: id, NodeType: ne.node.Type, Text: ne.node.Text,
				Path: ne.path, Old: oe.node.Note, New: ne.node.Note,
			})
			d.Summary.OtherChanged++
		}
		if ne.node.Type == TypeQuestion {
			if !optionsEqual(oe.node.Options, ne.node.Options) {
				d.Changes = append(d.Changes, Change{
					Kind: KindOptionsChanged, NodeID: id, NodeType: ne.node.Type, Text: ne.node.Text,
					Path: ne.path, Old: stringSlice(oe.node.Options), New: stringSlice(ne.node.Options),
				})
				d.Summary.OtherChanged++
			}
			if oe.node.Answer != ne.node.Answer {
				kind := KindAnswerChanged
				if oe.node.Answer == "" {
					kind = KindAnswerSet
				}
				d.Changes = append(d.Changes, Change{
					Kind: kind, NodeID: id, NodeType: ne.node.Type, Text: ne.node.Text,
					Path: ne.path, Old: oe.node.Answer, New: ne.node.Answer,
				})
				if ne.node.Answer == "" {
					// Clearing an answer reopens the question; it is not a new answer.
					d.Summary.OtherChanged++
				} else {
					d.Summary.Answered++
				}
			}
		}
	}
	for _, id := range oldOrder {
		if _, ok := newIdx[id]; ok {
			continue
		}
		oe := oldIdx[id]
		d.Changes = append(d.Changes, Change{
			Kind: KindNodeRemoved, NodeID: id, NodeType: oe.node.Type, Text: oe.node.Text,
			Path: oe.path, Old: oe.node.Text,
		})
		d.Summary.Removed++
	}
	return d
}

func stringSlice(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// ChangelogMeta describes the release a changelog belongs to.
type ChangelogMeta struct {
	Title       string
	FromVersion string
	ToVersion   string
	PublishedBy string
	PublishedAt time.Time
	Note        string
}

func inline(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	return truncate(s, max)
}

func label(path []string, text string) string {
	t := inline(text, 200)
	if len(path) == 0 {
		return t
	}
	parts := make([]string, len(path))
	for i, p := range path {
		parts[i] = "「" + inline(p, 60) + "」"
	}
	return strings.Join(parts, "›") + " " + t
}

func pathOnly(path []string) string {
	if len(path) == 0 {
		return "根节点"
	}
	parts := make([]string, len(path))
	for i, p := range path {
		parts[i] = "「" + inline(p, 60) + "」"
	}
	return strings.Join(parts, "›")
}

func publisherLabel(by string) string {
	switch by {
	case "agent":
		return "Agent"
	case "user":
		return "用户"
	}
	return by
}

func typeLabel(t NodeType) string {
	switch t {
	case TypeQuestion:
		return "问题"
	case TypeDecision:
		return "决策"
	case TypeNote:
		return "备注"
	}
	return "主题"
}

func stringOf(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprint(v)
}

// RenderChangelog produces the Markdown change record for a release.
func RenderChangelog(meta ChangelogMeta, d Diff, next *Tree) string {
	var b strings.Builder
	if d.Initial {
		fmt.Fprintf(&b, "# %s %s 初始版本\n\n", meta.Title, meta.ToVersion)
	} else {
		fmt.Fprintf(&b, "# %s %s → %s 变更记录\n\n", meta.Title, meta.FromVersion, meta.ToVersion)
	}
	fmt.Fprintf(&b, "- 发布者：%s · 时间：%s\n", publisherLabel(meta.PublishedBy), meta.PublishedAt.Format("2006-01-02 15:04"))
	if strings.TrimSpace(meta.Note) != "" {
		fmt.Fprintf(&b, "- 备注：%s\n", inline(meta.Note, 500))
	}
	b.WriteString("\n## 概览\n\n")

	if d.Initial {
		fmt.Fprintf(&b, "共 %d 个节点 · 待澄清 %d 个问题\n", d.Summary.Added, d.Summary.OpenQuestions)
		if next != nil {
			b.WriteString("\n## 导图结构\n\n")
			b.WriteString(Outline(next))
		}
		if len(d.OpenQuestions) > 0 {
			b.WriteString("\n## 待澄清问题\n\n")
			writeQuestions(&b, d.OpenQuestions)
		}
		return b.String()
	}

	var parts []string
	add := func(n int, name string) {
		if n > 0 {
			parts = append(parts, fmt.Sprintf("%s %d", name, n))
		}
	}
	add(d.Summary.Added, "新增节点")
	add(d.Summary.Removed, "删除")
	add(d.Summary.Moved, "移动")
	add(d.Summary.TextChanged, "文本修改")
	add(d.Summary.OtherChanged, "其他修改")
	add(d.Summary.Answered, "新回答")
	add(d.Summary.NewQuestions, "新增待澄清")
	add(d.Summary.OpenQuestions, "仍待澄清")
	if len(parts) == 0 {
		b.WriteString("无变更\n")
	} else {
		b.WriteString(strings.Join(parts, " · ") + "\n")
	}

	var answered, cleared, addedQuestions, others []Change
	newQuestionIDs := map[string]bool{}
	for _, c := range d.Changes {
		switch {
		case c.Kind == KindAnswerSet || c.Kind == KindAnswerChanged:
			if stringOf(c.New) == "" {
				cleared = append(cleared, c)
			} else {
				answered = append(answered, c)
			}
		case c.Kind == KindNodeAdded && c.NodeType == TypeQuestion:
			addedQuestions = append(addedQuestions, c)
			newQuestionIDs[c.NodeID] = true
		default:
			others = append(others, c)
		}
	}

	if len(answered) > 0 {
		b.WriteString("\n## 已回答的问题\n\n")
		for i, c := range answered {
			fmt.Fprintf(&b, "%d. %s\n", i+1, label(c.Path, c.Text))
			fmt.Fprintf(&b, "   - 回答：%s\n", inline(stringOf(c.New), 1000))
			if c.Kind == KindAnswerChanged {
				fmt.Fprintf(&b, "   - 原回答：%s\n", inline(stringOf(c.Old), 1000))
			}
		}
	}
	if len(cleared) > 0 {
		b.WriteString("\n## 回答已清除的问题\n\n")
		for i, c := range cleared {
			fmt.Fprintf(&b, "%d. %s\n", i+1, label(c.Path, c.Text))
			fmt.Fprintf(&b, "   - 原回答：%s\n", inline(stringOf(c.Old), 1000))
		}
	}
	if len(addedQuestions) > 0 {
		b.WriteString("\n## 新增待澄清问题\n\n")
		for i, c := range addedQuestions {
			fmt.Fprintf(&b, "%d. %s\n", i+1, label(c.Path, c.Text))
		}
	}
	var remaining []Question
	for _, q := range d.OpenQuestions {
		if !newQuestionIDs[q.NodeID] {
			remaining = append(remaining, q)
		}
	}
	if len(remaining) > 0 {
		b.WriteString("\n## 仍待澄清\n\n")
		writeQuestions(&b, remaining)
	}
	if len(others) > 0 {
		b.WriteString("\n## 其他节点变更\n\n")
		for _, c := range others {
			switch c.Kind {
			case KindNodeAdded:
				fmt.Fprintf(&b, "- 新增：%s\n", label(c.Path, c.Text))
			case KindNodeRemoved:
				fmt.Fprintf(&b, "- 删除：%s\n", label(c.Path, c.Text))
			case KindNodeMoved:
				fmt.Fprintf(&b, "- 移动：%s：%s → %s\n", inline(c.Text, 100), pathOnly(c.OldPath), pathOnly(c.NewPath))
			case KindTextChanged:
				fmt.Fprintf(&b, "- 文本：%s：%q → %q\n", label(c.Path, c.Text), inline(stringOf(c.Old), 200), inline(stringOf(c.New), 200))
			case KindTypeChanged:
				fmt.Fprintf(&b, "- 类型：%s：%s → %s\n", label(c.Path, c.Text), typeLabel(NodeType(stringOf(c.Old))), typeLabel(NodeType(stringOf(c.New))))
			case KindNoteChanged:
				fmt.Fprintf(&b, "- 备注：%s：%q → %q\n", label(c.Path, c.Text), inline(stringOf(c.Old), 200), inline(stringOf(c.New), 200))
			case KindOptionsChanged:
				fmt.Fprintf(&b, "- 建议答案：%s：%s → %s\n", label(c.Path, c.Text), inline(joinAny(c.Old), 200), inline(joinAny(c.New), 200))
			}
		}
	}
	return b.String()
}

func joinAny(v any) string {
	switch s := v.(type) {
	case []string:
		return strings.Join(s, " / ")
	case string:
		return s
	}
	return fmt.Sprint(v)
}

func writeQuestions(b *strings.Builder, qs []Question) {
	for i, q := range qs {
		fmt.Fprintf(b, "%d. %s\n", i+1, label(q.Path, q.Text))
		if len(q.Options) > 0 {
			opts := make([]string, len(q.Options))
			for j, o := range q.Options {
				opts[j] = inline(o, 80)
			}
			fmt.Fprintf(b, "   - 建议：%s\n", strings.Join(opts, " / "))
		}
	}
}

// Outline renders the tree as a nested Markdown list.
func Outline(t *Tree) string {
	var b strings.Builder
	var walk func(n *Node, depth int)
	walk = func(n *Node, depth int) {
		indent := strings.Repeat("  ", depth)
		switch n.Type {
		case TypeQuestion:
			suffix := "待澄清"
			if n.Answer != "" {
				suffix = "已回答：" + inline(n.Answer, 120)
			}
			fmt.Fprintf(&b, "%s- [问题] %s — %s\n", indent, inline(n.Text, 200), suffix)
		case TypeDecision:
			fmt.Fprintf(&b, "%s- [决策] %s\n", indent, inline(n.Text, 200))
		case TypeNote:
			fmt.Fprintf(&b, "%s- [备注] %s\n", indent, inline(n.Text, 200))
		default:
			fmt.Fprintf(&b, "%s- %s\n", indent, inline(n.Text, 200))
		}
		for _, c := range n.Children {
			walk(c, depth+1)
		}
	}
	if t != nil && t.Root != nil {
		walk(t.Root, 0)
	}
	return b.String()
}
