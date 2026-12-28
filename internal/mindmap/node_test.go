package mindmap_test

import (
	"encoding/json"
	"strings"
	"testing"

	"dev-assistant/internal/mindmap"
)

func q(text string, opts ...string) mindmap.NodeSpec {
	return mindmap.NodeSpec{Type: mindmap.TypeQuestion, Text: text, Options: opts}
}

func topic(text string, children ...mindmap.NodeSpec) mindmap.NodeSpec {
	return mindmap.NodeSpec{Type: mindmap.TypeTopic, Text: text, Children: children}
}

func mustAdd(t *testing.T, tree *mindmap.Tree, parent string, specs ...mindmap.NodeSpec) []string {
	t.Helper()
	ids, err := tree.Add(parent, specs)
	if err != nil {
		t.Fatalf("Add(%s): %v", parent, err)
	}
	return ids
}

func newTree(t *testing.T) (*mindmap.Tree, string) {
	t.Helper()
	tree := mindmap.NewTree("电商后台")
	if err := tree.Validate(); err != nil {
		t.Fatalf("new tree invalid: %v", err)
	}
	return tree, tree.Root.ID
}

func str(s string) *string { return &s }

func TestNewTree(t *testing.T) {
	empty := mindmap.NewTree("   ")
	if empty.Root.Text != "未命名导图" {
		t.Fatalf("unexpected default root text %q", empty.Root.Text)
	}
	if empty.Root.Type != mindmap.TypeTopic || empty.Root.Children == nil {
		t.Fatalf("root must be a topic with non-nil children")
	}
	seen := map[string]bool{}
	for i := 0; i < 2000; i++ {
		id := mindmap.NewID()
		if !mindmap.ValidID(id) || !strings.HasPrefix(id, "n_") {
			t.Fatalf("invalid id %q", id)
		}
		if seen[id] {
			t.Fatalf("duplicate id %q", id)
		}
		seen[id] = true
	}
	if mindmap.ValidID("") || mindmap.ValidID("a b") || mindmap.ValidID(strings.Repeat("a", 41)) {
		t.Fatal("ValidID accepted a bad id")
	}
}

func TestAddNested(t *testing.T) {
	tree, root := newTree(t)
	ids := mustAdd(t, tree, root, topic("用户登录", q("是否需要微信登录？", "微信", "手机号")))
	if len(ids) != 2 {
		t.Fatalf("want 2 ids, got %d", len(ids))
	}
	login, question := tree.Find(ids[0]), tree.Find(ids[1])
	if login == nil || question == nil {
		t.Fatal("created nodes not found")
	}
	if question.Type != mindmap.TypeQuestion || len(question.Options) != 2 {
		t.Fatalf("question node not built correctly: %+v", question)
	}
	if got := tree.PathTexts(ids[1]); len(got) != 2 || got[0] != "电商后台" || got[1] != "用户登录" {
		t.Fatalf("unexpected path %v", got)
	}
	if tree.CountNodes() != 3 {
		t.Fatalf("want 3 nodes, got %d", tree.CountNodes())
	}
	if err := tree.Validate(); err != nil {
		t.Fatalf("tree invalid: %v", err)
	}
}

func TestAddErrorsLeaveTreeUntouched(t *testing.T) {
	tree, root := newTree(t)
	before := tree.CountNodes()
	if _, err := tree.Add(root, nil); err == nil {
		t.Fatal("empty specs must fail")
	}
	if _, err := tree.Add("n_missing", []mindmap.NodeSpec{topic("x")}); err == nil || !strings.Contains(err.Error(), "父节点不存在") {
		t.Fatalf("unknown parent error = %v", err)
	}
	if _, err := tree.Add(root, []mindmap.NodeSpec{topic("   ")}); err == nil || !strings.Contains(err.Error(), "文本不能为空") {
		t.Fatalf("empty text error = %v", err)
	}
	if _, err := tree.Add(root, []mindmap.NodeSpec{topic(strings.Repeat("字", mindmap.MaxTextLen+1))}); err == nil {
		t.Fatal("over-long text must fail")
	}
	if _, err := tree.Add(root, []mindmap.NodeSpec{{Type: "bogus", Text: "x"}}); err == nil {
		t.Fatal("invalid type must fail")
	}
	if tree.CountNodes() != before {
		t.Fatalf("failed Add mutated the tree: %d != %d", tree.CountNodes(), before)
	}
	if err := tree.Validate(); err != nil {
		t.Fatalf("tree invalid after failed adds: %v", err)
	}
}

func TestUpdate(t *testing.T) {
	tree, root := newTree(t)
	ids := mustAdd(t, tree, root, topic("登录"), q("是否需要微信登录？"))
	loginID, qID := ids[0], ids[1]

	if _, err := tree.Update(loginID, mindmap.NodePatch{Text: str("  用户登录  "), Note: str(" 备注 ")}); err != nil {
		t.Fatalf("update text: %v", err)
	}
	if n := tree.Find(loginID); n.Text != "用户登录" || n.Note != "备注" {
		t.Fatalf("text not normalized: %+v", n)
	}

	answer := "都要，微信优先"
	n, err := tree.Update(qID, mindmap.NodePatch{Answer: &answer})
	if err != nil || n.Answer != answer {
		t.Fatalf("set answer: %v %+v", err, n)
	}
	if tree.OpenQuestionCount() != 0 {
		t.Fatal("answered question must not be open")
	}

	// An answer on a non-question node is silently dropped.
	n, err = tree.Update(loginID, mindmap.NodePatch{Answer: str("x"), Options: &[]string{"a"}})
	if err != nil || n.Answer != "" || n.Options != nil {
		t.Fatalf("answer on topic kept: %v %+v", err, n)
	}

	// Switching to question keeps the answer given in the same patch.
	qt := mindmap.TypeQuestion
	n, err = tree.Update(loginID, mindmap.NodePatch{Type: &qt, Answer: str("是")})
	if err != nil || n.Type != mindmap.TypeQuestion || n.Answer != "是" {
		t.Fatalf("type switch: %v %+v", err, n)
	}

	// Invalid updates leave the tree untouched.
	before := tree.Clone()
	bad := mindmap.NodeType("bogus")
	if _, err := tree.Update(loginID, mindmap.NodePatch{Type: &bad}); err == nil {
		t.Fatal("invalid type must fail")
	}
	if _, err := tree.Update(loginID, mindmap.NodePatch{Text: str(" ")}); err == nil {
		t.Fatal("empty text must fail")
	}
	if _, err := tree.Update("n_missing", mindmap.NodePatch{Text: str("x")}); err == nil {
		t.Fatal("unknown node must fail")
	}
	if !mindmap.Equal(before, tree) {
		t.Fatal("failed Update mutated the tree")
	}
}

func TestMove(t *testing.T) {
	tree, root := newTree(t)
	ids := mustAdd(t, tree, root, topic("A", topic("A1"), topic("A2")), topic("B"))
	aID, a1ID, a2ID, bID := ids[0], ids[1], ids[2], ids[3]

	if err := tree.Move(a1ID, bID, nil); err != nil {
		t.Fatalf("reparent: %v", err)
	}
	if got := tree.PathTexts(a1ID); len(got) != 2 || got[1] != "B" {
		t.Fatalf("unexpected path after reparent: %v", got)
	}
	if len(tree.Find(aID).Children) != 1 {
		t.Fatal("old parent must keep only one child")
	}

	zero := 0
	if err := tree.Move(a2ID, bID, &zero); err != nil {
		t.Fatalf("move to index 0: %v", err)
	}
	if tree.Find(bID).Children[0].ID != a2ID {
		t.Fatal("index insert failed")
	}
	big := 99
	if err := tree.Move(aID, bID, &big); err != nil {
		t.Fatalf("move with out-of-range index: %v", err)
	}
	if c := tree.Find(bID).Children; c[len(c)-1].ID != aID {
		t.Fatal("out-of-range index must append")
	}

	before := tree.Clone()
	if err := tree.Move(aID, aID, nil); err == nil {
		t.Fatal("moving under itself must fail")
	}
	if err := tree.Move(bID, a1ID, nil); err == nil {
		t.Fatal("moving under own descendant must fail")
	}
	if err := tree.Move(root, aID, nil); err == nil {
		t.Fatal("moving root must fail")
	}
	if err := tree.Move("n_missing", aID, nil); err == nil {
		t.Fatal("moving unknown node must fail")
	}
	if err := tree.Move(aID, "n_missing", nil); err == nil {
		t.Fatal("moving to unknown parent must fail")
	}
	if !mindmap.Equal(before, tree) {
		t.Fatal("failed Move mutated the tree")
	}
}

func TestRemove(t *testing.T) {
	tree, root := newTree(t)
	ids := mustAdd(t, tree, root, topic("A", topic("A1")), topic("B"))
	if err := tree.Remove(ids[0]); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if tree.CountNodes() != 2 || tree.Find(ids[1]) != nil {
		t.Fatalf("subtree not removed: %d nodes", tree.CountNodes())
	}
	if err := tree.Remove(root); err == nil {
		t.Fatal("removing root must fail")
	}
	if err := tree.Remove("n_missing"); err == nil {
		t.Fatal("removing unknown node must fail")
	}
	if err := tree.Validate(); err != nil {
		t.Fatalf("tree invalid: %v", err)
	}
}

func TestQuestions(t *testing.T) {
	tree, root := newTree(t)
	mustAdd(t, tree, root,
		topic("用户登录", q("是否需要微信登录？", "微信", "手机号"), q("是否需要扫码？")),
		topic("订单", mindmap.NodeSpec{Type: mindmap.TypeQuestion, Text: "是否需要退款？", Answer: "需要"}),
	)
	all := tree.Questions()
	if len(all) != 3 {
		t.Fatalf("want 3 questions, got %d", len(all))
	}
	if all[0].Text != "是否需要微信登录？" || len(all[0].Options) != 2 || all[0].Answered {
		t.Fatalf("unexpected first question: %+v", all[0])
	}
	if got := all[0].Path; len(got) != 2 || got[0] != "电商后台" || got[1] != "用户登录" {
		t.Fatalf("unexpected question path: %v", got)
	}
	if !all[2].Answered || all[2].Answer != "需要" {
		t.Fatalf("answered question not reported: %+v", all[2])
	}
	open := tree.OpenQuestions()
	if len(open) != 2 || open[0].Text != "是否需要微信登录？" || open[1].Text != "是否需要扫码？" {
		t.Fatalf("unexpected open questions: %+v", open)
	}
	if tree.OpenQuestionCount() != 2 {
		t.Fatal("open question count mismatch")
	}
	if open[0].Options == nil || open[1].Options == nil {
		t.Fatal("options must never be nil in Question")
	}
}

func TestValidate(t *testing.T) {
	if err := (&mindmap.Tree{}).Validate(); err == nil {
		t.Fatal("nil root must fail")
	}
	dup := &mindmap.Tree{Root: &mindmap.Node{ID: "n_1", Type: mindmap.TypeTopic, Text: "r", Children: []*mindmap.Node{
		{ID: "n_1", Type: mindmap.TypeTopic, Text: "a"},
	}}}
	if err := dup.Validate(); err == nil || !strings.Contains(err.Error(), "重复") {
		t.Fatalf("duplicate id error = %v", err)
	}
	rootType := &mindmap.Tree{Root: &mindmap.Node{ID: "n_1", Type: mindmap.TypeQuestion, Text: "r"}}
	if err := rootType.Validate(); err == nil || !strings.Contains(err.Error(), "根节点") {
		t.Fatalf("root type error = %v", err)
	}
	answerOnTopic := &mindmap.Tree{Root: &mindmap.Node{ID: "n_1", Type: mindmap.TypeTopic, Text: "r", Children: []*mindmap.Node{
		{ID: "n_2", Type: mindmap.TypeTopic, Text: "a", Answer: "x"},
	}}}
	if err := answerOnTopic.Validate(); err == nil {
		t.Fatal("answer on topic must fail")
	}

	deep := &mindmap.Tree{Root: &mindmap.Node{ID: "n_0", Type: mindmap.TypeTopic, Text: "0"}}
	cur := deep.Root
	for i := 1; i <= mindmap.MaxDepth; i++ {
		child := &mindmap.Node{ID: mindmap.NewID(), Type: mindmap.TypeTopic, Text: "x"}
		cur.Children = []*mindmap.Node{child}
		cur = child
	}
	if err := deep.Validate(); err == nil || !strings.Contains(err.Error(), "层级") {
		t.Fatalf("depth error = %v", err)
	}

	wide := &mindmap.Tree{Root: &mindmap.Node{ID: "n_0", Type: mindmap.TypeTopic, Text: "0"}}
	for i := 0; i < mindmap.MaxNodes; i++ {
		wide.Root.Children = append(wide.Root.Children, &mindmap.Node{ID: mindmap.NewID(), Type: mindmap.TypeTopic, Text: "x"})
	}
	if err := wide.Validate(); err == nil || !strings.Contains(err.Error(), "节点数") {
		t.Fatalf("node count error = %v", err)
	}
}

func TestCloneEqualAndJSON(t *testing.T) {
	tree, root := newTree(t)
	mustAdd(t, tree, root, topic("A", q("Q?", "o1")), mindmap.NodeSpec{Type: mindmap.TypeDecision, Text: "D"})
	clone := tree.Clone()
	if !mindmap.Equal(tree, clone) {
		t.Fatal("clone must be equal")
	}
	clone.Root.Children[0].Text = "changed"
	if mindmap.Equal(tree, clone) || tree.Root.Children[0].Text != "A" {
		t.Fatal("clone must be independent")
	}

	data, err := json.Marshal(tree)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var back mindmap.Tree
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	back.Normalize()
	if !mindmap.Equal(tree, &back) {
		t.Fatal("JSON round trip changed the tree")
	}
	if !strings.Contains(string(data), `"options":["o1"]`) || !strings.Contains(string(data), `"children":[]`) {
		t.Fatalf("unexpected JSON: %s", data)
	}
	if mindmap.Equal(tree, nil) || mindmap.Equal(nil, tree) || !mindmap.Equal(nil, nil) {
		t.Fatal("Equal nil handling is wrong")
	}
}
