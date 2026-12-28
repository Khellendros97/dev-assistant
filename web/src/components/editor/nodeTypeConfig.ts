import type { LucideIcon } from 'lucide-react';
import { Flag, HelpCircle, Layers, Network, StickyNote } from 'lucide-react';
import type { DiffStatus, NodeType } from '../../types';

export interface TypeVisual {
  label: string;
  icon: LucideIcon;
  bar: string; // hex 色条颜色
  badgeBg: string;
  badgeText: string;
  iconColor: string;
}

export const TYPE_VISUAL: Record<NodeType, TypeVisual> = {
  topic: {
    label: '主题',
    icon: Layers,
    bar: '#4f46e5',
    badgeBg: 'bg-indigo-50',
    badgeText: 'text-indigo-700',
    iconColor: 'text-indigo-600',
  },
  question: {
    label: '问题',
    icon: HelpCircle,
    bar: '#d97706',
    badgeBg: 'bg-amber-50',
    badgeText: 'text-amber-700',
    iconColor: 'text-amber-600',
  },
  decision: {
    label: '决策',
    icon: Flag,
    bar: '#0d9488',
    badgeBg: 'bg-teal-50',
    badgeText: 'text-teal-700',
    iconColor: 'text-teal-600',
  },
  note: {
    label: '备注',
    icon: StickyNote,
    bar: '#64748b',
    badgeBg: 'bg-slate-100',
    badgeText: 'text-slate-600',
    iconColor: 'text-slate-500',
  },
};

export function RootIcon(): LucideIcon {
  return Network;
}

export interface DiffVisual {
  label: string;
  cardClass: string;
  badgeClass: string;
  edgeColor: string;
}

export const DIFF_VISUAL: Record<DiffStatus, DiffVisual> = {
  added: {
    label: '新增',
    cardClass: 'border-emerald-500 ring-2 ring-emerald-200 bg-emerald-50/30',
    badgeClass: 'bg-emerald-600 text-white',
    edgeColor: '#10b981',
  },
  modified: {
    label: '修改',
    cardClass: 'border-yellow-500 ring-2 ring-yellow-200 bg-yellow-50/40',
    badgeClass: 'bg-yellow-500 text-white',
    edgeColor: '#eab308',
  },
  removed: {
    label: '已删除',
    cardClass: 'border-2 border-dashed border-red-500 bg-red-50/85 opacity-90',
    badgeClass: 'bg-red-600 text-white',
    edgeColor: '#ef4444',
  },
  answered: {
    label: '已回答',
    cardClass: 'border-blue-500 ring-2 ring-blue-200 bg-blue-50/30',
    badgeClass: 'bg-blue-600 text-white',
    edgeColor: '#3b82f6',
  },
};
