import { create } from 'zustand';
import { apiFetch } from '../lib/api';
import type { InboxResponse } from '../types';
import { useAuthStore } from './authStore';

interface InboxSummaryState {
  openQuestions: number;
  unackedRevisions: number;
  loading: boolean;
  refresh: () => Promise<void>;
}

let inflight: Promise<void> | null = null;

export const useInboxStore = create<InboxSummaryState>((set) => ({
  openQuestions: 0,
  unackedRevisions: 0,
  loading: false,
  refresh: async () => {
    if (useAuthStore.getState().status !== 'authenticated') {
      set({ openQuestions: 0, unackedRevisions: 0 });
      return;
    }
    if (inflight) return inflight;
    set({ loading: true });
    inflight = (async () => {
      try {
        const data = await apiFetch<InboxResponse>('/api/inbox');
        set({
          openQuestions: (data.open_questions || []).length,
          unackedRevisions: (data.unacked_revisions || []).length,
          loading: false,
        });
      } catch {
        set({ loading: false });
      } finally {
        inflight = null;
      }
    })();
    return inflight;
  },
}));

export function refreshInboxSummary(): void {
  void useInboxStore.getState().refresh();
}
