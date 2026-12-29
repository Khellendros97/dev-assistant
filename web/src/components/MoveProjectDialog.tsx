import { useEffect, useState } from 'react';
import { Loader2 } from 'lucide-react';
import { getErrorMessage } from '../lib/api';
import type { Collection, Project } from '../types';
import { Dialog } from './ui/Dialog';

interface MoveProjectDialogProps {
  open: boolean;
  project: Project | null;
  collections: Collection[];
  onClose: () => void;
  /** Resolves when the project was moved; rejecting keeps the dialog open. */
  onSubmit: (project: Project, collectionId: string) => Promise<void>;
}

export function MoveProjectDialog({
  open,
  project,
  collections,
  onClose,
  onSubmit,
}: MoveProjectDialogProps) {
  const [target, setTarget] = useState('');
  const [error, setError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);

  useEffect(() => {
    if (!open || !project) return;
    const current = project.collection_id ?? '';
    setTarget(collections.some((c) => c.id === current) ? current : '');
    setError(null);
    setSubmitting(false);
    // Only reset when another project is opened for moving.
  }, [open, project?.id]);

  if (!project) return null;

  async function handleSubmit() {
    if (submitting || !project) return;
    setSubmitting(true);
    setError(null);
    try {
      await onSubmit(project, target);
    } catch (err) {
      setError(getErrorMessage(err));
    } finally {
      setSubmitting(false);
    }
  }

  return (
    <Dialog
      open={open}
      onClose={() => {
        if (!submitting) onClose();
      }}
      title="移动到项目集"
      subtitle={`选择「${project.name}」所属的项目集`}
      size="sm"
      closeOnBackdrop={!submitting}
      closeOnEsc={!submitting}
      footer={
        <>
          <button
            type="button"
            data-testid="project-move-cancel"
            disabled={submitting}
            onClick={onClose}
            className="rounded-lg border border-slate-300 bg-white px-3.5 py-2 text-sm font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-50"
          >
            取消
          </button>
          <button
            type="button"
            data-testid="project-move-submit"
            disabled={submitting}
            onClick={() => void handleSubmit()}
            className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 px-3.5 py-2 text-sm font-medium text-white hover:bg-indigo-700 disabled:opacity-60"
          >
            {submitting && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
            移动
          </button>
        </>
      }
    >
      <div className="space-y-3">
        <div>
          <label htmlFor="project-move-select" className="block text-xs font-medium text-slate-700">
            目标项目集
          </label>
          <select
            id="project-move-select"
            data-testid="project-move-select"
            data-autofocus
            value={target}
            onChange={(e) => setTarget(e.target.value)}
            disabled={submitting}
            className="mt-1.5 w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-100"
          >
            <option value="">未分组</option>
            {collections.map((c) => (
              <option key={c.id} value={c.id}>
                {c.name}
              </option>
            ))}
          </select>
        </div>
        <p className="text-xs leading-5 text-slate-500">
          移动只改变分类，不会影响项目的导图、版本与交付产物。
        </p>
        {error && (
          <div role="alert" className="rounded-lg border border-red-200 bg-red-50 px-3 py-2 text-xs text-red-700">
            {error}
          </div>
        )}
      </div>
    </Dialog>
  );
}
