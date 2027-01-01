export type NodeType = 'topic' | 'question' | 'decision' | 'note';

export interface MindNode {
  id: string;
  type: NodeType;
  text: string;
  note?: string;
  answer?: string;
  options?: string[];
  children: MindNode[];
}

export interface TreeData {
  root: MindNode;
}

export type Summary = {
  added: number;
  removed: number;
  moved: number;
  text_changed: number;
  other_changed: number;
  answered: number;
  new_questions: number;
  open_questions: number;
};

export type ChangeKind =
  | 'node_added'
  | 'node_removed'
  | 'node_moved'
  | 'text_changed'
  | 'type_changed'
  | 'note_changed'
  | 'options_changed'
  | 'answer_set'
  | 'answer_changed';

export interface ChangeItem {
  kind: ChangeKind;
  node_id: string;
  node_type?: NodeType | string;
  text?: string;
  path?: string[];
  old?: unknown;
  new?: unknown;
  old_path?: string[];
  new_path?: string[];
}

export interface Project {
  id: string;
  name: string;
  description?: string;
  /** 项目所属项目集；为空或缺失表示未分组 */
  collection_id?: string | null;
  created_at?: string | null;
  updated_at?: string | null;
  map_count?: number;
  open_questions?: number;
  unacked_revisions?: number;
  artifact_count?: number;
}

export interface Collection {
  id: string;
  name: string;
  description?: string;
  project_count?: number;
  created_at?: string | null;
  updated_at?: string | null;
}

export interface MapListItem {
  id: string;
  major: number;
  title: string;
  /** 导图自己设置的标题；为空表示继承项目标题 */
  own_title?: string;
  latest_version: string | null;
  latest_minor: number | null;
  latest_published_at?: string | null;
  draft_dirty?: boolean;
  open_questions?: number;
  unacked_revisions?: number;
}

export interface ArtifactSummary {
  id: string;
  project_id?: string;
  kind: string;
  name: string;
  /** 产物自己设置的标题；为空表示继承项目标题 */
  own_name?: string;
  description?: string;
  created_at?: string | null;
  updated_at?: string | null;
  latest_version?: number | null;
  latest_published_at?: string | null;
  version_count?: number;
}

export interface ProjectDetailResponse {
  project: Project;
  maps: MapListItem[];
  artifacts: ArtifactSummary[];
}

export interface MapInfo {
  id: string;
  project_id: string;
  major: number;
  title: string;
  /** 导图自己设置的标题；为空表示继承项目标题 */
  own_title?: string;
  /** 项目标题，导图未设置标题时继承它 */
  project_name?: string;
  version: string | null;
  latest_minor: number | null;
  latest_published_at?: string | null;
  draft_rev: number;
  draft_updated_at?: string | null;
  has_unpublished_changes: boolean;
  open_questions: number;
  next_version: string;
}

export interface MapLatestInfo {
  minor: number;
  version: string;
  published_by: string;
  published_at: string;
  note?: string;
}

export interface MapResponse {
  map: MapInfo;
  draft: TreeData;
  latest?: MapLatestInfo | null;
}

export interface MapMeta {
  draft_rev: number;
  latest_minor: number | null;
  latest_published_at?: string | null;
  open_questions: number;
  has_unpublished_changes: boolean;
}

export interface DraftSaveResponse {
  draft_rev: number;
  latest_minor?: number | null;
  has_unpublished_changes: boolean;
  open_questions: number;
}

export interface OpenQuestionPreview {
  node_id: string;
  path: string[];
  text: string;
  options?: string[];
}

export interface PreviewChangelogResponse {
  next_version: string;
  has_changes: boolean;
  changelog_md: string;
  changes: ChangeItem[];
  summary: Summary;
  open_questions?: OpenQuestionPreview[];
}

export interface Revision {
  map_id: string;
  minor: number;
  version: string;
  published_by: string;
  published_at: string;
  note?: string;
  acked_at?: string | null;
  changelog_md?: string;
  changes?: ChangeItem[];
  summary?: Summary;
  title?: string;
}

export interface RevisionDetailResponse {
  revision: Revision & { snapshot?: TreeData };
  snapshot?: TreeData;
}

export interface DiffResponse {
  changes: ChangeItem[];
  summary: Summary;
  changelog_md: string;
}

export interface RestoreResponse {
  draft_rev: number;
  has_unpublished_changes: boolean;
}

export interface ArtifactVersionFile {
  path: string;
  size: number;
}

export interface ArtifactVersion {
  version: number;
  note?: string;
  entry?: string;
  zip_size?: number;
  file_count?: number;
  published_by?: string;
  published_at?: string;
  files?: ArtifactVersionFile[];
}

export interface ArtifactDetailResponse {
  artifact: ArtifactSummary & { project_id: string };
  versions: ArtifactVersion[];
}

export interface RenderUrlResponse {
  url: string;
  expires_at?: string | null;
}

export interface InboxQuestion {
  project_id: string;
  project_name: string;
  map_id: string;
  map_title: string;
  map_version?: string | null;
  node_id: string;
  path: string[];
  text: string;
  options?: string[];
}

export interface InboxRevision {
  project_id: string;
  project_name: string;
  map_id: string;
  map_title: string;
  version: string;
  minor?: number;
  published_at: string;
  published_by: string;
  note?: string;
}

export interface InboxResponse {
  open_questions: InboxQuestion[];
  unacked_revisions: InboxRevision[];
}

export interface McpTool {
  name: string;
  description: string;
}

export interface McpInfo {
  server_name: string;
  version: string;
  endpoint: string;
  tools: McpTool[];
  snippets: {
    generic: string;
    dsh: string;
    curl: string;
  };
}

export interface McpToken {
  id: string;
  name: string;
  prefix: string;
  created_at: string;
  last_used_at: string | null;
  expires_at: string | null;
  revoked_at: string | null;
}

export interface McpTokensResponse {
  tokens: McpToken[];
}

export interface McpTokenCreateResponse {
  token: McpToken;
  secret: string;
}

export type TokenStatus = 'active' | 'revoked' | 'expired';

export function getTokenStatus(token: McpToken, now: number = Date.now()): TokenStatus {
  if (token.revoked_at) return 'revoked';
  if (token.expires_at && new Date(token.expires_at).getTime() < now) return 'expired';
  return 'active';
}

export type SaveState = 'saved' | 'saving' | 'error' | 'conflict';
export type DiffStatus = 'added' | 'modified' | 'removed' | 'answered';

export type PublishBy = 'agent' | 'user' | string;

// ---- collaboration links ---------------------------------------------------

export type ShareScope = 'project' | 'collection';
export type ShareMode = 'qa' | 'readonly' | 'readwrite';

/** A collaboration link as listed for the owner; never holds the secret. */
export interface ShareLink {
  id: string;
  scope?: ShareScope;
  mode?: ShareMode;
  project_id?: string;
  collection_id?: string;
  prefix: string;
  note: string;
  created_at: string;
  expires_at: string;
  revoked_at: string | null;
  active: boolean;
}

export interface ShareMapItem {
  id: string;
  major: number;
  title: string;
  latest_version: string | null;
  draft_rev: number;
  question_count: number;
  open_questions: number;
}

export interface ShareProjectRef {
  id: string;
  name: string;
  description: string;
}

export interface ShareCollectionRef {
  id: string;
  name: string;
  description: string;
}

export interface ShareProjectView {
  project: ShareProjectRef;
  maps: ShareMapItem[];
  artifacts: ArtifactSummary[];
}

export interface ShareOverview {
  scope?: ShareScope;
  mode?: ShareMode;
  can_write?: boolean;
  can_get_mcp_token?: boolean;
  collection?: ShareCollectionRef;
  projects?: ShareProjectView[];
  /** Populated for project-scoped links (single project). */
  project?: ShareProjectRef;
  maps?: ShareMapItem[];
  expires_at: string;
}

/** Alias matching the backend ShareView DTO name. */
export type ShareView = ShareOverview;

export interface ShareQuestion {
  node_id: string;
  path: string[];
  text: string;
  note?: string;
  options: string[];
  answer?: string;
  answered: boolean;
}

export interface ShareMapDetail {
  id: string;
  project_id: string;
  major: number;
  title: string;
  draft_rev: number;
  draft_updated_at: string;
  open_questions: number;
}

export interface ShareMapView {
  map: ShareMapDetail;
  draft: TreeData;
  questions: ShareQuestion[];
}

export interface ShareCreateResponse {
  share: ShareLink;
  path: string;
  url: string;
}

export interface ShareSubmitResponse {
  meta: MapMeta;
}

/** MCP info exposed to a readwrite share link (snippets contain <令牌> placeholder). */
export interface ShareMcpInfo {
  server_name: string;
  endpoint: string;
  snippets: {
    generic: string;
    dsh: string;
    curl: string;
  };
}

export type ShareMcpToken = McpToken;

export interface ShareMcpTokensResponse {
  tokens: ShareMcpToken[];
}

export interface ShareMcpTokenCreateResponse {
  token: ShareMcpToken;
  secret: string;
  endpoint: string;
}
