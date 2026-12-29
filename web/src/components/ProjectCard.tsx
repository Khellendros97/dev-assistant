import {
  ArrowRight,
  Boxes,
  FolderInput,
  HelpCircle,
  Inbox,
  Map as MapIcon,
} from 'lucide-react';
import { formatDateTime } from '../lib/format';
import type { Project } from '../types';
import { Badge } from './ui/StateViews';

interface ProjectCardProps {
  project: Project;
  onOpen: (id: string) => void;
  onMove: (project: Project) => void;
}

export function ProjectCard({ project: p, onOpen, onMove }: ProjectCardProps) {
  const qCount = p.open_questions ?? 0;
  const uCount = p.unacked_revisions ?? 0;

  return (
    <div
      data-testid="project-card"
      data-project-id={p.id}
      role="button"
      tabIndex={0}
      onClick={() => onOpen(p.id)}
      onKeyDown={(e) => {
        if (e.key === 'Enter') onOpen(p.id);
      }}
      className="group flex cursor-pointer flex-col rounded-xl border border-slate-200 bg-white p-5 shadow-xs transition-all hover:-translate-y-0.5 hover:border-indigo-300 hover:shadow-md"
    >
      <div className="flex items-start justify-between gap-3">
        <h3 className="text-base font-semibold text-slate-900 group-hover:text-indigo-700">{p.name}</h3>
        <div className="flex shrink-0 items-center gap-1">
          <button
            type="button"
            data-testid="project-move-button"
            title="移动到项目集"
            aria-label={`移动「${p.name}」到项目集`}
            onClick={(e) => {
              e.stopPropagation();
              onMove(p);
            }}
            onKeyDown={(e) => e.stopPropagation()}
            className="rounded-md p-1 text-slate-300 transition-colors hover:bg-indigo-50 hover:text-indigo-600"
          >
            <FolderInput className="h-4 w-4" />
          </button>
          <ArrowRight className="h-4 w-4 text-slate-300 transition-transform group-hover:translate-x-0.5 group-hover:text-indigo-500" />
        </div>
      </div>
      <p className="mt-1.5 line-clamp-2 min-h-[2.5rem] text-xs leading-5 text-slate-500">
        {p.description || '暂无项目描述'}
      </p>

      <div className="mt-4 flex flex-wrap items-center gap-2">
        {qCount > 0 ? (
          <Badge tone="amber">
            <HelpCircle className="h-3 w-3" />
            待澄清 {qCount}
          </Badge>
        ) : (
          <Badge tone="gray">待澄清 0</Badge>
        )}
        {uCount > 0 ? (
          <Badge tone="indigo">
            <Inbox className="h-3 w-3" />
            Agent 未读 {uCount}
          </Badge>
        ) : (
          <Badge tone="gray">未读变更 0</Badge>
        )}
      </div>

      <div className="mt-4 flex items-center justify-between border-t border-slate-100 pt-3 text-xs text-slate-400">
        <span className="flex items-center gap-3">
          <span className="inline-flex items-center gap-1">
            <MapIcon className="h-3.5 w-3.5" />
            {p.map_count ?? 0} 导图
          </span>
          <span className="inline-flex items-center gap-1">
            <Boxes className="h-3.5 w-3.5" />
            {p.artifact_count ?? 0} 产物
          </span>
        </span>
        <span>{formatDateTime(p.updated_at)}</span>
      </div>
    </div>
  );
}
