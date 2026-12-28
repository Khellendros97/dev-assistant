import type { NodeType, PublishBy } from '../types';

export function formatDateTime(value?: string | null): string {
  if (!value) return '—';
  const d = new Date(value);
  if (Number.isNaN(d.getTime())) return value;
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

export function nodeTypeLabel(type?: string): string {
  switch (type) {
    case 'topic':
      return '主题';
    case 'question':
      return '问题';
    case 'decision':
      return '决策';
    case 'note':
      return '备注';
    default:
      return type || '主题';
  }
}

export function publisherLabel(by?: PublishBy): string {
  return by === 'agent' ? 'Agent' : by === 'user' ? '用户' : by || '用户';
}

export function artifactKindLabel(kind?: string): string {
  switch (kind) {
    case 'architecture':
      return '架构图';
    case 'prototype':
      return '交互原型';
    case 'ui':
      return '界面稿';
    case 'design':
      return '设计稿';
    case 'document':
      return '文档';
    case 'report':
      return '报告';
    default:
      return kind || '产物';
  }
}

export function formatBytes(bytes?: number): string {
  if (bytes === undefined || bytes === null || Number.isNaN(bytes)) return '—';
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
}

export const NODE_TYPES: NodeType[] = ['topic', 'question', 'decision', 'note'];
