# 开发助手（dev-assistant）

自托管的单机/单团队「开发助手」Web 应用，版本 `0.1.0`。它把 **coding agent 通过 MCP 维护需求/方案思维导图与静态产物** 和 **用户在中文 Web 界面回答澄清问题、修改导图、查看并发布版本** 放在同一个闭环里。

- 后端：Go 单二进制（`modernc.org/sqlite` 纯 Go SQLite，无需 CGO；`web/embed.go` 通过 `//go:embed all:dist` 内嵌前端构建产物）。
- 前端：React 19 + Vite + TypeScript + Tailwind CSS，界面语言为中文。
- MCP 服务：基于 `github.com/modelcontextprotocol/go-sdk` 的 Streamable HTTP 服务，`ServerName` 为 `dev-assistant`。

## 功能概览

- **项目与思维导图**：一个项目下可建多张导图；节点类型有 `topic`（主题）、`question`（待澄清问题）、`decision`（已确定的决策）、`note`（备注）。问题节点可附带建议选项 `options`，回答 `answer` 非空即视为已回答。
- **项目集分类**：项目列表页左侧可新建、编辑、删除项目集，把项目分类存放（一个项目最多属于一个项目集）；按项目集筛选，或用卡片上的「移动到项目集」随时改归属。删除项目集不会删除其中的项目，它们会回到「未分组」。
- **分享协作链接**：项目详情页或项目集可生成 7 天有效、可随时吊销的协作链接（前端路由 `/s/{token}`，令牌形如 `sl_` + 43 位随机字符），发给无需登录的协作者，明文只显示一次。支持三种协作模式：`qa` 问答（仅项目链接可用，项目链接默认模式；协作者可查看问题列表与导图草稿并填写回答，但不能浏览版本/差异或产物，也不能改结构）、`readonly` 只读（浏览范围内导图草稿/版本/差异与产物详情/渲染/下载，不能写）、`readwrite` 读写（可保存草稿、发布/恢复版本、新建/删除导图、修改/删除产物，并可在分享页自助获取绑定该链接的受限 MCP 令牌；不能创建/修改/删除项目、移动项目归属或管理分享链接）。项目集协作链接范围是整个项目集，动态覆盖当前及未来移入的项目，移出即失去访问，且只支持只读/读写两种模式。
- **标题继承**：导图与产物都可以单独设置标题，标题留空时显示项目标题。新建导图时标题可不填；编辑器标题输入框为空时以项目标题作占位符；项目详情页的导图卡片与产物页会标注「继承项目标题」；产物页可随时改名或清空标题。
- **草稿与版本发布**：每张导图共享一份草稿，发布生成不可变快照（`v{major}.{minor}`），自动计算结构化变更与 Markdown 变更记录，支持任意两个版本对比、预览下次发布的变更、恢复历史版本到草稿。
- **人机协同澄清**：agent 通过 MCP 建导图、加问题、发布并拿到 `clarify_url` 发给用户；用户在 Web 端填回答、改导图并发布小版本；agent 用 `get_changes` 读取变更记录。
- **产物托管与沙箱预览**：agent 上传 zip 包（如 HTML 架构图、流程图、方案文档），同名同 `kind` 自动累加产物版本；用户在 Web 端沙箱 iframe 中在线预览、切换版本、下载原 zip，或直接把带签名的 `render_url` 发给他人查看。
- **访问控制**：单一登录口令 + 会话 Cookie 保护 Web/REST；独立的 MCP 令牌（Bearer / `?token=`）保护 `/mcp`，可在 Web 端新建、设置有效期和吊销。

## 快速开始

### 1. 环境要求

- **Go**：`go.mod` 声明的版本为 **`go 1.26.0`**（本机当前安装的是 `go1.26.0`，位于 `/usr/local/go/bin`）。安装 Go ≥ 1.25 并保留默认 `GOTOOLCHAIN=auto` 即可：当本地 Go 版本低于 `go.mod` 声明版本时，Go 会自动经 GOPROXY 下载所需工具链（因此本机即使不是 1.26.0 也会自动拉取）。`scripts/build.sh` 已内置 `GOPROXY=https://goproxy.cn,direct` 并把 `/usr/local/go/bin` 追加到 `PATH`。数据库驱动 `modernc.org/sqlite` 为纯 Go 实现，不需要 C 编译器。
- **Node + pnpm**：用于构建前端（`web/package.json` 使用 Vite 8、React 19、TypeScript 7，包管理器为 pnpm，仓库内含 `pnpm-lock.yaml`）。常规构建会把前端 `dist` 内嵌进 Go 二进制，因此完整构建需要 Node 和 pnpm；只有在本机已经有 `web/dist` 时才能用 `--skip-web` 跳过前端构建。

### 2. 构建

在仓库根目录执行：

```bash
./scripts/build.sh
```

脚本会切换到仓库根目录，先执行 `cd web && pnpm install --frozen-lockfile && pnpm build`，再执行 `go build -o bin/dev-assistant ./cmd/dev-assistant`，最后打印二进制绝对路径 `bin/dev-assistant`。

只改 Go 代码、想复用已构建好的 `web/dist` 时：

```bash
./scripts/build.sh --skip-web
```

`--skip-web` 要求 `web/dist/index.html` 已存在（否则 `go:embed all:dist` 无法内嵌前端），脚本会在缺失时提前报错退出。

### 3. 启动

```bash
./scripts/start.sh
```

- `scripts/start.sh` 会先切换到仓库根目录，检查 `bin/dev-assistant` 存在且可执行（不存在则提示先运行 `scripts/build.sh` 并以非零退出），然后 `exec ./bin/dev-assistant`。
- 由于默认 `DEV_ASSISTANT_DATA_DIR` 是相对路径 `./data`，通过 `scripts/start.sh` 启动时数据目录固定落在 **仓库根目录下的 `data/`**。如果直接在其他目录手动运行二进制，默认 `./data` 相对于当时的当前工作目录解析。
- 默认监听 **`0.0.0.0:3100`**，浏览器打开 `http://<主机>:3100` 即可进入登录页。
- 停止服务：按 `Ctrl+C` 或发送 `SIGTERM`，服务会停止接收新请求并在最多 10 秒内完成优雅关闭（`http.Server.Shutdown`）。

### 4. 首次启动凭据

首次启动（数据库中尚无对应记录）时，`Bootstrap` 会自动完成：

1. 在 SQLite `settings` 表生成 **32 字节随机 HMAC-SHA256 密钥**（hex 编码存储，用于签名产物渲染 URL）。
2. 生成 **登录口令**：若设置了 `DEV_ASSISTANT_PASSWORD` 则使用它（至少 8 个字符，否则启动失败）；否则随机生成 16 位字母数字口令（去掉了易混淆字符如 `0/O`、`1/l/I`）。数据库只存 `bcrypt` 哈希（`password_hash`）。
3. 生成 **初始 MCP 令牌**：若数据库中令牌数为 0，使用 `DEV_ASSISTANT_MCP_TOKEN`（至少 12 个字符，否则启动失败）或自动生成 `da_` + 43 位 base64url 随机串的令牌（形如 `da_xxxxxxxx…`），以名称 `default` 入库。数据库只存令牌的 SHA-256 哈希与前 11 位前缀。

只要本次启动新建了口令或初始令牌，服务就会把凭据写入 **`<数据目录>/credentials.json`**（默认 `data/credentials.json`）：

- 文件权限为 **`0600`**（仅属主可读写），所在数据目录权限为 `0700`。服务日志也会打印凭据文件路径。
- 文件字段（`Credentials` 结构体）：
  - `password`：本次生成的明文登录口令（仅当本次创建了口令时包含该字段）
  - `mcp_token`：本次生成的明文 MCP 令牌（仅当本次创建了令牌时包含该字段）
  - `mcp_endpoint`：MCP 接入地址（例如 `http://127.0.0.1:3100/mcp`；若配置了 `DEV_ASSISTANT_PUBLIC_URL` 则为 `<PUBLIC_URL>/mcp`）
  - `note`：固定提示文本（`首次启动自动生成，请妥善保存。口令可在网页中修改；MCP 令牌可在网页中吊销后重新创建。`）
- **找回初始令牌**：初始令牌的明文只保存在这个 `credentials.json` 里（数据库只有哈希），忘记时可 `cat data/credentials.json` 查看 `mcp_token`。若该文件已删除或丢失，无法从数据库反推出明文，请登录 Web 端在 `/settings/mcp` 新建令牌并吊销旧令牌。
- **明文令牌只在创建时显示一次**：在 Web 端 `/settings/mcp` 新建的令牌，完整明文 `secret` 只在创建成功的响应/弹窗中返回和展示一次，关闭弹窗后只能看到前缀（`prefix`）。请立即复制保存。
- **改环境变量不会重置已有口令/令牌**：`DEV_ASSISTANT_PASSWORD` 只在数据库还没有 `password_hash` 时读取；`DEV_ASSISTANT_MCP_TOKEN` 只在数据库令牌数为 0 时读取。已有数据目录再次启动时，修改这两个变量不会覆盖数据库里已有的口令或令牌（登录口令请在 `/settings/password` 修改）。

## 环境变量

全部配置通过环境变量注入（见 `internal/config/config.go` 与 `cmd/dev-assistant/main.go`）。字符串型变量在去除首尾空白后若为空串则使用默认值（`DEV_ASSISTANT_PASSWORD` 除外，它直接读原始值、仅在非空时参与初始化判断）：

| 变量 | 默认值 | 说明 |
|---|---|---|
| `DEV_ASSISTANT_ADDR` | `0.0.0.0:3100` | HTTP 监听地址，Web 静态页、`/api`、`/mcp`、`/a` 共用这一个端口。若地址以 `0.0.0.0:` 或 `:` 开头，自动推导 `mcp_endpoint` 时会换成 `127.0.0.1:<端口>`。 |
| `DEV_ASSISTANT_DATA_DIR` | `./data` | 运行时数据目录（会转为绝对路径，启动时以 `0700` 创建）。内含 SQLite 数据库 `dev-assistant.db`、`credentials.json` 和解压后的产物目录 `artifacts/`。 |
| `DEV_ASSISTANT_PUBLIC_URL` | 空 | 对外公开访问的基础 URL（如 `https://dev.example.com`，会去掉末尾 `/`）。设置后，MCP 工具返回的 `clarify_url`、产物 `render_url` 以及 `/api/mcp-info` 中的端点优先使用它拼接。未设置时：Web 请求按当前请求的协议与 `Host`（考虑 `X-Forwarded-Proto` / `X-Forwarded-Host` 首项）推导；MCP 工具调用按**该次 MCP 请求**的协议与 `Host` 推导——agent 从哪个地址连入，`clarify_url` / `render_url` 就用哪个地址，远程 agent 不会拿到服务器自己的回环地址；完全没有请求上下文时才按 `http://<DEV_ASSISTANT_ADDR>` 推导。转发头里的 `Host` 只接受纯 `host[:port]`，含路径等其它字符的会被忽略并回退到请求自身的 `Host`；`X-Forwarded-Proto` 只接受 `http` / `https`。 |
| `DEV_ASSISTANT_PASSWORD` | 空（自动生成 16 位随机口令） | 首次初始化登录口令，**至少 8 个字符**（按 rune 计），不足 8 字符会导致首次启动报错。仅在数据库尚无 `password_hash` 时生效。 |
| `DEV_ASSISTANT_MCP_TOKEN` | 空（自动生成 `da_` 前缀随机令牌） | 首次初始化名为 `default` 的 MCP 令牌，**至少 12 个字符**（按字节长度 `len(secret)` 判断），不足 12 字符会导致首次启动报错。仅在数据库令牌总数为 0 时生效。 |
| `DEV_ASSISTANT_MAX_BODY_MB` | `64` | 单次 HTTP JSON 请求体与 MCP 请求体的最大字节数（单位 MB，内部左移 20 位）。仅当解析为正整数且 **`1 ≤ 值 ≤ 1024`** 时生效，否则回退默认 `64`（即 64 MiB = `64 << 20` 字节）。注意 `content_base64` 上传产物还受 zip 本身 50 MB 上限约束。 |
| `DEV_ASSISTANT_ALLOWED_UPLOAD_ROOTS` | `/root/dev-assistant` | `publish_artifact` 使用 `file_path` 时允许读取本地 zip 的根目录列表，按系统路径列表分隔符分隔（Linux 为 `:`），每项转绝对路径并 `Clean`。**注意：默认值是代码里写死的 `/root/dev-assistant`（`config.go`），不是自动探测的当前项目路径**——如果把项目部署/克隆到其他目录运行，且 agent 产物放在其他目录，必须显式设置此变量。 |
| `DEV_ASSISTANT_ALLOW_PRIVATE_FETCH` | 未设置（即禁止） | 只有值恰好为字符串 `"1"` 时为真。为真时允许 `url` 来源拉取回环、内网等私有 IP；默认（其他任何值）拦截回环/内网/链路本地等地址以防 SSRF。 |
| `DEV_ASSISTANT_WEB_DIR` | 空（使用内嵌的 `web.Dist()`） | 在 `main.go` 中单独读取：非空时（去空白后）转为绝对路径并改用 `os.DirFS(dir)` 从该磁盘目录提供前端静态文件，而不是使用编译时内嵌的前端。 |

## 使用流程

### 1. 思维导图与澄清闭环

典型分工如下（节点树中的节点 ID 由服务端生成，格式为 `n_` + 12 位十六进制；除特别说明外，工具成功返回的文本内容 `content[].text` 为格式化后的 JSON 字符串）：

1. **agent 创建项目与导图**
   - `create_project`（`name`、`description`）得到 `project.id`（`prj_…`）。
   - `create_map`（`project_id`、`title`、可选 `root_text`、可选 `nodes` 初始节点树）得到 `map_id`、`root_node_id` 和 `clarify_url`（`version` 此时为 `null`、`published` 为 `false`，尚未发布）。
   - 若 `create_map` 时传了 `nodes` 但初始节点校验未通过，接口不会回滚整个导图，而是返回 `warning` 字段，导图和根节点已存在，可用 `add_nodes` 继续补充。
2. **agent 组织内容与待澄清问题**
   - 用 `add_nodes`（`map_id`、`parent_id`、`nodes`，`nodes` 里每项可带 `children` 嵌套）批量追加节点；`type` 设为 `question` 即为待澄清问题，可同时给 `options`（字符串数组建议选项）。
   - 用 `update_node`、`move_node`、`remove_node` 调整草稿；用 `get_map`（`format=tree` 拿带 ID 的 JSON 树，或 `format=markdown` 拿缩进大纲）与 `list_questions` 查看问题状态。
   - 提醒：MCP 的导图修改工具都直接改 **草稿**，并递增 `draft_rev`。
3. **agent 发布首个版本（v1.0）**
   - 调用 `publish_map`（`map_id`、可选 `note`）。项目里第 1 张导图（`major=1`）首次发布的 `minor` 为 `0`，版本串即 **`v1.0`**（第 2 张导图首次发布则为 `v2.0`）。
   - 返回 `version`、`changelog_md`、`open_questions`（未回答的问题数）以及 **`clarify_url`**（形如 `<站点 Origin>/p/<project_id>/<map_id>`，Origin 取 agent 连入 MCP 的地址，或 `DEV_ASSISTANT_PUBLIC_URL`）。
4. **把 `clarify_url` 发给用户，用户回答并发布**
   - 用户打开 `clarify_url`：未登录时会被前端引导到 `/login`（用 `data/credentials.json` 中的口令登录，会话默认 30 天有效），登录后进入导图编辑页 `/p/:projectId/m/:mapId`。
   - 用户可以直接编辑节点文字、拖动/调整层级、修改问题选项，在 `question` 节点上选择建议选项或输入回答。前端在停止操作 **800ms 后自动保存草稿**（`PUT /api/maps/{id}/draft`）。
   - 编辑页每 **10 秒** 轻量轮询一次 `GET /api/maps/{id}/meta` 检查服务端草稿版本与新发布版本。
   - 用户点击「发布 v{next}」打开发布弹窗（调用 `GET /api/maps/{id}/preview-changelog` 预览差异），确认后调用 `POST /api/maps/{id}/publish`（以 `published_by: "user"` 发布，生成下一个 `minor`，如 `v1.1`），得到新的 Markdown 变更记录（用户也可以复制 `changelog_md` 发给 agent）。首次发布会显示为 `v{major}.0` 初始版本。
5. **agent 拉取变更并继续迭代**
   - agent 调用 `get_changes`（`project_id`、可选 `map_id`、可选 `since_version`）读取已发布版本的 Markdown 变更说明与结构化变更项；返回非空版本的同时将这些版本标记为已读（`acked_at`）。
   - agent 根据用户的回答继续修改草稿（如把已确定方案改成 `decision`、补充下一轮问题），再次 `publish_map` 发布下一个 `minor`，形成循环。
   - Web 端 `/inbox`（待办页）汇总了所有已发布导图最新版本中的未回答问题（`open_questions`）以及最新版本尚未被 agent 读取的导图（`unacked_revisions`），方便用户集中处理。

### 2. 产物上传与预览

1. **agent 打包并上传**
   - 把要展示的静态站点/图表（入口默认 `index.html`）打成 zip。
   - 调用 `publish_artifact`：
     - 必填：`project_id`、`name`、`source`（`file_path` / `url` / `content_base64` 三选一）。
     - 可选：`kind`（默认 `architecture`）、`description`、`note`、`entry`（包内入口相对路径，默认 `index.html`）。
   - **版本规则**：按 `(project_id, kind, name)` 查找产物——不存在则新建产物（返回 `created: true`）并分配版本号 **`1`**；已存在则在该产物下新增版本，版本号取 `COALESCE(MAX(version),0)+1`（从 1 起递增，如 `1`、`2`…）。若同名同 `kind` 产物已存在且本次传了非空且不同的 `description`，会同步更新产物描述。产物版本号是独立的整数序列，**不是**导图的 `v{major}.{minor}`。
   - 返回值包含 `artifact`、`version`（含入口、大小、文件数、文件清单）、**`render_url`**（带签名绝对 URL）、`render_expires_at`（过期时间，当前时间 + 7 天）。
2. **用户查看产物**
   - 直接把 `render_url` 发给用户：在签名有效期内（7 天）**无需登录**即可在浏览器打开；链接路径前缀自带签名，页面内相对路径引用的 JS/CSS/图片等资源会自动复用该前缀，因此多文件静态站点可以正常加载。
   - 或在 Web 端进入项目详情 `/p/:projectId` → 产物列表 → `/p/:projectId/a/:artifactId`：页面用 `<iframe sandbox="allow-scripts">` 内嵌渲染，支持切换历史版本、重新获取签名预览 URL、下载原始 zip（`{name}-v{n}.zip`）。
   - 过期后重新调用 MCP `get_artifact` 或 REST `GET /api/artifacts/{id}/versions/{n}/render-url` 即可拿到新的 7 天有效链接。

## MCP 接入

### 端点与协议

- 端点路径：**`http://<主机>:3100/mcp`**（路由同时挂载了 `/mcp` 和 `/mcp/`；若设置了 `DEV_ASSISTANT_PUBLIC_URL`，以 `<DEV_ASSISTANT_PUBLIC_URL>/mcp` 对外公布）。
- 传输：MCP **Streamable HTTP**（`POST /mcp` 发送 JSON-RPC 请求，配置了 `JSONResponse: true`，服务端以 `application/json` 返回 JSON-RPC 响应）。建议请求头带：
  - `Content-Type: application/json`
  - `Accept: application/json, text/event-stream`
- 服务实现信息：`name`（`ServerName`）为 `"dev-assistant"`，标题为 `"开发助手"`，版本为二进制版本 `"0.1.0"`。

### 鉴权方式

支持以下两种携带令牌的方式：

1. **推荐：`Authorization: Bearer <TOKEN>` 请求头**
   - 注意代码逻辑：只要 `Authorization` 请求头非空，就只按 `Bearer <token>` 解析；若该头格式不对（例如不是 `Bearer` 开头），即使 URL 里带了 `?token=` 也会直接返回 401，不会回退到查询参数。
2. **备选：URL 查询参数 `?token=<TOKEN>`**
   - 仅当 `Authorization` 请求头为空时才读取，供无法自定义 HTTP 头的客户端使用。注意查询参数中的 token 可能进入浏览器历史或代理访问日志，能用请求头时优先用请求头。

令牌校验规则：按令牌的 SHA-256 哈希匹配数据库记录，要求未吊销（`revoked_at` 为空）且未过期（`expires_at` 为空或晚于当前时间）。验证通过后会更新 `last_used_at`（限流：距离上次记录时间超过 1 分钟才写库）。校验失败（缺失、无效、已吊销、已过期）统一返回 **HTTP 401**，响应带 `WWW-Authenticate: Bearer realm="dev-assistant"`，请求体为：

```json
{"jsonrpc":"2.0","id":null,"error":{"code":-32001,"message":"缺少访问令牌：请在 Authorization 请求头中携带 Bearer 令牌"}}
```

### 在 Web 端 `/settings/mcp` 管理令牌

登录后进入 **「MCP 管理」页面 `/settings/mcp`**：

- **接入信息卡片**：显示当前 MCP 端点 URL（可一键复制）、服务名与版本、17 个 MCP 工具的名称与说明（可展开/收起清单），以及三段可一键复制的接入示例片段（通用 JSON 配置、DSH `cordis.patch.yml` 片段、`curl` 初始化命令；片段中的 `<令牌>` 需自行替换为真实令牌）。
- **令牌列表**：显示名称、前缀（`prefix`，令牌前 11 个字符）、状态（有效 / 已过期 / 已吊销）、创建时间、**最后使用时间**（`last_used_at`，从未使用过时为空，服务端最多每分钟刷新一次）与过期时间（`expires_at`）；已吊销的令牌排在列表后面。
- **新建令牌**：
  - 名称必填、唯一、≤ 64 字符且不能含控制字符。
  - 有效期 `expires_in_days` 可为 `null`（永不过期）或 `1`–`3650` 天的整数；页面提供常用选项（默认 90 天，可选永不过期）。
  - **最多同时存在 20 个有效（未吊销且未过期）令牌**（`MaxActiveTokens = 20`），达到上限需先吊销不用的令牌。
  - 创建成功返回 `{"token": {元数据}, "secret": "da_…完整明文"}`，**明文 `secret` 仅在创建成功这一次显示**，关闭弹窗即无法再从界面或 API 查回。
- **吊销令牌**：点击吊销并确认后调用 `DELETE /api/mcp-tokens/{id}`（返回 `204`），在记录上写入 `revoked_at`（保留历史记录不物理删除），**下一次 MCP 请求立即返回 401 失效**。对不存在或已吊销的令牌重复吊销返回 `404`。

### 接入示例

以下示例中的 `<主机>` 换成服务器地址，`<TOKEN>` 换成真实 MCP 令牌（初始令牌见 `data/credentials.json` 的 `mcp_token`）。

#### 1. 通用 Streamable HTTP 客户端 JSON 配置

与 Web 端 `/api/mcp-info` 的 `snippets.generic` 一致：

```json
{
  "mcpServers": {
    "dev-assistant": {
      "type": "streamable-http",
      "url": "http://<主机>:3100/mcp",
      "headers": { "Authorization": "Bearer <TOKEN>" }
    }
  }
}
```

#### 2. DSH 的 MCP 配置片段

DSH 通过 `@deepseek-ai/dsh-mcp-client` 插件接入，关键配置字段为 `serverName`、`transport: streamable-http`、`url`、`headers`、`failOnStartupError`。

若封装为 DSH 配置包（bundle），把下面内容放进 `cordis.patch.yml`（并在包的 `package.json` 中声明 `"dsh": { "bundle": { "patch": "./cordis.patch.yml" } }`）。这与 Web 端「MCP 管理」页 `snippets.dsh` 给出的片段一致（其中 `headers` 写成下面紧凑写法与 Web 页的换行写法等价）：

```yaml
- insert:
    - id: dev-assistant-mcp
      name: '@deepseek-ai/dsh-mcp-client'
      config:
        serverName: dev-assistant
        transport: streamable-http
        url: http://<主机>:3100/mcp
        headers: { Authorization: "Bearer <TOKEN>" }
        failOnStartupError: true
```

对应的纯 JSON 配置对象形式如下（字段名与值类型完全一致）：

```json
{
  "serverName": "dev-assistant",
  "transport": "streamable-http",
  "url": "http://<主机>:3100/mcp",
  "headers": { "Authorization": "Bearer <TOKEN>" },
  "failOnStartupError": true
}
```

#### 3. `curl` 初始化与 `tools/list` 示例

服务端支持无状态式的单条 JSON-RPC POST（响应为 `application/json`），下面两条命令可分别独立执行验证连通性与工具列表：

```bash
# 1) initialize：协商协议版本，返回服务端信息与 instructions
curl -sS -X POST 'http://<主机>:3100/mcp' \
  -H 'Authorization: Bearer <TOKEN>' \
  -H 'Content-Type: application/json' \
  -H 'Accept: application/json, text/event-stream' \
  -d '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"curl","version":"1.0"}}}'

# 2) tools/list：列出全部 17 个工具及其 JSON Schema
curl -sS -X POST 'http://<主机>:3100/mcp' \
  -H 'Authorization: Bearer <TOKEN>' \
  -H 'Content-Type: application/json' \
  -H 'Accept: application/json, text/event-stream' \
  -d '{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}'
```

若你的 MCP 客户端库维护会话并在响应头中返回了 `Mcp-Session-Id`，按客户端库常规做法在后续请求中携带该请求头即可；无法设置请求头的简易客户端也可以改用 `'http://<主机>:3100/mcp?token=<TOKEN>'` 作为 URL 而省略 `Authorization` 头。

### 大产物上传提醒：优先 `file_path`，慎用 `content_base64`

`publish_artifact` 的 `source` 支持 `file_path`、`url`、`content_base64` 三种来源，但对 agent 来说：

- **优先用 `file_path`**：只要 agent 能把 zip 写到 **运行 dev-assistant 的那台服务器的文件系统**（本地或挂载共享盘），并放在 `DEV_ASSISTANT_ALLOWED_UPLOAD_ROOTS` 允许的目录内，就只把文件路径传给 MCP。文件字节不经过模型上下文，几乎不消耗额外 token。
- **慎用 `content_base64`**：它要把整个 zip 的 Base64 字符串作为工具入参写进模型对话上下文，体积比原 zip 大约膨胀 33%，大文件会迅速消耗大量 token 甚至撑爆上下文；此外它同时受两层大小限制——单次 MCP 请求体上限 `DEV_ASSISTANT_MAX_BODY_MB`（默认 64 MiB）和 zip 包本身的 50 MB 上限（Base64 编码后的字符串约 66.7 MB，即使原 zip 50 MB 也会因超过 64 MiB 请求体限制而失败，实际经 `content_base64` 可传的原 zip 通常不超过约 **48 MB**，再大更是必超请求体上限）。
- **公网可下载的 zip 可用 `url`**：不需要文件落盘也不占模型 token，但默认禁止指向回环/内网 IP，且要求目标直接返回 HTTP 200。

## MCP 工具表（17 个）

下表与 `internal/mcpapi/mcpapi.go` 中注册的 17 个工具一一对应（MCP 管理页展示的也是这份清单）。除 `get_map` 的 `markdown` 格式外，成功返回的文本内容均为格式化 JSON；出错时返回 `isError: true` 及中文错误说明。

| # | 工具名 | 关键入参 | 返回内容 |
|---|---|---|---|
| 1 | `list_projects` | 无 | `{"projects":[...]}`：每项含 `id`、`name`、`description`、`maps`（每项 `id`、`major`、`title`、`latest_version`）、`open_questions`、`unacked_revisions`、`artifacts`（产物数量）。 |
| 2 | `create_project` | `name`（必填，≤100 字符）、`description`（可选，≤2000 字符） | `{"project": {...}}`：`ProjectDTO`（`id`、`name`、`description`、`created_at`、`updated_at` 及各计数字段）。 |
| 3 | `get_project` | `project_id`（必填） | `{"project": {...}, "maps": [...], "artifacts": [...]}`：项目详情、各导图摘要、产物摘要。 |
| 4 | `list_maps` | `project_id`（必填） | `{"project_id", "maps":[...]}`：每张导图的 `id`、`major`、`title`、`latest_version`、`latest_minor`、`draft_dirty`、`open_questions`、`unacked_revisions` 等。 |
| 5 | `create_map` | `project_id`（必填）；可选 `title`（标题 ≤200 字符，留空时继承项目标题）、`root_text`（默认同有效标题）、`nodes`（`NodeSpec` 数组） | `{"map_id", "project_id", "title", "version": null, "published": false, "root_node_id", "clarify_url"}`；传了 `nodes` 且成功时还含 `node_ids`，失败时含 `warning`（导图已建成功）。 |
| 6 | `get_map` | `map_id`（必填）；可选 `version`（如 `"1.2"`/`"v1.2"`）、`include_draft`（默认 `false`）、`format`（`tree` 默认 / `markdown`） | `format=tree`：`{"map", "source": "draft"\|"published", "version", "tree": {"root": {...}}, "node_count", "open_questions"}`。`format=markdown`：纯文本 Markdown 大纲 + 待澄清问题 node_id 列表。注：默认读取最新已发布版本，若该导图从未发布过则回退返回草稿（`source: "draft"`）；`include_draft=true` 优先返回当前草稿。 |
| 7 | `add_nodes` | `map_id`、`parent_id`、`nodes`（均必填；`nodes` 中每项 `text` 必填，`type` 默认 `topic`，可选 `note`/`options`/`answer`/`children`） | `{"node_ids": [...], "draft_rev", "note"}`：`node_ids` 按深度优先创建顺序排列（每个节点自身在前、其子节点紧随其后），顺序对应输入 `nodes`。 |
| 8 | `update_node` | `map_id`、`node_id`（必填）；可选 `text`、`type`、`note`、`options`、`answer` | `{"node": {...}, "draft_rev"}`：部分更新，未传（`null`）的字段保持不变；`note`/`answer` 传 `""`、`options` 传 `[]` 可清空。 |
| 9 | `move_node` | `map_id`、`node_id`、`new_parent_id`（均必填）；可选 `index` | `{"draft_rev"}`：`index` 为从 0 开始的兄弟位置，省略、`index < 0` 或超出末尾时放到最后。根节点不可移动，不能移入自身或后代下。 |
| 10 | `remove_node` | `map_id`、`node_id`（均必填） | `{"draft_rev"}`：连同全部子节点删除；根节点不可删除（报 400）。 |
| 11 | `list_questions` | `map_id`（必填）；可选 `status`（`open` 默认 / `answered` / `all`） | `{"map_id", "source": "draft", "questions": [...]}`：**读取当前草稿**中的 `question` 节点；每项含 `node_id`、`path`、`text`、`options`、`answered` 及非空时的 `answer`。 |
| 12 | `publish_map` | `map_id`（必填）；可选 `note`（≤2000 字符） | `{"map_id", "project_id", "version", "published_at", "changelog_md", "open_questions", "clarify_url", "next_step"}`：以 `published_by="agent"` 发布下一个小版本。草稿与上次发布无差异时报 400。 |
| 13 | `list_revisions` | `map_id`（必填） | `{"map_id", "revisions": [...]}`：按 `minor` 倒序的版本列表（含 `minor`、`version`、`published_by`、`published_at`、`note`、`acked_at`、`summary`，**不含** `changelog_md` 和 `changes` 详情字段）。 |
| 14 | `get_changes` | `project_id`（必填）；可选 `map_id`、`since_version`（如 `"1.0"` 或 `"v1.0"`） | 返回 **2 段 text content**：第 1 段是拼好的 Markdown 变更说明文本；第 2 段是 JSON 字符串 `{"changes":[{"map_id","title","from_version","to_version","latest_version","has_newer","revisions":[含完整 changelog_md 与 changes 的修订对象]}]}`。 |
| 15 | `publish_artifact` | `project_id`、`source`（必填，`file_path`/`url`/`content_base64` 三选一）；可选 `name`（留空时继承项目标题；同名同 `kind` 的产物会新增一个版本）、`kind`、`description`、`note`、`entry` | `{"artifact", "version", "render_url", "render_expires_at", "created", "next_step"}`：`render_url` 为带 7 天有效期的绝对签名 URL。 |
| 16 | `list_artifacts` | `project_id`（必填） | `{"project_id", "artifacts": [...]}`：项目下每个产物及其最新版本号（`latest_version`）、版本总数（`version_count`）等摘要。 |
| 17 | `get_artifact` | `artifact_id`（必填）；可选 `version`（整数版本号，省略取最新） | `{"artifact", "version", "versions", "render_url", "render_expires_at"}`：其中 `version` 是指定版本的完整对象（含 `files` 文件清单、`entry`、`zip_size` 等），`versions` 是所有版本的简要列表（`version`、`note`、`published_by`、`published_at`，按版本倒序）。 |

### `get_changes` 详细规则

以下行为以 `internal/service/maps.go` 的 `AgentChanges` / `mapChanges` 及 `internal/mcpapi/tools.go` 为准：

- **范围**：`project_id` 必填。传了 `map_id` 时只查这张导图（若不属于该项目返回 400）；省略 `map_id` 时遍历该项目下所有导图，**从未发布过的导图会被跳过**（不会出现在 `changes` 数组里）。
- **`since_version` 过滤**：
  - 给出 `since_version` 时，返回该版本 `minor` **之后**（即 `minor > since_minor`，不包含 `since_version` 本身）的所有已发布版本，按 `minor` **升序**排列（`from_version` 为该 `since_version` 格式化后的 `v{major}.{minor}`，`to_version` 为返回版本的最大版本号；该版本之后没有新版本时 `revisions` 为空数组，`to_version` 等于 `from_version`）。
  - 省略 `since_version` 时，每张已发布导图只返回**最新一个**版本（若最新版本 `minor > 0`，`from_version` 自动填为前一个版本号 `v{major}.{minor-1}`；若最新就是 `minor=0` 初始版本，`from_version` 为 `null`）。
- **不区分发布者（注意与工具简介的差异）**：工具简介写的是「读取用户发布的变更」，但代码里 `AgentChanges` **并没有按 `published_by` 过滤**——满足版本范围的 agent 自己发布的版本（`published_by: "agent"`）和用户发布的版本（`published_by: "user"`）都会返回。调用方应按每条 revision 上的 `published_by` 字段自行判断是不是用户发的版本。
- **标记已读的条件与范围**：
  - 只有当某张导图本次返回的 `revisions` **非空**时，才会把这批返回的版本（及其之后所有尚未标记 `acked_at` 的版本）的 `acked_at` 更新为当前时间；返回为空则不改任何已读状态。
  - 因此**想「看一眼但不消费已读状态」时不要随便调 `get_changes`**——只要返回了版本就会标记已读。若只想查已读状态或指定版本快照，可用 `list_revisions` / `get_map`（version 参数）或 Web REST 的 `GET /api/maps/{id}/changes`（REST 接口不修改 `acked_at`）。
- **`has_newer` 恒为 `false`**：代码中 `MapChanges.HasNewer` 没有任何赋值逻辑，返回值始终是 `false`。判断是否有更新应比较 `to_version` / `from_version` 与 `latest_version`，不要依赖 `has_newer`。

### 版本参数格式

`get_map` 的 `version`、`get_changes` 的 `since_version`（以及 REST `GET /api/maps/{id}/changes` 的 `?since=`）统一使用 `service.ParseVersion` 解析：

- **接受 `"1.0"` 或 `"v1.0"`**（前缀 `v` 可选，大小写敏感只识别小写 `v`）。
- 也兼容只写 `minor` 的字符串（例如 `"2"`，解析为 `major=0, minor=2`）。
- 解析结果要求 `major >= 0`、`minor >= 0`，否则返回 400。
- 因为**一张导图的 `major` 固定不变**，查询单张导图的具体版本或过滤其版本列表时，服务端实际只用解析出的 **`minor`** 去匹配该导图的版本表，不校验传入的 `major` 是否与导图自身的 `major` 一致。
- 例外：REST 的 `GET /api/maps/{id}/diff` 参数 `from`、`to` 不走 `ParseVersion`，`from` 直接传 `minor` 整数字符串（如 `?from=0`），`to` 传 `minor` 整数字符串或 `draft`（省略 `to` 时默认 `draft`）；REST `POST /api/maps/{id}/restore` 请求体的 `minor` 也是整数。

## 版本与变更记录规则

### `major` / `minor` / `draft_rev` 分别是什么

- **`major`（大版本号 = 一张导图 / 一条导图版本线）**：新建导图时由数据库取该项目当前最大 `major` 加 1（从 **1** 开始：`COALESCE(MAX(major),0)+1`）。**一张导图终生绑定一个 `major`**，同一张导图上的后续发布只增加 `minor`；若要开一个新的 `major`，需要新建一张导图（可在内容层面手动搬运旧导图结构后重新发布）。同一项目内 `major` 唯一。
- **`minor`（小版本号 = 一次发布）**：一张导图每次成功发布递增 1，**首次发布 `minor` 为 `0`**，之后依次是 `1`、`2`…。同一导图内 `(map_id, minor)` 唯一，快照不可修改。
- **版本串格式**：`v{major}.{minor}`（`VersionString`），例如 `v1.0`、`v1.2`、`v3.0`。
- **`draft_rev`（草稿修订号，不是发布版本号）**：从 1 开始，每次修改草稿加 1（Web 保存、`restore`、MCP 的增/改/移/删节点都会加 1）。Web 端整树保存 `PUT /draft` 携带 `base_rev` 做乐观锁：与数据库当前 `draft_rev` 不一致时返回 **409 `{"error":"导图已被其他方修改","draft_rev": <最新值>}`**，前端提示冲突并暂停自动保存，避免覆盖对方修改。MCP 的 `add_nodes`/`update_node`/`move_node`/`remove_node` 在数据库事务内基于最新草稿直接修改并递增 `draft_rev`，不要求调用方传 `base_rev`。

### 发布规则与「无变更拒绝发布」

- 每次发布（无论用户 Web 端还是 agent `publish_map`）都在一个事务内：把当前草稿与最近一次发布的快照做 `DiffTrees`，快照存为新的 `minor` 版本并生成 `changelog_md`（Markdown 变更说明）与 `changes`（结构化变更项）、`summary`（汇总计数）。发布不会清空草稿，发布后的草稿初始等于刚发布的快照（`draft_dirty=false`、`has_unpublished_changes=false`）。
- **无变更拒绝发布**：当该导图**已有**发布版本，且草稿与最近发布快照之间 `diff.Changes` 为空时，发布返回 **400 `草稿与最近一次发布没有差异`**（`Preview` 中 `has_changes` 为 `false`）。
- **首次发布例外**：从未发布过的导图第一次发布（生成 `v{major}.0`）不受「无差异」限制——哪怕导图只有一个根节点也可以首发；此时 `DiffTrees` 视其为 `Initial=true` 的初始版本，`changes` 数组为空（不逐个罗列节点新增），`summary.added` 记为根节点以外的节点总数，`changelog_md` 标题为 `# <标题> v{major}.0 初始版本` 并附完整导图大纲和待澄清问题列表。非首次发布的 `changelog_md` 包含概览、已回答的问题（含原回答对照）、回答已清除的问题、新增待澄清问题、仍待澄清问题、其他节点变更等小节，也会把版本 `note` 写进备注行（渲染时备注截断至 500 字符）。

### 恢复历史版本不改历史

- 接口：`POST /api/maps/{id}/restore`，请求体 `{"minor": 1}`（传整数 `minor`）。Web 端也有对应的历史版本恢复操作。
- 行为：把指定 `minor` 的**已发布快照写回当前草稿**（`draft_rev` + 1），返回 `MapMeta`（`draft_rev`、`latest_minor`、`latest_published_at`、`open_questions`、`has_unpublished_changes`）。
- **不会改写或删除任何已发布版本**：`map_revisions` 中已有的历史快照、版本号、变更记录、发布时间和 `acked_at` 均保持不变。要让恢复后的内容重新成为「最新发布版本」，需要在恢复后再执行一次发布（生成新的 `minor`），此时变更记录是新版本与恢复前最近发布快照之间的差异。
- 恢复后 `has_unpublished_changes` 按草稿与最新发布快照的真实差异计算：若恢复的是较早的历史版本，则它与当前最新快照不同，`has_unpublished_changes` 为 `true`；若恢复的恰好就是最新已发布版本本身，则草稿与最新快照相同，`has_unpublished_changes` 为 `false`（并非总是 `true`）。

### 已读（`acked_at`）语义

- **含义**：`acked_at` 是版本表 `map_revisions.acked_at` 字段（RFC 3339 时间戳字符串或 `null`），表示「该版本已被 agent 通过 MCP `get_changes` 读取并确认过」。任何新发布的版本 `acked_at` 初始都是 `null`（**包括 agent 自己调用 `publish_map` 发布的版本**）。
- **只由 `get_changes` 标记**：Web 界面没有「标记已读」按钮；REST `GET /api/maps/{id}/changes` 也明确不修改已读状态。只有 MCP `get_changes` 在上述「返回非空版本」条件下写入 `acked_at`（SQL 为 `WHERE map_id=? AND minor>? AND acked_at IS NULL`，不会覆盖已有的 `acked_at` 时间）。
- **`unacked_revisions` 计数的口径**：Web 端项目列表/详情（`ProjectDTO.UnackedRevisions`）、导图摘要（`MapDTO.UnackedRevisions`）和 `/api/inbox` 的 `unacked_revisions` **只检查每张导图最新一个发布版本（`latest`）的 `acked_at` 是否为 `null`**——若 `latest.AckedAt == nil` 则该导图未读计数为 `1`，否则为 `0`（不是把所有未读 `minor` 累加起来；所以即使更早的 `v1.0` 还没单独被标记，只要最新 `v1.1` 被 `get_changes` 返回并标记了，计数就归零）。
- 副作用提示：因为 `get_changes` 不过滤 `published_by`，如果 agent 刚 `publish_map` 完紧接着调一次不带 `since_version` 的 `get_changes`，会把自己刚发的版本读出来并标记 `acked_at`，使该导图在 Web 待办里的「未读版本」提示消失。此外 Web 待办 `open_questions` 取自**最新已发布版本快照**中的未回答问题，而 MCP `list_questions` 取自**当前草稿**（含用户尚未发布的回答），两者口径不同。

### 节点类型与树校验上限

导图 JSON 结构为 `{"root": {节点}}`，每个节点字段：`id`、`type`、`text`、`note`、`children`（必有，数组），以及仅 `question` 节点保留的 `answer`（`omitempty`）和 `options`（`omitempty`）。

- **四种节点类型**（`NodeType`）：
  - `topic`：普通主题（`type` 为空时默认补成 `topic`）。**根节点强制为 `topic`**（`Normalize` 会把根节点类型重置为 `topic`，非 `topic` 根节点在 `Validate` 时也会报错）。
  - `question`：待澄清的问题。`answer` 去空白后非空即算已回答（`answered: true`），空串表示待澄清；`options` 为建议答案字符串数组（自动去空白、剔除空项，全部为空则规范为 `nil`）。只有 `question` 节点允许有非空 `answer` 或非空 `options`，其它类型节点在 `Normalize` 时会被清空这两个字段（注意：通过 `update_node` 把 `question` 改成非 `question` 类型会同时清掉它的 `answer` 和 `options`）。
  - `decision`：已确定的决策。
  - `note`：备注。
- **结构操作约束**：根节点不可删除、不可移动；节点不能移动到自己之下或自己的后代之下；同一节点不能出现重复 `id`。
- **校验上限**（`internal/mindmap/node.go` 常量，超限返回 400 `mindmap.Error`）：
  - 最大层级深度 `MaxDepth = 20`（根节点算第 1 层）
  - 最大节点总数 `MaxNodes = 5000`（含根节点）
  - 节点文本 `text`：非空（去首尾空白后不能为空），最多 `MaxTextLen = 4000` 个字符（按 rune 计）
  - 备注 `note`：最多 `MaxNoteLen = 4000` 个字符
  - 问题回答 `answer`：最多 `MaxAnswerLen = 20000` 个字符
  - 建议答案 `options`：最多 `MaxOptions = 20` 条，每条最多 `MaxOptionLen = 500` 个字符
  - 节点 ID：非空、长度 ≤ 40，只能包含英文字母、数字、`_`、`-`（服务端自动生成的格式为 `n_` 加 12 位小写十六进制；`PUT /draft` 由 Web 提交时前端本地新建的节点也遵循同一字符集），树内唯一
  - 导图标题 `title`：可留空（留空时继承项目标题），最多 200 字符；项目名称：1–100 字符，项目描述 ≤ 2000 字符；项目集名称：1–100 字符且不能与已有项目集重名，项目集描述 ≤ 2000 字符；协作链接备注 `note` ≤ 200 字符（可空，不允许 NUL）；协作模式 `mode` 只能取 `qa`（仅项目链接可用，项目链接省略或传空串时默认 `qa`）、`readonly`、`readwrite`（项目集链接 `mode` 必填且只能为 `readonly` 或 `readwrite`，省略/空串返回 400，传 `qa` 返回 400「项目集协作链接不支持问答模式」）；每个项目或每个项目集最多 10 个有效分享链接（`MaxActiveShareLinks = 10`，已吊销/已过期不计入名额）；每个读写链接最多 5 个有效协作 MCP 令牌（`MaxShareTokens = 5`），协作令牌 `name` 必填、去首尾空白后 1–64 字符、不含控制字符且在**同一链接内唯一（含已吊销/已过期的同名记录，重名 409）**；单次提交回答 `answers` 为 1–200 条、`answer` 非空且 ≤ 20000 字符；分享链接 secret 为 `sl_` + 43 位随机字符（总长 46），协作令牌 secret 为 `st_` + 43 位随机字符（总长 46），DTO 中 `prefix` 均为 secret 前 11 个字符；发布备注 `note` ≤ 2000 字符；产物名称：可留空（留空时继承项目标题），最多 100 字符，产物描述与产物版本备注 ≤ 2000 字符。

### 变更类型（`kind`）与 `summary`

`DiffTrees` 按节点 **`id`** 对比新旧两棵树生成差异。单个变更项（`mindmap.Change`）的 JSON 字段为：

- `kind`：变更类型字符串（见下表）
- `node_id`、`node_type`、`text`：节点 ID、类型与文本（`node_removed` 使用旧快照的值，其余使用新快照/当前值）
- `path`：节点祖先路径数组，按从根到近父的顺序，**包含根节点文本、不包含节点自身文本**；根节点自身的 `path` 为 `[]`
- `old_path`、`new_path`：仅 `node_moved` 输出（`omitempty`），分别为旧父路径与新父路径
- `old`、`new`：**这两个键在 JSON 中始终存在**（没有 `omitempty`），不适用的类型其值为 `null`。各 `kind` 对应的 `old`/`new` 值如下：

| `kind` | 含义 | `old` → `new` | 计入的 `summary` 字段 |
|---|---|---|---|
| `node_added` | 新增节点（含新增 `question` 节点） | `null` → 新节点文本 | `added` +1；若为 `question` 另 `new_questions` +1 |
| `node_removed` | 删除节点（删除父节点时其后代各自也会生成一条删除项） | 旧节点文本 → `null` | `removed` +1 |
| `node_moved` | 父节点改变，或在共同保留的兄弟节点中的相对顺序改变（另带 `old_path`、`new_path`） | `null` → `null` | `moved` +1 |
| `text_changed` | 节点文本变化 | 旧文本 → 新文本 | `text_changed` +1 |
| `type_changed` | 节点类型变化 | 旧类型字符串 → 新类型字符串 | `other_changed` +1 |
| `note_changed` | 备注变化 | 旧备注 → 新备注 | `other_changed` +1 |
| `options_changed` | 建议答案数组变化（节点当前为 `question` 时比较） | 旧数组 → 新数组（无值时为 `[]`） | `other_changed` +1 |
| `answer_set` | 问题首次被回答（原 `answer` 为空串，新 `answer` 不同） | `""` → 新回答 | `answered` +1 |
| `answer_changed` | 原回答非空且被修改（含把回答清回空串的情况） | 旧回答 → 新回答 | 新回答非空时 `answered` +1；清回空串时 `other_changed` +1 |

补充规则：

- **顺序变化判定**：`node_moved` 的同级顺序判断只看在新旧快照中都存在且父节点未变的「共同兄弟」之间的相对名次（`rankChanged`）；纯粹因为旁边新增了兄弟或删除了兄弟而导致的下标位移**不算移动**。
- **变更项排列顺序**：先按新树前序遍历输出新增/移动/文本/类型/备注/选项/回答类变更，最后按旧树前序遍历顺序输出所有被删除节点的 `node_removed` 变更。
- **`answer_set` / `answer_changed` 的前提**：只有在新旧节点都作为 `question` 参与比较时才会比较 `answer` 和 `options`（若类型从 `topic` 改成 `question`，`answer` 变化不会单独产生 `answer_set` 项，而会有 `type_changed`）。
- **清空回答**：把非空回答清回空串时，变更项仍是 `answer_changed`（`old` 为旧回答、`new` 为 `""`），但它不算「新回答」——计入 `summary.other_changed` 而非 `summary.answered`，问题重新回到待澄清状态（计入 `summary.open_questions`），`changelog_md` 中单列在「回答已清除的问题」小节（只写原回答）。
- `summary` 共 8 个整数字段：`added`、`removed`、`moved`、`text_changed`、`other_changed`、`answered`、`new_questions`、`open_questions`（最后一个始终取目标树——即新快照/草稿——中 `type=question` 且 `answer` 为空的节点数）。

## 产物（架构图 / 静态 HTML 包）

### `source` 的三种来源

`publish_artifact` 的 `source` 字段必须且只能填 `file_path`、`url`、`content_base64` 中的一个（其余保持空或省略；若一个都没填或填了多个，报 400）：

| 来源字段 | 格式与行为 | 限制 |
|---|---|---|
| `file_path` | 服务器本地 zip 路径。绝对路径直接使用；相对路径会依次拼接 `DEV_ASSISTANT_ALLOWED_UPLOAD_ROOTS` 中的每个根目录尝试。必须用 `filepath.EvalSymlinks` 解析符号链接后的真实路径，且真实路径仍位于允许根目录内。 | 必须是普通文件，大小 ≤ 50 MB。不在允许根目录内（含符号链接逃逸）返回 **403**「文件不在允许的目录内」。 |
| `url` | `http` 或 `https` URL，由服务端发起 GET 下载。 | 仅接受 HTTP `200`；重定向最多跟随 **5** 次；TCP 拨号超时 30 秒，整体下载超时 2 分钟；下载大小上限 50 MB（按 `Content-Length` 预检 + 实际读取 `io.LimitReader` 双重限制）。默认拦截回环/内网/私有/链路本地/CGNAT 等目标 IP（在 `DialContext` 拨号阶段对 IP 拦截，可防域名解析绕过，对重定向后的地址同样生效），仅 `DEV_ASSISTANT_ALLOW_PRIVATE_FETCH=1` 时放行。 |
| `content_base64` | zip 文件的 Base64 字符串（兼容标准带填充 `base64.StdEncoding` 与无填充 `base64.RawStdEncoding` 解码）。 | Base64 不合法或解码为空返回 400；解码后 zip 大小上限 50 MB；同时受 HTTP/MCP 请求体上限 `DEV_ASSISTANT_MAX_BODY_MB`（默认 64 MiB）约束。 |

### zip 校验限制（`internal/artifacts/artifacts.go`）

上传的 zip 在写入正式目录前会先解压到 `data/artifacts/.staging/` 暂存区校验，任一项不通过则清理暂存目录并返回 400：

- **压缩包本身大小**：`MaxZipBytes = 50 MiB`（50 << 20 = 50 MB 级字节数），不能为空文件。
- **解压后总大小**：`MaxTotalBytes = 200 MiB`（200 << 20）。先按各文件声明的解压大小预累计，再在实际写出文件字节时按实际字节数二次封顶（防解压炸弹）。
- **单文件大小**：`MaxFileBytes = 50 MiB`，解压后任何单个文件不能超过 50 MiB（实际写出时也按剩余总配额限制读取）。
- **文件数量**：`MaxFiles = 5000`（只计算文件条目，目录条目和自动忽略项不计入；第 5001 个文件报错）。
- **路径与条目类型安全**：
  - 条目名必须是以 `/` 分隔的相对路径，拒绝空路径、以 `/` 开头的绝对路径、含反斜杠 `\` 或 NUL 字节的路径、`path.Clean` 后等于 `.` / `..` / 以 `../` 开头的越界路径。
  - 拒绝符号链接（`mode&os.ModeSymlink != 0`）以及一切非普通文件（`!mode.IsRegular()`，如设备、管道等）。
  - 路径规范化后**不允许重复文件**（如同一目录下等价路径出现两次会报「压缩包包含重复文件」）。
  - 自动忽略 `.DS_Store`、名为 `__MACOSX` 或其下的所有条目（不计入清单与数量）。
  - 解压写出到磁盘时会再次校验目标绝对路径仍位于暂存目录内。
- **入口文件必须存在**：`entry`（默认 `"index.html"`，同样经过 `CleanPath` 校验，须为合法包内相对路径）必须在 zip 的非忽略文件列表中真实存在，否则报 `压缩包中找不到入口文件 "<entry>"`。入口可以是子目录路径（如 `dist/index.html`），但会原样作为入口文件路径使用。

### 扩展名白名单（作用于在线预览，不拦截上传）

- 上传 zip 时**不会因为包内文件扩展名不在白名单中而拒绝整个 zip**（只要通过上面的路径/大小/文件类型校验即可入库并下载）。
- 白名单控制的是**通过签名 URL 在线访问单个文件时是否允许直接输出**（`AllowedExtension` / `ServeFile`）。扩展名不区分大小写，允许的内联预览类型为：

| 类别 | 扩展名 | 返回的 `Content-Type` |
|---|---|---|
| HTML / 样式 / 脚本 / 数据 | `.html`、`.htm` | `text/html; charset=utf-8` |
| | `.css` | `text/css; charset=utf-8` |
| | `.js`、`.mjs` | `text/javascript; charset=utf-8` |
| | `.json`、`.map` | `application/json; charset=utf-8` |
| | `.wasm` | `application/wasm` |
| 图片 | `.png`、`.jpg`、`.jpeg`、`.gif`、`.svg`、`.webp`、`.avif`、`.ico` | 对应图片 MIME（`image/png`、`image/jpeg`、`image/gif`、`image/svg+xml`、`image/webp`、`image/avif`、`image/x-icon`） |
| 字体 | `.woff`、`.woff2`、`.ttf`、`.otf` | `font/woff`、`font/woff2`、`font/ttf`、`font/otf` |
| 纯文本与文本格式 | `.txt`、`.md` | `text/plain; charset=utf-8`（注意 `.md` 按纯文本返回，不渲染 HTML） |
| | `.csv` | `text/csv; charset=utf-8` |
| | `.xml` | `application/xml; charset=utf-8` |

- 请求不在白名单内的扩展名（如 `.zip`、`.pdf`、`.exe`、无扩展名文件）时返回 **403 `该文件类型不允许在线预览`**。在线渲染接口仅允许 `GET` 和 `HEAD`，其它方法返回 **405**（带 `Allow: GET, HEAD`）。
- 在线访问包内某个目录路径（或路径为空时）会尝试返回该目录下的 `index.html`（若 `rel` 为空则先回退到该版本的 `entry` 字段）。

### 签名渲染 URL 格式与有效期

- **路径格式**：`/a/{artifactID}/{version}/{token}/{entry路径}`（每个路径段经 `url.PathEscape` 转义）。
  - 示例：`/a/art_1a2b3c4d5e6f/1/1j2k3l4m5.<43位base64url签名>/index.html`（`token` 段本身不含 `/`，由点号分隔为左右两段）。
  - `{token}` 结构为 `<expUnix 的 base36 编码>.<HMAC-SHA256(密钥, "{artifactID}|{version}|{expUnix}") 的 RawURLEncoding 字符串>`。
  - 校验时同时核对 `exp` 未过期（`now <= exp`，按 Unix 秒比较）与 HMAC 签名常量时间比较一致（`hmac.Equal`），签名与 `artifactID`、`version` 绑定——不同产物或不同版本之间不能混用同一个 token 路径前缀。
- **有效期**：`RenderTTL = 7 * 24 * time.Hour`，即 **7 天**。每次生成签名 URL 都按「当前时间 + 7 天」签发新的 `exp` 与 `expires_at`，旧的未过期 URL 在到期前依然可用。过期或篡改后访问返回 **403 `渲染链接无效或已过期`**。
- **返回值差异（注意 REST 与 MCP 的区别）**：
  - MCP `publish_artifact` 与 `get_artifact`：返回的 `render_url` 是拼接了站点基础 URL 的**绝对 URL**（方便直接发给用户或外部系统），基础 URL 取 agent 连入 MCP 的地址，或 `DEV_ASSISTANT_PUBLIC_URL`。
  - REST `GET /api/artifacts/{id}/versions/{n}/render-url`：返回的 `url` 是 **站内相对路径**（`/a/...`，不带域名），需配合前端同源使用；响应体为 `{"url": "/a/...", "expires_at": "..."}`。
  - 带签名 URL 下的资源加载**不检查登录会话 Cookie**，凭有效签名即可访问，方便直接发给未登录用户或第三方查看。

### 沙箱 iframe 与产物响应头

- **前端 iframe**：Web 产物预览页（`web/src/pages/ArtifactPage.tsx`）渲染 `<iframe sandbox="allow-scripts" …>`。`sandbox` 值**只有 `allow-scripts`**：
  - 允许产物内的 JavaScript 执行（交互图可用）；
  - **不包含 `allow-same-origin`**：iframe 运行在 opaque origin（不透明源）中，即使 `render_url` 与主站同域，产物脚本也无法读取主站 Cookie、`localStorage`、会话存储，也无法以主站同源身份发起带凭证的 API 请求；
  - 同时默认禁止顶层导航、弹窗、表单自动提交等未显式授权的能力。
- **HTTP 响应安全头**（`ServeFile`）：
  - `Content-Security-Policy: sandbox allow-scripts`：即使有人直接把 `render_url` 在新标签页顶层打开（脱离 Web 页的 iframe），浏览器依然会按 sandbox 策略处理该文档（同样只允许脚本、不授予同源权限）。
  - `X-Content-Type-Options: nosniff`：禁止 MIME 嗅探，配合严格白名单 `Content-Type` 防止把文本/数据文件当 HTML/脚本执行。
  - `Referrer-Policy: no-referrer`：产物内跳转外部链接或请求子资源时不泄露带签名的来源 URL。
  - `Access-Control-Allow-Origin: *`、`Cache-Control: private, max-age=3600`。
  - 主站普通 Web 页面响应则带 `X-Frame-Options: DENY`，防止主站管理界面被外部网页 iframe 嵌套。
- **磁盘存储与清理**：解压文件存于 `<data>/artifacts/{artifactID}/v{version}/`，原始 zip 存于 `<data>/artifacts/{artifactID}/v{version}.zip`（供下载接口使用，下载文件名 `{name}-v{n}.zip`）。同名同 `kind` 再次上传同版本号时不会覆盖历史版本（版本号递增）。

## REST API 概要

完整契约（请求体、响应示例、错误格式）见 **[docs/api.md](docs/api.md)**。以下概要与当前代码路由（`internal/httpapi/httpapi.go`）对应：

### 通用约定

- 业务接口前缀为 `/api`，请求和响应均为 `application/json; charset=utf-8`；时间字段为 RFC 3339（带纳秒）字符串，可空时间为 `null`。
- 除 `POST /api/auth/login`、`GET /api/health` 和公开协作接口（以 `/api/share/` 为前缀的所有路径，即 `/api/share/{token}` 及其子路径，凭链接令牌鉴权）外，所有 `/api/` 接口都要求会话 Cookie `da_session`（HttpOnly，30 天有效），未登录返回 `401 {"error":"未登录"}`。注意不带尾斜杠的 `/api/share` 不以 `/api/share/` 开头，仍需会话；协作 MCP 令牌（`st_` 前缀）也不能作为 Cookie 调用 `/api/` 接口。
- 同源校验：除 `POST /api/auth/login` 和 `GET /api/health` 外，`/api/` 下所有非 `GET`/`HEAD`/`OPTIONS` 请求（包括公开协作接口）若携带非空 `Origin` 头，解析出的 Host 必须与请求 `Host` 或 `X-Forwarded-Host`（整体去首尾空白，不拆分逗号列表）之一一致（不区分大小写），否则返回 **403 `{"error":"跨站请求被拒绝"}`**；不带 `Origin` 头的非浏览器客户端（如 curl）不受此限。除登录与健康检查外的 `/api/` 响应（含公开协作接口）统一带 `Cache-Control: no-store`；所有响应（含登录与健康检查）均带 `X-Content-Type-Options: nosniff` 与 `Referrer-Policy: no-referrer`。
- 错误响应统一为 JSON `{"error":"中文错误说明"}`（草稿冲突的 409 额外带 `"draft_rev": <当前草稿修订号>`）。常见状态码：`400` 参数/校验错误（含协作模式非法、备注或令牌名不合法、单次回答超 200 条、有效链接数或有效令牌数达到上限等）、`401` 未登录或改密当前口令错误、`403` 跨站请求被拒绝或**协作链接模式门禁拒绝**（问答模式链接访问浏览接口、只读模式链接提交回答、非读写模式链接写内容或访问 MCP 令牌接口等）、`404` 资源或路由不存在（**公开协作接口中，项目/导图/产物不在链接当前覆盖范围内也一律返回 404，不泄露存在性**）、`409` 冲突（草稿 `base_rev` 不一致、产物或令牌重名等）、`410` 分享链接已过期或已吊销（`分享链接已过期` / `分享链接已被吊销`）、`429` 登录限速、`500` 内部错误（固定为 `服务器内部错误`，详情只写服务端日志）。另：访问 `/mcp` 时缺少、无效、已吊销或已过期的令牌（含所属分享链接已吊销/过期/不再是读写模式的协作令牌）返回 **HTTP 401**（不是 403），带 `WWW-Authenticate: Bearer realm="dev-assistant"` 与 JSON-RPC 错误 `{"jsonrpc":"2.0","id":null,"error":{"code":-32001,"message":"访问令牌无效或已过期"}}`。
- 未匹配到具体接口的 `/api/...` 请求返回 `404 {"error":"接口不存在"}`。

### 路由分组速览

| 模块 | 方法与路径 |
|---|---|
| 认证 | `POST /api/auth/login`（公开，限速 10 次/分钟，成功设 Cookie）、`POST /api/auth/logout`（204）、`GET /api/auth/me`（含 `mcp_endpoint`）、`POST /api/auth/password`（改口令，204） |
| MCP 信息与令牌 | `GET /api/mcp-info`（`server_name`、`version`、`endpoint`、`tools`、`snippets`）、`GET /api/mcp-tokens`、`POST /api/mcp-tokens`（201，返回一次性 `secret`）、`DELETE /api/mcp-tokens/{id}`（吊销，204） |
| 项目 | `GET /api/projects`、`POST /api/projects`（201）、`GET /api/projects/{id}`（含 `maps`、`artifacts`）、`PATCH /api/projects/{id}`、`DELETE /api/projects/{id}`（级联删除导图、修订、产物记录、该项目下的分享链接及其协作令牌并清理产物磁盘文件，204） |
| 项目集 | `GET /api/collections`、`POST /api/collections`（201）、`PATCH /api/collections/{id}`、`DELETE /api/collections/{id}`（其中的项目变为未分组，但绑定该集合的分享链接及其协作令牌会被级联删除，204）。项目对象带 `collection_id`，`POST`/`PATCH /api/projects` 可用 `collection_id` 指定或改变归属（省略=不变、空串=移出） |
| 分享协作（所有者） | 项目：`GET /api/projects/{id}/shares`、`POST /api/projects/{id}/shares`（201，请求体可省略，可带 `mode` 与 `note`，返回一次性 `path`/`url`）、`DELETE /api/shares/{id}`（吊销链接并在同一事务吊销其下协作令牌，204）；项目集：`GET /api/collections/{id}/shares`、`POST /api/collections/{id}/shares`（201，`mode` 必须为 `readonly` 或 `readwrite`） |
| 公开协作·概览与问答（前缀 `/api/share/{token}`，免会话） | `GET /api/share/{token}`（概览，三种模式均可）、`GET /api/share/{token}/maps/{mapID}`（问题与草稿树，三种模式均可）、`PUT /api/share/{token}/maps/{mapID}/answers`（提交回答，`qa`/`readwrite` 可用，`readonly` 403） |
| 公开协作·浏览（`readonly`/`readwrite`） | `GET /api/share/{token}/projects/{projectID}/maps`、`GET /api/share/{token}/maps/{mapID}/view`、`GET /api/share/{token}/maps/{mapID}/preview-changelog`、`GET /api/share/{token}/maps/{mapID}/revisions`、`GET /api/share/{token}/maps/{mapID}/revisions/{minor}`、`GET /api/share/{token}/maps/{mapID}/diff`（查询参数 `from`、`to`）、`GET /api/share/{token}/maps/{mapID}/changes`（查询参数 `since`）、`GET /api/share/{token}/projects/{projectID}/artifacts`、`GET /api/share/{token}/artifacts/{id}`、`GET /api/share/{token}/artifacts/{id}/versions/{n}/render-url`、`GET /api/share/{token}/artifacts/{id}/versions/{n}/download`（`qa` 模式访问以上浏览接口均返回 403） |
| 公开协作·读写编辑（仅 `readwrite`） | `POST /api/share/{token}/projects/{projectID}/maps`（201）、`PUT /api/share/{token}/maps/{mapID}/draft`（200）、`POST /api/share/{token}/maps/{mapID}/publish`（201）、`POST /api/share/{token}/maps/{mapID}/restore`（200）、`DELETE /api/share/{token}/maps/{mapID}`（204）、`PATCH /api/share/{token}/artifacts/{id}`（200）、`DELETE /api/share/{token}/artifacts/{id}`（204）（非 `readwrite` 返回 403，目标不在范围内返回 404） |
| 公开协作·MCP 信息与令牌（仅 `readwrite`） | `GET /api/share/{token}/mcp-info`（200，返回 `server_name`/`endpoint`/`snippets`）、`GET /api/share/{token}/mcp-tokens`（200）、`POST /api/share/{token}/mcp-tokens`（201，一次性返回 `secret` 与 `endpoint`）、`DELETE /api/share/{token}/mcp-tokens/{id}`（204）（非 `readwrite` 均返回 403） |
| 导图（项目下） | `GET /api/projects/{id}/maps`、`POST /api/projects/{id}/maps`（201；`title` 可留空，留空继承项目标题） |
| 导图编辑与发布 | `GET /api/maps/{id}`、`GET /api/maps/{id}/meta`、`PUT /api/maps/{id}/draft`、`GET /api/maps/{id}/preview-changelog`、`POST /api/maps/{id}/publish`（201）、`POST /api/maps/{id}/restore`（200）、`DELETE /api/maps/{id}`（删除单张导图及其全部已发布版本，204） |
| 版本与差异 | `GET /api/maps/{id}/revisions`、`GET /api/maps/{id}/revisions/{minor}`（返回 `{"revision": {…修订字段, "snapshot": {"root":…}}}`）、`GET /api/maps/{id}/diff?from=<minor>&to=<minor\|draft>`、`GET /api/maps/{id}/changes?since=1.0`（不改已读状态） |
| 产物 | `GET /api/projects/{id}/artifacts`、`GET /api/artifacts/{id}`、`PATCH /api/artifacts/{id}`（改标题与描述；名称留空=继承项目标题，同项目同 `kind` 名称冲突返回 409）、`DELETE /api/artifacts/{id}`（删除单个产物及其全部版本并清理磁盘文件，204）、`GET /api/artifacts/{id}/versions/{n}/render-url`（返回站内相对签名 URL）、`GET /api/artifacts/{id}/versions/{n}/download`（下载 `application/zip`）。产物对象带 `name`（有效标题）与 `own_name`（自身标题，空表示继承） |
| 待办与健康检查 | `GET /api/inbox`、`GET /api/health`（公开，返回 `{"status":"ok","version":"0.1.0"}`） |

### `/api` 以外的 HTTP 路由

- `/mcp`、`/mcp/`：MCP Streamable HTTP 端点（用 Bearer Token / `?token=` 鉴权，不用会话 Cookie）。
- `/a/{artifactID}/{version}/{token}/{path...}`：产物签名渲染地址（HMAC 签名鉴权，不用会话 Cookie）。
- 其它非 `/api`、非 `/mcp`、非 `/a/` 的 `GET`/`HEAD` 路径：由前端静态文件服务处理——命中具体静态资源文件则直接返回（`assets/` 下的资源带 `Cache-Control: public, max-age=31536000, immutable`，其余如 `index.html` 带 `no-cache`）；未命中且无扩展名的路径回退到 `index.html`（支持 React Router 前端路由刷新）；带扩展名但找不到文件的路径返回 404。非 `GET`/`HEAD` 方法访问前端路由返回 405。

## 开发

### 前端开发（Vite 代理）

先让后端在 `3100` 端口运行（可用现有二进制或 `scripts/start.sh`），然后在 `web/` 目录启动 Vite 开发服务器：

```bash
cd web
pnpm install --frozen-lockfile   # 首次或依赖变更时
pnpm dev
```

- Vite 默认监听 `0.0.0.0:5173`（`strictPort: false`，5173 被占用时会自动换端口，看终端输出的实际端口），浏览器访问 Vite 的地址开发调试。
- `web/vite.config.ts` 中 `/api` 和 **`/a`** 代理到 `http://127.0.0.1:3100`（因此产物预览接口和签名图片也能通过 Vite 端口正常访问）。注意 `/mcp` 不在前端代理范围内（MCP 客户端直接连接后端 3100 端口即可）。
- **重要：不要把代理配置里的 `changeOrigin` 打开（不要改成 `true`）**：
  - 当前配置是 `changeOrigin: false`，转发请求保留浏览器原始的 `Host`（如 `localhost:5173`）。
  - 后端对写请求做同源校验：浏览器发的 POST/PUT/PATCH/DELETE 会带 `Origin: http://localhost:5173`。如果 `changeOrigin: true`，Vite 会把转发请求的 `Host` 改成 `127.0.0.1:3100`，后端发现 `Origin` 的 host（`localhost:5173`）≠ `r.Host`（`127.0.0.1:3100`），就会把所有写请求拒绝为 **403 `跨站请求被拒绝`**（而 GET 请求因为不检查 Origin 仍然正常，很容易误判成接口 bug）。

### 后端开发：直接读磁盘上的 `web/dist`

不想每次改前端都重编 Go 二进制时，先构建前端产物，再让后端从磁盘目录读取：

```bash
cd web && pnpm build && cd ..
DEV_ASSISTANT_WEB_DIR=web/dist ./bin/dev-assistant
# 或者：DEV_ASSISTANT_WEB_DIR=web/dist ./scripts/start.sh
```

- `DEV_ASSISTANT_WEB_DIR` 支持相对路径（代码会相对当前工作目录转成绝对路径）。
- 之后修改前端代码只需在 `web/` 重新运行 `pnpm build`（`vite build` 默认会清空并重新生成 `dist`），刷新浏览器即可看到新前端（`index.html` 响应头是 `Cache-Control: no-cache`），不用重启 Go 服务。若 Go 源码有改动，用 `./scripts/build.sh --skip-web` 重新编译后端再重启即可。

### 测试与检查命令

后端（仓库根目录执行；若默认 `proxy.golang.org` 网络不通，可前缀 `GOPROXY=https://goproxy.cn,direct`）：

```bash
go test ./...
```

前端单元测试、类型检查与构建（在 `web/` 目录执行）：

```bash
cd web
pnpm typecheck   # tsc --noEmit
pnpm test        # vitest run（jsdom 环境，匹配 src/**/*.test.{ts,tsx}）
pnpm build       # tsc --noEmit && vite build（先类型检查再打包到 web/dist）
pnpm e2e         # node scripts/e2e.mjs（端到端联调脚本，见下方注意事项）
```

**`pnpm e2e` 注意事项**（阅读 `web/scripts/e2e.mjs` 得出，与单元测试完全不同）：

1. **不会自动启动后端**，而是连接一个已经在运行的服务：默认目标为 `http://127.0.0.1:3100`（若未就绪直接退出码 2）。可以用环境变量或参数指定地址与等待秒数，例如：
   - `pnpm e2e -- --url=http://127.0.0.1:3100 --wait=180`（或不经 pnpm 直接运行 `node scripts/e2e.mjs --url=http://127.0.0.1:3100 --wait=180`）。
2. **浏览器依赖**：使用 `playwright-core` 启动本机 Chromium，可执行文件路径取环境变量 `CHROME_PATH`（未设置时默认 `/root/.cache/ms-playwright/chromium-1217/chrome-linux64/chrome`）。若机器上没有该 Chromium，需先安装浏览器并设置 `CHROME_PATH`。
3. **凭据与数据目录硬编码读取**：脚本固定读取 **`<仓库根>/data/credentials.json`** 中的 `password` 字段登录（与目标实例用的 `DEV_ASSISTANT_DATA_DIR` 无关，路径写死在脚本里）。同时它会连接目标服务**真实创建项目与项目集、调用 MCP 发布版本与 zip 产物、新建/吊销令牌、生成并吊销协作链接（另开一个不带会话 Cookie 的浏览器上下文访问协作页）并写截图到 `web/e2e-screenshots/`**。脚本结束时只清理它自己创建的项目、项目集和未吊销的测试令牌（协作链接随测试项目一并删除）。
4. 因此请只在专用测试环境运行 `pnpm e2e`；若要隔离运行，可另起一个端口（如 `DEV_ASSISTANT_ADDR=127.0.0.1:3101`）并确保该实例使用仓库默认 `./data`（使 `data/credentials.json` 与目标实例口令一致），再用 `--url=http://127.0.0.1:3101` 执行 `node scripts/e2e.mjs`。

## 目录结构

```text
/root/dev-assistant
├── cmd/dev-assistant/main.go     # 启动、配置、路由装配（version = "0.1.0"）
├── internal/
│   ├── config/                   # 环境变量与默认值
│   ├── mindmap/                  # 树操作、校验、diff、changelog（纯函数）
│   ├── store/                    # SQLite schema、迁移、查询
│   ├── service/                  # 项目、导图、版本、产物、认证、MCP 令牌
│   ├── httpapi/                  # REST 处理器、会话中间件
│   ├── mcpapi/                   # MCP 工具注册、令牌中间件
│   ├── artifacts/                # zip 校验/解压、签名 URL、静态服务
│   └── apperr/                   # 带 HTTP 状态码的错误类型
├── web/                          # Vite + React 前端（dist 被 web/embed.go 内嵌）
├── docs/api.md                   # REST 契约（详细字段与示例以此文件为准）
├── scripts/                      # build.sh（构建二进制）、start.sh（启动二进制）
└── data/                         # 运行时数据（SQLite、产物、credentials.json，默认被 .gitignore 忽略）
```

## 安全说明

- **口令哈希存储**：登录口令只在 `settings` 表保存 `bcrypt`（`bcrypt.DefaultCost`）哈希；`POST /api/auth/password` 修改口令须验证当前口令正确（否则 401），新口令长度要求 **8–128 个字符**（按 rune 计）。首次自动生成的明文口令只出现在权限为 `0600` 的 `credentials.json` 中，数据目录权限为 `0700`。
- **会话 Cookie 安全**：会话 Cookie 名为 `da_session`，设置 `HttpOnly: true`（防 XSS 脚本读取）、`SameSite: Lax`、`Path=/`，有效期 **30 天**（`SessionTTL`）；在 HTTPS 直连或请求带 `X-Forwarded-Proto: https` 时自动加 `Secure` 属性。数据库 `sessions` 表只存会话 token 的 SHA-256 哈希，登出会删除服务端会话记录并下发过期 Cookie。已认证 `/api/` 响应带 `Cache-Control: no-store`，页面响应带 `X-Frame-Options: DENY` 与 `X-Content-Type-Options: nosniff`。
- **登录限速与同源检查**：登录接口按客户端 IP 限速（1 分钟窗口内失败满 10 次返回 429，成功登录清空计数；仅当直连对端为回环地址时才采信 `X-Forwarded-For` 最后一段）。除 `POST /api/auth/login` 与 `GET /api/health` 外的 `/api/` 非 `GET`/`HEAD`/`OPTIONS` 请求（含公开协作接口）在携带非空 `Origin` 头时检查同源，跨站请求返回 403。
- **MCP 令牌只存哈希**：`mcp_tokens` 表存 `token_hash`（SHA-256 hex）和 `token_prefix`（前 11 字符）用于列表展示，不存完整明文（首次自动写入的 `credentials.json` 是唯一保存初始明文的地方）。`TokenDTO` 字段不包含 `secret` 或 `token_hash`。有效令牌最多 20 个，支持 1–3650 天过期时间或永久有效；吊销与过期判断在每次请求时实时生效。`last_used_at` 按 1 分钟节流更新以减少数据库写放大。
- **协作链接与协作令牌只存哈希、按模式与范围授权**：`share_links` 表只存链接 `token_hash`（SHA-256 hex）与 `token_prefix`（前 11 字符），链接明文（`sl_…`）只在创建时返回一次；有效期固定 7 天，过期与吊销在每次请求时实时生效，链接过期或已吊销访问返回 410（`分享链接已过期` / `分享链接已被吊销`），链接不存在或链接令牌长度非法（去空白后 <12 或 >200 字符）返回 404。权限按模式区分并由服务端在每次请求强制校验：`qa` 可获取导图问题列表与草稿树并提交问题回答（不能调用版本/差异/产物浏览接口，不能清空已有回答或改结构）、`readonly` 可浏览范围内导图与产物但不能写、`readwrite` 可读写范围内导图与产物并自助获取 MCP 令牌。范围上：项目链接只覆盖单个项目；项目集链接按请求的**实时归属**覆盖集合内当前项目（未来移入的自动获得访问，移出后立即失去）；范围外的项目、导图、产物在公开协作 REST 与协作 MCP 中都一律按 **404「不存在」**处理，不泄露存在性；协作者与协作令牌均不能创建/修改/删除项目、移动项目归属或管理分享链接。读写链接自助签发的**协作 MCP 令牌**（`share_mcp_tokens` 表，secret 前缀 `st_`）同样只存哈希与 11 位 `token_prefix`，明文只显示一次；令牌 `expires_at` 等于链接 `expires_at`，链接过期、被吊销（吊销链接会在同一事务中吊销其下所有未吊销令牌）或所属项目/项目集被删除（外键 `ON DELETE CASCADE` 物理删除链接与令牌记录）时令牌立即失效（`/mcp` 返回 401）。注意：协作链接与协作令牌本身即凭证，`readwrite` 模式下持有者即可改动与删除内容、签发新令牌，请谨慎分发；吊销分享链接也不会使已签发的产物渲染签名 URL（`/a/…`，7 天有效）提前失效。
- **产物沙箱与响应头隔离**：Web 端用 `<iframe sandbox="allow-scripts">`（无 `allow-same-origin`，隔离同源 Cookie/存储），服务端对产物响应额外下发 `Content-Security-Policy: sandbox allow-scripts` 与 `X-Content-Type-Options: nosniff`，并在签名 URL 上绑定产物 ID、版本和过期时间（HMAC-SHA256 防篡改、7 天过期）。预览扩展名白名单、固定 `Content-Type` 映射与 `Referrer-Policy: no-referrer` 进一步降低内容嗅探与信息泄露风险。注意：**签名 URL 本身即凭证**，有效期内任何拿到链接的人都可访问对应版本产物，请按需分发。
- **SQL 参数化与事务**：`internal/store` 的查询统一使用 `?` 占位符参数化执行（表名、列名为代码内固定常量，不拼接用户输入），杜绝 SQL 注入。SQLite 开启 `foreign_keys(1)`（外键级联删除）、`journal_mode(WAL)` 和 `busy_timeout(10000)`（10 秒锁等待），并限制 `SetMaxOpenConns(1)` 串行化写入、避免锁竞争；多步写操作放在 `WithTx` 事务里执行。各业务实体 ID（`prj_`、`map_`、`rev_`、`art_`、`ver_`、`tok_` 前缀加随机 hex）与节点 ID 均用 `crypto/rand` 生成。
- **请求体与超时限制**：REST JSON 解码经 `http.MaxBytesReader` 包裹，MCP Streamable HTTP 也设置了 `MaxRequestBodyBytes`，统一受 `DEV_ASSISTANT_MAX_BODY_MB` 限制（默认 64 MiB，配置范围 1–1024 MB），超限返回 400「请求体超过大小限制」而不是耗尽内存。HTTP 服务设置 `ReadHeaderTimeout: 15s`、`IdleTimeout: 2m`。
- **上传根目录限制**：`file_path` 来源读取本地文件前，会用 `filepath.EvalSymlinks` 解析所有符号链接，再用真实路径做根目录边界检查（`rootReal` 相等或带分隔符前缀匹配），并拒绝非普通文件和超过 50 MiB 的文件，防止通过 `..` 或符号链接读取 `data/credentials.json` 等敏感文件（除非误把根目录配成 `/` 之类过宽目录，生产环境建议把 `DEV_ASSISTANT_ALLOWED_UPLOAD_ROOTS` 收窄到专用上传目录）。
- **URL 拉取默认禁止回环/内网（SSRF 防护）**：`url` 来源只允许 `http`/`https`，默认在 TCP 建连时拦截 `127.0.0.0/8` 等回环地址、`10/8` `172.16/12` `192.168/16` 私网、链路本地地址、组播地址、未指定地址、`0.0.0.0/8`、`100.64.0.0/10`（运营商级 NAT）以及 IPv6 ULA `fc00::/7`；限制重定向 ≤ 5 次、总超时 2 分钟、响应体 ≤ 50 MiB。只有显式设置 `DEV_ASSISTANT_ALLOW_PRIVATE_FETCH=1` 才会放开内网拉取。
- **部署暴露面提醒**：服务本身只提供明文 HTTP（没有内建 TLS 终止和 `Set-Cookie` 之外的 HSTS），且默认监听 `0.0.0.0:3100` 对所有网卡开放。若暴露在公网，建议放在 Nginx/Caddy 等 HTTPS 反向代理后，并设置 `DEV_ASSISTANT_PUBLIC_URL=https://你的域名`；仅限本机使用时可设 `DEV_ASSISTANT_ADDR=127.0.0.1:3100` 并妥善保管 `data/credentials.json`（不要提交进版本库，根目录 `.gitignore` 已默认忽略 `data/`）。

## 已知限制

- **单用户模型**：整个系统只有一个共享登录口令（无多用户账号、角色、权限隔离），所有登录者在同一个空间里看到同样的项目、草稿与令牌管理权限。多个浏览器或 agent 同时编辑同一导图草稿时，仅靠 `draft_rev` 乐观锁在 Web 端提示冲突（agent 的 MCP 节点编辑接口基于事务直接改草稿，不与 Web 的 `base_rev` 冲突检测互锁），不适合多人实时同图共编。
- **项目集只在 Web 端与 REST 管理**：MCP 没有项目集相关工具，agent 用 `create_project` 创建的项目默认「未分组」，需要用户在 Web 端移动。项目集不能嵌套，一个项目最多属于一个项目集。
- **协作链接的范围粒度与生命周期固定**：最小授权单位是一个项目或一个项目集，**不能只分享某一张导图或某一个产物**；有效期固定 7 天，不能自定义有效期或续期，只能到期后重建。项目集链接不支持问答模式。没有 MCP 工具可创建或吊销分享链接（所有者只能在 Web 端或通过带会话 Cookie 的 REST 操作），协作接口与协作令牌也**不能管理项目本身**（不能创建/重命名/删除项目，不能把项目移入或移出项目集）。协作者通过 `/answers` 提交的回答直接写入共享草稿（受 `draft_rev` 乐观锁保护），不会通知项目所有者，也不记录协作者身份（`readwrite` 模式发布版本时 `published_by` 统一记为 `user`）。
- **轮询而非实时协作**：Web 前端不用 WebSocket 或 SSE 推送变更，导图页每 10 秒轮询一次 `GET /api/maps/{id}/meta` 拉取轻量状态（因此 agent 改了草稿或发布了新版本，Web 页面最多约 10 秒后才知道；若本地有未保存修改或冲突需手动处理）。MCP 的 Streamable HTTP 响应也配置为普通 JSON（`JSONResponse: true`），不提供 SSE 事件流推送。
- **无 Webhook / 邮件通知**：发布新版本、新增问题或回答问题都不会主动触发 Webhook、邮件、IM 机器人等外部通知；`get_changes` 也需要 agent 主动调用（或按 `since_version` 轮询）才能拿到变更。
- **导图不能导出图片 / PDF**：Web 前端和 MCP 均不提供把思维导图导出为 PNG/JPG/SVG/PDF 的功能（`get_map` 只支持 JSON 树 `tree` 和 Markdown 文本大纲 `markdown` 两种格式）。如需可视化分享，可把导图整理成静态 HTML 页面打包 zip 通过产物预览分享，或用户自行截图。
- **产物无版本间 diff**：产物只记录每个版本完整的 zip 快照、大小、文件数量与文件路径清单（`path`、`size`），支持版本切换预览和下载任意版本的 zip，但不提供两个产物版本之间的文件增删对比、文本 diff 或二进制 diff 接口（同名同 `kind` 上传只做全量新版本覆盖指针）。
- **导图/产物的单独删除与 `major` 复用**：REST 支持单独删除单张导图（`DELETE /api/maps/{id}`，连带其全部已发布版本）和单个产物（`DELETE /api/artifacts/{id}`，连带其全部版本并清理磁盘上的 zip 文件），返回 204；读写协作链接也可删除链接范围内的单张导图和单个产物。但 **MCP 没有删除导图或删除产物的工具**（删除整个项目只能通过 REST `DELETE /api/projects/{id}`，会连带删除其下所有导图、版本、产物记录与产物磁盘文件，以及该项目名下的分享链接与协作令牌）。另外，新建导图的 `major` 取当前项目 `MAX(major) + 1`：如果删除了当前 `major` 最大的那张导图，**下一张新建导图会复用该 `major`**，因此不能再假设 `major` 严格单调递增不复用（版本号前缀 `v{major}.` 可能对应到后建的另一张导图）。
