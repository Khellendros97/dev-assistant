import type { ChangeItem, DiffStatus, MindNode, NodeType, TreeData } from '../types';
import { NODE_TYPES } from './format';
import { findNode, normalizeNode } from './tree';

export interface NodeDiffMeta {
  status: DiffStatus;
  changes: ChangeItem[];
  ghost: boolean;
}

export interface DiffViewResult {
  tree: TreeData;
  metaById: Map<string, NodeDiffMeta>;
}

const STATUS_PRIORITY: Record<DiffStatus, number> = {
  removed: 4,
  added: 3,
  answered: 2,
  modified: 1,
};

export function statusForChangeKind(kind: string): DiffStatus | null {
  switch (kind) {
    case 'node_added':
      return 'added';
    case 'node_removed':
      return 'removed';
    case 'answer_set':
    case 'answer_changed':
      return 'answered';
    case 'node_moved':
    case 'text_changed':
    case 'type_changed':
    case 'note_changed':
    case 'options_changed':
      return 'modified';
    default:
      return null;
  }
}

export function diffStatusLabel(status: DiffStatus): string {
  switch (status) {
    case 'added':
      return '新增';
    case 'modified':
      return '修改';
    case 'removed':
      return '删除';
    case 'answered':
      return '已回答';
  }
}

export function changeKindLabel(kind: string): string {
  switch (kind) {
    case 'node_added':
      return '新增节点';
    case 'node_removed':
      return '删除节点';
    case 'node_moved':
      return '移动位置';
    case 'text_changed':
      return '文本修改';
    case 'type_changed':
      return '类型修改';
    case 'note_changed':
      return '备注修改';
    case 'options_changed':
      return '建议选项修改';
    case 'answer_set':
      return '回答问题';
    case 'answer_changed':
      return '修改回答';
    default:
      return kind;
  }
}

/**
 * 契约约定 path 为祖先节点文本数组：包含根节点文本、不包含节点自身。
 * 根节点本身 path 为 []；根的直接子节点 path 为 [root.text]。
 */
function resolveAncestorPath(root: MindNode, rawSegments: string[]): MindNode | null {
  if (rawSegments.length === 0) return root;
  let cur: MindNode | null = root;
  let segments = rawSegments;
  if (rawSegments[0] !== root.text) {
    // 若首段在根的子节点中能匹配，则视作不含根文本的路径；否则仍跳过首段尝试
    const directChild = (root.children || []).find((c) => c.text === rawSegments[0]);
    if (!directChild) return null;
    segments = rawSegments;
  } else {
    segments = rawSegments.slice(1);
  }
  for (const seg of segments) {
    if (!cur) return null;
    const next: MindNode | undefined = (cur.children || []).find((c) => c.text === seg);
    cur = next || null;
  }
  return cur;
}

function resolveRemovedParent(root: MindNode, change: ChangeItem): MindNode {
  const rawPaths = [change.path, change.old_path].filter((p): p is string[] => Array.isArray(p));
  const candidates: string[][] = [];

  for (const p of rawPaths) {
    candidates.push(p);
  }
  // 兼容少数实现把节点自身文本也放进 path 末尾的情况（且不是普通祖先路径时）
  for (const p of rawPaths) {
    if (p.length > 0 && change.text && p[p.length - 1] === change.text) {
      candidates.push(p.slice(0, -1));
    }
  }

  for (const path of candidates) {
    const found = resolveAncestorPath(root, path);
    if (found) return found;
  }
  return root;
}

function asString(v: unknown): string {
  return typeof v === 'string' ? v : '';
}

/**
 * 根据 diff 变更列表构建用于画布渲染的树与高亮信息：
 * 删除的节点以红色虚线“幽灵节点”插回原父节点（依据旧路径文本匹配），不修改传入 tree。
 */
export function buildDiffView(tree: TreeData, changes: ChangeItem[]): DiffViewResult {
  const cloned: TreeData = JSON.parse(JSON.stringify(tree)) as TreeData;
  const metaById = new Map<string, NodeDiffMeta>();

  function record(id: string, change: ChangeItem, ghost = false) {
    const status = statusForChangeKind(change.kind);
    if (!status) return;
    const prev = metaById.get(id);
    if (!prev) {
      metaById.set(id, { status, changes: [change], ghost });
    } else {
      prev.changes.push(change);
      if (STATUS_PRIORITY[status] > STATUS_PRIORITY[prev.status]) {
        prev.status = status;
      }
      prev.ghost = prev.ghost || ghost;
    }
  }

  for (const change of changes || []) {
    if (!change || !change.node_id) continue;
    if (change.kind === 'node_removed') {
      continue;
    }
    record(change.node_id, change);
  }

  // 处理删除节点（可能多个删除节点共享同一父路径，放在同一父节点下；
  // 若整棵子树被删除，子级幽灵节点优先挂到同样被删除的父级幽灵节点下）
  const removedChanges = (changes || []).filter((c) => c && c.kind === 'node_removed' && c.node_id);
  const ghostAttach = new Map<string, MindNode[]>();
  const ghostByChange = new Map<ChangeItem, MindNode>();

  // 按 path 深度从浅到深处理，保证父级幽灵节点先创建
  const sortedRemoved = [...removedChanges].sort(
    (a, b) => (a.path?.length || 0) - (b.path?.length || 0),
  );

  for (const change of sortedRemoved) {
    const cPath = change.path || [];
    const lastSeg = cPath[cPath.length - 1];
    const prefixPath = lastSeg !== undefined ? cPath.slice(0, -1) : null;

    let targetParentNodeId: string | null = null;
    if (lastSeg !== undefined && prefixPath) {
      const candidateParent = sortedRemoved.find((r) => {
        if (r === change || r.text !== lastSeg) return false;
        const rPath = r.path || [];
        return rPath.length === prefixPath.length && rPath.every((seg, i) => seg === prefixPath[i]);
      });
      if (candidateParent) {
        const pGhost = ghostByChange.get(candidateParent);
        if (pGhost) targetParentNodeId = pGhost.id;
      }
    }

    const parentNodeId = targetParentNodeId || resolveRemovedParent(cloned.root, change).id;
    const rawType = change.node_type as string | undefined;
    const type: NodeType = rawType && (NODE_TYPES as string[]).includes(rawType) ? (rawType as NodeType) : 'topic';
    let id = change.node_id;
    if (
      findNode(cloned.root, id) ||
      [...(ghostAttach.get(parentNodeId) || [])].some((n) => n.id === id)
    ) {
      id = `${change.node_id}__removed`;
    }
    const ghostNode = normalizeNode(
      {
        id,
        type,
        text: asString(change.text) || asString(change.old) || '已删除节点',
        note: '',
        children: [],
      },
      id,
    );
    const list = ghostAttach.get(parentNodeId) || [];
    list.push(ghostNode);
    ghostAttach.set(parentNodeId, list);
    ghostByChange.set(change, ghostNode);
    record(id, change, true);
  }

  function attachGhosts(node: MindNode): MindNode {
    const children = (node.children || []).map(attachGhosts);
    const extra = ghostAttach.get(node.id) || [];
    if (!extra.length && children.every((c, i) => c === node.children[i])) {
      return node;
    }
    return { ...node, children: [...children, ...extra] };
  }

  const finalRoot = attachGhosts(cloned.root);
  return { tree: { root: finalRoot }, metaById };
}
