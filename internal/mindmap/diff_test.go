package mindmap_test

import (
	"strings"
	"testing"
	"time"

	"dev-assistant/internal/mindmap"
)

type fixture struct {
	tree                 *mindmap.Tree
	root, login, q1, ord string
}

// base builds: 电商后台 → [用户登录 → [是否需要微信登录？], 订单]
func base(t *testing.T) fixture {
	t.Helper()
	tree, root := newTree(t)
	ids := mustAdd(t, tree, root, topic("用户登录", q("是否需要微信登录？", "微信", "手机号")), topic("订单"))
	return fixture{tree: tree, root: root, login: ids[0], q1: ids[1], ord: ids[2]}
}

func kinds(d mindmap.Diff) []string {
	out := make([]string, 0, len(d.Changes))
	for _, c := range d.Changes {
		out = append(out, c.Kind+":"+c.NodeID)
	}
	return out
}

func findChange(d mindmap.Diff, kind, nodeID string) *mindmap.Change {
	for i := range d.Changes {
		if d.Changes[i].Kind == kind && d.Changes[i].NodeID == nodeID {
			return &d.Changes[i]
		}
	}
	return nil
}

func TestDiffInitialAndEmpty(t *testing.T) {
	f := base(t)
	d := mindmap.DiffTrees(nil, f.tree)
	if !d.Initial || len(d.Changes) != 0 {
		t.Fatalf("initial diff must have no changes: %+v", d)
	}
	if d.Summary.Added != 3 || d.Summary.OpenQuestions != 1 || len(d.OpenQuestions) != 1 {
		t.Fatalf("unexpected initial summary: %+v", d.Summary)
	}
	if d := mindmap.DiffTrees(nil, nil); d.Initial || len(d.Changes) != 0 || d.Changes == nil || d.OpenQuestions == nil {
		t.Fatalf("nil next must yield an empty diff: %+v", d)
	}
	if d := mindmap.DiffTrees(f.tree, f.tree); d.Initial || len(d.Changes) != 0 || d.Summary != (mindmap.Summary{OpenQuestions: 1}) {
		t.Fatalf("identical trees must not differ: %+v", d)
	}
}

func TestDiffChanges(t *testing.T) {
	f := base(t)
	next := f.tree.Clone()
	if _, err := next.Update(f.q1, mindmap.NodePatch{Answer: str("都要，微信优先")}); err != nil {
		t.Fatal(err)
	}
	if _, err := next.Update(f.ord, mindmap.NodePatch{Text: str("订单管理")}); err != nil {
		t.Fatal(err)
	}
	newQ := mustAdd(t, next, f.login, q("是否需要扫码？"))
	mustAdd(t, next, f.root, topic("支付"))

	d := mindmap.DiffTrees(f.tree, next)
	want := []string{
		mindmap.KindAnswerSet + ":" + f.q1,
		mindmap.KindNodeAdded + ":" + newQ[0],
		mindmap.KindTextChanged + ":" + f.ord,
	}
	if got := kinds(d); len(got) != 4 || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] || !strings.HasPrefix(got[3], mindmap.KindNodeAdded+":") {
		t.Fatalf("unexpected changes: %v", got)
	}
	s := d.Summary
	if s.Added != 2 || s.Removed != 0 || s.Moved != 0 || s.TextChanged != 1 || s.OtherChanged != 0 || s.Answered != 1 || s.NewQuestions != 1 || s.OpenQuestions != 1 {
		t.Fatalf("unexpected summary: %+v", s)
	}
	a := findChange(d, mindmap.KindAnswerSet, f.q1)
	if a.Old != "" || a.New != "都要，微信优先" || a.NodeType != mindmap.TypeQuestion {
		t.Fatalf("unexpected answer change: %+v", a)
	}
	if got := a.Path; len(got) != 2 || got[0] != "电商后台" || got[1] != "用户登录" {
		t.Fatalf("unexpected change path: %v", got)
	}
	added := findChange(d, mindmap.KindNodeAdded, newQ[0])
	if added.Text != "是否需要扫码？" || added.New != "是否需要扫码？" {
		t.Fatalf("unexpected added change: %+v", added)
	}
	if len(d.OpenQuestions) != 1 || d.OpenQuestions[0].NodeID != newQ[0] {
		t.Fatalf("unexpected open questions: %+v", d.OpenQuestions)
	}
}

func TestDiffRemoveMoveAndRank(t *testing.T) {
	f := base(t)

	// Removing a sibling does not count as a move for the survivors.
	removed := f.tree.Clone()
	if err := removed.Remove(f.q1); err != nil {
		t.Fatal(err)
	}
	d := mindmap.DiffTrees(f.tree, removed)
	if d.Summary.Removed != 1 || d.Summary.Moved != 0 || d.Summary.Added != 0 {
		t.Fatalf("unexpected summary after removal: %+v", d.Summary)
	}
	if c := findChange(d, mindmap.KindNodeRemoved, f.q1); c == nil || c.Old != "是否需要微信登录？" || len(c.Path) != 2 {
		t.Fatalf("unexpected removal change: %+v", c)
	}

	// Appending a sibling does not count as a move either.
	appended := f.tree.Clone()
	mustAdd(t, appended, f.root, topic("支付"))
	if d := mindmap.DiffTrees(f.tree, appended); d.Summary.Moved != 0 || d.Summary.Added != 1 {
		t.Fatalf("append must not move siblings: %+v", d.Summary)
	}

	// Reordering siblings moves both nodes.
	reordered := f.tree.Clone()
	if err := reordered.Move(f.ord, f.root, &[]int{0}[0]); err != nil {
		t.Fatal(err)
	}
	d = mindmap.DiffTrees(f.tree, reordered)
	if d.Summary.Moved != 2 || len(d.Changes) != 2 {
		t.Fatalf("reorder must move both siblings: %v %+v", kinds(d), d.Summary)
	}
	c := findChange(d, mindmap.KindNodeMoved, f.ord)
	if c == nil || len(c.OldPath) != 1 || len(c.NewPath) != 1 || c.OldPath[0] != "电商后台" || c.NewPath[0] != "电商后台" {
		t.Fatalf("unexpected move change: %+v", c)
	}

	// Reparenting moves only the node itself.
	reparented := f.tree.Clone()
	if err := reparented.Move(f.q1, f.ord, nil); err != nil {
		t.Fatal(err)
	}
	d = mindmap.DiffTrees(f.tree, reparented)
	if d.Summary.Moved != 1 || d.Changes[0].Kind != mindmap.KindNodeMoved || d.Changes[0].NodeID != f.q1 {
		t.Fatalf("unexpected reparent diff: %v", kinds(d))
	}
	if len(d.Changes[0].OldPath) != 2 || len(d.Changes[0].NewPath) != 2 || d.Changes[0].NewPath[1] != "订单" {
		t.Fatalf("unexpected reparent paths: %+v", d.Changes[0])
	}
}

func TestDiffFieldChanges(t *testing.T) {
	f := base(t)
	next := f.tree.Clone()
	answer := "只要微信"
	if _, err := next.Update(f.q1, mindmap.NodePatch{Answer: &answer, Options: &[]string{"微信"}, Note: str("待确认")}); err != nil {
		t.Fatal(err)
	}
	qt := mindmap.TypeQuestion
	if _, err := next.Update(f.ord, mindmap.NodePatch{Type: &qt}); err != nil {
		t.Fatal(err)
	}
	answered := next.Clone()
	if _, err := answered.Update(f.q1, mindmap.NodePatch{Answer: str("都要")}); err != nil {
		t.Fatal(err)
	}

	d := mindmap.DiffTrees(f.tree, next)
	s := d.Summary
	if s.Answered != 1 || s.OtherChanged != 3 || s.TextChanged != 0 || s.Moved != 0 {
		t.Fatalf("unexpected summary: %+v", s)
	}
	if c := findChange(d, mindmap.KindOptionsChanged, f.q1); c == nil || len(c.Old.([]string)) != 2 || len(c.New.([]string)) != 1 {
		t.Fatalf("unexpected options change: %+v", c)
	}
	if c := findChange(d, mindmap.KindNoteChanged, f.q1); c == nil || c.Old != "" || c.New != "待确认" {
		t.Fatalf("unexpected note change: %+v", c)
	}
	if c := findChange(d, mindmap.KindTypeChanged, f.ord); c == nil || c.Old != "topic" || c.New != "question" {
		t.Fatalf("unexpected type change: %+v", c)
	}

	d = mindmap.DiffTrees(next, answered)
	if c := findChange(d, mindmap.KindAnswerChanged, f.q1); c == nil || c.Old != "只要微信" || c.New != "都要" || d.Summary.Answered != 1 {
		t.Fatalf("unexpected answer change: %+v", d.Changes)
	}
	if len(d.Changes) != 1 {
		t.Fatalf("only the answer must change: %v", kinds(d))
	}
}

func TestRenderChangelog(t *testing.T) {
	tree, root := newTree(t)
	ids := mustAdd(t, tree, root,
		topic("用户登录", q("是否需要微信登录？", "微信", "手机号")),
		topic("订单", q("是否需要退款？", "是", "否")),
		topic("临时模块"),
	)
	login, q1, ord, temp := ids[0], ids[1], ids[2], ids[4]
	next := tree.Clone()
	if _, err := next.Update(q1, mindmap.NodePatch{Answer: str("都要，微信优先")}); err != nil {
		t.Fatal(err)
	}
	if _, err := next.Update(ord, mindmap.NodePatch{Text: str("订单管理")}); err != nil {
		t.Fatal(err)
	}
	mustAdd(t, next, login, q("是否需要扫码？", "是", "否"))
	mustAdd(t, next, root, topic("支付"))
	removed := next.Clone()
	if err := removed.Remove(temp); err != nil {
		t.Fatal(err)
	}
	d := mindmap.DiffTrees(tree, removed)

	meta := mindmap.ChangelogMeta{
		Title: "电商后台", FromVersion: "v1.0", ToVersion: "v1.1",
		PublishedBy: "user", PublishedAt: time.Date(2026, 12, 28, 11, 30, 0, 0, time.UTC), Note: "第一轮澄清",
	}
	md := mindmap.RenderChangelog(meta, d, removed)
	for _, want := range []string{
		"# 电商后台 v1.0 → v1.1 变更记录",
		"- 发布者：用户 · 时间：2026-12-28 11:30",
		"- 备注：第一轮澄清",
		"## 概览",
		"新增节点 2 · 删除 1 · 文本修改 1 · 新回答 1 · 新增待澄清 1 · 仍待澄清 2",
		"## 已回答的问题",
		"1. 「电商后台」›「用户登录」 是否需要微信登录？",
		"   - 回答：都要，微信优先",
		"## 新增待澄清问题",
		"1. 「电商后台」›「用户登录」 是否需要扫码？",
		"## 仍待澄清",
		"1. 「电商后台」›「订单管理」 是否需要退款？\n   - 建议：是 / 否",
		"## 其他节点变更",
		"- 新增：「电商后台」 支付",
		"- 删除：「电商后台」 临时模块",
		"- 文本：「电商后台」 订单管理：\"订单\" → \"订单管理\"",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("changelog missing %q\n---\n%s", want, md)
		}
	}
	if strings.Contains(md, "原回答") {
		t.Error("answer_set must not print a previous answer")
	}

	initial := mindmap.RenderChangelog(mindmap.ChangelogMeta{
		Title: "电商后台", ToVersion: "v1.0", PublishedBy: "agent", PublishedAt: meta.PublishedAt,
	}, mindmap.DiffTrees(nil, tree), tree)
	for _, want := range []string{
		"# 电商后台 v1.0 初始版本",
		"- 发布者：Agent",
		"共 5 个节点 · 待澄清 2 个问题",
		"## 导图结构",
		"- 电商后台\n  - 用户登录\n    - [问题] 是否需要微信登录？ — 待澄清\n  - 订单\n    - [问题] 是否需要退款？ — 待澄清\n  - 临时模块\n",
		"## 待澄清问题",
		"   - 建议：微信 / 手机号",
	} {
		if !strings.Contains(initial, want) {
			t.Errorf("initial changelog missing %q\n---\n%s", want, initial)
		}
	}

	settled := tree.Clone()
	if _, err := settled.Update(q1, mindmap.NodePatch{Answer: str("都要")}); err != nil {
		t.Fatal(err)
	}
	if _, err := settled.Update(ids[3], mindmap.NodePatch{Answer: str("需要")}); err != nil {
		t.Fatal(err)
	}
	empty := mindmap.RenderChangelog(meta, mindmap.DiffTrees(settled, settled), settled)
	if !strings.Contains(empty, "## 概览\n\n无变更") {
		t.Errorf("empty diff must render 无变更:\n%s", empty)
	}
}

func TestDiffAnswerCleared(t *testing.T) {
	f := base(t)
	answered := f.tree.Clone()
	if _, err := answered.Update(f.q1, mindmap.NodePatch{Answer: str("都要")}); err != nil {
		t.Fatal(err)
	}
	cleared := answered.Clone()
	if _, err := cleared.Update(f.q1, mindmap.NodePatch{Answer: str("")}); err != nil {
		t.Fatal(err)
	}

	d := mindmap.DiffTrees(answered, cleared)
	if c := findChange(d, mindmap.KindAnswerChanged, f.q1); c == nil || c.Old != "都要" || c.New != "" {
		t.Fatalf("unexpected cleared answer change: %+v", d.Changes)
	}
	if d.Summary.Answered != 0 || d.Summary.OtherChanged != 1 || d.Summary.OpenQuestions != 1 || len(d.OpenQuestions) != 1 {
		t.Fatalf("cleared answer must count as other change and reopen the question: %+v", d.Summary)
	}

	md := mindmap.RenderChangelog(mindmap.ChangelogMeta{
		Title: "电商后台", FromVersion: "v1.0", ToVersion: "v1.1",
		PublishedBy: "user", PublishedAt: time.Date(2026, 12, 28, 11, 30, 0, 0, time.UTC),
	}, d, cleared)
	for _, want := range []string{
		"其他修改 1 · 仍待澄清 1",
		"## 回答已清除的问题",
		"1. 「电商后台」›「用户登录」 是否需要微信登录？\n   - 原回答：都要\n",
		"## 仍待澄清",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("changelog missing %q\n---\n%s", want, md)
		}
	}
	if strings.Contains(md, "## 已回答的问题") || strings.Contains(md, "回答：\n") {
		t.Errorf("cleared answer must not be listed as answered:\n%s", md)
	}
}

func TestOutline(t *testing.T) {
	f := base(t)
	if _, err := f.tree.Update(f.q1, mindmap.NodePatch{Answer: str("都要")}); err != nil {
		t.Fatal(err)
	}
	mustAdd(t, f.tree, f.root, mindmap.NodeSpec{Type: mindmap.TypeDecision, Text: "采用 JWT"}, mindmap.NodeSpec{Type: mindmap.TypeNote, Text: "多行\n备注"})
	got := mindmap.Outline(f.tree)
	want := "- 电商后台\n  - 用户登录\n    - [问题] 是否需要微信登录？ — 已回答：都要\n  - 订单\n  - [决策] 采用 JWT\n  - [备注] 多行 备注\n"
	if got != want {
		t.Fatalf("unexpected outline:\n%q\nwant\n%q", got, want)
	}
	if mindmap.Outline(nil) != "" {
		t.Fatal("nil outline must be empty")
	}
}
