// Package mindmap implements the mind map tree model: node types, validation,
// tree operations, diffing between snapshots and changelog rendering.
package mindmap

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
)

// NodeType enumerates the supported node kinds.
type NodeType string

const (
	TypeTopic    NodeType = "topic"
	TypeQuestion NodeType = "question"
	TypeDecision NodeType = "decision"
	TypeNote     NodeType = "note"
)

// Limits applied to every tree.
const (
	MaxDepth     = 20
	MaxNodes     = 5000
	MaxTextLen   = 4000
	MaxNoteLen   = 4000
	MaxAnswerLen = 20000
	MaxOptions   = 20
	MaxOptionLen = 500
)

// Error is a user-facing validation or operation error.
type Error struct{ Msg string }

func (e *Error) Error() string { return e.Msg }

func errf(format string, args ...any) error {
	return &Error{Msg: fmt.Sprintf(format, args...)}
}

// Node is one mind map node. Answer and Options are only meaningful for
// question nodes and are omitted from JSON otherwise.
type Node struct {
	ID       string   `json:"id"`
	Type     NodeType `json:"type"`
	Text     string   `json:"text"`
	Note     string   `json:"note"`
	Answer   string   `json:"answer,omitempty"`
	Options  []string `json:"options,omitempty"`
	Children []*Node  `json:"children"`
}

// Tree is a whole mind map.
type Tree struct {
	Root *Node `json:"root"`
}

// NodeSpec describes a node to be added. IDs are assigned by the server.
type NodeSpec struct {
	Type     NodeType   `json:"type,omitempty"`
	Text     string     `json:"text"`
	Note     string     `json:"note,omitempty"`
	Answer   string     `json:"answer,omitempty"`
	Options  []string   `json:"options,omitempty"`
	Children []NodeSpec `json:"children,omitempty"`
}

// NodePatch carries a partial update. Nil fields are left untouched.
type NodePatch struct {
	Type    *NodeType
	Text    *string
	Note    *string
	Answer  *string
	Options *[]string
}

// NewID returns a fresh node ID.
func NewID() string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return "n_" + hex.EncodeToString(b[:])
}

// NewTree builds a tree with a single topic root.
func NewTree(rootText string) *Tree {
	t := &Tree{Root: &Node{ID: NewID(), Type: TypeTopic, Text: strings.TrimSpace(rootText), Children: []*Node{}}}
	if t.Root.Text == "" {
		t.Root.Text = "未命名导图"
	}
	return t
}

// ValidID reports whether id has an acceptable shape.
func ValidID(id string) bool {
	if id == "" || len(id) > 40 {
		return false
	}
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-':
		default:
			return false
		}
	}
	return true
}

func validType(t NodeType) bool {
	switch t {
	case TypeTopic, TypeQuestion, TypeDecision, TypeNote:
		return true
	}
	return false
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// Normalize trims text, fills defaults and strips fields that do not belong to
// the node type. The root is always a topic.
func Normalize(n *Node, isRoot bool) {
	n.Text = strings.TrimSpace(n.Text)
	n.Note = strings.TrimSpace(n.Note)
	if isRoot {
		n.Type = TypeTopic
	}
	if n.Type == "" {
		n.Type = TypeTopic
	}
	if n.Type != TypeQuestion {
		n.Answer = ""
		n.Options = nil
	} else {
		n.Answer = strings.TrimSpace(n.Answer)
		cleaned := make([]string, 0, len(n.Options))
		for _, o := range n.Options {
			o = strings.TrimSpace(o)
			if o != "" {
				cleaned = append(cleaned, o)
			}
		}
		if len(cleaned) == 0 {
			n.Options = nil
		} else {
			n.Options = cleaned
		}
	}
	if n.Children == nil {
		n.Children = []*Node{}
	}
	for _, c := range n.Children {
		Normalize(c, false)
	}
}

// Normalize normalizes the whole tree.
func (t *Tree) Normalize() {
	if t == nil || t.Root == nil {
		return
	}
	Normalize(t.Root, true)
}

// Validate checks structural and content constraints. It does not normalize.
func (t *Tree) Validate() error {
	if t == nil || t.Root == nil {
		return errf("导图内容为空")
	}
	seen := make(map[string]bool)
	count := 0
	var walk func(n *Node, isRoot bool, depth int) error
	walk = func(n *Node, isRoot bool, depth int) error {
		count++
		if count > MaxNodes {
			return errf("导图节点数超过上限 %d", MaxNodes)
		}
		if depth > MaxDepth {
			return errf("导图层级超过上限 %d", MaxDepth)
		}
		if !ValidID(n.ID) {
			return errf("节点 ID 不合法：%q", truncate(n.ID, 60))
		}
		if seen[n.ID] {
			return errf("节点 ID 重复：%s", n.ID)
		}
		seen[n.ID] = true
		if isRoot && n.Type != TypeTopic {
			return errf("根节点必须是 topic 类型")
		}
		if !validType(n.Type) {
			return errf("节点类型不合法：%q", truncate(string(n.Type), 40))
		}
		if n.Text == "" {
			return errf("节点文本不能为空（节点 %s）", n.ID)
		}
		if len([]rune(n.Text)) > MaxTextLen {
			return errf("节点文本超过 %d 字符（节点 %s）", MaxTextLen, n.ID)
		}
		if len([]rune(n.Note)) > MaxNoteLen {
			return errf("节点备注超过 %d 字符（节点 %s）", MaxNoteLen, n.ID)
		}
		if n.Type == TypeQuestion {
			if len([]rune(n.Answer)) > MaxAnswerLen {
				return errf("问题回答超过 %d 字符（节点 %s）", MaxAnswerLen, n.ID)
			}
			if len(n.Options) > MaxOptions {
				return errf("建议答案超过 %d 条（节点 %s）", MaxOptions, n.ID)
			}
			for _, o := range n.Options {
				if len([]rune(o)) > MaxOptionLen {
					return errf("建议答案超过 %d 字符（节点 %s）", MaxOptionLen, n.ID)
				}
			}
		} else if n.Answer != "" || len(n.Options) > 0 {
			return errf("只有问题节点才能有回答或建议答案（节点 %s）", n.ID)
		}
		for _, c := range n.Children {
			if c == nil {
				return errf("导图包含空子节点")
			}
			if err := walk(c, false, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	return walk(t.Root, true, 1)
}

type location struct {
	node   *Node
	parent *Node
	index  int
}

func (t *Tree) find(id string) *location {
	if t == nil || t.Root == nil {
		return nil
	}
	var found *location
	var walk func(n, parent *Node, index int)
	walk = func(n, parent *Node, index int) {
		if found != nil {
			return
		}
		if n.ID == id {
			found = &location{node: n, parent: parent, index: index}
			return
		}
		for i, c := range n.Children {
			walk(c, n, i)
		}
	}
	walk(t.Root, nil, 0)
	return found
}

// Find returns the node with the given ID, or nil.
func (t *Tree) Find(id string) *Node {
	if l := t.find(id); l != nil {
		return l.node
	}
	return nil
}

// Walk visits every node depth-first, parents before children. The path holds
// the texts of the node's ancestors, including the root, excluding the node.
func (t *Tree) Walk(fn func(n *Node, parent *Node, path []string)) {
	if t == nil || t.Root == nil {
		return
	}
	var walk func(n, parent *Node, path []string)
	walk = func(n, parent *Node, path []string) {
		fn(n, parent, path)
		childPath := append(append([]string{}, path...), n.Text)
		for _, c := range n.Children {
			walk(c, n, childPath)
		}
	}
	walk(t.Root, nil, nil)
}

// PathTexts returns the texts of the node's ancestors, including the root and
// excluding the node itself.
func (t *Tree) PathTexts(id string) []string {
	var out []string
	t.Walk(func(n *Node, parent *Node, path []string) {
		if n.ID == id {
			out = append([]string{}, path...)
		}
	})
	if out == nil {
		out = []string{}
	}
	return out
}

// IsDescendant reports whether id is a strict descendant of ancestorID.
func (t *Tree) IsDescendant(ancestorID, id string) bool {
	anc := t.find(ancestorID)
	if anc == nil {
		return false
	}
	var found bool
	var walk func(n *Node)
	walk = func(n *Node) {
		if found {
			return
		}
		for _, c := range n.Children {
			if c.ID == id {
				found = true
				return
			}
			walk(c)
		}
	}
	walk(anc.node)
	return found
}

// CountNodes returns the total number of nodes.
func (t *Tree) CountNodes() int {
	n := 0
	t.Walk(func(*Node, *Node, []string) { n++ })
	return n
}

func buildNode(spec NodeSpec) *Node {
	n := &Node{
		ID:       NewID(),
		Type:     spec.Type,
		Text:     spec.Text,
		Note:     spec.Note,
		Answer:   spec.Answer,
		Options:  append([]string(nil), spec.Options...),
		Children: []*Node{},
	}
	if n.Type == "" {
		n.Type = TypeTopic
	}
	for _, c := range spec.Children {
		n.Children = append(n.Children, buildNode(c))
	}
	return n
}

// Add appends the given specs as children of parentID and returns the IDs of
// all created nodes in creation order. The tree is left untouched when the
// result would be invalid.
func (t *Tree) Add(parentID string, specs []NodeSpec) ([]string, error) {
	if len(specs) == 0 {
		return nil, errf("没有要添加的节点")
	}
	work := t.Clone()
	loc := work.find(parentID)
	if loc == nil {
		return nil, errf("父节点不存在：%s", parentID)
	}
	var ids []string
	for _, s := range specs {
		n := buildNode(s)
		loc.node.Children = append(loc.node.Children, n)
		var collect func(x *Node)
		collect = func(x *Node) {
			ids = append(ids, x.ID)
			for _, c := range x.Children {
				collect(c)
			}
		}
		collect(n)
	}
	work.Normalize()
	if err := work.Validate(); err != nil {
		return nil, err
	}
	t.Root = work.Root
	return ids, nil
}

// Update applies a partial update to the node and returns the updated node.
// The tree is left untouched when the result would be invalid.
func (t *Tree) Update(id string, p NodePatch) (*Node, error) {
	work := t.Clone()
	loc := work.find(id)
	if loc == nil {
		return nil, errf("节点不存在：%s", id)
	}
	n := loc.node
	if p.Type != nil {
		n.Type = *p.Type
	}
	if p.Text != nil {
		n.Text = *p.Text
	}
	if p.Note != nil {
		n.Note = *p.Note
	}
	if p.Answer != nil {
		n.Answer = *p.Answer
	}
	if p.Options != nil {
		n.Options = append([]string(nil), (*p.Options)...)
	}
	work.Normalize()
	if err := work.Validate(); err != nil {
		return nil, err
	}
	t.Root = work.Root
	return t.Find(id), nil
}

// Move reparents a node under newParentID. When index is nil the node is
// appended as the last child. The tree is left untouched on error.
func (t *Tree) Move(id, newParentID string, index *int) error {
	work := t.Clone()
	if id == work.Root.ID {
		return errf("根节点不能移动")
	}
	loc := work.find(id)
	if loc == nil {
		return errf("节点不存在：%s", id)
	}
	if newParentID == id {
		return errf("节点不能移动到自身之下")
	}
	if work.IsDescendant(id, newParentID) {
		return errf("节点不能移动到自己的后代节点之下")
	}
	target := work.find(newParentID)
	if target == nil {
		return errf("目标父节点不存在：%s", newParentID)
	}
	// Remove from the old parent.
	loc.parent.Children = append(loc.parent.Children[:loc.index], loc.parent.Children[loc.index+1:]...)
	pos := len(target.node.Children)
	if index != nil && *index >= 0 && *index < pos {
		pos = *index
	}
	target.node.Children = append(target.node.Children, nil)
	copy(target.node.Children[pos+1:], target.node.Children[pos:])
	target.node.Children[pos] = loc.node
	work.Normalize()
	if err := work.Validate(); err != nil {
		return err
	}
	t.Root = work.Root
	return nil
}

// Remove deletes the node and its subtree. The root cannot be removed.
func (t *Tree) Remove(id string) error {
	if id == t.Root.ID {
		return errf("根节点不能删除")
	}
	loc := t.find(id)
	if loc == nil {
		return errf("节点不存在：%s", id)
	}
	loc.parent.Children = append(loc.parent.Children[:loc.index], loc.parent.Children[loc.index+1:]...)
	return nil
}

// Question is a question node with its location.
type Question struct {
	NodeID   string   `json:"node_id"`
	Path     []string `json:"path"`
	Text     string   `json:"text"`
	Note     string   `json:"note,omitempty"`
	Options  []string `json:"options"`
	Answer   string   `json:"answer,omitempty"`
	Answered bool     `json:"answered"`
}

// Questions returns every question node in document order.
func (t *Tree) Questions() []Question {
	out := []Question{}
	t.Walk(func(n *Node, parent *Node, path []string) {
		if n.Type != TypeQuestion {
			return
		}
		opts := n.Options
		if opts == nil {
			opts = []string{}
		}
		out = append(out, Question{
			NodeID:   n.ID,
			Path:     append([]string{}, path...),
			Text:     n.Text,
			Note:     n.Note,
			Options:  opts,
			Answer:   n.Answer,
			Answered: n.Answer != "",
		})
	})
	return out
}

// OpenQuestions returns the questions that still have no answer.
func (t *Tree) OpenQuestions() []Question {
	all := t.Questions()
	out := []Question{}
	for _, q := range all {
		if !q.Answered {
			out = append(out, q)
		}
	}
	return out
}

// OpenQuestionCount returns the number of unanswered questions.
func (t *Tree) OpenQuestionCount() int {
	n := 0
	t.Walk(func(x *Node, _ *Node, _ []string) {
		if x.Type == TypeQuestion && x.Answer == "" {
			n++
		}
	})
	return n
}

// Equal reports whether two trees are structurally identical.
func Equal(a, b *Tree) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return nodeEqual(a.Root, b.Root)
}

func nodeEqual(a, b *Node) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	if a.ID != b.ID || a.Type != b.Type || a.Text != b.Text || a.Note != b.Note || a.Answer != b.Answer {
		return false
	}
	if len(a.Options) != len(b.Options) {
		return false
	}
	for i := range a.Options {
		if a.Options[i] != b.Options[i] {
			return false
		}
	}
	if len(a.Children) != len(b.Children) {
		return false
	}
	for i := range a.Children {
		if !nodeEqual(a.Children[i], b.Children[i]) {
			return false
		}
	}
	return true
}

// Clone returns a deep copy of the tree.
func (t *Tree) Clone() *Tree {
	if t == nil {
		return nil
	}
	return &Tree{Root: cloneNode(t.Root)}
}

func cloneNode(n *Node) *Node {
	if n == nil {
		return nil
	}
	c := &Node{
		ID:       n.ID,
		Type:     n.Type,
		Text:     n.Text,
		Note:     n.Note,
		Answer:   n.Answer,
		Children: make([]*Node, 0, len(n.Children)),
	}
	if n.Options != nil {
		c.Options = append([]string(nil), n.Options...)
	}
	for _, ch := range n.Children {
		c.Children = append(c.Children, cloneNode(ch))
	}
	return c
}
