import { create } from 'zustand';
import { apiFetch, onUnauthorized } from '../lib/api';

export type AuthStatus = 'loading' | 'authenticated' | 'unauthenticated';

interface AuthState {
  status: AuthStatus;
  mcpEndpoint: string | null;
  checkAuth: () => Promise<void>;
  login: (password: string) => Promise<void>;
  logout: () => Promise<void>;
}

export const useAuthStore = create<AuthState>((set) => ({
  status: 'loading',
  mcpEndpoint: null,
  checkAuth: async () => {
    try {
      const data = await apiFetch<{ authenticated: boolean; mcp_endpoint?: string }>('/api/auth/me');
      if (data.authenticated) {
        set({ status: 'authenticated', mcpEndpoint: data.mcp_endpoint || null });
      } else {
        set({ status: 'unauthenticated', mcpEndpoint: null });
      }
    } catch {
      set({ status: 'unauthenticated', mcpEndpoint: null });
    }
  },
  login: async (password: string) => {
    await apiFetch('/api/auth/login', { method: 'POST', body: { password } });
    set({ status: 'authenticated' });
  },
  logout: async () => {
    try {
      await apiFetch('/api/auth/logout', { method: 'POST' });
    } catch {
      // 即使后端会话已失效也视为退出成功
    }
    set({ status: 'unauthenticated', mcpEndpoint: null });
  },
}));

onUnauthorized(() => {
  if (useAuthStore.getState().status === 'authenticated') {
    useAuthStore.setState({ status: 'unauthenticated' });
  }
});
