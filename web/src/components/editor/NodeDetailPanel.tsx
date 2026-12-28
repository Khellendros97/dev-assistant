import { useMemo } from 'react';
import {
  ArrowDown,
  ArrowUp,
  ChevronRight,
  GitBranch,
  HelpCircle,
  Trash2,
  X,
} from 'lucide-react';
import type { DiffStatus, MindNode, NodeType } from '../../types';
import { NODE_TYPES, nodeTypeLabel } from '../../lib/format';
import { findParent, getDescendantIds } from '../../lib/tree';
import { useMapStore } from '../../store/mapStore';
import { DIFF_VISUAL } from './nodeTypeConfig';

interface NodeDetailPanelProps {
  selectedId: string | null;
  diffMeta?: { status: DiffStatus; ghost: boolean } | null;
  diffChangesText?: string[];
  readOnly?: boolean;
  /** 对比模式传入对比视图根节点与选中节点（含幽灵节点），不改动本地 store */
  viewRoot?: MindNode | null;
  viewNode?: MindNode | null;
  onClose: () => void;
  onRequestDelete: (id: string) => void;
}

interface FlatOption {
  node: MindNode;
  depth: number;
  disabled: boolean;
}

function findInTree(root: MindNode, id: string): MindNode | null {
  if (root.id === id) return root;
  for (const c of root.children || []) {
    const r = findInTree(c, id);
    if (r) return r;
  }
  return null;
}

function findNodePath(root: MindNode, id: string): MindNode[] {
  if (root.id === id) return [root];
  for (const c of root.children || []) {
    const sub = findNodePath(c, id);
    if (sub.length) return [root, ...sub];
  }
  return [];
}

export function NodeDetailPanel({
  selectedId,
  diffMeta,
  diffChangesText,
  readOnly = false,
  viewRoot,
  viewNode,
  onClose,
  onRequestDelete,
}: NodeDetailPanelProps) {
  const storeRoot = useMapStore((s) => s.tree.root);
  const root = viewRoot ?? storeRoot;
  const updateNode = useMapStore((s) => s.updateNode);
  const moveNode = useMapStore((s) => s.moveNode);
  const reorderNode = useMapStore((s) => s.reorderNode);
  const addChild = useMapStore((s) => s.addChild);
  const setEditingNode = useMapStore((s) => s.setEditingNode);

  const node = useMemo(() => {
    if (viewNode) return viewNode;
    if (!selectedId) return null;
    return findInTree(root, selectedId);
  }, [root, selectedId, viewNode]);

  const parent = useMemo(() => (node ? findParent(root, node.id) : null), [root, node]);

  const siblingInfo = useMemo(() => {
    if (!parent || !node) return { index: -1, count: 0 };
    const idx = parent.children.findIndex((c) => c.id === node.id);
    return { index: idx, count: parent.children.length };
  }, [parent, node]);

  // 可选择的父节点：排除自身与所有后代
  const parentOptions = useMemo<FlatOption[]>(() => {
    if (!node) return [];
    const forbidden = new Set<string>([node.id, ...getDescendantIds(node)]);
    const out: FlatOption[] = [];
    function walk(n: MindNode, depth: number) {
      if (!forbidden.has(n.id)) {
        out.push({ node: n, depth, disabled: false });
      }
      n.children.forEach((c) => walk(c, depth + 1));
    }
    walk(root, 0);
    return out;
  }, [root, node]);

  if (!node) return null;

  const isRoot = node.id === root.id;
  const answered = node.type === 'question' && Boolean((node.answer || '').trim());
  const isGhost = Boolean(diffMeta?.ghost || readOnly);
  const pathNodes = useMemo(() => findNodePath(root, node.id), [root, node.id]);
  const diffInfo = diffMeta ? DIFF_VISUAL[diffMeta.status] : null;

  return (
    <aside className="editor-detail-panel" data-testid="detail-panel" aria-label="节点详情面板">
      {/* 头部 */}
      <div className="flex shrink-0 items-center justify-between border-b border-slate-100 px-4 py-3">
        <div className="flex items-center gap-2">
          <span className="text-sm font-semibold text-slate-800">节点详情</span>
          {isRoot ? (
            <span className="rounded bg-indigo-50 px-1.5 py-0.5 text-[10px] font-medium text-indigo-700">根节点</span>
          ) : null}
        </div>
        <button
          type="button"
          onClick={onClose}
          title="收起详情面板"
          className="rounded-md p-1 text-slate-400 hover:bg-slate-100 hover:text-slate-700"
        >
          <X className="h-4 w-4" />
        </button>
      </div>

      {/* 面包屑路径 */}
      <div className="flex shrink-0 flex-wrap items-center gap-0.5 border-b border-slate-50 bg-slate-50/60 px-4 py-2 text-[11px] text-slate-500">
        {pathNodes.map((p, idx) => (
          <span key={p.id} className="inline-flex items-center gap-0.5">
            {idx > 0 && <ChevronRight className="h-3 w-3 text-slate-300" />}
            <span className={p.id === node.id ? 'max-w-[110px] truncate font-medium text-slate-700' : 'max-w-[90px] truncate'} title={p.text}>
              {p.text || '未命名节点'}
            </span>
          </span>
        ))}
        {pathNodes.length === 0 && <span>{node.text}</span>}
      </div>

      <div className="min-h-0 flex-1 space-y-4 overflow-y-auto p-4">
        {diffInfo && (
          <div className="rounded-lg border border-slate-200 bg-slate-50 px-3 py-2.5 text-xs">
            <div className="flex items-center justify-between">
              <span className="font-medium text-slate-600">版本对比标记</span>
              <span className={`rounded-full px-2 py-0.5 text-[11px] font-semibold ${diffInfo.badgeClass}`}>
                {diffInfo.label}
              </span>
            </div>
            {diffChangesText && diffChangesText.length > 0 && (
              <ul className="mt-2 space-y-1 text-[11px] leading-relaxed text-slate-500">
                {diffChangesText.map((t, i) => (
                  <li key={i}>• {t}</li>
                ))}
              </ul>
            )}
            {isGhost && <p className="mt-1.5 text-[11px] text-red-600">该节点在当前草稿中已被删除（只读预览）。</p>}
          </div>
        )}

        {/* 类型 */}
        <div>
          <label className="block text-xs font-medium text-slate-700">类型</label>
          <select
            data-testid="detail-type"
            value={node.type}
            disabled={isGhost}
            onChange={(e) => updateNode(node.id, { type: e.target.value as NodeType })}
            className="mt-1.5 w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm text-slate-800 focus:border-indigo-500 focus:outline-none disabled:cursor-not-allowed disabled:bg-slate-50 disabled:text-slate-500"
          >
            {NODE_TYPES.map((t) => (
              <option key={t} value={t}>
                {nodeTypeLabel(t)}（{t}）
              </option>
            ))}
          </select>
        </div>

        {/* 文本 */}
        <div>
          <div className="flex items-center justify-between">
            <label className="block text-xs font-medium text-slate-700">文本</label>
            <span className={`text-[11px] ${node.text.length > 4000 ? 'text-red-600' : 'text-slate-400'}`}>
              {node.text.length}/4000
            </span>
          </div>
          <textarea
            data-testid="detail-text"
            rows={3}
            maxLength={4000}
            disabled={isGhost}
            value={node.text}
            onFocus={() => {
              // 从详情面板编辑文本时退出画布行内编辑，避免双编辑器草稿互相覆盖
              const st = useMapStore.getState();
              if (st.editingNodeId === node.id) st.setEditingNode(null);
            }}
            onChange={(e) => updateNode(node.id, { text: e.target.value })}
            placeholder="节点内容…"
            className="mt-1.5 w-full resize-y rounded-lg border border-slate-300 px-3 py-2 text-sm leading-relaxed text-slate-900 focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-50 disabled:bg-slate-50 disabled:text-slate-500"
          />
          {isGhost ? null : (
            <div className="mt-1 flex items-center justify-between text-[11px] text-slate-400">
              <span>双击画布节点可行内编辑</span>
              {!isGhost && (
                <button
                  type="button"
                  onClick={() => setEditingNode(node.id)}
                  className="text-indigo-600 hover:text-indigo-800"
                >
                  行内编辑
                </button>
              )}
            </div>
          )}
        </div>

        {/* 备注 */}
        <div>
          <label className="block text-xs font-medium text-slate-700">备注</label>
          <textarea
            data-testid="detail-note"
            rows={3}
            maxLength={8000}
            disabled={isGhost}
            value={node.note || ''}
            onChange={(e) => updateNode(node.id, { note: e.target.value })}
            placeholder="补充背景、约束或参考信息（可选）…"
            className="mt-1.5 w-full resize-y rounded-lg border border-slate-300 px-3 py-2 text-sm leading-relaxed text-slate-800 focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-50 disabled:bg-slate-50 disabled:text-slate-500"
          />
        </div>

        {/* 问题专属字段 */}
        {node.type === 'question' && (
          <div className="space-y-3 rounded-xl border border-amber-100 bg-amber-50/35 p-3">
            <div className="flex items-center justify-between">
              <span className="flex items-center gap-1.5 text-xs font-semibold text-slate-800">
                <HelpCircle className="h-3.5 w-3.5 text-amber-600" />
                澄清与回答
              </span>
              {answered ? (
                <span className="rounded-full bg-emerald-100 px-2 py-0.5 text-[11px] font-semibold text-emerald-700">
                  已回答
                </span>
              ) : (
                <span className="rounded-full bg-amber-100 px-2 py-0.5 text-[11px] font-semibold text-amber-800 ring-1 ring-amber-200">
                  待澄清
                </span>
              )}
            </div>

            <div>
              <label className="block text-xs font-medium text-slate-700">回答</label>
              <textarea
                data-testid="detail-answer"
                rows={3}
                maxLength={8000}
                disabled={isGhost}
                value={node.answer || ''}
                onChange={(e) => updateNode(node.id, { answer: e.target.value })}
                placeholder="输入回答内容，或点击下方建议选项填入…"
                className="mt-1.5 w-full resize-y rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm leading-relaxed text-slate-900 focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-50 disabled:bg-slate-50 disabled:text-slate-500"
              />
            </div>

            <div>
              <div className="text-xs font-medium text-slate-700">建议选项</div>
              {(node.options || []).length === 0 ? (
                <p className="mt-1.5 text-[11px] text-slate-400">暂无 Agent 提供的建议选项</p>
              ) : (
                <div className="mt-2 flex flex-col gap-1.5">
                  {(node.options || []).map((opt, i) => {
                    const active = (node.answer || '').trim() === opt.trim() && opt.trim() !== '';
                    return (
                      <button
                        key={`${i}-${opt.slice(0, 16)}`}
                        type="button"
                        data-testid={`detail-option-${i}`}
                        disabled={isGhost}
                        onClick={() => updateNode(node.id, { answer: opt })}
                        title={active ? '当前已选用该选项' : '点击填入回答框，可继续编辑'}
                        className={`w-full rounded-lg border px-2.5 py-2 text-left text-xs leading-snug transition-colors ${
                          active
                            ? 'border-emerald-400 bg-emerald-50 font-medium text-emerald-900 ring-1 ring-emerald-200'
                            : 'border-slate-200 bg-white text-slate-700 hover:border-indigo-300 hover:bg-indigo-50/50'
                        } disabled:cursor-not-allowed disabled:opacity-60`}
                      >
                        <span className="mr-1.5 inline-flex h-4 w-4 items-center justify-center rounded bg-slate-100 text-[10px] font-semibold text-slate-500">
                          {i + 1}
                        </span>
                        {opt}
                      </button>
                    );
                  })}
                </div>
              )}
            </div>

            <div className="flex items-center justify-between pt-1">
              <button
                type="button"
                data-testid="detail-clear-answer"
                disabled={isGhost || !(node.answer || '').length}
                onClick={() => updateNode(node.id, { answer: '' })}
                className="rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-100 disabled:cursor-not-allowed disabled:opacity-45"
              >
                清除回答
              </button>
              <span className="text-[11px] text-slate-400">清空后恢复为“待澄清”</span>
            </div>

            {/* 手动编辑建议选项（每行一个） */}
            {!isGhost && (
              <details className="pt-1 text-[11px] text-slate-500">
                <summary className="cursor-pointer select-none hover:text-indigo-600">编辑候选选项列表</summary>
                <textarea
                  data-testid="detail-options-editor"
                  rows={3}
                  defaultValue={(node.options || []).join('\n')}
                  key={`opts-${node.id}-${(node.options || []).length}`}
                  onBlur={(e) => {
                    const next = e.target.value
                      .split('\n')
                      .map((s) => s.trim())
                      .filter(Boolean);
                    const prev = node.options || [];
                    if (next.join('\n') !== prev.join('\n')) {
                      updateNode(node.id, { options: next });
                    }
                  }}
                  placeholder="每行一个建议选项，失焦后保存"
                  className="mt-2 w-full rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs text-slate-700 focus:border-indigo-400 focus:outline-none"
                />
              </details>
            )}
          </div>
        )}

        {/* 层级调整：父节点与排序 */}
        <div className="space-y-3 rounded-xl border border-slate-200 bg-slate-50/50 p-3">
          <div className="flex items-center gap-1.5 text-xs font-semibold text-slate-700">
            <GitBranch className="h-3.5 w-3.5 text-indigo-600" />
            层级与顺序
          </div>

          <div>
            <label className="block text-[11px] font-medium text-slate-600">父节点</label>
            <select
              data-testid="detail-parent"
              value={parent?.id || ''}
              disabled={isRoot || isGhost}
              onChange={(e) => {
                const pid = e.target.value;
                if (pid && pid !== parent?.id) moveNode(node.id, pid);
              }}
              className="mt-1 w-full rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 text-xs text-slate-800 focus:border-indigo-500 focus:outline-none disabled:cursor-not-allowed disabled:bg-slate-100 disabled:text-slate-400"
            >
              {isRoot && <option value="">根节点无父节点</option>}
              {parentOptions.map(({ node: pn, depth }) => (
                <option key={pn.id} value={pn.id}>
                  {'　'.repeat(Math.min(depth, 8))}
                  {pn.id === root.id ? '【根】' : ''}
                  {pn.text.slice(0, 28) || '（空）'}
                  {pn.text.length > 28 ? '…' : ''} [{nodeTypeLabel(pn.type)}]
                </option>
              ))}
            </select>
          </div>

          <div className="flex items-center gap-2">
            <button
              type="button"
              data-testid="detail-move-up"
              disabled={isRoot || isGhost || siblingInfo.index <= 0}
              onClick={() => reorderNode(node.id, 'up')}
              className="flex flex-1 items-center justify-center gap-1 rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-100 disabled:cursor-not-allowed disabled:opacity-45"
            >
              <ArrowUp className="h-3.5 w-3.5" />
              上移
            </button>
            <button
              type="button"
              data-testid="detail-move-down"
              disabled={isRoot || isGhost || siblingInfo.index === -1 || siblingInfo.index >= siblingInfo.count - 1}
              onClick={() => reorderNode(node.id, 'down')}
              className="flex flex-1 items-center justify-center gap-1 rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-100 disabled:cursor-not-allowed disabled:opacity-45"
            >
              <ArrowDown className="h-3.5 w-3.5" />
              下移
            </button>
          </div>
          {isRoot && <p className="text-[11px] text-slate-400">根节点不可删除或移动到其他节点下</p>}
        </div>
      </div>

      {/* 底部操作 */}
      {!isGhost && (
        <div className="shrink-0 border-t border-slate-100 bg-white p-3">
          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={() => {
                const id = addChild(node.id);
                if (id) setEditingNode(id);
              }}
              className="flex-1 rounded-lg border border-indigo-200 bg-indigo-50 px-3 py-2 text-xs font-medium text-indigo-700 hover:bg-indigo-100"
            >
              ＋ 添加子节点
            </button>
            {!isRoot && (
              <button
                type="button"
                data-testid="detail-delete-button"
                onClick={() => onRequestDelete(node.id)}
                className="inline-flex items-center justify-center gap-1 rounded-lg border border-red-200 bg-red-50 px-3 py-2 text-xs font-medium text-red-700 hover:bg-red-100"
                title="删除节点（可用 Ctrl+Z 撤销）"
              >
                <Trash2 className="h-3.5 w-3.5" />
                删除
              </button>
            )}
          </div>
        </div>
      )}
    </aside>
  );
}
