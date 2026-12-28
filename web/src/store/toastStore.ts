import { create } from 'zustand';

export type ToastType = 'success' | 'error' | 'info' | 'warning';

export interface ToastAction {
  label: string;
  onClick: () => void | Promise<void>;
  testId?: string;
  primary?: boolean;
}

export interface ToastItem {
  id: string;
  type: ToastType;
  message: string;
  actions?: ToastAction[];
  duration?: number;
  createdAt: number;
}

interface ToastState {
  toasts: ToastItem[];
  dismiss: (id: string) => void;
  push: (input: { type: ToastType; message: string; actions?: ToastAction[]; duration?: number }) => string;
  clear: () => void;
}

const timers = new Map<string, ReturnType<typeof setTimeout>>();
let counter = 0;

function makeId(): string {
  counter += 1;
  return `toast_${Date.now().toString(36)}_${counter}_${Math.random().toString(36).slice(2, 7)}`;
}

export const useToastStore = create<ToastState>((set, get) => ({
  toasts: [],
  dismiss: (id) => {
    const timer = timers.get(id);
    if (timer) {
      clearTimeout(timer);
      timers.delete(id);
    }
    set((state) => ({ toasts: state.toasts.filter((t) => t.id !== id) }));
  },
  push: ({ type, message, actions, duration }) => {
    const id = makeId();
    const defaultDuration =
      duration !== undefined ? duration : type === 'error' ? 7000 : type === 'success' ? 4500 : 5000;
    const item: ToastItem = {
      id,
      type,
      message,
      actions,
      duration: defaultDuration,
      createdAt: Date.now(),
    };
    set((state) => ({ toasts: [...state.toasts.slice(-4), item] }));
    if (defaultDuration > 0 && Number.isFinite(defaultDuration)) {
      const timer = setTimeout(() => {
        get().dismiss(id);
      }, defaultDuration);
      timers.set(id, timer);
    }
    return id;
  },
  clear: () => {
    for (const t of timers.values()) clearTimeout(t);
    timers.clear();
    set({ toasts: [] });
  },
}));

export const toast = {
  success: (message: string, opts?: { actions?: ToastAction[]; duration?: number }) =>
    useToastStore.getState().push({ type: 'success', message, ...opts }),
  error: (message: string, opts?: { actions?: ToastAction[]; duration?: number }) =>
    useToastStore.getState().push({ type: 'error', message, ...opts }),
  info: (message: string, opts?: { actions?: ToastAction[]; duration?: number }) =>
    useToastStore.getState().push({ type: 'info', message, ...opts }),
  warning: (message: string, opts?: { actions?: ToastAction[]; duration?: number }) =>
    useToastStore.getState().push({ type: 'warning', message, ...opts }),
};
