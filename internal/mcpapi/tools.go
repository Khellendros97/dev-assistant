package mcpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"dev-assistant/internal/apperr"
	"dev-assistant/internal/mindmap"
	"dev-assistant/internal/service"
)

type handlers struct {
	svc *service.Service
}

// base returns the public origin used for links handed to the user. It follows
// the address the agent used to reach the MCP endpoint, so a remote agent never
// receives links to the server's own loopback address.
func (h *handlers) base(ctx context.Context) string {
	if origin, ok := ctx.Value(baseKey{}).(string); ok && origin != "" {
		return origin
	}
	return strings.TrimSuffix(h.svc.DefaultEndpoint(), "/mcp")
}

func (h *handlers) clarifyURL(ctx context.Context, projectID, mapID string) string {
	return fmt.Sprintf("%s/p/%s/m/%s", h.base(ctx), projectID, mapID)
}

func text(s string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}}
}

func jsonResult(v any) (*mcp.CallToolResult, any, error) {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, nil, apperr.Internal(err)
	}
	return text(string(data)), nil, nil
}

type emptyInput struct{}

type projectBrief struct {
	ID               string     `json:"id"`
	Name             string     `json:"name"`
	Description      string     `json:"description,omitempty"`
	Maps             []mapBrief `json:"maps"`
	OpenQuestions    int        `json:"open_questions"`
	UnackedRevisions int        `json:"unacked_revisions"`
	Artifacts        int        `json:"artifacts"`
}

type mapBrief struct {
	ID            string  `json:"id"`
	Major         int     `json:"major"`
	Title         string  `json:"title"`
	LatestVersion *string `json:"latest_version"`
}

func (h *handlers) listProjects(ctx context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, any, error) {
	projects, err := h.svc.ListProjects(ctx)
	if err != nil {
		return nil, nil, err
	}
	projects, err = visibleProjects(ctx, h.svc, projects)
	if err != nil {
		return nil, nil, err
	}
	out := make([]projectBrief, 0, len(projects))
	for _, p := range projects {
		maps, err := h.svc.ListMaps(ctx, p.ID)
		if err != nil {
			return nil, nil, err
		}
		briefs := make([]mapBrief, 0, len(maps))
		for _, m := range maps {
			briefs = append(briefs, mapBrief{ID: m.ID, Major: m.Major, Title: m.Title, LatestVersion: m.LatestVersion})
		}
		out = append(out, projectBrief{
			ID: p.ID, Name: p.Name, Description: p.Description, Maps: briefs,
			OpenQuestions: p.OpenQuestions, UnackedRevisions: p.UnackedRevisions, Artifacts: p.ArtifactCount,
		})
	}
	return jsonResult(map[string]any{"projects": out})
}

type createProjectInput struct {
	Name        string `json:"name" jsonschema:"项目名称"`
	Description string `json:"description,omitempty" jsonschema:"项目简介，可省略"`
}

func (h *handlers) createProject(ctx context.Context, _ *mcp.CallToolRequest, in createProjectInput) (*mcp.CallToolResult, any, error) {
	if restricted(ctx) {
		return nil, nil, apperr.Forbidden("协作链接令牌不能创建项目，只能在链接覆盖的项目内工作")
	}
	p, err := h.svc.CreateProject(ctx, service.ProjectInput{Name: in.Name, Description: in.Description})
	if err != nil {
		return nil, nil, err
	}
	return jsonResult(map[string]any{"project": p})
}

type projectIDInput struct {
	ProjectID string `json:"project_id" jsonschema:"项目 ID"`
}

func (h *handlers) getProject(ctx context.Context, _ *mcp.CallToolRequest, in projectIDInput) (*mcp.CallToolResult, any, error) {
	if err := checkProject(ctx, h.svc, in.ProjectID); err != nil {
		return nil, nil, err
	}
	detail, err := h.svc.GetProject(ctx, in.ProjectID)
	if err != nil {
		return nil, nil, err
	}
	return jsonResult(detail)
}

func (h *handlers) listMaps(ctx context.Context, _ *mcp.CallToolRequest, in projectIDInput) (*mcp.CallToolResult, any, error) {
	if err := checkProject(ctx, h.svc, in.ProjectID); err != nil {
		return nil, nil, err
	}
	maps, err := h.svc.ListMaps(ctx, in.ProjectID)
	if err != nil {
		return nil, nil, err
	}
	return jsonResult(map[string]any{"project_id": in.ProjectID, "maps": maps})
}

type createMapInput struct {
	ProjectID string             `json:"project_id"`
	Title     string             `json:"title,omitempty" jsonschema:"导图标题，可省略或留空；留空时继承项目标题"`
	RootText  string             `json:"root_text,omitempty"`
	Nodes     []mindmap.NodeSpec `json:"nodes,omitempty"`
}

func (h *handlers) createMap(ctx context.Context, _ *mcp.CallToolRequest, in createMapInput) (*mcp.CallToolResult, any, error) {
	if err := checkProject(ctx, h.svc, in.ProjectID); err != nil {
		return nil, nil, err
	}
	dto, err := h.svc.CreateMap(ctx, in.ProjectID, service.CreateMapInput{Title: in.Title, RootText: in.RootText})
	if err != nil {
		return nil, nil, err
	}
	view, err := h.svc.GetMap(ctx, dto.ID)
	if err != nil {
		return nil, nil, err
	}
	if view.Draft == nil || view.Draft.Root == nil {
		return nil, nil, apperr.Internal(errors.New("新导图缺少根节点"))
	}
	out := map[string]any{
		"map_id":       dto.ID,
		"project_id":   in.ProjectID,
		"title":        view.Map.Title,
		"version":      nil,
		"published":    false,
		"root_node_id": view.Draft.Root.ID,
	}
	// A collaborator already holds the link, and the server keeps only its
	// hash, so the URL cannot be handed out again.
	if !restricted(ctx) {
		out["clarify_url"] = h.clarifyURL(ctx, in.ProjectID, dto.ID)
	}
	if len(in.Nodes) > 0 {
		ids, _, err := h.svc.AddNodes(ctx, dto.ID, view.Draft.Root.ID, in.Nodes)
		if err != nil {
			out["warning"] = "导图已创建，但初始节点添加失败：" + apperr.Message(err) + "。可用 add_nodes 继续补充。"
		} else {
			out["node_ids"] = ids
		}
	}
	return jsonResult(out)
}

type getMapInput struct {
	MapID        string `json:"map_id" jsonschema:"导图 ID"`
	Version      string `json:"version,omitempty" jsonschema:"指定已发布版本，如 1.2 或 v1.2；省略则取最新已发布版本"`
	IncludeDraft bool   `json:"include_draft,omitempty" jsonschema:"为 true 时返回当前草稿，而不是已发布版本"`
	Format       string `json:"format,omitempty" jsonschema:"tree（默认，返回带节点 ID 的完整 JSON 树）或 markdown（便于阅读的缩进列表）"`
}

func (h *handlers) getMap(ctx context.Context, _ *mcp.CallToolRequest, in getMapInput) (*mcp.CallToolResult, any, error) {
	if err := checkMap(ctx, h.svc, in.MapID); err != nil {
		return nil, nil, err
	}
	view, err := h.svc.GetMap(ctx, in.MapID)
	if err != nil {
		return nil, nil, err
	}
	if view.Draft == nil {
		return nil, nil, apperr.Internal(errors.New("导图草稿缺失"))
	}
	tree := view.Draft
	source, version := "draft", ""
	if !in.IncludeDraft {
		minor := -1
		switch {
		case strings.TrimSpace(in.Version) != "":
			v, err := service.ParseVersion(in.Version)
			if err != nil {
				return nil, nil, err
			}
			minor = v.Minor
		case view.Latest != nil:
			minor = view.Latest.Minor
		}
		if minor >= 0 {
			detail, err := h.svc.GetRevision(ctx, in.MapID, minor)
			if err != nil {
				return nil, nil, err
			}
			if detail.Snapshot == nil {
				return nil, nil, apperr.Internal(errors.New("版本快照缺失"))
			}
			tree, source, version = detail.Snapshot, "published", detail.Revision.Version
		}
	}

	switch strings.ToLower(strings.TrimSpace(in.Format)) {
	case "", "tree":
		return jsonResult(map[string]any{
			"map":            view.Map,
			"source":         source,
			"version":        version,
			"tree":           tree,
			"node_count":     tree.CountNodes(),
			"open_questions": tree.OpenQuestionCount(),
		})
	case "markdown":
		label := "草稿"
		if source == "published" {
			label = "版本 " + version
		}
		var b strings.Builder
		fmt.Fprintf(&b, "# %s（%s）\n\n", view.Map.Title, label)
		b.WriteString(mindmap.Outline(tree))
		if qs := tree.OpenQuestions(); len(qs) > 0 {
			b.WriteString("\n待澄清问题（node_id 用于 update_node 填写答案）：\n")
			for _, q := range qs {
				fmt.Fprintf(&b, "- %s：%s（路径：%s）\n", q.NodeID, q.Text, q.Path)
			}
		}
		return text(b.String()), nil, nil
	default:
		return nil, nil, apperr.BadRequest("format 只能是 tree 或 markdown")
	}
}

type addNodesInput struct {
	MapID    string             `json:"map_id"`
	ParentID string             `json:"parent_id"`
	Nodes    []mindmap.NodeSpec `json:"nodes"`
}

func (h *handlers) addNodes(ctx context.Context, _ *mcp.CallToolRequest, in addNodesInput) (*mcp.CallToolResult, any, error) {
	if err := checkMap(ctx, h.svc, in.MapID); err != nil {
		return nil, nil, err
	}
	ids, rev, err := h.svc.AddNodes(ctx, in.MapID, in.ParentID, in.Nodes)
	if err != nil {
		return nil, nil, err
	}
	return jsonResult(map[string]any{
		"node_ids":  ids,
		"draft_rev": rev,
		"note":      "node_ids 的顺序与输入一致：按 nodes 顺序，每个节点自身在前、其子节点紧随其后。",
	})
}

type updateNodeInput struct {
	MapID   string    `json:"map_id" jsonschema:"导图 ID"`
	NodeID  string    `json:"node_id" jsonschema:"节点 ID"`
	Text    *string   `json:"text,omitempty" jsonschema:"新的节点文字"`
	Type    *string   `json:"type,omitempty" jsonschema:"新的节点类型：topic、question、decision 或 note"`
	Note    *string   `json:"note,omitempty" jsonschema:"新的备注；传空字符串可清除"`
	Options *[]string `json:"options,omitempty" jsonschema:"新的建议答案（仅 question）；传空数组可清除"`
	Answer  *string   `json:"answer,omitempty" jsonschema:"问题的回答（仅 question）；传空字符串表示未回答"`
}

func (h *handlers) updateNode(ctx context.Context, _ *mcp.CallToolRequest, in updateNodeInput) (*mcp.CallToolResult, any, error) {
	if err := checkMap(ctx, h.svc, in.MapID); err != nil {
		return nil, nil, err
	}
	patch := mindmap.NodePatch{Text: in.Text, Note: in.Note, Options: in.Options, Answer: in.Answer}
	if in.Type != nil {
		t := mindmap.NodeType(strings.TrimSpace(*in.Type))
		patch.Type = &t
	}
	node, rev, err := h.svc.UpdateNode(ctx, in.MapID, in.NodeID, patch)
	if err != nil {
		return nil, nil, err
	}
	return jsonResult(map[string]any{"node": node, "draft_rev": rev})
}

type moveNodeInput struct {
	MapID       string `json:"map_id" jsonschema:"导图 ID"`
	NodeID      string `json:"node_id" jsonschema:"要移动的节点 ID"`
	NewParentID string `json:"new_parent_id" jsonschema:"新的父节点 ID"`
	Index       *int   `json:"index,omitempty" jsonschema:"在兄弟节点中的位置（从 0 开始），省略则放到末尾"`
}

func (h *handlers) moveNode(ctx context.Context, _ *mcp.CallToolRequest, in moveNodeInput) (*mcp.CallToolResult, any, error) {
	if err := checkMap(ctx, h.svc, in.MapID); err != nil {
		return nil, nil, err
	}
	rev, err := h.svc.MoveNode(ctx, in.MapID, in.NodeID, in.NewParentID, in.Index)
	if err != nil {
		return nil, nil, err
	}
	return jsonResult(map[string]any{"draft_rev": rev})
}

type removeNodeInput struct {
	MapID  string `json:"map_id" jsonschema:"导图 ID"`
	NodeID string `json:"node_id" jsonschema:"要删除的节点 ID（连同全部子节点）"`
}

func (h *handlers) removeNode(ctx context.Context, _ *mcp.CallToolRequest, in removeNodeInput) (*mcp.CallToolResult, any, error) {
	if err := checkMap(ctx, h.svc, in.MapID); err != nil {
		return nil, nil, err
	}
	rev, err := h.svc.RemoveNode(ctx, in.MapID, in.NodeID)
	if err != nil {
		return nil, nil, err
	}
	return jsonResult(map[string]any{"draft_rev": rev})
}

type listQuestionsInput struct {
	MapID  string `json:"map_id" jsonschema:"导图 ID"`
	Status string `json:"status,omitempty" jsonschema:"open（默认，仅未回答）、answered（仅已回答）或 all"`
}

func (h *handlers) listQuestions(ctx context.Context, _ *mcp.CallToolRequest, in listQuestionsInput) (*mcp.CallToolResult, any, error) {
	if err := checkMap(ctx, h.svc, in.MapID); err != nil {
		return nil, nil, err
	}
	view, err := h.svc.GetMap(ctx, in.MapID)
	if err != nil {
		return nil, nil, err
	}
	if view.Draft == nil {
		return nil, nil, apperr.Internal(errors.New("导图草稿缺失"))
	}
	all := view.Draft.Questions()
	status := strings.ToLower(strings.TrimSpace(in.Status))
	out := make([]mindmap.Question, 0, len(all))
	switch status {
	case "", "open":
		for _, q := range all {
			if !q.Answered {
				out = append(out, q)
			}
		}
	case "answered":
		for _, q := range all {
			if q.Answered {
				out = append(out, q)
			}
		}
	case "all":
		out = append(out, all...)
	default:
		return nil, nil, apperr.BadRequest("status 只能是 open、answered 或 all")
	}
	return jsonResult(map[string]any{"map_id": in.MapID, "source": "draft", "questions": out})
}

type publishMapInput struct {
	MapID string `json:"map_id" jsonschema:"导图 ID"`
	Note  string `json:"note,omitempty" jsonschema:"版本备注，可省略"`
}

func (h *handlers) publishMap(ctx context.Context, _ *mcp.CallToolRequest, in publishMapInput) (*mcp.CallToolResult, any, error) {
	if err := checkMap(ctx, h.svc, in.MapID); err != nil {
		return nil, nil, err
	}
	view, err := h.svc.GetMap(ctx, in.MapID)
	if err != nil {
		return nil, nil, err
	}
	res, err := h.svc.Publish(ctx, in.MapID, in.Note, "agent")
	if err != nil {
		return nil, nil, err
	}
	out := map[string]any{
		"map_id":         in.MapID,
		"project_id":     view.Map.ProjectID,
		"version":        res.Revision.Version,
		"published_at":   res.Revision.PublishedAt,
		"changelog_md":   res.Revision.ChangelogMD,
		"open_questions": res.OpenQuestions,
	}
	// The link a collaborator works through is not recoverable from the
	// server, so a collaboration token gets no clarify_url to hand out.
	if !restricted(ctx) {
		out["clarify_url"] = h.clarifyURL(ctx, view.Map.ProjectID, in.MapID)
		out["next_step"] = "把 clarify_url 发给用户，请其查看变更并回答待澄清的问题。"
	}
	return jsonResult(out)
}

type mapIDInput struct {
	MapID string `json:"map_id" jsonschema:"导图 ID"`
}

func (h *handlers) listRevisions(ctx context.Context, _ *mcp.CallToolRequest, in mapIDInput) (*mcp.CallToolResult, any, error) {
	if err := checkMap(ctx, h.svc, in.MapID); err != nil {
		return nil, nil, err
	}
	revisions, err := h.svc.ListRevisions(ctx, in.MapID)
	if err != nil {
		return nil, nil, err
	}
	return jsonResult(map[string]any{"map_id": in.MapID, "revisions": revisions})
}

type getChangesInput struct {
	ProjectID    string `json:"project_id" jsonschema:"项目 ID"`
	MapID        string `json:"map_id,omitempty" jsonschema:"导图 ID；省略则覆盖项目下每张已发布的导图"`
	SinceVersion string `json:"since_version,omitempty" jsonschema:"从该版本之后开始，如 1.0 或 v1.0；省略则每张导图只返回最新一个版本"`
}

func (h *handlers) getChanges(ctx context.Context, _ *mcp.CallToolRequest, in getChangesInput) (*mcp.CallToolResult, any, error) {
	if err := checkProject(ctx, h.svc, in.ProjectID); err != nil {
		return nil, nil, err
	}
	var since *service.Version
	if s := strings.TrimSpace(in.SinceVersion); s != "" {
		v, err := service.ParseVersion(s)
		if err != nil {
			return nil, nil, err
		}
		since = &v
	}
	changes, err := h.svc.AgentChanges(ctx, in.ProjectID, in.MapID, since)
	if err != nil {
		return nil, nil, err
	}
	var b strings.Builder
	if len(changes) == 0 {
		b.WriteString("没有已发布的版本。")
	}
	for _, mc := range changes {
		fmt.Fprintf(&b, "## %s（map_id：%s）\n\n", mc.Title, mc.MapID)
		if len(mc.Revisions) == 0 {
			b.WriteString("该版本之后没有新的发布。\n\n")
			continue
		}
		for _, r := range mc.Revisions {
			fmt.Fprintf(&b, "### 版本 %s（%s，发布者：%s）\n\n%s\n\n", r.Version, r.PublishedAt.Format(time.RFC3339), r.PublishedBy, r.ChangelogMD)
		}
	}
	data, err := json.MarshalIndent(map[string]any{"changes": changes}, "", "  ")
	if err != nil {
		return nil, nil, apperr.Internal(err)
	}
	return &mcp.CallToolResult{Content: []mcp.Content{
		&mcp.TextContent{Text: strings.TrimSpace(b.String())},
		&mcp.TextContent{Text: string(data)},
	}}, nil, nil
}

type artifactSourceInput struct {
	FilePath      string `json:"file_path,omitempty" jsonschema:"服务器本地 zip 文件路径（需在允许的目录内）"`
	URL           string `json:"url,omitempty" jsonschema:"zip 包的 http/https 地址"`
	ContentBase64 string `json:"content_base64,omitempty" jsonschema:"zip 内容的 base64"`
}

type publishArtifactInput struct {
	ProjectID   string              `json:"project_id" jsonschema:"项目 ID"`
	Name        string              `json:"name,omitempty" jsonschema:"产物名称，可留空；留空时继承项目标题；同名同 kind 的产物会新增一个版本"`
	Kind        string              `json:"kind,omitempty" jsonschema:"产物类别，如 architecture、flowchart、doc；须匹配 ^[a-z0-9][a-z0-9_-]{0,31}$（首字符为小写字母或数字，总长不超过 32），默认 architecture"`
	Description string              `json:"description,omitempty" jsonschema:"产物说明，可省略"`
	Note        string              `json:"note,omitempty" jsonschema:"版本备注，可省略"`
	Entry       string              `json:"entry,omitempty" jsonschema:"入口文件（包内相对路径，如 index.html）；省略时自动探测 index.html"`
	Source      artifactSourceInput `json:"source" jsonschema:"zip 包来源，三选一"`
}

func (h *handlers) publishArtifact(ctx context.Context, _ *mcp.CallToolRequest, in publishArtifactInput) (*mcp.CallToolResult, any, error) {
	if err := checkProject(ctx, h.svc, in.ProjectID); err != nil {
		return nil, nil, err
	}
	res, err := h.svc.PublishArtifact(ctx, service.PublishArtifactInput{
		ProjectID:   in.ProjectID,
		Name:        in.Name,
		Kind:        in.Kind,
		Description: in.Description,
		Note:        in.Note,
		Entry:       in.Entry,
		Source: service.ArtifactSource{
			FilePath:      in.Source.FilePath,
			URL:           in.Source.URL,
			ContentBase64: in.Source.ContentBase64,
		},
		PublishedBy: "agent",
		Base:        h.base(ctx),
	})
	if err != nil {
		return nil, nil, err
	}
	return jsonResult(map[string]any{
		"artifact":          res.Artifact,
		"version":           res.Version,
		"render_url":        res.RenderURL,
		"render_expires_at": res.RenderExpiresAt,
		"created":           res.Created,
		"next_step":         "把 render_url 发给用户，用户可在浏览器中查看渲染结果。",
	})
}

func (h *handlers) listArtifacts(ctx context.Context, _ *mcp.CallToolRequest, in projectIDInput) (*mcp.CallToolResult, any, error) {
	if err := checkProject(ctx, h.svc, in.ProjectID); err != nil {
		return nil, nil, err
	}
	list, err := h.svc.ListArtifacts(ctx, in.ProjectID)
	if err != nil {
		return nil, nil, err
	}
	return jsonResult(map[string]any{"project_id": in.ProjectID, "artifacts": list})
}

type getArtifactInput struct {
	ArtifactID string `json:"artifact_id" jsonschema:"产物 ID"`
	Version    *int   `json:"version,omitempty" jsonschema:"版本号；省略则取最新版本"`
}

func (h *handlers) getArtifact(ctx context.Context, _ *mcp.CallToolRequest, in getArtifactInput) (*mcp.CallToolResult, any, error) {
	if err := checkArtifact(ctx, h.svc, in.ArtifactID); err != nil {
		return nil, nil, err
	}
	view, err := h.svc.GetArtifact(ctx, in.ArtifactID)
	if err != nil {
		return nil, nil, err
	}
	if len(view.Versions) == 0 {
		return nil, nil, apperr.NotFound("产物还没有任何版本")
	}
	chosen := view.Versions[0]
	if in.Version != nil {
		found := false
		for _, v := range view.Versions {
			if v.Version == *in.Version {
				chosen, found = v, true
				break
			}
		}
		if !found {
			return nil, nil, apperr.NotFound("产物版本不存在：v%d", *in.Version)
		}
	}
	link, exp, err := h.svc.RenderURL(ctx, in.ArtifactID, chosen.Version, h.base(ctx))
	if err != nil {
		return nil, nil, err
	}
	versions := make([]map[string]any, 0, len(view.Versions))
	for _, v := range view.Versions {
		versions = append(versions, map[string]any{
			"version":      v.Version,
			"note":         v.Note,
			"published_by": v.PublishedBy,
			"published_at": v.PublishedAt,
		})
	}
	return jsonResult(map[string]any{
		"artifact":          view.Artifact,
		"version":           chosen,
		"versions":          versions,
		"render_url":        link,
		"render_expires_at": exp,
	})
}
