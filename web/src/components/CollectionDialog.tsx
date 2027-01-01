import { useEffect, useState, type FormEvent } from 'react';
import { Link2, Loader2 } from 'lucide-react';
import { getErrorMessage } from '../lib/api';
import { Dialog } from './ui/Dialog';

export interface CollectionInput {
  name: string;
  description: string;
}

interface CollectionDialogProps {
  open: boolean;
  mode: 'create' | 'edit';
  initialName?: string;
  initialDescription?: string;
  onClose: () => void;
  /** Resolves when the collection was saved; rejecting keeps the dialog open. */
  onSubmit: (input: CollectionInput) => Promise<void>;
  /** 编辑已有项目集时提供「协作分享」入口 */
  onOpenShare?: () => void;
}

export function CollectionDialog({
  open,
  mode,
  initialName = '',
  initialDescription = '',
  onClose,
  onSubmit,
  onOpenShare,
}: CollectionDialogProps) {
  const [name, setName] = useState(initialName);
  const [description, setDescription] = useState(initialDescription);
  const [error, setError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);

  useEffect(() => {
    if (!open) return;
    setName(initialName);
    setDescription(initialDescription);
    setError(null);
    setSubmitting(false);
  }, [open, initialName, initialDescription]);

  async function handleSubmit(e?: FormEvent) {
    e?.preventDefault();
    if (submitting) return;
    const trimmed = name.trim();
    if (!trimmed) {
      setError('请填写项目集名称');
      return;
    }
    setSubmitting(true);
    setError(null);
    try {
      await onSubmit({ name: trimmed, description: description.trim() });
    } catch (err) {
      setError(getErrorMessage(err));
    } finally {
      setSubmitting(false);
    }
  }

  const editing = mode === 'edit';

  return (
    <Dialog
      open={open}
      onClose={() => {
        if (!submitting) onClose();
      }}
      title={editing ? '编辑项目集' : '新建项目集'}
      subtitle="项目集用于把项目分类管理，一个项目最多属于一个项目集"
      size="sm"
      closeOnBackdrop={!submitting}
      closeOnEsc={!submitting}
      footer={
        <>
          {editing && onOpenShare && (
            <button
              type="button"
              data-testid="collection-dialog-share-button"
              disabled={submitting}
              onClick={onOpenShare}
              className="mr-auto inline-flex items-center gap-1.5 rounded-lg border border-indigo-200 bg-indigo-50 px-3 py-2 text-xs font-medium text-indigo-700 hover:bg-indigo-100 disabled:opacity-50"
            >
              <Link2 className="h-3.5 w-3.5" />
              协作分享
            </button>
          )}
          <button
            type="button"
            data-testid="collection-cancel"
            disabled={submitting}
            onClick={onClose}
            className="rounded-lg border border-slate-300 bg-white px-3.5 py-2 text-sm font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-50"
          >
            取消
          </button>
          <button
            type="button"
            data-testid="collection-submit"
            disabled={submitting}
            onClick={() => void handleSubmit()}
            className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 px-3.5 py-2 text-sm font-medium text-white hover:bg-indigo-700 disabled:opacity-60"
          >
            {submitting && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
            {editing ? '保存' : '创建项目集'}
          </button>
        </>
      }
    >
      <form onSubmit={handleSubmit} className="space-y-4">
        <div>
          <label className="block text-xs font-medium text-slate-700">
            项目集名称 <span className="text-red-500">*</span>
          </label>
          <input
            data-testid="collection-name-input"
            data-autofocus
            value={name}
            onChange={(e) => {
              setName(e.target.value);
              if (error) setError(null);
            }}
            placeholder="例如：客户项目"
            maxLength={100}
            className="mt-1.5 w-full rounded-lg border border-slate-300 px-3 py-2 text-sm focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-100"
          />
        </div>
        <div>
          <label className="block text-xs font-medium text-slate-700">项目集描述</label>
          <textarea
            data-testid="collection-desc-input"
            value={description}
            onChange={(e) => setDescription(e.target.value)}
            rows={3}
            maxLength={2000}
            placeholder="简要描述这个项目集的范围（可选）"
            className="mt-1.5 w-full resize-none rounded-lg border border-slate-300 px-3 py-2 text-sm focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-100"
          />
        </div>
        {error && (
          <div role="alert" className="rounded-lg border border-red-200 bg-red-50 px-3 py-2 text-xs text-red-700">
            {error}
          </div>
        )}
      </form>
    </Dialog>
  );
}
