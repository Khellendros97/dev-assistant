# 开发助手 REST API 契约

本文件是前端与后端之间的接口约定。所有接口以 `/api` 为前缀，请求与响应均为 `application/json; charset=utf-8`。

## 通用约定

- 除 `POST /api/auth/login`、`GET /api/health` 与以 `/api/share/` 为前缀的公开协作接口（见「分享协作链接」一节）外，所有 `/api/` 接口都要求会话 Cookie（`da_session`，HttpOnly，30 天有效）。未登录返回 `401 {"error":"未登录"}`。注意 `/api/share/` 前缀的免会话豁免也包含该前缀下不存在的路径（会由路由层返回 `404 {"error":"接口不存在"}` 或方法不匹配 `405`），而不带尾斜杠的 `/api/share` 不豁免会话；除登录和 `/api/health` 外，`/api/` 下非 `GET`/`HEAD`/`OPTIONS` 请求若带非空 `Origin` 头仍须同源，跨站返回 `403`。
- 错误响应统一为 `{"error": "中文可读信息"}`，状态码含义：400 参数错误、401 未登录（`POST /api/auth/password` 的"当前口令错误"也是 401，此时会话仍然有效，不应跳转登录页）、403 跨站请求被拒绝 / 签名无效或过期 / 来源或扩展名不允许 / 协作链接模式门禁拒绝（如只读链接提交回答或写内容、问答链接访问浏览接口等，见「分享协作链接」）、404 不存在（公开协作接口中目标不在链接范围内也返回 404，不泄露存在性）、405 方法不允许、409 冲突（草稿 `base_rev` 冲突、产物或令牌重名等）、410 分享链接已过期或已吊销、429 限速、500 内部错误。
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

**协作令牌（分享链接自助签发）与所有者令牌的差异**：

读写模式的协作链接允许协作者通过公开接口 `/api/share/{token}/mcp-tokens` 自助签发 MCP 令牌（接口详见「分享协作链接」一节），它与上面的所有者令牌一样存入数据库时只保留 SHA-256 哈希与 11 位前缀，但权限与生命周期受绑定链接约束：

| 维度 | 所有者令牌（`/api/mcp-tokens` 管理） | 协作令牌（`/api/share/{token}/mcp-tokens` 自助签发） |
|---|---|---|
| 管理鉴权 | 需登录会话 Cookie `da_session` | 凭分享链接 `{token}`（免会话），且链接必须为 `readwrite` 模式 |
| `secret` 前缀与记录 `id` | `da_` 前缀，`tok_…` | `st_` 前缀（总长 46 字符），`stk_…`；明文同样只在创建时返回一次 |
| 有效期 | 默认永不过期，可用 `expires_in_days` 指定 1–3650 天 | 不可指定有效期，`expires_at` 直接等于分享链接的 `expires_at`（签发后固定为链接的剩余有效期） |
| 数量与名称 | 最多 20 个有效令牌，名称全局唯一，1–64 字符无控制字符 | 每个链接最多 5 个有效令牌（`MaxShareTokens = 5`）；`name` 同样为 1–64 字符无控制字符，且在**同一链接内唯一（含已吊销/已过期的同名记录）**，重名返回 `409` |
| 项目与功能范围 | 不受限，可访问全部项目并使用全部 17 个 MCP 工具（含 `create_project`） | 只能访问分享链接当前覆盖的项目（项目集链接动态跟随移入/移出），范围外工具调用一律报 404「不存在」；`list_projects` 只返回范围内项目；`create_project` 被拒绝（MCP 工具错误：「协作链接令牌不能创建项目，只能在链接覆盖的项目内工作」）。范围内其余 16 个工具均可调用（含 `publish_artifact`、`create_map` 等写工具），但 `create_map` 与 `publish_map` 的返回中不含 `clarify_url`（`publish_map` 也不含 `next_step`），通过 MCP `publish_map` 发布的版本 `published_by` 为 `agent` |
| 失效条件 | 被单独吊销或到达自身 `expires_at` | 令牌自身被吊销/到期，或其绑定的分享链接被吊销（吊销链接会在同一事务吊销其下全部未吊销令牌）、过期，或链接所属项目/项目集被删除（外键级联物理删除链接与令牌记录），或链接模式不再是 `readwrite` |
| 列表排序 | `GET /api/mcp-tokens` 按创建时间倒序 | `GET /api/share/{token}/mcp-tokens` 同样按 `created_at` 倒序（`ORDER BY created_at DESC, id`），含已吊销与已过期记录 |

两类令牌访问 `/mcp`（Streamable HTTP，支持 `Authorization: Bearer <secret>` 或 `?token=` 查询参数）时的鉴权失败行为一致：返回 **HTTP 401**（不是 403）与 `WWW-Authenticate: Bearer realm="dev-assistant"`，响应体为 JSON-RPC 错误 `{"jsonrpc":"2.0","id":null,"error":{"code":-32001,"message":"访问令牌无效或已过期"}}`（未带令牌时 `message` 为 `缺少访问令牌：请在 Authorization 请求头中携带 Bearer 令牌`）。注意：`tools/list` 对两类令牌都列出全部 17 个工具，权限差异在工具执行时校验。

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
`DELETE /api/projects/{id}` → `204`。除项目内导图、版本与产物（含磁盘文件）外，数据库外键级联也会一并删除该项目的全部项目分享链接记录及这些链接下的协作令牌记录。

## 项目集

项目集用于把项目分类管理。一个项目最多属于一个项目集；删除项目集不会删除其中的项目，它们会变为未分组（但绑定该集合的集合分享链接会随集合被级联删除）。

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
`DELETE /api/collections/{id}` → `204`，其中的项目变为未分组（`collection_id` 由外键 `ON DELETE SET NULL` 清空），而绑定该集合的分享链接及其下的协作令牌会被外键 `ON DELETE CASCADE` 级联删除（链接对象本身不区分已吊销与否，全部物理删除）。

`project_count` 是该项目集下的项目数量。项目集不存在时返回 `404`。

项目集也支持生成覆盖整个项目集的协作分享链接（`GET`/`POST /api/collections/{id}/shares`，仅支持只读/读写模式，动态覆盖集合内当前与未来移入的项目），详见下一节「分享协作链接」。

## 分享协作链接

所有者可以为某个项目或某个项目集生成协作链接，发给不需要登录的协作者。链接有固定的 7 天有效期（`ShareLinkTTL`），可随时吊销；**链接本身即凭证**，`readwrite` 模式下持有者可修改与删除内容、签发 MCP 令牌，请按需分发。

- **链接形态与存储**：令牌（secret）形如 `sl_` + 43 位随机字符（总长 46，例如 `sl_9JRLq8X2e…`）。服务端只保存它的 SHA-256 哈希（`token_hash`）与前 11 位前缀（`token_prefix`），完整明文只在创建时返回一次。分享链接记录 `id` 形如 `shr_…`。
- **范围（`scope`）**：`project`（项目链接）只覆盖单个项目；`collection`（项目集链接）覆盖整个项目集，按项目**当前实时归属**动态生效——移入集合的现有或未来项目立即可被访问，移出集合的项目立即失去访问。最小授权单位是一个项目或一个项目集，不能只分享单张导图或单个产物。
- **三种协作模式（`mode`）**：
  - `qa`（问答）：**仅项目链接支持**（项目链接省略 `mode` 或传空串/纯空白时的默认值）。可查看概览、指定导图的问题列表与草稿树并提交问题回答；不能访问版本/差异/产物等浏览接口，不能写导图或产物。
  - `readonly`（只读）：可浏览范围内导图的列表、详情、草稿、发布预览、版本、快照、差异与变更记录，以及产物的列表、详情、渲染 URL 与 zip 下载；**不能提交回答（提交返回 403）**，不能做任何写操作。
  - `readwrite`（读写）：拥有 `readonly` 的全部浏览能力，还可以提交回答、保存草稿、发布版本、恢复版本、新建/删除导图、修改/删除产物，并可自助创建/列出/吊销绑定本链接的 MCP 令牌。**不能**管理项目本身（不能创建/修改/删除项目、不能把项目移入或移出项目集）或管理分享链接。
- **项目集链接的模式限制**：项目集链接只支持 `readonly` 和 `readwrite`，**不支持 `qa`**（传 `qa` 返回 `400 「项目集协作链接不支持问答模式」`；省略或传空串 `mode` 返回 `400 「协作模式不合法：」`）。
- **有效期与级联删除**：链接过期（`now >= expires_at`）或已吊销（`revoked_at != null`）访问公开接口返回 `410`；删除链接所属的项目或项目集时，数据库外键 `ON DELETE CASCADE` 会把链接记录物理删除（之后再访问返回 `404`）。吊销链接会在同一事务中吊销其下所有未吊销的协作 MCP 令牌；但吊销链接**不会**使此前已签发的产物渲染签名 URL（`/a/…`，7 天有效）提前失效。

模式与各接口分组对照（`✅` 可用，`403` 表示模式门禁拒绝）：

| 接口分组 | `qa`（仅项目） | `readonly` | `readwrite` |
|---|---|---|---|
| 概览（`GET /api/share/{token}`、`GET /api/share/{token}/maps/{mapID}`） | ✅ | ✅ | ✅ |
| 导图浏览与版本（`projects/{projectID}/maps`、`view`、`preview-changelog`、`revisions`、`diff`、`changes` 等 GET） | 403 | ✅ | ✅ |
| 回答提交（`PUT …/maps/{mapID}/answers`） | ✅ | 403（`只读链接不能提交回答`） | ✅ |
| 读写编辑（导图新建/存草稿/发布/恢复/删除） | 403 | 403 | ✅ |
| 产物（列表/详情浏览；修改/删除） | 浏览 403 / 修改 403 | 浏览 ✅ / 修改 403 | ✅ |
| 渲染与下载（`render-url`、`download`） | 403 | ✅ | ✅ |
| MCP 信息与令牌（`mcp-info`、`mcp-tokens`） | 403 | 403 | ✅ |

**所有者管理接口**（需要会话 Cookie `da_session`）：

| 方法 | 路径 | 请求体 | 响应与状态码 |
|---|---|---|---|
| GET | `/api/projects/{id}/shares` | — | `200 {"shares": [分享链接对象]}`（含已吊销与已过期记录，按 `created_at DESC, id` 排序；无记录为 `[]`）。项目不存在 `404` |
| POST | `/api/projects/{id}/shares` | `{"mode": "qa", "note": "发给客户确认"}`（请求体可省略或传 `{}`；`mode` 可省略/空串，默认 `qa`，可选 `qa`/`readonly`/`readwrite`；`note` 可空，≤ 200 字符，禁 NUL） | `201 {"share": {分享链接对象}, "path": "/s/sl_…", "url": "http://host/s/sl_…"}`。`url` 使用请求推导出的 BaseURL（优先 `cfg.PublicURL`），无法推导时退化为相对 `path`。项目不存在 `404`；`mode` 非法 `400`；有效链接数已达 10 个 `400` |
| DELETE | `/api/shares/{id}` | — | `204`（吊销，同时吊销其下全部未吊销的协作令牌）。不存在（或已因级联删除）`404`（`分享链接不存在：{id}`）；已吊销再删 `400`（`分享链接已被吊销`）。注意：已过期但尚未吊销的链接仍可调用本接口吊销并返回 `204` |
| GET | `/api/collections/{id}/shares` | — | `200 {"shares": [分享链接对象]}`（仅返回 `scope` 为 `collection` 的链接，排序与字段规则同上）。项目集不存在 `404` |
| POST | `/api/collections/{id}/shares` | `{"mode": "readonly", "note": "客户只读浏览"}`（`mode` **必填**，只能为 `readonly` 或 `readwrite`；`note` 规则同上） | `201 {"share": {…}, "path": "/s/sl_…", "url": "http://host/s/sl_…"}`。项目集不存在 `404`；省略/`qa`/其它 `mode` 返回 `400`；有效链接数已达 10 个返回 `400`（项目集链接的名额与项目链接分别独立计数） |

分享链接对象（`ShareLinkDTO`，不含明文令牌）：

```json
// 项目链接示例（scope="project"；集合链接则只有 collection_id、没有 project_id）
{
  "id": "shr_1a2b3c4d5e6f", "scope": "project", "project_id": "prj_1a2b3c4d5e6f",
  "mode": "readwrite", "prefix": "sl_9JRLq8X2e", "note": "发给客户确认",
  "created_at": "…", "expires_at": "…", "revoked_at": null,
  "active": true
}
```

`scope` 为 `"project"` 时带 `project_id`（`collection_id` 因 `omitempty` 省略），为 `"collection"` 时带 `collection_id`（`project_id` 省略）。`prefix` 是明文 secret 的前 11 个字符（含 `sl_` 前缀，例如 `sl_9JRLq8X2e`）。`active` 表示链接当前是否可用（`revoked_at == null && expires_at > now`）。项目或项目集的有效链接数（未吊销且未过期）上限均为 `MaxActiveShareLinks = 10`。

**公开协作接口通用规则**（以下全部接口以 `/api/share/` 为前缀，**无需会话 Cookie**，凭路径中的 `{token}` 鉴权；同源校验与 `Cache-Control: no-store` 仍然生效）：

- **鉴权与错误顺序**：`resolveShare` 先验证链接本身：令牌去空白后长度 `<12` 或 `>200`、或哈希不存在返回 `404`（`分享链接不存在`）；已吊销返回 `410`（`分享链接已被吊销`）；已过期返回 `410`（`分享链接已过期`）。链接有效后先检查**模式门禁**（不符返回 `403`，文案如 `问答链接只能回答问题，不能查看导图和产物`、`只读链接不能提交回答`、`协作链接不是读写模式，不能修改内容`、`只有读写模式的协作链接可以获取 MCP 令牌` 等），最后检查**范围**（不在链接当前覆盖范围内的项目/导图/产物一律返回 `404`，不泄露其存在）。例外（参数预检先于 `resolveShare`）：`PUT …/answers` 的 `answers` 空数组或超过 200 条先报 `400`；`POST …/mcp-tokens` 的 `name` 不合法先报 `400`；`…/diff` 的 `from` 非整数先报 `400`；`…/changes` 的 `since` 格式非法先报 `400`；路径参数 `{minor}`/`{n}` 非非负整数先报 `400`（`参数 minor 不合法`/`参数 n 不合法`）。
- **请求体与多余字段**：除标明「可省略」的接口外，所有带请求体的接口都要求非空合法 JSON（空 body 返回 `400 请求体不能为空`），多余未知 JSON 字段会被忽略。下列表格中的 `MapDTO`、`MapView`、`MapMeta`、`Preview`、`PublishResult`、`修订对象`、`DiffResult`、`MapChanges`、`ArtifactDTO`、`ArtifactView` 分别与本文「项目」「导图」「产物」各节中同名对象结构完全一致。

**1. 概览（三种模式 `qa` / `readonly` / `readwrite` 均可调用）**

| 方法 | 路径 | 请求体 / 查询参数 | 响应体与状态码 |
|---|---|---|---|
| GET | `/api/share/{token}` | — | `200` `ShareView`（见下方 JSON 与说明） |
| GET | `/api/share/{token}/maps/{mapID}` | — | `200 {"map": {"id", "project_id", "major", "title", "draft_rev", "draft_updated_at", "open_questions"}, "draft": {"root": {节点}}, "questions": [问题摘要]}`（`map.open_questions` 按草稿树统计，`title` 为有效标题；`mapID` 不在链接范围内 `404`） |

**2. 导图浏览与版本（`readonly` / `readwrite` 可用，`qa` 返回 `403`）**

| 方法 | 路径 | 请求体 / 查询参数 | 响应体与状态码 |
|---|---|---|---|
| GET | `/api/share/{token}/projects/{projectID}/maps` | — | `200 {"maps": [MapDTO]}`（按 `major` 升序，`projectID` 不在链接范围内 `404`） |
| GET | `/api/share/{token}/maps/{mapID}/view` | — | `200` `MapView`（`{"map": MapDetail, "draft": 树, "latest": 最近修订或 null}`，同所有者 `GET /api/maps/{id}`） |
| GET | `/api/share/{token}/maps/{mapID}/preview-changelog` | — | `200` `Preview`（`next_version`、`has_changes`、`changelog_md`、`changes`、`summary`、`open_questions`） |
| GET | `/api/share/{token}/maps/{mapID}/revisions` | — | `200 {"revisions": [修订对象（不含 changelog_md 与 changes）]}`（按 `minor` 倒序） |
| GET | `/api/share/{token}/maps/{mapID}/revisions/{minor}` | — | `200 {"revision": {完整修订对象, "snapshot": {"root": {节点}}}}`（`minor` 非非负整数 `400`；版本不存在 `404`） |
| GET | `/api/share/{token}/maps/{mapID}/diff` | 查询参数：`from`（必填，非负整数 minor）、`to`（可选，默认 `draft`，可传非负整数 minor 或 `draft`） | `200` `DiffResult`（`changes`、`summary`、`changelog_md`）。`from` 非整数或负数 `400`；`to` 非 `draft` 且非非负整数 `400`（`目标版本不合法：…`）；`to < from` `400`（`目标版本不能早于起始版本`）；版本不存在 `404` |
| GET | `/api/share/{token}/maps/{mapID}/changes` | 查询参数：`since`（可选，版本号如 `1.0`、`v1.0` 或纯 minor 数字） | `200` `MapChanges`（`map_id`、`title`、`from_version`、`to_version`、`latest_version`、`has_newer`（恒 `false`）、`revisions`）。语义同 `GET /api/maps/{id}/changes`，**不修改**已读状态 `acked_at` |

**3. 回答提交（`qa` 与 `readwrite` 可用，`readonly` 返回 `403`）**

| 方法 | 路径 | 请求体 / 查询参数 | 响应体与状态码 |
|---|---|---|---|
| PUT | `/api/share/{token}/maps/{mapID}/answers` | `{"base_rev": 12, "answers": [{"node_id": "n_…", "answer": "…"}]}` | `200 {"meta": {MapMeta}}`（`MapMeta` 字段：`draft_rev`、`latest_minor`、`latest_published_at`、`open_questions`、`has_unpublished_changes`）。校验/冲突状态码见下方规则 |

**4. 导图读写编辑（仅 `readwrite`，其它模式一律 `403`；目标不在链接范围内 `404`）**

| 方法 | 路径 | 请求体 / 查询参数 | 响应体与状态码 |
|---|---|---|---|
| POST | `/api/share/{token}/projects/{projectID}/maps` | `{"title": "可选标题", "root_text": "可选根节点文本"}`（请求体必填，可传 `{}`；`title` 留空继承项目名，`root_text` 省略默认取有效标题） | `201 {"map": MapDTO}`（新建导图 `draft_rev` 为 `1`、`latest_version` 为 `null`、`draft_dirty` 为 `false`） |
| PUT | `/api/share/{token}/maps/{mapID}/draft` | `{"base_rev": 6, "title": "可选新标题", "tree": {"root": {节点}}}`（请求体必填；`title` 省略=不改标题，传空串=清除自身标题恢复继承项目标题） | `200` 直接返回 `MapMeta` 对象（**不包** `meta` 外层键，注意与 `/answers` 的 `200` 区分）；`base_rev` 冲突返回 `409 {"error": "导图已被其他方修改", "draft_rev": 当前修订号}`；`tree` 缺失或结构非法 `400` |
| POST | `/api/share/{token}/maps/{mapID}/publish` | `{"note": "可选发布备注"}`（请求体可省略；`note` ≤ 2000 字符） | `201` `PublishResult`：`{"revision": {完整修订对象（含 changelog_md/changes/summary），且 "published_by": "user"}, "open_questions": 0}`。已有发布且草稿无差异 `400` |
| POST | `/api/share/{token}/maps/{mapID}/restore` | `{"minor": 1}`（请求体必填，`minor` 必须为非负整数） | `200` 直接返回 `MapMeta` 对象（把指定版本快照写回草稿，`draft_rev` +1）。`minor` 缺失或负数 `400`（`缺少有效的版本号 minor`）；版本不存在 `404` |
| DELETE | `/api/share/{token}/maps/{mapID}` | — | `204`（物理删除整张导图及其全部已发布版本，不可恢复） |

**5. 产物（浏览需 `readonly`/`readwrite`，修改/删除仅 `readwrite`）**

| 方法 | 路径 | 请求体 / 查询参数 | 响应体与状态码 |
|---|---|---|---|
| GET | `/api/share/{token}/projects/{projectID}/artifacts` | — | `200 {"artifacts": [ArtifactDTO]}`（按 `updated_at DESC, id` 排序；`qa` 返回 `403`） |
| GET | `/api/share/{token}/artifacts/{id}` | — | `200` `ArtifactView`（`{"artifact": ArtifactDTO, "versions": [ArtifactVersionDTO]}`，`versions` 按版本号倒序；`qa` `403`，范围外 `404`） |
| PATCH | `/api/share/{token}/artifacts/{id}` | `{"name": "新标题", "description": "…"}`（请求体必填；`name` 留空=清除自身标题继承项目名） | `200 {"artifact": ArtifactDTO}`。非 `readwrite` `403`；同项目同 `kind` 重名 `409`（规则同所有者 `PATCH /api/artifacts/{id}`） |
| DELETE | `/api/share/{token}/artifacts/{id}` | — | `204`（删除产物全部版本记录并清理磁盘 zip 与目录，不可恢复；非 `readwrite` `403`） |

**6. 渲染与下载（`readonly` / `readwrite` 可用，`qa` 返回 `403`）**

| 方法 | 路径 | 请求体 / 查询参数 | 响应体与状态码 |
|---|---|---|---|
| GET | `/api/share/{token}/artifacts/{id}/versions/{n}/render-url` | — | `200 {"url": "/a/art_…/2/<签名>/index.html", "expires_at": "…"}`（返回**站内相对路径**签名 URL，有效期 7 天；`/a/…` 链接本身无需会话或分享令牌即可访问，且不随分享链接吊销而提前失效） |
| GET | `/api/share/{token}/artifacts/{id}/versions/{n}/download` | — | `200`，`Content-Type: application/zip` 流，`Content-Disposition: attachment`，文件名为 `{有效名称}-v{n}.zip`（**非 JSON 响应**，`n` 非非负整数 `400`，版本或产物不存在 `404`） |

**7. MCP 信息与令牌（仅 `readwrite` 可用，`qa`/`readonly` 一律 `403`）**

| 方法 | 路径 | 请求体 / 查询参数 | 响应体与状态码 |
|---|---|---|---|
| GET | `/api/share/{token}/mcp-info` | — | `200 {"server_name": "dev-assistant", "endpoint": "http://…/mcp", "snippets": {"generic": "…", "dsh": "…", "curl": "…"}}`（注意：**不含**所有者 `GET /api/mcp-info` 中的 `version` 与 `tools` 字段；`snippets` 里的令牌占位为字面量 `<令牌>`，需替换为 `secret`） |
| GET | `/api/share/{token}/mcp-tokens` | — | `200 {"tokens": [TokenDTO]}`（只返回**本链接**下的令牌，含已吊销/已过期记录，按 `created_at DESC, id` 排序，无记录为 `[]`；非 `readwrite` `403`） |
| POST | `/api/share/{token}/mcp-tokens` | `{"name": "my-agent"}`（请求体必填；**不接受** `expires_in_days`；`name` 去空白后 1–64 字符、无控制字符） | `201 {"token": TokenDTO, "secret": "st_…", "endpoint": "http://…/mcp"}`（`secret` 完整明文仅此一次返回）。规则与错误码见下方说明 |
| DELETE | `/api/share/{token}/mcp-tokens/{id}` | — | `204`（吊销本链接下该令牌，写入 `revoked_at` 保留记录）。`{id}` 为令牌对象 `id`（`stk_…`）；不存在或**已吊销**均返回 `404`（`令牌不存在或已吊销：{id}`） |

`ShareView`（`GET /api/share/{token}` 的 `200` 响应）示例：

```json
{
  "scope": "project", "mode": "readonly", "can_write": false, "can_get_mcp_token": false,
  "projects": [
    {
      "project": {"id": "prj_…", "name": "订单履约", "description": "…"},
      "maps": [
        {"id": "map_…", "major": 1, "title": "用户登录与注册", "latest_version": "v1.1", "draft_rev": 7, "question_count": 3, "open_questions": 1}
      ],
      "artifacts": [
        {"id": "art_…", "project_id": "prj_…", "kind": "architecture", "name": "系统架构图", "own_name": "系统架构图", "description": "…", "created_at": "…", "updated_at": "…", "latest_version": 2, "latest_published_at": "…", "version_count": 2}
      ]
    }
  ],
  "project": {"id": "prj_…", "name": "订单履约", "description": "…"},
  "maps": [{"id": "map_…", "major": 1, "title": "用户登录与注册", "latest_version": "v1.1", "draft_rev": 7, "question_count": 3, "open_questions": 1}],
  "expires_at": "…"
}
```

`ShareView` 字段说明：

- `can_write` 与 `can_get_mcp_token` 恒等于 `mode == "readwrite"`。`expires_at` 为链接到期时间。
- `projects` 总是数组（空项目集为 `[]`），其中每个元素含 `project`（`{id, name, description}`）、`maps`（`ShareMapItem` 数组，按 `major` 升序；`latest_version` 未发布时为 `null`；`question_count` 与 `open_questions` 均按**草稿树**统计）与 `artifacts`（`ArtifactDTO` 数组；`qa` 模式下固定为 `[]`）。项目集链接下 `projects` 的顺序来自项目列表（`updated_at DESC, id`）。
- 仅 `scope == "project"` 时额外返回顶层 `project` 与 `maps`（镜像 `projects[0]` 的对应字段，便于单项目页面直接使用）；`scope == "collection"` 时不返回顶层 `project`/`maps`，而是返回顶层 `collection` 对象（`{id, name, description}`）。

问题摘要与提交回答规则：

- 问题摘要（`questions` 元素）为 `{"node_id", "path", "text", "note", "options", "answer", "answered"}`（`note` 与 `answer` 为空时省略对应键）；`path` 是祖先节点文本数组。注意 `GET …/maps/{mapID}` 在三种模式下都会返回完整 `draft` 草稿树，问答模式只是不能调用版本/产物等浏览接口。
- `answers` 不能为空（空数组/缺省返回 `400`「没有要提交的回答」），一次最多 `MaxShareAnswers = 200` 条（超出返回 `400`「一次最多提交 200 条回答」）；这两个数量检查在验证链接令牌之前执行。
- 同一批次内 `node_id` 去首尾空白后不能为空（`400`「节点 ID 不能为空」）且不能重复（`400`「节点重复：…」）；节点必须在草稿树中存在（否则 `404`「节点不存在：…」）且类型必须为 `question`（否则 `400`「只有问题节点可以填写回答（节点 …）」）。
- `answer` 去首尾空白后不能为空（协作者不能清空已有回答），长度不超过 `MaxAnswerLen = 20000` 字符。先通过所有条目校验后才检查 `base_rev`。
- `base_rev` 必须等于当前草稿修订号，否则返回 `409 {"error": "导图已被其他方修改", "draft_rev": <当前修订号>}`，草稿不变。提交成功只写入回答并让 `draft_rev` +1，导图结构不变；同一问题可以覆盖已有回答。范围外 `{mapID}` 返回 `404`（在模式门禁之后检查）。

协作 MCP 令牌对象与签发规则：

- `TokenDTO` 字段为 `{id, name, prefix, created_at, last_used_at, expires_at, revoked_at}`：`id` 形如 `stk_` + 12 位 hex；`prefix` 为 `st_` 开头 secret 的前 11 个字符；`expires_at` **永不为 `null`**，恒等于链接的 `expires_at`；`last_used_at` 在令牌被用于访问 `/mcp` 时按 1 分钟节流更新。秘密明文为 `st_` + 43 位随机字符（总长 46），只在 `POST` 时返回一次。
- 签发顺序与错误：先校验 `name`（空返回 `400`「令牌名称不能为空」、超长 `400`「令牌名称不能超过 64 个字符」、含控制字符 `400`「令牌名称不能包含控制字符」，先于链接验证）→ 链接验证（`404`/`410`）→ 链接模式必须是 `readwrite`（否则 `403`「只有读写模式的协作链接可以获取 MCP 令牌」）→ **同名冲突**：与该链接下任何已有令牌（**包括已吊销与已过期的记录**）`name` 相同返回 `409`「令牌名称已存在：…」→ **数量上限**：未吊销且未过期的有效令牌数达到 `MaxShareTokens = 5` 返回 `400`「有效令牌已达上限 5 个，请先吊销不再使用的令牌」。

公开协作错误码速查：`400` 请求体/参数/模式/上限错误；`403` 模式门禁不符或同源拒绝；`404` 链接不存在/长度不合法，或项目/导图/产物不在链接当前覆盖范围内；`409` 草稿 `base_rev` 冲突或令牌重名；`410` 链接已过期（`分享链接已过期`）或已吊销（`分享链接已被吊销`）；`405` 路径存在但方法不匹配。

协作页面：前端路由 `/s/{token}`，无需登录即可打开。

## 导图

`GET /api/projects/{id}/maps` → `{"maps": [同项目详情中的 maps 元素]}`。

`POST /api/projects/{id}/maps`，请求体 `{"title":"用户登录与注册","root_text":"…"}`（`title` 可省略或留空，留空时导图标题继承项目标题；`root_text` 可省略，默认等于有效标题）→ `201 {"map": {…同上元素，draft_dirty 为 false，latest_version 为 null}}`。导图元素中的 `title` 始终是有效标题（永不为空），`own_title` 是导图自己设置的标题（空串表示继承），`project_name` 是所属项目标题。

`DELETE /api/maps/{id}` → `204`，删除单张导图及其全部已发布版本（`map_revisions` 级联删除）。注意新建导图的 `major` 取当前项目 `MAX(major) + 1`，若删掉了 `major` 最大的导图，下一张新建导图会复用该 `major`。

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

`POST /api/maps/{id}/publish`，请求体 `{"note":"可选备注"}` → `201 {"revision": 修订对象, "open_questions": 2}`；已有发布版本且草稿与最近一次发布无差异时返回 `400 {"error":"草稿与最近一次发布没有差异"}`（从未发布过的首个版本即使无变更也可发布）。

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

`DELETE /api/artifacts/{id}` → `204`，删除单个产物及其全部版本记录，并在事务提交后清理磁盘上的 zip 文件与产物目录（不可恢复）。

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
