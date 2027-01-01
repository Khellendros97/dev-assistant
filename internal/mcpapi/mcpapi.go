// Package mcpapi exposes the application service to coding agents as an MCP
// server over Streamable HTTP.
package mcpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"dev-assistant/internal/apperr"
	"dev-assistant/internal/service"
)

// ServerName is the MCP server name reported to clients.
const ServerName = "dev-assistant"

const instructions = `开发助手：管理项目、思维导图和产物包。

典型流程：create_project → create_map → add_nodes / update_node / move_node / remove_node → publish_map → 把 clarify_url 发给用户。
用户回答问题并发布新版本后，用 get_changes 读取变更记录。
节点 ID 可通过 get_map（format=tree）获得；问题节点用 list_questions 查询。
产物用 publish_artifact 上传 zip 包，返回可在浏览器打开的渲染链接。`

// toolDef is one entry of the tool directory.
type toolDef struct {
	name        string
	description string
	readOnly    bool
	destructive bool
	idempotent  bool
}

var toolDefs = []toolDef{
	{"list_projects", "列出所有项目及其导图、待澄清问题数、未读变更数和产物数。", true, false, false},
	{"create_project", "创建项目。", false, false, false},
	{"get_project", "获取项目详情：基本信息、各导图最新版本、未读变更数、产物列表。", true, false, false},
	{"list_maps", "列出项目下的全部导图。", true, false, false},
	{"create_map", "在项目下新建一张导图（新的导图版本线），可同时给出初始节点。", false, false, false},
	{"get_map", "读取导图。默认返回最新已发布版本；include_draft=true 返回当前草稿；version 指定某个已发布版本。format=tree（默认）返回带节点 ID 的完整 JSON 树，format=markdown 返回便于阅读的缩进列表。", true, false, false},
	{"add_nodes", "在指定父节点下批量添加节点（可嵌套），返回新节点 ID。", false, false, false},
	{"update_node", "修改节点：文字、类型、备注、选项或答案。只改传入的字段。", false, false, true},
	{"move_node", "把节点移动到新的父节点下；index 指定在兄弟节点中的位置（从 0 开始），省略则放到末尾。", false, false, true},
	{"remove_node", "删除节点及其全部子节点。", false, true, false},
	{"list_questions", "列出导图草稿中的问题节点。status=open（默认）只列未回答的，answered 只列已回答的，all 列出全部。", true, false, false},
	{"publish_map", "把草稿发布为下一个小版本，返回版本号、变更说明（Markdown）、待澄清问题数，以及发给用户的澄清链接 clarify_url。", false, false, false},
	{"list_revisions", "列出一张导图的全部已发布版本（倒序）。", true, false, false},
	{"get_changes", "读取已发布的变更记录并标记为已读（不区分发布者，也包含 agent 自己用 publish_map 发布的版本）。map_id 省略时返回项目下每张导图的最新一个版本；给出 map_id 与 since_version 时返回该版本之后的全部版本。返回 Markdown 变更说明与结构化变更项。", false, false, true},
	{"publish_artifact", "上传产物包（zip）：架构图、流程图、方案文档等。同名同 kind 的产物会新增一个版本。source 三选一：file_path（服务器本地路径）、url（http/https 地址）、content_base64（zip 的 base64）。返回可在浏览器打开的渲染链接。", false, false, false},
	{"list_artifacts", "列出项目下的全部产物及其最新版本。", true, false, false},
	{"get_artifact", "获取产物详情：元数据、文件清单，以及某个版本（默认最新）的带签名渲染链接。", true, false, false},
}

func (d toolDef) tool(schema *jsonschema.Schema) *mcp.Tool {
	t := &mcp.Tool{
		Name:        d.name,
		Description: d.description,
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint:    d.readOnly,
			DestructiveHint: &d.destructive,
			IdempotentHint:  d.readOnly || d.idempotent,
		},
	}
	if schema != nil {
		t.InputSchema = schema
	}
	return t
}

// Tools returns the tool directory shown on the MCP settings page.
func Tools() []service.ToolInfo {
	out := make([]service.ToolInfo, 0, len(toolDefs))
	for _, d := range toolDefs {
		out = append(out, service.ToolInfo{Name: d.name, Description: d.description})
	}
	return out
}

// New builds an MCP server with every tool registered.
func New(svc *service.Service, version string) *mcp.Server {
	srv := mcp.NewServer(
		&mcp.Implementation{Name: ServerName, Title: "开发助手", Version: version},
		&mcp.ServerOptions{Instructions: instructions},
	)
	h := &handlers{svc: svc}
	byName := make(map[string]toolDef, len(toolDefs))
	for _, d := range toolDefs {
		byName[d.name] = d
	}
	tool := func(name string, schema *jsonschema.Schema) *mcp.Tool {
		d, ok := byName[name]
		if !ok {
			panic("mcpapi: unknown tool " + name)
		}
		return d.tool(schema)
	}

	mcp.AddTool(srv, tool("list_projects", nil), h.listProjects)
	mcp.AddTool(srv, tool("create_project", nil), h.createProject)
	mcp.AddTool(srv, tool("get_project", nil), h.getProject)
	mcp.AddTool(srv, tool("list_maps", nil), h.listMaps)
	mcp.AddTool(srv, tool("create_map", createMapSchema()), h.createMap)
	mcp.AddTool(srv, tool("get_map", nil), h.getMap)
	mcp.AddTool(srv, tool("add_nodes", addNodesSchema()), h.addNodes)
	mcp.AddTool(srv, tool("update_node", nil), h.updateNode)
	mcp.AddTool(srv, tool("move_node", nil), h.moveNode)
	mcp.AddTool(srv, tool("remove_node", nil), h.removeNode)
	mcp.AddTool(srv, tool("list_questions", nil), h.listQuestions)
	mcp.AddTool(srv, tool("publish_map", nil), h.publishMap)
	mcp.AddTool(srv, tool("list_revisions", nil), h.listRevisions)
	mcp.AddTool(srv, tool("get_changes", nil), h.getChanges)
	mcp.AddTool(srv, tool("publish_artifact", nil), h.publishArtifact)
	mcp.AddTool(srv, tool("list_artifacts", nil), h.listArtifacts)
	mcp.AddTool(srv, tool("get_artifact", nil), h.getArtifact)
	return srv
}

// Handler returns the Streamable HTTP endpoint, protected by bearer token
// authentication. The token may be sent in the Authorization header or, for
// clients that cannot set headers, in the token query parameter.
func Handler(svc *service.Service, version string) http.Handler {
	srv := New(svc, version)
	streamable := mcp.NewStreamableHTTPHandler(
		func(*http.Request) *mcp.Server { return srv },
		&mcp.StreamableHTTPOptions{
			JSONResponse:        true,
			MaxRequestBodyBytes: svc.Config().MaxBodyBytes,
		},
	)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := bearerToken(r)
		if token == "" {
			rpcError(w, http.StatusUnauthorized, "缺少访问令牌：请在 Authorization 请求头中携带 Bearer 令牌")
			return
		}
		granted, err := svc.VerifyMCPAccess(r.Context(), token)
		if err != nil {
			if apperr.Status(err) >= http.StatusInternalServerError {
				rpcError(w, http.StatusInternalServerError, "服务器内部错误")
				return
			}
			rpcError(w, http.StatusUnauthorized, "访问令牌无效或已过期")
			return
		}
		// Tool handlers hand links to the user; they must use the address the
		// agent reached us on, not the server's own loopback default.
		ctx := context.WithValue(r.Context(), baseKey{}, svc.BaseURL(r))
		// A token minted through a collaboration link may only reach what that
		// link covers; the tools check this on every call.
		ctx = withAccess(ctx, granted)
		streamable.ServeHTTP(w, r.WithContext(ctx))
	})
}

// baseKey carries the origin of the MCP request to the tool handlers.
type baseKey struct{}

func bearerToken(r *http.Request) string {
	if h := strings.TrimSpace(r.Header.Get("Authorization")); h != "" {
		scheme, token, ok := strings.Cut(h, " ")
		if !ok || !strings.EqualFold(scheme, "Bearer") {
			return ""
		}
		return strings.TrimSpace(token)
	}
	return strings.TrimSpace(r.URL.Query().Get("token"))
}

func rpcError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if status == http.StatusUnauthorized {
		w.Header().Set("WWW-Authenticate", `Bearer realm="dev-assistant"`)
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"jsonrpc": "2.0",
		"id":      nil,
		"error":   map[string]any{"code": -32001, "message": message},
	})
}

// nodeSchema describes a node that may contain nested children. The recursive
// reference keeps the tool input open-ended without a depth limit in the
// schema; the server enforces its own depth limit.
func nodeSchema() *jsonschema.Schema {
	return &jsonschema.Schema{
		Type:        "object",
		Description: "一个导图节点。children 可嵌套。",
		Properties: map[string]*jsonschema.Schema{
			"type":     {Type: "string", Enum: []any{"topic", "question", "decision", "note"}, Description: "节点类型：topic 主题（默认）、question 待澄清的问题、decision 已确定的决策、note 备注"},
			"text":     {Type: "string", Description: "节点文字"},
			"note":     {Type: "string", Description: "补充说明，可省略"},
			"answer":   {Type: "string", Description: "仅 question：用户的回答；留空表示尚未回答"},
			"options":  {Type: "array", Items: &jsonschema.Schema{Type: "string"}, Description: "仅 question：供用户选择的建议答案，可省略"},
			"children": {Type: "array", Items: &jsonschema.Schema{Ref: "#/$defs/node"}, Description: "子节点，可省略"},
		},
		Required: []string{"text"},
	}
}

func createMapSchema() *jsonschema.Schema {
	return &jsonschema.Schema{
		Type: "object",
		Properties: map[string]*jsonschema.Schema{
			"project_id": {Type: "string", Description: "项目 ID"},
			"title":      {Type: "string", Description: "导图标题，可省略或留空；留空时继承项目标题"},
			"root_text":  {Type: "string", Description: "根节点文字，可省略，默认与标题相同（标题为空时用项目名称）"},
			"nodes":      {Type: "array", Items: &jsonschema.Schema{Ref: "#/$defs/node"}, Description: "初始节点（相对根节点），可省略"},
		},
		Required: []string{"project_id"},
		Defs:     map[string]*jsonschema.Schema{"node": nodeSchema()},
	}
}

func addNodesSchema() *jsonschema.Schema {
	return &jsonschema.Schema{
		Type: "object",
		Properties: map[string]*jsonschema.Schema{
			"map_id":    {Type: "string", Description: "导图 ID"},
			"parent_id": {Type: "string", Description: "父节点 ID"},
			"nodes":     {Type: "array", Items: &jsonschema.Schema{Ref: "#/$defs/node"}, Description: "要添加的节点（可嵌套）"},
		},
		Required: []string{"map_id", "parent_id", "nodes"},
		Defs:     map[string]*jsonschema.Schema{"node": nodeSchema()},
	}
}
