import { useEffect } from 'react';
import { Navigate, Outlet, useLocation } from 'react-router';
import { useAuthStore } from '../store/authStore';
import { refreshInboxSummary } from '../store/inboxStore';
import { Navbar } from './Navbar';
import { FullScreenLoading } from './ui/StateViews';

export function ProtectedLayout() {
  const status = useAuthStore((s) => s.status);
  const location = useLocation();

  useEffect(() => {
    if (status === 'loading') {
      void useAuthStore.getState().checkAuth();
    }
  }, [status]);

  useEffect(() => {
    if (status !== 'authenticated') return undefined;
    refreshInboxSummary();
    const timer = setInterval(() => {
      refreshInboxSummary();
    }, 30_000);
    return () => clearInterval(timer);
  }, [status, location.pathname]);

  if (status === 'loading') {
    return <FullScreenLoading />;
  }

  if (status === 'unauthenticated') {
    const target = `${location.pathname}${location.search}`;
    return <Navigate to={`/login?redirect=${encodeURIComponent(target)}`} replace />;
  }

  return (
    <div className="flex min-h-screen flex-col">
      <Navbar />
      <main className="flex min-h-0 flex-1 flex-col">
        <Outlet />
      </main>
    </div>
  );
}
