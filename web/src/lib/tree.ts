import type { MindNode, NodeType, TreeData } from '../types';
import { NODE_TYPES } from './format';

export function createNodeId(): string {
  const bytes = new Uint8Array(6);
  const cryptoObj = globalThis.crypto;
  if (cryptoObj && typeof cryptoObj.getRandomValues === 'function') {
    cryptoObj.getRandomValues(bytes);
  } else {
    for (let i = 0; i < bytes.length; i += 1) {
      bytes[i] = Math.floor(Math.random() * 256);
    }
  }
  const hex = Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('');
  return `n_${hex}`;
}

function normalizeType(raw: unknown): NodeType {
  return typeof raw === 'string' && (NODE_TYPES as string[]).includes(raw) ? (raw as NodeType) : 'topic';
}

export function normalizeNode(raw: unknown, fallbackId?: string): MindNode {
  const obj = (raw && typeof raw === 'object' ? raw : {}) as Record<string, unknown>;
  const type = normalizeType(obj.type);
  const id =
    typeof obj.id === 'string' && obj.id.trim()
      ? obj.id
      : fallbackId || createNodeId();
  const rawChildren = Array.isArray(obj.children) ? obj.children : [];
  const node: MindNode = {
    id,
    type,
    text: typeof obj.text === 'string' ? obj.text : String(obj.text ?? ''),
    note: typeof obj.note === 'string' ? obj.note : '',
    children: rawChildren.map((child) => normalizeNode(child)),
  };
  if (type === 'question') {
    node.answer = typeof obj.answer === 'string' ? obj.answer : '';
    node.options = Array.isArray(obj.options) ? obj.options.map((o) => String(o)) : [];
  }
  return node;
}

export function normalizeTree(raw: unknown): TreeData {
  const obj = (raw && typeof raw === 'object' ? raw : {}) as Record<string, unknown>;
  return { root: normalizeNode(obj.root, createNodeId()) };
}

export function cloneTree(tree: TreeData): TreeData {
  return JSON.parse(JSON.stringify(tree)) as TreeData;
}

export function findNode(root: MindNode, id: string): MindNode | null {
  if (root.id === id) return root;
  for (const child of root.children || []) {
    const found = findNode(child, id);
    if (found) return found;
  }
  return null;
}

export function findParent(root: MindNode, id: string): MindNode | null {
  for (const child of root.children || []) {
    if (child.id === id) return root;
    const found = findParent(child, id);
    if (found) return found;
  }
  return null;
}

/** 返回从根到目标节点的 id 链（包含 root 与目标节点）；找不到返回 null */
export function findPathIds(root: MindNode, id: string): string[] | null {
  if (root.id === id) return [root.id];
  for (const child of root.children || []) {
    const sub = findPathIds(child, id);
    if (sub) return [root.id, ...sub];
  }
  return null;
}

export function getDescendantIds(node: MindNode): string[] {
  const result: string[] = [];
  const stack = [...(node.children || [])].reverse();
  while (stack.length) {
    const cur = stack.pop()!;
    result.push(cur.id);
    for (let i = (cur.children || []).length - 1; i >= 0; i -= 1) {
      stack.push(cur.children[i]);
    }
  }
  return result;
}

export function countDescendants(node: MindNode): number {
  let count = 0;
  for (const child of node.children || []) {
    count += 1 + countDescendants(child);
  }
  return count;
}

export function isDescendant(root: MindNode, ancestorId: string, targetId: string): boolean {
  if (ancestorId === targetId) return true;
  const ancestor = findNode(root, ancestorId);
  if (!ancestor) return false;
  return getDescendantIds(ancestor).includes(targetId);
}

export function collectNodes(root: MindNode): MindNode[] {
  return [root, ...(root.children || []).flatMap((c) => collectNodes(c))];
}

export function findEmptyTextNode(root: MindNode): MindNode | null {
  if (!root.text || !root.text.trim()) return root;
  for (const child of root.children || []) {
    const found = findEmptyTextNode(child);
    if (found) return found;
  }
  return null;
}

export function canMoveNode(root: MindNode, nodeId: string, newParentId: string): boolean {
  if (!nodeId || !newParentId) return false;
  if (nodeId === root.id || nodeId === newParentId) return false;
  const node = findNode(root, nodeId);
  const parent = findNode(root, newParentId);
  if (!node || !parent) return false;
  // newParent 不能是 node 自己的后代
  return !getDescendantIds(node).includes(newParentId);
}

export function applyPatchToNode(node: MindNode, patch: Partial<MindNode>): MindNode {
  const next: MindNode = {
    ...node,
    children: node.children || [],
  };
  if (patch.text !== undefined) next.text = patch.text;
  if (patch.note !== undefined) next.note = patch.note;
  if (patch.type !== undefined) next.type = patch.type;

  if (next.type === 'question') {
    if (patch.answer !== undefined) {
      next.answer = patch.answer;
    } else if (next.answer === undefined) {
      next.answer = '';
    }
    if (patch.options !== undefined) {
      next.options = patch.options;
    } else if (next.options === undefined) {
      next.options = [];
    }
  } else {
    // 非问题节点不携带 answer / options 字段
    delete next.answer;
    delete next.options;
  }
  return next;
}

export function updateNodeImmutable(root: MindNode, id: string, patch: Partial<MindNode>): MindNode {
  if (root.id === id) return applyPatchToNode(root, patch);
  let changed = false;
  const nextChildren = (root.children || []).map((child) => {
    if (child.id !== id && !findNode(child, id)) return child;
    const updated = updateNodeImmutable(child, id, patch);
    if (updated !== child) changed = true;
    return updated;
  });
  if (!changed) return root;
  return { ...root, children: nextChildren };
}

export function insertChildImmutable(
  root: MindNode,
  parentId: string,
  child: MindNode,
  index?: number,
): MindNode {
  if (root.id === parentId) {
    const children = [...(root.children || [])];
    const clamped = index === undefined ? children.length : Math.max(0, Math.min(index, children.length));
    children.splice(clamped, 0, child);
    return { ...root, children };
  }
  let changed = false;
  const nextChildren = (root.children || []).map((c) => {
    if (c.id !== parentId && !findNode(c, parentId)) return c;
    const updated = insertChildImmutable(c, parentId, child, index);
    if (updated !== c) changed = true;
    return updated;
  });
  return changed ? { ...root, children: nextChildren } : root;
}

export function removeNodeImmutable(
  root: MindNode,
  id: string,
): { root: MindNode; removed: MindNode | null; parentId: string | null } {
  let removed: MindNode | null = null;
  let parentId: string | null = null;

  function walk(node: MindNode): MindNode {
    const idx = (node.children || []).findIndex((c) => c.id === id);
    if (idx !== -1) {
      removed = node.children[idx];
      parentId = node.id;
      const nextChildren = node.children.filter((c) => c.id !== id);
      return { ...node, children: nextChildren };
    }
    let changed = false;
    const nextChildren = (node.children || []).map((c) => {
      const u = walk(c);
      if (u !== c) changed = true;
      return u;
    });
    return changed ? { ...node, children: nextChildren } : node;
  }

  const nextRoot = walk(root);
  return { root: nextRoot, removed, parentId };
}

/**
 * 移动节点到 newParentId 下（index 为移动后在新父节点 children 中的目标下标，省略则追加到末尾）。
 * 校验失败（如移动根节点、移动到自己或后代下、节点不存在）时返回原树引用。
 */
export function moveNodeImmutable(
  root: MindNode,
  nodeId: string,
  newParentId: string,
  index?: number,
): MindNode {
  if (!canMoveNode(root, nodeId, newParentId)) return root;
  const { root: without, removed } = removeNodeImmutable(root, nodeId);
  if (!removed) return root;
  return insertChildImmutable(without, newParentId, removed, index);
}

export function ensureUniqueNodeIds(root: MindNode): MindNode {
  const seen = new Set<string>();
  function walk(node: MindNode): MindNode {
    let id = node.id && !seen.has(node.id) ? node.id : createNodeId();
    seen.add(id);
    const children = (node.children || []).map(walk);
    if (id !== node.id || children.some((c, i) => c !== node.children[i])) {
      return { ...node, id, children };
    }
    return node;
  }
  return walk(root);
}
