import { Link, NavLink, useLocation, useNavigate } from 'react-router';
import { FolderKanban, Inbox, KeyRound, LogOut, Plug } from 'lucide-react';
import { useAuthStore } from '../store/authStore';
import { useInboxStore } from '../store/inboxStore';

export function Navbar() {
  const location = useLocation();
  const navigate = useNavigate();
  const logout = useAuthStore((s) => s.logout);
  const openQuestions = useInboxStore((s) => s.openQuestions);
  const unacked = useInboxStore((s) => s.unackedRevisions);
  const totalTodo = openQuestions + unacked;

  const linkClass = (active: boolean) =>
    `inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-sm font-medium transition-colors ${
      active ? 'bg-indigo-50 text-indigo-700' : 'text-slate-600 hover:bg-slate-100 hover:text-slate-900'
    }`;

  async function handleLogout() {
    await logout();
    navigate('/login', { replace: true });
  }

  return (
    <header className="sticky top-0 z-40 h-14 shrink-0 border-b border-slate-200 bg-white/95 backdrop-blur">
      <div className="mx-auto flex h-full max-w-[1600px] items-center justify-between gap-3 px-4 sm:px-6">
        <div className="flex items-center gap-5">
          <Link to="/" className="flex items-center gap-2 text-base font-semibold text-slate-900">
            <span className="flex h-8 w-8 items-center justify-center rounded-lg bg-indigo-600 text-sm font-bold text-white shadow-sm">
              开
            </span>
            <span className="whitespace-nowrap">开发助手</span>
          </Link>

          <nav className="flex items-center gap-1 overflow-x-auto">
            <NavLink
              to="/"
              data-testid="nav-projects"
              className={() => linkClass(location.pathname === '/' || location.pathname.startsWith('/p/'))}
            >
              <FolderKanban className="h-4 w-4" />
              <span className="whitespace-nowrap">项目</span>
            </NavLink>

            <NavLink to="/inbox" data-testid="nav-inbox" className={() => linkClass(location.pathname === '/inbox')}>
              <Inbox className="h-4 w-4" />
              <span className="whitespace-nowrap">待办</span>
              {totalTodo > 0 && (
                <span className="ml-0.5 rounded-full bg-amber-100 px-1.5 py-0.5 text-[11px] font-semibold leading-none text-amber-800">
                  {totalTodo > 99 ? '99+' : totalTodo}
                </span>
              )}
            </NavLink>

            <NavLink
              to="/settings/mcp"
              data-testid="nav-mcp"
              className={() => linkClass(location.pathname === '/settings/mcp')}
            >
              <Plug className="h-4 w-4" />
              <span className="whitespace-nowrap">MCP 管理</span>
            </NavLink>
          </nav>
        </div>

        <div className="flex shrink-0 items-center gap-1.5">
          <Link
            to="/settings/password"
            data-testid="nav-password"
            className={linkClass(location.pathname === '/settings/password')}
          >
            <KeyRound className="h-4 w-4" />
            <span className="hidden whitespace-nowrap sm:inline">修改口令</span>
          </Link>
          <button
            type="button"
            data-testid="nav-logout"
            onClick={handleLogout}
            className="inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-sm font-medium text-slate-600 hover:bg-red-50 hover:text-red-600"
          >
            <LogOut className="h-4 w-4" />
            <span className="hidden whitespace-nowrap sm:inline">退出登录</span>
          </button>
        </div>
      </div>
    </header>
  );
}
