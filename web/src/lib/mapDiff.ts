import { apiFetch } from './api';
import { buildDiffView, type NodeDiffMeta } from './diff';
import { normalizeTree } from './tree';
import type {
  ChangeItem,
  DiffResponse,
  MindNode,
  RevisionDetailResponse,
  Summary,
  TreeData,
} from '../types';

/** 表示“首次发布前 / 无历史版本”的虚拟基准值，不会直接传给后端 /diff */
export const INITIAL_FROM = -1;

export interface ActiveDiffView {
  from: number;
  to: number | 'draft';
  fromLabel: string;
  toLabel: string;
  data: DiffResponse;
  baseTree: TreeData;
  viewTree: TreeData;
  metaById: Map<string, NodeDiffMeta>;
}

/**
 * 找到目标版本在已发布版本序列中的上一版本 minor。
 * 后端首个发布版本的 minor 为 0（v{major}.0），因此没有上一版本时返回 null，而不是 0。
 */
export function findPreviousMinor(sortedDescMinors: number[], targetMinor: number): number | null {
  const desc = [...sortedDescMinors].sort((a, b) => b - a);
  const idx = desc.indexOf(targetMinor);
  if (idx !== -1) {
    return idx + 1 < desc.length ? desc[idx + 1] : null;
  }
  const smaller = desc.filter((m) => m < targetMinor);
  return smaller.length > 0 ? smaller[0] : null;
}

/**
 * 初始基准对比（无上一发布版本）：以目标快照或草稿为渲染树，
 * 将全部非根节点标记为新增绿，避免请求不存在的 from 版本导致 404。
 */
export function buildInitialBaselineDiffView(
  rawTree: TreeData,
  to: number | 'draft',
  toLabel: string,
): ActiveDiffView {
  const baseTree = normalizeTree(rawTree);
  const changes: ChangeItem[] = [];
  let openQuestions = 0;
  let questionCount = 0;

  const walk = (node: MindNode, ancestors: string[]) => {
    if (node.type === 'question') {
      questionCount += 1;
      if (!node.answer || !String(node.answer).trim()) openQuestions += 1;
    }
    if (ancestors.length > 0) {
      changes.push({
        kind: 'node_added',
        node_id: node.id,
        node_type: node.type,
        text: node.text,
        path: ancestors,
        new: node.text,
      });
    }
    (node.children || []).forEach((child) => walk(child, [...ancestors, node.text]));
  };
  walk(baseTree.root, []);

  const summary: Summary = {
    added: changes.length,
    removed: 0,
    moved: 0,
    text_changed: 0,
    other_changed: 0,
    answered: 0,
    new_questions: questionCount,
    open_questions: openQuestions,
  };
  const data: DiffResponse = {
    changes,
    summary,
    changelog_md: `## 首次发布内容预览\n\n当前${to === 'draft' ? '草稿' : '版本'}包含 **${changes.length}** 个子节点、**${questionCount}** 个问题（其中待澄清 **${openQuestions}** 个）。首次发布后以上节点全部计为新增。`,
  };
  const built = buildDiffView(baseTree, changes);
  return {
    from: INITIAL_FROM,
    to,
    fromLabel: '初始（全部新增）',
    toLabel,
    data,
    baseTree,
    viewTree: built.tree,
    metaById: built.metaById,
  };
}

function extractSnapshot(res: RevisionDetailResponse): TreeData | null {
  // 后端 Go 返回顶层 snapshot，api.md 写 snapshot 位于 revision 内 —— 两者兼容
  const snap = res?.snapshot || res?.revision?.snapshot;
  return snap && snap.root ? snap : null;
}

/**
 * 请求两版本（或草稿）之间的 diff，并构建用于画布只读预览的树与高亮映射。
 * from 为 null 或 INITIAL_FROM 时走本地“初始基准（全部新增）”预览，不调用后端 /diff。
 * to 为具体版本号时以该版本快照为基准渲染（保证 node_added 节点也存在于渲染树中）；
 * to 为 'draft' 时优先使用调用方传入的 draftTree。
 */
export async function fetchActiveDiffView(params: {
  mapId: string;
  from: number | null;
  to: number | 'draft';
  draftTree?: TreeData;
  fromLabel?: string;
  toLabel?: string;
  /** 自定义导图接口前缀（如分享链接下的 /api/share/{token}/maps/{id}），默认走登录态 /api/maps/{id} */
  basePath?: string;
}): Promise<ActiveDiffView> {
  const { mapId, from, to, draftTree } = params;
  const apiBase = params.basePath || `/api/maps/${encodeURIComponent(mapId)}`;

  if (from === null || from < 0) {
    let targetTree: TreeData | undefined;
    if (to === 'draft') {
      if (draftTree) {
        targetTree = { root: structuredClone(draftTree.root) };
      } else {
        const full = await apiFetch<{ draft: TreeData }>(apiBase);
        targetTree = { root: structuredClone(full.draft.root) };
      }
    } else {
      const res = await apiFetch<RevisionDetailResponse>(
        `${apiBase}/revisions/${to}`,
      );
      const snap = extractSnapshot(res);
      if (snap) {
        targetTree = { root: structuredClone(snap.root) };
      }
    }
    if (!targetTree) {
      throw new Error('未获取到该版本快照，无法生成对比视图');
    }
    const view = buildInitialBaselineDiffView(
      targetTree,
      to,
      params.toLabel || (to === 'draft' ? '当前草稿' : `v1.${to}`),
    );
    return {
      ...view,
      fromLabel: params.fromLabel || view.fromLabel,
      toLabel: params.toLabel || view.toLabel,
    };
  }

  const diff = await apiFetch<DiffResponse>(
    `${apiBase}/diff?from=${from}&to=${encodeURIComponent(String(to))}`,
  );

  let baseTree: TreeData;
  if (to === 'draft') {
    if (draftTree) {
      baseTree = { root: structuredClone(draftTree.root) };
    } else {
      const full = await apiFetch<{ draft: TreeData }>(apiBase);
      baseTree = { root: structuredClone(full.draft.root) };
    }
  } else {
    const res = await apiFetch<RevisionDetailResponse>(
      `${apiBase}/revisions/${to}`,
    );
    const snapshot = extractSnapshot(res);
    if (snapshot) {
      baseTree = { root: structuredClone(snapshot.root) };
    } else if (draftTree) {
      baseTree = { root: structuredClone(draftTree.root) };
    } else {
      baseTree = { root: { id: 'root', type: 'topic', text: '根节点', children: [] } as MindNode };
    }
  }

  const built = buildDiffView(baseTree, diff.changes || []);
  return {
    from,
    to,
    fromLabel: params.fromLabel || `v1.${from}`,
    toLabel: params.toLabel || (to === 'draft' ? '当前草稿' : `v1.${to}`),
    data: diff,
    baseTree,
    viewTree: built.tree,
    metaById: built.metaById,
  };
}
