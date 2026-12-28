import { memo, useEffect, useRef, useState } from 'react';
import { Handle, Position, type Node, type NodeProps } from '@xyflow/react';
import { ChevronDown, ChevronRight, Network, Trash2 } from 'lucide-react';
import type { DiffStatus, MindNode } from '../../types';
import { nodeTypeLabel } from '../../lib/format';
import { useMapStore } from '../../store/mapStore';
import { DIFF_VISUAL, TYPE_VISUAL } from './nodeTypeConfig';

export interface MindNodeCardData extends Record<string, unknown> {
  mindNode: MindNode;
  isRoot: boolean;
  hasChildren: boolean;
  collapsed: boolean;
  hiddenCount: number;
  dropTarget?: boolean;
  diffStatus?: DiffStatus | null;
  ghost?: boolean;
  readOnly?: boolean;
}

export type MindFlowNode = Node<MindNodeCardData, 'mindNode'>;

export const MindNodeCard = memo(function MindNodeCard({
  data,
  selected,
}: NodeProps<MindFlowNode>) {
  const node: MindNode = data.mindNode;
  const answered = node.type === 'question' && Boolean((node.answer || '').trim());
  const answerText = (node.answer || '').trim();

  const editing = useMapStore((s) => s.editingNodeId === node.id) && !data.readOnly && !data.ghost;
  const setEditingNode = useMapStore((s) => s.setEditingNode);
  const updateNode = useMapStore((s) => s.updateNode);
  const toggleCollapse = useMapStore((s) => s.toggleCollapse);

  const [draft, setDraft] = useState(node.text);
  const textareaRef = useRef<HTMLTextAreaElement | null>(null);
  const cancelledRef = useRef(false);

  useEffect(() => {
    if (editing) {
      setDraft(node.text);
      cancelledRef.current = false;
      const id = requestAnimationFrame(() => {
        const el = textareaRef.current;
        const active = document.activeElement as HTMLElement | null;
        // 不抢占详情面板等其他编辑器已获得焦点的输入控件
        const activeIsOtherEditor =
          active &&
          active !== document.body &&
          active !== el &&
          (active.tagName === 'INPUT' || active.tagName === 'TEXTAREA' || active.tagName === 'SELECT');
        if (el && !activeIsOtherEditor) {
          el.focus();
          el.select();
        }
      });
      return () => cancelAnimationFrame(id);
    }
    return undefined;
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [editing]);

  // 行内编辑期间若文本被外部（如右侧详情面板）更新且行内输入框未聚焦，同步本地草稿避免覆盖
  useEffect(() => {
    if (editing && document.activeElement !== textareaRef.current) {
      setDraft(node.text);
    }
  }, [node.text, editing]);

  function commitInline() {
    const trimmed = draft.trim();
    if (trimmed && trimmed !== node.text) {
      updateNode(node.id, { text: trimmed });
    }
    setEditingNode(null);
  }

  const TypeIcon = data.isRoot ? Network : TYPE_VISUAL[node.type]?.icon || TYPE_VISUAL.topic.icon;
  const visual = TYPE_VISUAL[node.type] || TYPE_VISUAL.topic;
  const diffVisual = data.diffStatus ? DIFF_VISUAL[data.diffStatus] : null;

  const cardBorderClass = diffVisual
    ? diffVisual.cardClass
    : selected
      ? 'border-indigo-500 ring-2 ring-indigo-200 shadow-md'
      : data.dropTarget
        ? 'border-indigo-500 ring-4 ring-indigo-300/60 shadow-lg scale-[1.02]'
        : 'border-slate-200 hover:border-indigo-300 shadow-sm hover:shadow-md';

  const barColor =
    data.diffStatus === 'removed'
      ? '#ef4444'
      : node.type === 'question'
        ? answered
          ? '#059669'
          : '#d97706'
        : visual.bar;

  return (
    <div
      data-testid={`node-${node.id}`}
      data-node-id={node.id}
      data-node-type={node.type}
      data-ghost={data.ghost ? 'true' : undefined}
      data-diff-status={data.diffStatus || undefined}
      onDoubleClick={(e) => {
        e.stopPropagation();
        if (!data.readOnly && !data.ghost) {
          setEditingNode(node.id);
        }
      }}
      className={`mind-node-card relative flex flex-col overflow-hidden rounded-xl border bg-white transition-all duration-150 ${cardBorderClass} ${
        data.ghost ? 'cursor-default' : ''
      }`}
    >
      {/* 左侧类型色条 */}
      <span
        aria-hidden="true"
        className="absolute inset-y-0 left-0 w-1.5"
        style={{ backgroundColor: barColor }}
      />

      <Handle
        type="target"
        position={Position.Left}
        className="!h-2 !w-2 !border-0 !bg-transparent !opacity-0"
      />
      <Handle
        type="source"
        position={Position.Right}
        className="!h-2 !w-2 !border-0 !bg-transparent !opacity-0"
      />

      <div className="flex h-full flex-col pl-3.5 pr-3 py-2.5">
        {/* 顶行：类型 / 徽标 / 折叠按钮 */}
        <div className="flex items-center justify-between gap-1.5 text-[11px] leading-none">
          <span className={`inline-flex items-center gap-1 font-medium ${data.ghost ? 'text-red-500' : visual.iconColor}`}>
            <TypeIcon className="h-3.5 w-3.5 shrink-0" />
            {data.isRoot ? '根主题' : nodeTypeLabel(node.type)}
          </span>

          <div className="flex items-center gap-1">
            {diffVisual ? (
              <span className={`rounded-full px-2 py-0.5 text-[10px] font-semibold leading-none ${diffVisual.badgeClass}`}>
                {diffVisual.label}
              </span>
            ) : node.type === 'question' ? (
              answered ? (
                <span className="rounded-full border border-emerald-200 bg-emerald-100 px-2 py-0.5 text-[10px] font-semibold leading-none text-emerald-700">
                  已回答
                </span>
              ) : (
                <span className="rounded-full border border-amber-300 bg-amber-100 px-2 py-0.5 text-[10px] font-bold leading-none text-amber-900 shadow-xs">
                  待澄清
                </span>
              )
            ) : null}

            {data.hasChildren && !data.ghost && (
              <button
                type="button"
                data-testid={`collapse-${node.id}`}
                title={data.collapsed ? `展开子树（${data.hiddenCount} 个节点）` : '折叠子树'}
                onClick={(e) => {
                  e.stopPropagation();
                  toggleCollapse(node.id);
                }}
                onMouseDown={(e) => e.stopPropagation()}
                onDoubleClick={(e) => e.stopPropagation()}
                className={`nodrag nopan ml-0.5 inline-flex h-5 min-w-5 items-center gap-0.5 rounded-md px-1 text-[10px] font-semibold transition-colors ${
                  data.collapsed
                    ? 'bg-indigo-50 text-indigo-700 ring-1 ring-indigo-200 hover:bg-indigo-100'
                    : 'text-slate-400 hover:bg-slate-100 hover:text-slate-700'
                }`}
              >
                {data.collapsed ? <ChevronRight className="h-3 w-3" /> : <ChevronDown className="h-3 w-3" />}
                {data.collapsed && <span>{data.hiddenCount}</span>}
              </button>
            )}
          </div>
        </div>

        {/* 文本 / 行内编辑 */}
        <div className="mt-1.5 flex min-h-0 flex-1 items-start">
          {editing ? (
            <textarea
              ref={textareaRef}
              data-testid={`inline-edit-${node.id}`}
              value={draft}
              rows={2}
              maxLength={4000}
              onChange={(e) => setDraft(e.target.value)}
              onBlur={() => {
                if (cancelledRef.current) {
                  cancelledRef.current = false;
                  return;
                }
                commitInline();
              }}
              onKeyDown={(e) => {
                e.stopPropagation();
                if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) {
                  e.preventDefault();
                  commitInline();
                } else if (e.key === 'Escape') {
                  e.preventDefault();
                  cancelledRef.current = true;
                  setEditingNode(null);
                }
              }}
              onMouseDown={(e) => e.stopPropagation()}
              onDoubleClick={(e) => e.stopPropagation()}
              className="nodrag nopan h-full w-full resize-none rounded-md border border-indigo-300 bg-indigo-50/40 px-1.5 py-0.5 text-[13px] font-medium leading-[1.4] text-slate-900 focus:border-indigo-500 focus:bg-white focus:outline-none"
            />
          ) : (
            <p
              className={`line-clamp-2 w-full break-words text-[13px] font-medium leading-[1.38] ${
                data.ghost ? 'text-red-800/85' : 'text-slate-900'
              }`}
              title={node.text}
            >
              {node.text || '（空文本）'}
            </p>
          )}
        </div>

        {/* 底行：已回答摘要 或 删除标记 */}
        {data.ghost || data.diffStatus === 'removed' ? (
          <div className="mt-0.5 flex items-center gap-1 text-[11px] text-red-600">
            <Trash2 className="h-3 w-3 shrink-0" />
            <span>此节点已在该变更中移除</span>
          </div>
        ) : node.type === 'question' && answered && !editing ? (
          <div className="mt-0.5 flex items-center gap-1 truncate rounded bg-emerald-50 px-1.5 py-0.5 text-[11px] text-emerald-800">
            <span className="shrink-0 font-medium text-emerald-600">答：</span>
            <span className="truncate" title={answerText}>
              {answerText}
            </span>
          </div>
        ) : node.note && !editing ? (
          <div className="mt-0.5 truncate text-[11px] text-slate-400" title={node.note}>
            备注：{node.note}
          </div>
        ) : null}
      </div>
    </div>
  );
});
