# 开发助手 REST API 契约

本文件是前端与后端之间的接口约定。所有接口以 `/api` 为前缀，请求与响应均为 `application/json; charset=utf-8`。

## 通用约定

- 除 `POST /api/auth/login`、`GET /api/health` 与「分享协作链接」一节列出的公开协作接口（`/api/share/{token}` 及其子路径）外，所有接口都要求会话 Cookie（`da_session`，HttpOnly）。未登录返回 `401 {"error":"未登录"}`。
- 错误响应统一为 `{"error": "中文可读信息"}`，状态码含义：400 参数错误、401 未登录（`POST /api/auth/password` 的"当前口令错误"也是 401，此时会话仍然有效，不应跳转登录页）、403 跨站请求被拒绝 / 签名无效或过期 / 来源或扩展名不允许、404 不存在、405 方法不允许、409 版本冲突、410 分享链接已过期或已吊销、429 限速、500 内部错误。
- 时间字段均为 RFC 3339 字符串（例：`2026-12-28T11:30:00+08:00`），无值时为 `null`。
- 删除成功返回 `204`，无响应体。

## 导图节点

```json
{
  "id": "n_5f3a2b1c9d0e",
  "type": "topic",
  "text": "用户登录",
  "note": "",
  "children": []
}
```

- `id`：节点 ID。服务端生成的形如 `n_` + 12 位十六进制；前端在本地新建节点时也按此格式生成。树内唯一。
- `type`：`topic` | `question` | `decision` | `note`。
- `text`：节点文本，非空，≤ 4000 字符。
- `note`：备注，可为空串。
- `answer`：仅 `question` 节点有效，空串表示"待澄清"。
- `options`：仅 `question` 节点有效，agent 给出的建议答案，字符串数组，可为空数组或省略。
- `children`：子节点数组。
- 整棵导图为 `{"root": {节点}}`；根节点不可删除、不可移动。

## 变更项

```json
{
  "kind": "answer_set",
  "node_id": "n_5f3a2b1c9d0e",
  "node_type": "question",
  "text": "手机号验证码、微信扫码是否都要？",
  "path": ["用户登录", "登录方式"],
  "old": "",
  "new": "都要，微信优先"
}
```

| kind | 含义 | 字段 |
|---|---|---|
| `node_added` | 新增节点 | `node_type`, `text`, `path`, `new`（新节点文本） |
| `node_removed` | 删除节点 | `node_type`, `text`, `path`（旧路径）, `old` |
| `node_moved` | 父节点或同级顺序变化 | `node_type`, `text`, `path`（新路径）, `old_path`, `new_path` |
| `text_changed` | 文本变化 | `node_type`, `text`（新文本）, `path`, `old`, `new` |
| `type_changed` | 类型变化 | `text`, `path`, `old`, `new` |
| `note_changed` | 备注变化 | `text`, `path`, `old`, `new` |
| `options_changed` | 建议答案变化 | `text`, `path`, `old`（字符串数组）, `new`（字符串数组） |
| `answer_set` | 问题首次被回答 | `text`（问题）, `path`, `old`（空串）, `new`（回答） |
| `answer_changed` | 回答被修改 | `text`（问题）, `path`, `old`, `new` |

`path` 是该节点祖先节点的文本数组，按从根到近父的顺序，**包含根节点、不包含节点自身**；根节点自身的 `path` 为 `[]`。`open_questions[].path` 同理。

`old` 与 `new` 两个键在**所有**变更项中都会出现（不适用的值为 `null`，如 `node_added` 的 `old`、`node_removed` 的 `new`；`answer_set` 的 `old` 为空串）；`old_path` / `new_path` 只在 `node_moved` 中出现。把非空回答清空为空串也算 `answer_changed`，但此时计入 `summary.other_changed`（不计入 `summary.answered`），问题重新变为待澄清，变更记录里单列在「回答已清除的问题」下。

`summary` 结构（用于列表与概览）：

```json
{
  "added": 2, "removed": 1, "moved": 1, "text_changed": 3, "other_changed": 0,
  "answered": 4, "new_questions": 1, "open_questions": 2
}
```

## 认证

| 方法 | 路径 | 请求体 | 响应 |
|---|---|---|---|
| POST | `/api/auth/login` | `{"password":"…"}` | `200 {"ok":true}` 并下发 Cookie；`401 {"error":"口令错误"}`；`429 {"error":"尝试过于频繁，请稍后再试"}` |
| POST | `/api/auth/logout` | — | `204` |
| GET | `/api/auth/me` | — | `200 {"authenticated":true,"mcp_endpoint":"http://host/mcp"}` |
| POST | `/api/auth/password` | `{"current":"…","new":"…"}` | `204`；`400` 新口令少于 8 位；`401` 当前口令错误 |

## MCP 管理

`GET /api/mcp-info`

```json
{
  "server_name": "dev-assistant",
  "version": "0.1.0",
  "endpoint": "http://121.196.155.101:3100/mcp",
  "tools": [{"name": "create_project", "description": "…"}],
  "snippets": {"generic": "…文本…", "dsh": "…文本…", "curl": "…文本…"}
}
```

`GET /api/mcp-tokens`

```json
{
  "tokens": [
    {
      "id": "tok_9f2c1a4b7d8e",
      "name": "claude-code",
      "prefix": "da_3f9a2b",
      "created_at": "…",
      "last_used_at": "…",
      "expires_at": null,
      "revoked_at": null
    }
  ]
}
```

`POST /api/mcp-tokens`，请求体 `{"name":"claude-code","expires_in_days":90}`（`expires_in_days` 可省略或为 `null` 表示永不过期）。

```json
// 201
{
  "token": {"id": "tok_…", "name": "claude-code", "prefix": "da_3f9a2b", "created_at": "…", "last_used_at": null, "expires_at": "…", "revoked_at": null},
  "secret": "da_3f9a2b…完整明文，仅此一次返回"
}
```

`DELETE /api/mcp-tokens/{id}` → `204`（吊销，保留记录）。

状态判断：`revoked_at != null` 为已吊销；否则 `expires_at != null && expires_at <= now` 为已过期（恰好等于当前时间也算过期）；否则有效。

## 项目

`GET /api/projects`

```json
{
  "projects": [
    {
      "id": "prj_1a2b3c4d5e6f", "name": "商城", "description": "…",
      "collection_id": "col_1a2b3c4d5e6f",
      "created_at": "…", "updated_at": "…",
      "map_count": 2, "open_questions": 5, "unacked_revisions": 1, "artifact_count": 1
    }
  ]
}
```

`collection_id` 为所属项目集的 id，未归入任何项目集时为空字符串 `""`。

`POST /api/projects`，请求体 `{"name":"商城","description":"…","collection_id":"col_…"}` → `201 {"project": {同上单个对象}}`。`collection_id` 可省略（未分组）；给出时必须是已存在的项目集，否则返回 `404`。

`GET /api/projects/{id}`

```json
{
  "project": {"id": "prj_…", "name": "商城", "description": "…", "collection_id": "", "created_at": "…", "updated_at": "…"},
  "maps": [
    {
      "id": "map_…", "major": 1, "title": "用户登录与注册",
      "latest_version": "v1.1", "latest_minor": 1, "latest_published_at": "…",
      "draft_dirty": true, "open_questions": 2, "unacked_revisions": 1
    }
  ],
  "artifacts": [
    {
      "id": "art_…", "kind": "architecture", "name": "系统架构图", "description": "…",
      "created_at": "…", "updated_at": "…",
      "latest_version": 2, "latest_published_at": "…", "version_count": 2
    }
  ]
}
```

`latest_version` 在尚未发布时为 `null`。`draft_dirty` 表示草稿与最近一次发布存在差异。

`PATCH /api/projects/{id}`，请求体 `{"name":"…","description":"…"}` → `200 {"project": …}`。

请求体可带 `collection_id` 用于把项目移入或移出项目集：省略该字段表示保持原所属项目集不变；传空字符串 `""` 表示移出（变为未分组）；传项目集 id 表示移入，该项目集不存在时返回 `404`。只移动项目不会改变 `updated_at`。
`DELETE /api/projects/{id}` → `204`。

## 项目集

项目集用于把项目分类管理。一个项目最多属于一个项目集；删除项目集不会删除其中的项目，它们会变为未分组。

`GET /api/collections`

```json
{
  "collections": [
    {
      "id": "col_1a2b3c4d5e6f", "name": "客户项目", "description": "…",
      "project_count": 3, "created_at": "…", "updated_at": "…"
    }
  ]
}
```

`POST /api/collections`，请求体 `{"name":"客户项目","description":"…"}` → `201 {"collection": {同上单个对象}}`。名称必填、最多 100 个字符且不能重复（重名返回 `409`）；描述最多 2000 个字符。
`PATCH /api/collections/{id}`，请求体 `{"name":"…","description":"…"}` → `200 {"collection": …}`。
`DELETE /api/collections/{id}` → `204`，其中的项目变为未分组。

`project_count` 是该项目集下的项目数量。项目集不存在时返回 `404`。

## 分享协作链接

项目所有者可以为某个项目生成协作链接，发给不需要登录的协作者。持有链接的人只能看到这个项目导图中的问题并填写回答：不能修改导图结构、不能发布版本、不能查看产物，也不能访问其它项目。链接固定 7 天后失效，可随时吊销；**链接本身即凭证**，请按需分发。

令牌形如 `sl_` + 43 位随机串。服务端只保存它的 SHA-256 哈希与前 11 位前缀，明文只在创建时返回一次；每个项目最多同时保留 10 个有效链接。

管理接口（需要会话 Cookie）：

| 方法 | 路径 | 请求体 | 响应 |
|---|---|---|---|
| GET | `/api/projects/{id}/shares` | — | `200 {"shares": [分享链接对象]}`，按创建时间倒序 |
| POST | `/api/projects/{id}/shares` | `{"note":"发给客户确认"}`（可省略或为空串，最多 200 字符） | `201 {"share": {…}, "path": "/s/sl_…", "url": "http://host/s/sl_…"}` |
| DELETE | `/api/shares/{id}` | — | `204`；链接已吊销返回 `400`；不存在返回 `404` |

分享链接对象：

```json
{
  "id": "shr_1a2b3c4d5e6f", "project_id": "prj_1a2b3c4d5e6f",
  "prefix": "sl_9JRLq8X2eeS", "note": "发给客户确认",
  "created_at": "…", "expires_at": "…", "revoked_at": null,
  "active": true
}
```

`active` 表示链接当前是否可用（未吊销且未过期）。对象中不含明文令牌。项目不存在时返回 `404`；有效链接已达 10 个时 `POST` 返回 `400`。

协作接口（公开，无需会话 Cookie；同源校验与 `Cache-Control: no-store` 仍然生效）：

| 方法 | 路径 | 请求体 | 响应 |
|---|---|---|---|
| GET | `/api/share/{token}` | — | `200 {"project": {"id","name","description"}, "maps": [{"id","major","title","latest_version","draft_rev","question_count","open_questions"}], "expires_at": "…"}` |
| GET | `/api/share/{token}/maps/{mapID}` | — | `200 {"map": {"id","project_id","major","title","draft_rev","draft_updated_at","open_questions"}, "draft": {"root": {节点}}, "questions": [问题摘要]}` |
| PUT | `/api/share/{token}/maps/{mapID}/answers` | `{"base_rev": 12, "answers": [{"node_id": "n_…", "answer": "…"}]}` | `200 {"meta": {"draft_rev", "latest_minor", "latest_published_at", "open_questions", "has_unpublished_changes"}}` |

问题摘要：`{"node_id", "path", "text", "note", "options", "answer", "answered"}`；`path` 是祖先节点文本数组（含义同「变更项」）。

提交回答的规则：

- `answers` 不能为空，一次最多 200 条；同一 `node_id` 不能重复。
- `answer` 去首尾空白后不能为空（协作者不能清空已有回答），长度不超过 20000 字符。
- `node_id` 必须是该导图中的 `question` 节点，否则返回 `400`；节点不存在返回 `404`。
- `base_rev` 必须等于当前草稿修订号，否则返回 `409 {"error": "导图已被其他方修改", "draft_rev": <当前修订号>}`，草稿不变。
- 提交成功只写入回答并让 `draft_rev` +1，导图结构不变；同一问题可以覆盖已有回答。
- `{mapID}` 不属于链接对应的项目时返回 `404`（不透露该导图存在）。

错误码：`404` 令牌不存在或长度不合法、导图或节点不存在；`410` 链接已过期或已吊销；`400` 参数错误；`409` 草稿冲突。

协作页面：前端路由 `/s/{token}`，无需登录即可打开。

## 导图

`GET /api/projects/{id}/maps` → `{"maps": [同项目详情中的 maps 元素]}`。

`POST /api/projects/{id}/maps`，请求体 `{"title":"用户登录与注册","root_text":"…"}`（`title` 可省略或留空，留空时导图标题继承项目标题；`root_text` 可省略，默认等于有效标题）→ `201 {"map": {…同上元素，draft_dirty 为 false，latest_version 为 null}}`。导图元素中的 `title` 始终是有效标题（永不为空），`own_title` 是导图自己设置的标题（空串表示继承），`project_name` 是所属项目标题。

`GET /api/maps/{id}`

```json
{
  "map": {
    "id": "map_…", "project_id": "prj_…", "major": 1, "title": "用户登录与注册",
    "own_title": "用户登录与注册", "project_name": "订单履约",
    "version": "v1.1", "latest_minor": 1, "latest_published_at": "…",
    "draft_rev": 7, "draft_updated_at": "…",
    "has_unpublished_changes": true, "open_questions": 2, "next_version": "v1.2"
  },
  "draft": {"root": {节点}},
  "latest": {"minor": 1, "version": "v1.1", "published_by": "user", "published_at": "…", "note": "…"}
}
```

`GET /api/maps/{id}/meta`（轮询用，轻量）

```json
{"draft_rev": 7, "latest_minor": 1, "latest_published_at": "…", "open_questions": 2, "has_unpublished_changes": true}
```

从未发布过时 `latest_minor` 与 `latest_published_at` 为 `null`；首个发布版本的 `minor` 为 `0`（版本号 `v{major}.0`）。`PUT /draft` 与 `POST /restore` 的 `200` 响应也是这个对象。

`PUT /api/maps/{id}/draft`，请求体 `{"base_rev": 6, "title": "可选新标题", "tree": {"root": {节点}}}`（`title` 传空串表示清除自身标题、恢复继承项目标题）

```json
// 200：同 GET /meta 的对象
{"draft_rev": 7, "latest_minor": 1, "latest_published_at": "…", "open_questions": 2, "has_unpublished_changes": true}
// 409
{"error": "导图已被其他方修改", "draft_rev": 9}
```

`GET /api/maps/{id}/preview-changelog`（发布弹窗预览，不产生版本）

```json
{
  "next_version": "v1.2",
  "has_changes": true,
  "changelog_md": "# …",
  "changes": [变更项],
  "summary": {汇总},
  "open_questions": [{"node_id": "n_…", "path": ["…"], "text": "…", "options": []}]
}
```

`POST /api/maps/{id}/publish`，请求体 `{"note":"可选备注"}` → `201 {"revision": 修订对象, "open_questions": 2}`；无变更时 `400 {"error":"草稿与最近一次发布没有差异"}`。

修订对象：

```json
{
  "map_id": "map_…", "minor": 2, "version": "v1.2",
  "published_by": "user", "published_at": "…", "note": "…", "acked_at": null,
  "changelog_md": "# …", "changes": [变更项], "summary": {汇总}
}
```

`GET /api/maps/{id}/revisions` → `{"revisions": [修订对象（不含 changelog_md 与 changes）]}`，按 `minor` 倒序。

`GET /api/maps/{id}/revisions/{minor}` → `{"revision": {修订对象, "snapshot": {"root": {节点}}}}`。

`POST /api/maps/{id}/restore`，请求体 `{"minor": 1}` → `200` 返回同 `GET /meta` 的对象（`draft_rev` 为恢复后的新值；`has_unpublished_changes` 按恢复后的草稿与最新已发布快照实际比较得出，恢复的恰是最新版本时为 `false`）。把该版本快照写回草稿。

`GET /api/maps/{id}/diff?from=1&to=2`（`to` 可为 `draft`）→ `{"changes": [变更项], "summary": {汇总}, "changelog_md": "…"}`。

`GET /api/maps/{id}/changes?since=1.0`（`since` 可省略）→ `{"map_id": "map_…", "title": "…", "from_version": "v1.0", "to_version": "v1.1", "latest_version": "v1.1", "has_newer": false, "revisions": [修订对象]}`。省略 `since` 时只返回最新一个版本，此时 `from_version` 为上一版本；最新版本就是首个版本（`minor` 为 0）时 `from_version` 为 `null`。`has_newer` 目前恒为 `false`。不修改已读状态。

## 产物

`GET /api/projects/{id}/artifacts` → `{"artifacts": [同项目详情中的 artifacts 元素]}`。

`GET /api/artifacts/{id}`

```json
{
  "artifact": {"id": "art_…", "project_id": "prj_…", "kind": "architecture", "name": "系统架构图", "own_name": "系统架构图", "description": "…", "created_at": "…", "updated_at": "…", "latest_version": 2, "latest_published_at": "…", "version_count": 2},
  "versions": [
    {
      "version": 2, "note": "…", "entry": "index.html", "zip_size": 20480, "file_count": 5,
      "published_by": "agent", "published_at": "…",
      "files": [{"path": "index.html", "size": 1024}]
    }
  ]
}
```

`versions` 按版本号倒序。

`name` 始终是有效标题（永不为空），`own_name` 是产物自己设置的标题（空串表示继承项目标题）。

`PATCH /api/artifacts/{id}`，请求体 `{"name":"新标题","description":"…"}` → `200 {"artifact": {…同上 artifact 对象}}`。`name` 留空表示清除自身标题、继承项目标题。同一项目同一 `kind` 下名称冲突时返回 `409`：与已有命名产物同名报 `同一项目下已存在同名的产物：{name}`，已有未命名产物时再把另一个产物改为留空报 `同一项目下已存在未命名的同类产物，请先为它设置标题`。

`GET /api/artifacts/{id}/versions/{n}/render-url` → `{"url": "/a/art_…/2/<签名>/index.html", "expires_at": "…"}`。该 URL 的路径前缀自带签名，iframe 内的相对路径资源自动携带。

`GET /api/artifacts/{id}/versions/{n}/download` → `application/zip` 流，文件名 `{name}-v{n}.zip`。

## 待办

`GET /api/inbox`

```json
{
  "open_questions": [
    {
      "project_id": "prj_…", "project_name": "商城",
      "map_id": "map_…", "map_title": "用户登录与注册", "map_version": "v1.1",
      "node_id": "n_…", "path": ["用户登录", "登录方式"], "text": "…", "options": []
    }
  ],
  "unacked_revisions": [
    {
      "project_id": "prj_…", "project_name": "商城",
      "map_id": "map_…", "map_title": "用户登录与注册", "version": "v1.1",
      "published_at": "…", "published_by": "user", "note": "…"
    }
  ]
}
```

## 健康检查

`GET /api/health` → `{"status":"ok","version":"0.1.0"}`（无需登录）。
