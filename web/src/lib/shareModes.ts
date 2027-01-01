import type { ShareMode, ShareOverview, ShareProjectView, ShareScope } from '../types';

export interface ShareModeMeta {
  value: ShareMode;
  label: string;
  badgeTone: 'indigo' | 'blue' | 'green';
  /** 一句简短说明，用于创建弹窗选项与分享页提示 */
  description: string;
  /** 读写模式的补充提醒 */
  extraHint?: string;
}

export const SHARE_MODE_LIST: ShareModeMeta[] = [
  {
    value: 'qa',
    label: '问答模式',
    badgeTone: 'indigo',
    description: '协作者只能回答导图里的问题，不能修改导图或产物，也不能查看历史版本、差异和产物。',
  },
  {
    value: 'readonly',
    label: '只读模式',
    badgeTone: 'blue',
    description: '协作者可以只读浏览导图、历史版本和产物，不能修改任何内容。',
  },
  {
    value: 'readwrite',
    label: '读写模式',
    badgeTone: 'green',
    description: '协作者可以读写导图和产物（保存草稿、发布版本、新建/删除导图、修改/删除产物），但不能管理项目或分享链接。',
    extraHint: '协作者可自行获取 MCP 令牌，通过 MCP 访问链接范围内的项目。',
  },
];

export function normalizeShareMode(mode?: string | null): ShareMode {
  if (mode === 'readonly' || mode === 'readwrite') return mode;
  return 'qa';
}

export function shareModeMeta(mode?: string | null): ShareModeMeta {
  const normalized = normalizeShareMode(mode);
  return SHARE_MODE_LIST.find((m) => m.value === normalized) ?? SHARE_MODE_LIST[0];
}

export function shareModeLabel(mode?: string | null): string {
  return shareModeMeta(mode).label;
}

export function shareScopeLabel(scope?: ShareScope | string | null): string {
  return scope === 'collection' ? '项目集' : '项目';
}

/**
 * 规范化 ShareView 中的项目列表：后端对单项目链接同时返回顶层 project/maps 与 projects[]，
 * 这里做双保险，保证两种响应形状都能正确渲染。
 */
export function shareProjectEntries(overview: ShareOverview): ShareProjectView[] {
  if (Array.isArray(overview.projects) && overview.projects.length > 0) {
    return overview.projects.map((p) => ({
      project: p.project,
      maps: p.maps || [],
      artifacts: p.artifacts || [],
    }));
  }
  if (overview.project) {
    return [{ project: overview.project, maps: overview.maps || [], artifacts: [] }];
  }
  return [];
}

export function isReadwriteMode(overview: ShareOverview): boolean {
  const mode = normalizeShareMode(overview.mode);
  return mode === 'readwrite' && overview.can_write !== false;
}
