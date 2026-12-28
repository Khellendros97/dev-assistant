package mcpapi_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"dev-assistant/internal/artifacts"
	"dev-assistant/internal/config"
	"dev-assistant/internal/mcpapi"
	"dev-assistant/internal/mindmap"
	"dev-assistant/internal/service"
	"dev-assistant/internal/store"
)

func newService(t *testing.T) (*service.Service, service.Bootstrap) {
	t.Helper()
	dir := t.TempDir()
	cfg := config.Config{
		Addr:               "127.0.0.1:3100",
		DataDir:            dir,
		Password:           "test-password-123",
		MCPToken:           "da_test_token_1234567890",
		AllowedUploadRoots: []string{dir},
		MaxBodyBytes:       64 << 20,
	}
	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := service.New(st, nil, cfg)
	boot, err := svc.Bootstrap(context.Background())
	if err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	arts, err := artifacts.NewStore(cfg.ArtifactsDir(), boot.Secret)
	if err != nil {
		t.Fatalf("artifact store: %v", err)
	}
	svc.SetArtifacts(arts)
	return svc, boot
}

func connect(t *testing.T, svc *service.Service) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	ss, err := mcpapi.New(svc, "test").Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	t.Cleanup(func() { _ = ss.Close() })
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1"}, nil)
	cs, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func resultText(res *mcp.CallToolResult) string {
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}

func call(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return res
}

// callOK calls a tool, fails the test on a tool error and decodes the JSON
// result into out when out is not nil.
func callOK(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any, out any) *mcp.CallToolResult {
	t.Helper()
	res := call(t, cs, name, args)
	if res.IsError {
		t.Fatalf("%s: unexpected tool error: %s", name, resultText(res))
	}
	if out != nil {
		if err := json.Unmarshal([]byte(resultText(res)), out); err != nil {
			t.Fatalf("%s: decode result: %v\n%s", name, err, resultText(res))
		}
	}
	return res
}

// callErr calls a tool that is expected to fail and returns the error text.
func callErr(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) string {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		return err.Error()
	}
	if !res.IsError {
		t.Fatalf("%s: expected a tool error, got: %s", name, resultText(res))
	}
	return resultText(res)
}

func zipBase64(t *testing.T, files map[string]string) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip create %s: %v", name, err)
		}
		if _, err := io.WriteString(w, files[name]); err != nil {
			t.Fatalf("zip write %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

var wantTools = []string{
	"add_nodes", "create_map", "create_project", "get_artifact", "get_changes",
	"get_map", "get_project", "list_artifacts", "list_maps", "list_projects",
	"list_questions", "list_revisions", "move_node", "publish_artifact",
	"publish_map", "remove_node", "update_node",
}

func TestToolsDirectory(t *testing.T) {
	svc, _ := newService(t)
	dir := mcpapi.Tools()
	if len(dir) != len(wantTools) {
		t.Fatalf("Tools() returned %d tools, want %d", len(dir), len(wantTools))
	}
	dirNames := make([]string, 0, len(dir))
	for _, info := range dir {
		dirNames = append(dirNames, info.Name)
		if strings.TrimSpace(info.Description) == "" {
			t.Errorf("%s: empty description", info.Name)
		}
	}
	sort.Strings(dirNames)
	if strings.Join(dirNames, ",") != strings.Join(wantTools, ",") {
		t.Fatalf("Tools() = %v, want %v", dirNames, wantTools)
	}

	cs := connect(t, svc)
	lt, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	got := make([]string, 0, len(lt.Tools))
	byName := map[string]*mcp.Tool{}
	for _, tool := range lt.Tools {
		got = append(got, tool.Name)
		byName[tool.Name] = tool
		if tool.Description == "" {
			t.Errorf("%s: empty description", tool.Name)
		}
		if tool.InputSchema == nil {
			t.Errorf("%s: missing input schema", tool.Name)
		}
	}
	sort.Strings(got)
	if strings.Join(got, ",") != strings.Join(wantTools, ",") {
		t.Fatalf("listed tools = %v, want %v", got, wantTools)
	}

	if a := byName["list_projects"].Annotations; a == nil || !a.ReadOnlyHint {
		t.Error("list_projects should be annotated read-only")
	}
	if a := byName["remove_node"].Annotations; a == nil || a.DestructiveHint == nil || !*a.DestructiveHint {
		t.Error("remove_node should be annotated destructive")
	}

	// The recursive node schema must survive registration and round-trip.
	for _, name := range []string{"create_map", "add_nodes"} {
		raw, err := json.Marshal(byName[name].InputSchema)
		if err != nil {
			t.Fatalf("%s: marshal schema: %v", name, err)
		}
		var schema struct {
			Defs map[string]json.RawMessage `json:"$defs"`
		}
		if err := json.Unmarshal(raw, &schema); err != nil {
			t.Fatalf("%s: decode schema: %v", name, err)
		}
		if _, ok := schema.Defs["node"]; !ok {
			t.Errorf("%s: schema has no $defs/node: %s", name, raw)
		}
	}
}

type projectOut struct {
	Project struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"project"`
}

type createMapOut struct {
	MapID      string   `json:"map_id"`
	ProjectID  string   `json:"project_id"`
	Title      string   `json:"title"`
	Version    *string  `json:"version"`
	Published  bool     `json:"published"`
	RootNodeID string   `json:"root_node_id"`
	NodeIDs    []string `json:"node_ids"`
	ClarifyURL string   `json:"clarify_url"`
	Warning    string   `json:"warning"`
}

type mapViewOut struct {
	Map struct {
		ID            string  `json:"id"`
		Title         string  `json:"title"`
		Version       *string `json:"version"`
		NextVersion   string  `json:"next_version"`
		OpenQuestions int     `json:"open_questions"`
	} `json:"map"`
	Source        string       `json:"source"`
	Version       string       `json:"version"`
	Tree          mindmap.Tree `json:"tree"`
	NodeCount     int          `json:"node_count"`
	OpenQuestions int          `json:"open_questions"`
}

type questionsOut struct {
	MapID     string             `json:"map_id"`
	Source    string             `json:"source"`
	Questions []mindmap.Question `json:"questions"`
}

type publishOut struct {
	MapID         string `json:"map_id"`
	ProjectID     string `json:"project_id"`
	Version       string `json:"version"`
	ChangelogMD   string `json:"changelog_md"`
	OpenQuestions int    `json:"open_questions"`
	ClarifyURL    string `json:"clarify_url"`
	NextStep      string `json:"next_step"`
}

type changesOut struct {
	Changes []service.MapChanges `json:"changes"`
}

type projectsOut struct {
	Projects []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		Maps []struct {
			ID            string  `json:"id"`
			Major         int     `json:"major"`
			Title         string  `json:"title"`
			LatestVersion *string `json:"latest_version"`
		} `json:"maps"`
		OpenQuestions    int `json:"open_questions"`
		UnackedRevisions int `json:"unacked_revisions"`
		Artifacts        int `json:"artifacts"`
	} `json:"projects"`
}

type artifactOut struct {
	Artifact  service.ArtifactDTO        `json:"artifact"`
	Version   service.ArtifactVersionDTO `json:"version"`
	RenderURL string                     `json:"render_url"`
	Created   bool                       `json:"created"`
}

func TestAgentFlow(t *testing.T) {
	ctx := context.Background()
	svc, _ := newService(t)
	cs := connect(t, svc)

	var proj projectOut
	callOK(t, cs, "create_project", map[string]any{"name": "演示项目", "description": "用于联调"}, &proj)
	if proj.Project.ID == "" || proj.Project.Name != "演示项目" {
		t.Fatalf("create_project: %+v", proj)
	}
	projectID := proj.Project.ID

	var created createMapOut
	callOK(t, cs, "create_map", map[string]any{
		"project_id": projectID,
		"title":      "系统设计",
		"nodes": []any{map[string]any{
			"type": "topic", "text": "后端",
			"children": []any{map[string]any{
				"type": "question", "text": "用哪种数据库？", "options": []any{"SQLite", "PostgreSQL"},
			}},
		}},
	}, &created)
	if created.MapID == "" || created.RootNodeID == "" || created.Published || created.Version != nil || created.Warning != "" {
		t.Fatalf("create_map: %+v", created)
	}
	if len(created.NodeIDs) != 2 {
		t.Fatalf("create_map: node_ids = %v, want 2 ids", created.NodeIDs)
	}
	backendID, questionID := created.NodeIDs[0], created.NodeIDs[1]
	if want := "/p/" + projectID + "/m/" + created.MapID; !strings.HasSuffix(created.ClarifyURL, want) {
		t.Errorf("create_map: clarify_url = %q, want suffix %q", created.ClarifyURL, want)
	}
	mapID := created.MapID

	var draft mapViewOut
	callOK(t, cs, "get_map", map[string]any{"map_id": mapID, "include_draft": true}, &draft)
	if draft.Source != "draft" || draft.Version != "" {
		t.Errorf("get_map draft: source=%q version=%q", draft.Source, draft.Version)
	}
	if draft.Tree.Root == nil || len(draft.Tree.Root.Children) != 1 || draft.Tree.Root.Children[0].Text != "后端" {
		t.Fatalf("get_map draft: unexpected tree %+v", draft.Tree.Root)
	}
	if draft.OpenQuestions != 1 || draft.NodeCount != 3 {
		t.Errorf("get_map draft: open_questions=%d node_count=%d", draft.OpenQuestions, draft.NodeCount)
	}

	var qs questionsOut
	callOK(t, cs, "list_questions", map[string]any{"map_id": mapID}, &qs)
	if qs.Source != "draft" || len(qs.Questions) != 1 || qs.Questions[0].NodeID != questionID || qs.Questions[0].Answered {
		t.Fatalf("list_questions: %+v", qs)
	}
	if len(qs.Questions[0].Options) != 2 || len(qs.Questions[0].Path) == 0 {
		t.Errorf("list_questions: options=%v path=%q", qs.Questions[0].Options, qs.Questions[0].Path)
	}

	var added struct {
		NodeIDs  []string `json:"node_ids"`
		DraftRev int      `json:"draft_rev"`
	}
	callOK(t, cs, "add_nodes", map[string]any{
		"map_id": mapID, "parent_id": backendID,
		"nodes": []any{map[string]any{"text": "API 网关"}},
	}, &added)
	if len(added.NodeIDs) != 1 || added.DraftRev <= draft.Map.OpenQuestions-1 && added.DraftRev < 1 {
		t.Fatalf("add_nodes: %+v", added)
	}
	gatewayID := added.NodeIDs[0]

	var updated struct {
		Node     mindmap.Node `json:"node"`
		DraftRev int          `json:"draft_rev"`
	}
	callOK(t, cs, "update_node", map[string]any{
		"map_id": mapID, "node_id": questionID, "answer": "SQLite", "note": "单机部署",
	}, &updated)
	if updated.Node.Answer != "SQLite" || updated.Node.Note != "单机部署" || updated.Node.Type != mindmap.TypeQuestion {
		t.Fatalf("update_node: %+v", updated.Node)
	}

	callOK(t, cs, "list_questions", map[string]any{"map_id": mapID, "status": "answered"}, &qs)
	if len(qs.Questions) != 1 || !qs.Questions[0].Answered || qs.Questions[0].Answer != "SQLite" {
		t.Fatalf("list_questions answered: %+v", qs)
	}
	callOK(t, cs, "list_questions", map[string]any{"map_id": mapID, "status": "open"}, &qs)
	if len(qs.Questions) != 0 {
		t.Fatalf("list_questions open: %+v", qs)
	}
	callOK(t, cs, "list_questions", map[string]any{"map_id": mapID, "status": "all"}, &qs)
	if len(qs.Questions) != 1 {
		t.Fatalf("list_questions all: %+v", qs)
	}

	callOK(t, cs, "move_node", map[string]any{
		"map_id": mapID, "node_id": gatewayID, "new_parent_id": created.RootNodeID, "index": 0,
	}, nil)
	callOK(t, cs, "get_map", map[string]any{"map_id": mapID, "include_draft": true}, &draft)
	if got := draft.Tree.Root.Children; len(got) != 2 || got[0].ID != gatewayID || got[1].ID != backendID {
		t.Fatalf("move_node: root children = %+v", got)
	}

	var pub publishOut
	callOK(t, cs, "publish_map", map[string]any{"map_id": mapID, "note": "首版"}, &pub)
	if pub.Version != "v1.0" || pub.OpenQuestions != 0 || pub.ProjectID != projectID {
		t.Fatalf("publish_map: %+v", pub)
	}
	if !strings.Contains(pub.ChangelogMD, "后端") || !strings.Contains(pub.NextStep, "clarify_url") {
		t.Errorf("publish_map: changelog=%q next_step=%q", pub.ChangelogMD, pub.NextStep)
	}
	if !strings.HasSuffix(pub.ClarifyURL, "/p/"+projectID+"/m/"+mapID) {
		t.Errorf("publish_map: clarify_url = %q", pub.ClarifyURL)
	}

	// The user answers nothing yet, adds a question and publishes v1.1.
	if _, _, err := svc.AddNodes(ctx, mapID, created.RootNodeID, []mindmap.NodeSpec{{Type: mindmap.TypeQuestion, Text: "部署在哪？"}}); err != nil {
		t.Fatalf("service add_nodes: %v", err)
	}
	if _, err := svc.Publish(ctx, mapID, "用户补充", "user"); err != nil {
		t.Fatalf("service publish: %v", err)
	}

	res := callOK(t, cs, "get_changes", map[string]any{"project_id": projectID, "since_version": "1.0"}, nil)
	if len(res.Content) != 2 {
		t.Fatalf("get_changes: %d content blocks, want 2", len(res.Content))
	}
	md := resultText(&mcp.CallToolResult{Content: res.Content[:1]})
	if !strings.Contains(md, "v1.1") || !strings.Contains(md, "部署在哪？") {
		t.Errorf("get_changes markdown: %s", md)
	}
	var changes changesOut
	if err := json.Unmarshal([]byte(resultText(&mcp.CallToolResult{Content: res.Content[1:]})), &changes); err != nil {
		t.Fatalf("get_changes json: %v", err)
	}
	if len(changes.Changes) != 1 || changes.Changes[0].MapID != mapID || len(changes.Changes[0].Revisions) != 1 {
		t.Fatalf("get_changes: %+v", changes)
	}
	mc := changes.Changes[0]
	if mc.Revisions[0].Version != "v1.1" || mc.ToVersion == nil || *mc.ToVersion != "v1.1" || mc.HasNewer || mc.Revisions[0].PublishedBy != "user" {
		t.Errorf("get_changes: %+v", mc)
	}
	revs, err := svc.ListRevisions(ctx, mapID)
	if err != nil {
		t.Fatalf("service list_revisions: %v", err)
	}
	if len(revs) != 2 || revs[0].Version != "v1.1" || revs[0].AckedAt == nil {
		t.Fatalf("revisions after get_changes: %+v", revs)
	}

	// Without since_version every map contributes its latest revision.
	res = callOK(t, cs, "get_changes", map[string]any{"project_id": projectID}, nil)
	changes = changesOut{}
	if err := json.Unmarshal([]byte(resultText(&mcp.CallToolResult{Content: res.Content[1:]})), &changes); err != nil {
		t.Fatalf("get_changes latest json: %v", err)
	}
	if len(changes.Changes) != 1 || len(changes.Changes[0].Revisions) != 1 || changes.Changes[0].Revisions[0].Version != "v1.1" {
		t.Fatalf("get_changes latest: %+v", changes)
	}

	// A published version is the default; markdown is readable and carries IDs
	// of open questions.
	callOK(t, cs, "get_map", map[string]any{"map_id": mapID}, &draft)
	if draft.Source != "published" || draft.Version != "v1.1" || draft.OpenQuestions != 1 || draft.NodeCount != 5 {
		t.Fatalf("get_map published: source=%q version=%q open=%d nodes=%d", draft.Source, draft.Version, draft.OpenQuestions, draft.NodeCount)
	}
	mdRes := callOK(t, cs, "get_map", map[string]any{"map_id": mapID, "format": "markdown"}, nil)
	md = resultText(mdRes)
	for _, want := range []string{"# 系统设计（版本 v1.1）", "部署在哪？", "待澄清问题"} {
		if !strings.Contains(md, want) {
			t.Errorf("get_map markdown missing %q:\n%s", want, md)
		}
	}
	callOK(t, cs, "get_map", map[string]any{"map_id": mapID, "version": "1.0"}, &draft)
	if draft.Source != "published" || draft.Version != "v1.0" || draft.OpenQuestions != 0 || draft.NodeCount != 4 {
		t.Fatalf("get_map v1.0: source=%q version=%q open=%d nodes=%d", draft.Source, draft.Version, draft.OpenQuestions, draft.NodeCount)
	}

	callOK(t, cs, "remove_node", map[string]any{"map_id": mapID, "node_id": gatewayID}, nil)
	callOK(t, cs, "get_map", map[string]any{"map_id": mapID, "include_draft": true}, &draft)
	if draft.NodeCount != 4 || draft.Map.NextVersion != "v1.2" {
		t.Fatalf("after remove_node: nodes=%d next=%q", draft.NodeCount, draft.Map.NextVersion)
	}

	var revisions struct {
		MapID     string                `json:"map_id"`
		Revisions []service.RevisionDTO `json:"revisions"`
	}
	callOK(t, cs, "list_revisions", map[string]any{"map_id": mapID}, &revisions)
	if len(revisions.Revisions) != 2 || revisions.Revisions[0].Version != "v1.1" || revisions.Revisions[1].Version != "v1.0" {
		t.Fatalf("list_revisions: %+v", revisions.Revisions)
	}

	var projects projectsOut
	callOK(t, cs, "list_projects", nil, &projects)
	if len(projects.Projects) != 1 || len(projects.Projects[0].Maps) != 1 {
		t.Fatalf("list_projects: %+v", projects)
	}
	p := projects.Projects[0]
	if p.ID != projectID || p.Maps[0].LatestVersion == nil || *p.Maps[0].LatestVersion != "v1.1" || p.OpenQuestions != 1 {
		t.Errorf("list_projects: %+v", p)
	}

	var detail service.ProjectDetail
	callOK(t, cs, "get_project", map[string]any{"project_id": projectID}, &detail)
	if detail.Project.ID != projectID || len(detail.Maps) != 1 || detail.Artifacts == nil {
		t.Errorf("get_project: %+v", detail)
	}
	var maps struct {
		ProjectID string           `json:"project_id"`
		Maps      []service.MapDTO `json:"maps"`
	}
	callOK(t, cs, "list_maps", map[string]any{"project_id": projectID}, &maps)
	if maps.ProjectID != projectID || len(maps.Maps) != 1 || maps.Maps[0].Title != "系统设计" {
		t.Errorf("list_maps: %+v", maps)
	}

	// Artifacts.
	zipData := zipBase64(t, map[string]string{
		"index.html": `<html><body><h1>架构图</h1><img src="a.png"></body></html>`,
		"a.png":      "png-bytes",
		"data.json":  `{"ok":true}`,
	})
	var art artifactOut
	callOK(t, cs, "publish_artifact", map[string]any{
		"project_id": projectID, "name": "系统架构图", "kind": "architecture",
		"description": "首版架构图", "note": "v1",
		"source": map[string]any{"content_base64": zipData},
	}, &art)
	if !art.Created || art.Version.Version != 1 || art.Artifact.LatestVersion == nil || *art.Artifact.LatestVersion != 1 {
		t.Fatalf("publish_artifact: %+v", art)
	}
	if !strings.Contains(art.RenderURL, "/a/"+art.Artifact.ID+"/1/") {
		t.Errorf("publish_artifact: render_url = %q", art.RenderURL)
	}
	callOK(t, cs, "publish_artifact", map[string]any{
		"project_id": projectID, "name": "系统架构图", "kind": "architecture",
		"source": map[string]any{"content_base64": zipData},
	}, &art)
	if art.Created || art.Version.Version != 2 {
		t.Fatalf("publish_artifact second version: %+v", art)
	}

	var list struct {
		Artifacts []service.ArtifactDTO `json:"artifacts"`
	}
	callOK(t, cs, "list_artifacts", map[string]any{"project_id": projectID}, &list)
	if len(list.Artifacts) != 1 || list.Artifacts[0].VersionCount != 2 {
		t.Fatalf("list_artifacts: %+v", list.Artifacts)
	}

	var got struct {
		Artifact  service.ArtifactDTO        `json:"artifact"`
		Version   service.ArtifactVersionDTO `json:"version"`
		Versions  []map[string]any           `json:"versions"`
		RenderURL string                     `json:"render_url"`
	}
	callOK(t, cs, "get_artifact", map[string]any{"artifact_id": art.Artifact.ID, "version": 1}, &got)
	if got.Version.Version != 1 || len(got.Version.Files) != 3 || len(got.Versions) != 2 || got.RenderURL == "" {
		t.Fatalf("get_artifact: %+v", got)
	}

	// The signed render URL serves the entry file through the service.
	u, err := url.Parse(got.RenderURL)
	if err != nil {
		t.Fatalf("parse render url: %v", err)
	}
	parts := strings.SplitN(strings.TrimPrefix(u.Path, "/a/"), "/", 4)
	if len(parts) != 4 {
		t.Fatalf("render path = %q", u.Path)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, u.Path, nil)
	if err := svc.ServeRender(rec, req, parts[0], 1, parts[2], parts[3]); err != nil {
		t.Fatalf("serve render: %v", err)
	}
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "架构图") {
		t.Fatalf("serve render: status=%d body=%q", rec.Code, rec.Body.String())
	}
}

func TestToolErrors(t *testing.T) {
	svc, _ := newService(t)
	cs := connect(t, svc)

	var proj projectOut
	callOK(t, cs, "create_project", map[string]any{"name": "错误用例"}, &proj)
	var created createMapOut
	callOK(t, cs, "create_map", map[string]any{"project_id": proj.Project.ID, "title": "导图"}, &created)
	mapID := created.MapID

	if msg := callErr(t, cs, "get_map", map[string]any{"map_id": "map_missing"}); !strings.Contains(msg, "导图不存在") {
		t.Errorf("get_map unknown id: %q", msg)
	}
	if msg := callErr(t, cs, "get_map", map[string]any{"map_id": mapID, "format": "xml"}); !strings.Contains(msg, "format") {
		t.Errorf("get_map bad format: %q", msg)
	}
	if msg := callErr(t, cs, "get_map", map[string]any{"map_id": mapID, "version": "9.9"}); !strings.Contains(msg, "不存在") {
		t.Errorf("get_map unknown version: %q", msg)
	}
	if msg := callErr(t, cs, "add_nodes", map[string]any{
		"map_id": mapID, "parent_id": created.RootNodeID,
		"nodes": []any{map[string]any{"text": "x", "type": "bogus"}},
	}); !strings.Contains(msg, "bogus") {
		t.Errorf("add_nodes bad type: %q", msg)
	}
	if msg := callErr(t, cs, "add_nodes", map[string]any{
		"map_id": mapID, "parent_id": created.RootNodeID,
		"nodes": []any{map[string]any{"type": "topic"}},
	}); !strings.Contains(msg, "text") {
		t.Errorf("add_nodes missing text: %q", msg)
	}
	if msg := callErr(t, cs, "add_nodes", map[string]any{
		"map_id": mapID, "parent_id": "n_missing", "nodes": []any{map[string]any{"text": "x"}},
	}); !strings.Contains(msg, "节点不存在") {
		t.Errorf("add_nodes unknown parent: %q", msg)
	}
	if msg := callErr(t, cs, "update_node", map[string]any{"map_id": mapID, "node_id": "n_missing", "text": "x"}); !strings.Contains(msg, "节点不存在") {
		t.Errorf("update_node unknown node: %q", msg)
	}
	if msg := callErr(t, cs, "remove_node", map[string]any{"map_id": mapID, "node_id": created.RootNodeID}); msg == "" {
		t.Error("remove_node root: expected an error")
	}
	if msg := callErr(t, cs, "move_node", map[string]any{"map_id": mapID, "node_id": created.RootNodeID, "new_parent_id": created.RootNodeID}); msg == "" {
		t.Error("move_node onto itself: expected an error")
	}
	if msg := callErr(t, cs, "list_questions", map[string]any{"map_id": mapID, "status": "maybe"}); !strings.Contains(msg, "status") {
		t.Errorf("list_questions bad status: %q", msg)
	}
	if msg := callErr(t, cs, "get_changes", map[string]any{"project_id": proj.Project.ID, "since_version": "abc"}); !strings.Contains(msg, "版本号") {
		t.Errorf("get_changes bad version: %q", msg)
	}
	if msg := callErr(t, cs, "get_changes", map[string]any{"project_id": "prj_missing"}); !strings.Contains(msg, "项目不存在") {
		t.Errorf("get_changes unknown project: %q", msg)
	}
	if msg := callErr(t, cs, "publish_artifact", map[string]any{"project_id": proj.Project.ID, "name": "x", "source": map[string]any{}}); msg == "" {
		t.Error("publish_artifact without source: expected an error")
	}
	if msg := callErr(t, cs, "publish_artifact", map[string]any{
		"project_id": proj.Project.ID, "name": "x", "source": map[string]any{"file_path": "/etc/passwd"},
	}); msg == "" {
		t.Error("publish_artifact outside allowed roots: expected an error")
	}
	if msg := callErr(t, cs, "create_project", map[string]any{"name": "  "}); !strings.Contains(msg, "不能为空") {
		t.Errorf("create_project empty name: %q", msg)
	}
	if _, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "no_such_tool", Arguments: map[string]any{}}); err == nil {
		t.Error("unknown tool: expected a protocol error")
	}
}

type headerTransport struct {
	header http.Header
	base   http.RoundTripper
}

func (h headerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	for k, vs := range h.header {
		for _, v := range vs {
			r.Header.Add(k, v)
		}
	}
	return h.base.RoundTrip(r)
}

func postMCP(t *testing.T, endpoint string, header http.Header) (int, string) {
	t.Helper()
	body := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"probe","version":"1"}}}`
	req, err := http.NewRequest(http.MethodPost, endpoint, strings.NewReader(body))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	for k, vs := range header {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("post %s: %v", endpoint, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(data)
}

func TestHandlerAuth(t *testing.T) {
	ctx := context.Background()
	svc, boot := newService(t)
	// Registered before the client sessions so that, in LIFO order, the
	// sessions (and their long-lived SSE streams) close before the server.
	ts := httptest.NewServer(mcpapi.Handler(svc, "test"))
	t.Cleanup(ts.Close)
	endpoint := ts.URL + "/mcp"

	if code, body := postMCP(t, endpoint, nil); code != http.StatusUnauthorized || !strings.Contains(body, "缺少访问令牌") {
		t.Fatalf("no token: status=%d body=%s", code, body)
	}
	if code, body := postMCP(t, endpoint, http.Header{"Authorization": {"Bearer wrong-token"}}); code != http.StatusUnauthorized || !strings.Contains(body, "无效") {
		t.Fatalf("wrong token: status=%d body=%s", code, body)
	}
	if code, body := postMCP(t, endpoint, http.Header{"Authorization": {"Basic " + boot.Token}}); code != http.StatusUnauthorized {
		t.Fatalf("wrong scheme: status=%d body=%s", code, body)
	}

	connectWith := func(transport *mcp.StreamableClientTransport) *mcp.ClientSession {
		t.Helper()
		client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1"}, nil)
		cs, err := client.Connect(ctx, transport, nil)
		if err != nil {
			t.Fatalf("client connect: %v", err)
		}
		t.Cleanup(func() { _ = cs.Close() })
		return cs
	}

	headerClient := &http.Client{Transport: headerTransport{
		header: http.Header{"Authorization": {"Bearer " + boot.Token}},
		base:   http.DefaultTransport,
	}}
	cs := connectWith(&mcp.StreamableClientTransport{Endpoint: endpoint, HTTPClient: headerClient})
	lt, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("list tools with header token: %v", err)
	}
	if len(lt.Tools) != len(wantTools) {
		t.Fatalf("listed %d tools, want %d", len(lt.Tools), len(wantTools))
	}
	if got := cs.InitializeResult().ServerInfo; got == nil || got.Name != mcpapi.ServerName {
		t.Errorf("server info = %+v", got)
	}

	queryClient := connectWith(&mcp.StreamableClientTransport{Endpoint: endpoint + "?token=" + url.QueryEscape(boot.Token)})
	if _, err := queryClient.ListTools(ctx, nil); err != nil {
		t.Fatalf("list tools with query token: %v", err)
	}

	// A revoked token stops working immediately.
	tokens, err := svc.ListTokens(ctx)
	if err != nil {
		t.Fatalf("list tokens: %v", err)
	}
	if len(tokens) != 1 {
		t.Fatalf("tokens = %+v", tokens)
	}
	if err := svc.RevokeToken(ctx, tokens[0].ID); err != nil {
		t.Fatalf("revoke token: %v", err)
	}
	if code, body := postMCP(t, endpoint, http.Header{"Authorization": {"Bearer " + boot.Token}}); code != http.StatusUnauthorized {
		t.Fatalf("revoked token: status=%d body=%s", code, body)
	}
}

// Links handed to the user must use the address the agent used to reach the
// MCP endpoint, not the server's loopback default.
func TestLinksFollowRequestHost(t *testing.T) {
	ctx := context.Background()
	svc, boot := newService(t)
	ts := httptest.NewServer(mcpapi.Handler(svc, "test"))
	t.Cleanup(ts.Close)

	connectWith := func(header http.Header) *mcp.ClientSession {
		t.Helper()
		client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1"}, nil)
		cs, err := client.Connect(ctx, &mcp.StreamableClientTransport{
			Endpoint:   ts.URL + "/mcp",
			HTTPClient: &http.Client{Transport: headerTransport{header: header, base: http.DefaultTransport}},
		}, nil)
		if err != nil {
			t.Fatalf("client connect: %v", err)
		}
		t.Cleanup(func() { _ = cs.Close() })
		return cs
	}
	auth := http.Header{"Authorization": {"Bearer " + boot.Token}}

	cs := connectWith(auth)
	var proj projectOut
	callOK(t, cs, "create_project", map[string]any{"name": "链接测试"}, &proj)
	projectID := proj.Project.ID
	var created struct {
		MapID      string `json:"map_id"`
		ClarifyURL string `json:"clarify_url"`
	}
	callOK(t, cs, "create_map", map[string]any{"project_id": projectID, "title": "链接"}, &created)
	var pub struct {
		ClarifyURL string `json:"clarify_url"`
	}
	callOK(t, cs, "publish_map", map[string]any{"map_id": created.MapID}, &pub)
	var art struct {
		Artifact  service.ArtifactDTO `json:"artifact"`
		RenderURL string              `json:"render_url"`
	}
	callOK(t, cs, "publish_artifact", map[string]any{
		"project_id": projectID, "name": "链接产物",
		"source": map[string]any{"content_base64": zipBase64(t, map[string]string{"index.html": "<h1>ok</h1>"})},
	}, &art)
	var got struct {
		RenderURL string `json:"render_url"`
	}
	callOK(t, cs, "get_artifact", map[string]any{"artifact_id": art.Artifact.ID}, &got)

	for name, link := range map[string]string{
		"create_map.clarify_url":      created.ClarifyURL,
		"publish_map.clarify_url":     pub.ClarifyURL,
		"publish_artifact.render_url": art.RenderURL,
		"get_artifact.render_url":     got.RenderURL,
	} {
		if !strings.HasPrefix(link, ts.URL+"/") {
			t.Errorf("%s = %q, want prefix %q", name, link, ts.URL+"/")
		}
	}

	// Behind a reverse proxy the forwarded host and scheme win.
	proxy := connectWith(http.Header{
		"Authorization":     auth["Authorization"],
		"X-Forwarded-Host":  {"dev.example.com"},
		"X-Forwarded-Proto": {"https"},
	})
	var proxied struct {
		MapID      string `json:"map_id"`
		ClarifyURL string `json:"clarify_url"`
	}
	callOK(t, proxy, "create_map", map[string]any{"project_id": projectID, "title": "代理"}, &proxied)
	if want := "https://dev.example.com/p/" + projectID + "/m/" + proxied.MapID; proxied.ClarifyURL != want {
		t.Errorf("forwarded clarify_url = %q, want %q", proxied.ClarifyURL, want)
	}

	// A forged forwarded host that is not a plain host is ignored.
	forged := connectWith(http.Header{
		"Authorization":    auth["Authorization"],
		"X-Forwarded-Host": {"evil.example.com/redirect"},
	})
	var forgedOut struct {
		MapID      string `json:"map_id"`
		ClarifyURL string `json:"clarify_url"`
	}
	callOK(t, forged, "create_map", map[string]any{"project_id": projectID, "title": "伪造"}, &forgedOut)
	if !strings.HasPrefix(forgedOut.ClarifyURL, ts.URL+"/") {
		t.Errorf("forged host must be ignored: clarify_url = %q", forgedOut.ClarifyURL)
	}
}
