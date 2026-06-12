import { NavLink, Outlet } from 'react-router-dom'
import {
  FileCog,
  GitBranch,
  KeyRound,
  LayoutDashboard,
  LogOut,
  Moon,
  Rocket,
  ScrollText,
  Server,
  Sun,
  TerminalSquare,
  Users,
} from 'lucide-react'

import { useAuth } from '../context/AuthContext'
import { useTheme } from '../context/ThemeContext'
import { roleLabel } from '../labels'
import { cx } from './ui'

const nav = [
  { to: '/', label: '仪表盘', icon: LayoutDashboard, end: true },
  { to: '/servers', label: '服务器', icon: Server },
  { to: '/keys', label: '密钥', icon: KeyRound },
  { to: '/repos', label: '仓库', icon: GitBranch },
  { to: '/jobs', label: '发布任务', icon: Rocket },
  { to: '/configs', label: '配置管理', icon: FileCog },
  { to: '/terminal', label: '网页终端', icon: TerminalSquare },
  { to: '/logs', label: '日志审计', icon: ScrollText },
]

export function Layout() {
  const { user, role, can, logout } = useAuth()
  const { theme, toggle } = useTheme()
  const items = can('user.manage') ? [...nav, { to: '/users', label: '用户管理', icon: Users }] : nav

  return (
    <div className="flex h-screen overflow-hidden bg-bg text-text">
      <aside className="flex w-56 shrink-0 flex-col border-r border-border bg-panel">
        <div className="flex items-center gap-2 px-5 py-4">
          <div className="flex h-8 w-8 items-center justify-center rounded-lg bg-primary text-primary-fg">
            <Rocket className="h-5 w-5" />
          </div>
          <div>
            <div className="text-sm font-semibold leading-tight">CICD 控制台</div>
            <div className="text-xs text-muted">部署管理平台</div>
          </div>
        </div>
        <nav className="mt-2 flex-1 space-y-1 px-3">
          {items.map((n) => (
            <NavLink
              key={n.to}
              to={n.to}
              end={n.end}
              className={({ isActive }) =>
                cx(
                  'flex items-center gap-3 rounded-md px-3 py-2 text-sm font-medium transition-colors cursor-pointer',
                  isActive
                    ? 'bg-primary/15 text-primary'
                    : 'text-muted hover:bg-panel-2 hover:text-text',
                )
              }
            >
              <n.icon className="h-4 w-4" />
              {n.label}
            </NavLink>
          ))}
        </nav>
        <div className="border-t border-border px-5 py-3 text-xs text-muted">
          数据持久化于 SQLite
        </div>
      </aside>

      <div className="flex flex-1 flex-col overflow-hidden">
        <header className="flex h-14 shrink-0 items-center justify-end gap-3 border-b border-border bg-panel px-6">
          <span className="text-sm font-medium">{user?.username}</span>
          <span className="rounded-full bg-panel-2 px-2 py-0.5 text-xs text-muted">
            {roleLabel[role] ?? role}
          </span>
          <button
            onClick={() => void logout()}
            title="退出登录"
            className="flex h-8 w-8 items-center justify-center rounded-md text-muted hover:bg-panel-2 hover:text-text cursor-pointer"
          >
            <LogOut className="h-4 w-4" />
          </button>
          <button
            onClick={toggle}
            title="切换主题"
            className="flex h-8 w-8 items-center justify-center rounded-md text-muted hover:bg-panel-2 hover:text-text cursor-pointer"
          >
            {theme === 'dark' ? <Sun className="h-4 w-4" /> : <Moon className="h-4 w-4" />}
          </button>
        </header>
        <main className="flex-1 overflow-y-auto px-6 py-6">
          <Outlet />
        </main>
      </div>
    </div>
  )
}
