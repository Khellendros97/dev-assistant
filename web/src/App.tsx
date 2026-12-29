import { useEffect } from 'react';
import { BrowserRouter, Navigate, Route, Routes } from 'react-router';
import { ProtectedLayout } from './components/ProtectedLayout';
import { ToastViewport } from './components/ui/ToastViewport';
import { LoginPage } from './pages/LoginPage';
import { ProjectsPage } from './pages/ProjectsPage';
import { InboxPage } from './pages/InboxPage';
import { ProjectDetailPage } from './pages/ProjectDetailPage';
import { MapEditorPage } from './pages/MapEditorPage';
import { ArtifactPage } from './pages/ArtifactPage';
import { McpSettingsPage } from './pages/McpSettingsPage';
import { PasswordSettingsPage } from './pages/PasswordSettingsPage';
import { SharePage } from './pages/SharePage';
import { useAuthStore } from './store/authStore';

export function App() {
  const status = useAuthStore((s) => s.status);

  useEffect(() => {
    if (useAuthStore.getState().status === 'loading') {
      void useAuthStore.getState().checkAuth();
    }
  }, []);

  // 一旦认证成功，确保状态保持同步（例如多标签页 Cookie 失效时由 apiFetch 广播 401）
  useEffect(() => {
    if (status === 'authenticated' && useAuthStore.getState().status === 'loading') {
      void useAuthStore.getState().checkAuth();
    }
  }, [status]);

  return (
    <BrowserRouter>
      <Routes>
        <Route path="/login" element={<LoginPage />} />
        {/* Collaboration links carry their own token; no session is required. */}
        <Route path="/s/:token" element={<SharePage />} />
        <Route element={<ProtectedLayout />}>
          <Route path="/" element={<ProjectsPage />} />
          <Route path="/inbox" element={<InboxPage />} />
          <Route path="/p/:projectId" element={<ProjectDetailPage />} />
          <Route path="/p/:projectId/m/:mapId" element={<MapEditorPage />} />
          <Route path="/p/:projectId/a/:artifactId" element={<ArtifactPage />} />
          <Route path="/settings/mcp" element={<McpSettingsPage />} />
          <Route path="/settings/password" element={<PasswordSettingsPage />} />
        </Route>
        <Route path="*" element={<Navigate to="/" replace />} />
      </Routes>
      <ToastViewport />
    </BrowserRouter>
  );
}
