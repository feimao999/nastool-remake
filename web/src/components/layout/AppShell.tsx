import { ReactNode, useRef } from 'react'
import { Link, NavLink, useLocation, useNavigate } from 'react-router-dom'
import {
  BookmarkPlus,
  Calendar,
  Download,
  ExternalLink,
  FolderSync,
  LayoutDashboard,
  LayoutGrid,
  LogOut,
  ServerCog,
  Settings,
  ShieldCheck,
  Terminal,
  Tv,
  X,
} from 'lucide-react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  AuthStatusResponse,
  DownloaderSpeedStats,
  GITHUB_REPO_URL,
  HealthResponse,
  MediaDashboardData,
  MultiDownloadersResponse,
  apiRequest,
} from '@/lib/api'
import { formatSpeed } from '@/lib/format'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { LogDrawer } from '@/components/layout/LogDrawer'
import { cn } from '@/lib/utils'

interface AppShellProps {
  authStatus: AuthStatusResponse
  siteTitle?: string
  children: ReactNode
}

const NAV_ITEMS = [
  { to: '/', label: '首页看板', mobileLabel: '首页', icon: LayoutDashboard, badge: '' },
  { to: '/subscribe', label: '影视订阅', mobileLabel: '订阅', icon: BookmarkPlus, badge: '' },
  { to: '/mikan', label: 'Mikan 订阅', mobileLabel: 'Mikan', icon: Tv, badge: '' },
  { to: '/calendar', label: '订阅日历', mobileLabel: '日历', icon: Calendar, badge: '' },
  { to: '/downloads', label: '下载任务', mobileLabel: '下载', icon: Download, badge: '' },
  { to: '/transfer', label: '媒体整理', mobileLabel: '整理', icon: FolderSync, badge: '' },
  { to: '/service', label: '服务', mobileLabel: '服务', icon: ServerCog, badge: '' },
  { to: '/settings', label: '系统设置', mobileLabel: '设置', icon: Settings, badge: '' },
]

const MOBILE_PRIMARY_PATHS = ['/', '/subscribe', '/mikan', '/downloads'] as const
const MOBILE_PRIMARY_ITEMS = NAV_ITEMS.filter((item) =>
  (MOBILE_PRIMARY_PATHS as readonly string[]).includes(item.to),
)
const MOBILE_MORE_ITEMS = NAV_ITEMS.filter(
  (item) => !(MOBILE_PRIMARY_PATHS as readonly string[]).includes(item.to),
)

export function AppShell({ authStatus, siteTitle = 'Nastool Remake', children }: AppShellProps) {
  const navigate = useNavigate()
  const location = useLocation()
  const queryClient = useQueryClient()
  const moreDlgRef = useRef<HTMLDialogElement>(null)
  const isMoreActive = MOBILE_MORE_ITEMS.some(
    (item) => location.pathname === item.to || location.pathname.startsWith(`${item.to}/`),
  )

  const openLogConsole = () => {
    moreDlgRef.current?.close()
    window.dispatchEvent(new CustomEvent('nastool:open-logs'))
  }

  const healthQuery = useQuery({
    queryKey: ['health'],
    queryFn: () => apiRequest<HealthResponse>('/api/health'),
    staleTime: Infinity,
  })
  const appVersion = healthQuery.data?.version || ''

  const mediaQuery = useQuery({
    queryKey: ['media-dashboard'],
    queryFn: () => apiRequest<MediaDashboardData>('/api/media/dashboard'),
    staleTime: 30_000,
  })

  const dlSettingsQuery = useQuery({
    queryKey: ['settings-downloaders'],
    queryFn: () => apiRequest<MultiDownloadersResponse>('/api/settings/downloaders'),
    staleTime: 60_000,
  })
  const speedPollSec = dlSettingsQuery.data?.speedPollSeconds ?? 10

  const dlQuery = useQuery({
    queryKey: ['downloader-stats', 'default'],
    queryFn: () => apiRequest<DownloaderSpeedStats>('/api/downloader/stats'),
    enabled: speedPollSec > 0,
    refetchInterval: speedPollSec > 0 ? speedPollSec * 1000 : false,
  })

  const logoutMutation = useMutation({
    mutationFn: () => apiRequest('/api/auth/logout', { method: 'POST' }),
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: ['auth-status'] })
      navigate('/login', { replace: true })
    },
  })

  const mediaStatus = mediaQuery.data?.status
  const dlStatus = dlQuery.data

  return (
    <div className="min-h-dvh bg-[radial-gradient(ellipse_at_top_right,_rgba(99,102,241,0.14),_transparent_50%)] md:flex">
      {/* Desktop Sidebar */}
      <aside className="hidden w-64 shrink-0 flex-col justify-between border-r border-[var(--color-border)] bg-[var(--color-surface)]/90 p-4 backdrop-blur-md md:flex md:sticky md:top-0 md:h-dvh">
        <div className="flex flex-col gap-6">
          <div className="flex items-center gap-3 px-2 pt-1">
            <img
              src="/icon-192.png"
              alt={siteTitle}
              className="h-11 w-11 shrink-0 rounded-xl shadow-sm"
            />
            <div className="min-w-0">
              <p className="truncate text-base font-bold tracking-tight">{siteTitle}</p>
              <a
                href={GITHUB_REPO_URL}
                target="_blank"
                rel="noopener noreferrer"
                title="前往 GitHub 项目主页"
                className="inline-flex items-center gap-1 font-mono text-xs text-[var(--color-muted)] transition-colors hover:text-[var(--color-accent)]"
              >
                <span>{appVersion || 'GitHub'}</span>
                <ExternalLink className="h-3 w-3" aria-hidden="true" />
              </a>
            </div>
          </div>

          <nav aria-label="主导航" className="flex flex-col gap-1">
            {NAV_ITEMS.map((item) => {
              const Icon = item.icon
              return (
                <NavLink
                  key={item.to}
                  to={item.to}
                  end={item.to === '/'}
                  className={({ isActive }) =>
                    cn(
                      'flex items-center justify-between rounded-xl px-3 py-2.5 text-sm font-medium transition-colors',
                      isActive
                        ? 'bg-[var(--color-accent)] text-white shadow-sm'
                        : 'text-[var(--color-muted)] hover:bg-[var(--color-elevated)] hover:text-[var(--color-text)]',
                    )
                  }
                >
                  {({ isActive }) => (
                    <>
                      <span className="flex items-center gap-3">
                        <Icon className="h-4 w-4 shrink-0" />
                        <span>{item.label}</span>
                      </span>
                      {item.badge ? (
                        <span
                          className={cn(
                            'rounded-md px-1.5 py-0.5 font-mono text-[10px]',
                            isActive
                              ? 'bg-white/20 text-white'
                              : 'bg-[var(--color-border)] text-[var(--color-muted)]',
                          )}
                        >
                          {item.badge}
                        </span>
                      ) : null}
                    </>
                  )}
                </NavLink>
              )
            })}
          </nav>
        </div>

        <div className="flex flex-col gap-3 rounded-2xl border border-[var(--color-border)] bg-[var(--color-elevated)]/60 p-3.5">
          <div className="flex items-center justify-between gap-2">
            <div className="flex min-w-0 items-center gap-2">
              <ShieldCheck className="h-4 w-4 shrink-0 text-[var(--color-accent)]" />
              <span className="truncate text-sm font-medium">{authStatus.username || '管理员'}</span>
            </div>
            <Badge variant="outline" className="text-[10px]">
              {authStatus.authMethod === 'authentik' ? 'Authentik' : '本地'}
            </Badge>
          </div>
          <Button
            variant="outline"
            size="sm"
            className="w-full justify-center"
            onClick={() => logoutMutation.mutate()}
            disabled={logoutMutation.isPending}
          >
            <LogOut className="h-3.5 w-3.5" />
            退出登录
          </Button>
        </div>
      </aside>

      {/* Main Content Area */}
      <div className="flex min-w-0 flex-1 flex-col pb-20 md:pb-0">
        {/* Desktop Top Status Strip */}
        <div className="hidden items-center justify-end gap-2 border-b border-[var(--color-border)] bg-[var(--color-surface)]/70 px-8 py-2.5 backdrop-blur-md md:flex">
          <StatusPill
            to="/settings?tab=media"
            label={mediaStatus?.type === 'jellyfin' ? 'Jellyfin' : 'Emby'}
            configured={Boolean(mediaStatus?.configured && mediaStatus?.enabled)}
            online={Boolean(mediaStatus?.online)}
            detail={mediaStatus?.online ? mediaStatus.serverName || '在线' : '未启用或离线'}
          />
          <StatusPill
            to="/downloads"
            label={dlStatus?.name || 'qBittorrent'}
            configured={Boolean(dlStatus?.configured && dlStatus?.enabled)}
            online={Boolean(dlStatus?.online)}
            detail={
              speedPollSec === 0
                ? '已关闭自动刷新'
                : dlStatus?.online
                  ? `↓ ${formatSpeed(dlStatus.downloadSpeed)} · ↑ ${formatSpeed(dlStatus.uploadSpeed)}`
                  : dlStatus?.inCooldown
                    ? '离线冷却中'
                    : '未启用或离线'
            }
          />
        </div>

        {/* Mobile Header */}
        <header className="sticky top-0 z-20 flex items-center justify-between gap-2 border-b border-[var(--color-border)] bg-[var(--color-surface)]/90 px-3 py-2.5 backdrop-blur-md md:hidden">
          <div className="flex min-w-0 flex-1 items-center gap-2">
            <img
              src="/icon-192.png"
              alt={siteTitle}
              className="h-8 w-8 shrink-0 rounded-lg shadow-sm"
            />
            <span className="truncate text-sm font-bold">{siteTitle}</span>
            {appVersion ? (
              <a
                href={GITHUB_REPO_URL}
                target="_blank"
                rel="noopener noreferrer"
                title="前往 GitHub 项目主页"
                className="inline-flex shrink-0 items-center gap-0.5 rounded-md border border-[var(--color-border)] px-1.5 py-0.5 font-mono text-[10px] text-[var(--color-muted)] hover:text-[var(--color-accent)]"
              >
                {appVersion}
                <ExternalLink className="h-2.5 w-2.5" aria-hidden="true" />
              </a>
            ) : null}
          </div>
          <div className="flex shrink-0 items-center gap-1.5">
            <span
              className={cn(
                'h-2.5 w-2.5 shrink-0 rounded-full',
                mediaStatus?.online ? 'bg-emerald-500' : 'bg-slate-400',
              )}
              title="媒体服务器状态"
            />
            <span
              className={cn(
                'h-2.5 w-2.5 shrink-0 rounded-full',
                dlStatus?.online ? 'bg-emerald-500' : 'bg-slate-400',
              )}
              title="下载器状态"
            />
            <Button
              variant="ghost"
              size="sm"
              className="h-8 w-8 px-0"
              aria-label="打开实时日志控制台"
              title="实时日志"
              onClick={openLogConsole}
            >
              <Terminal className="h-4 w-4 text-[var(--color-accent)]" />
            </Button>
            <Button
              variant="ghost"
              size="sm"
              className="h-8 w-8 px-0"
              aria-label="退出登录"
              title="退出登录"
              onClick={() => logoutMutation.mutate()}
              disabled={logoutMutation.isPending}
            >
              <LogOut className="h-4 w-4" />
            </Button>
          </div>
        </header>

        <main className="mx-auto w-full max-w-6xl flex-1 px-4 py-6 sm:px-8">{children}</main>
      </div>

      {/* Mobile Bottom Navigation (5 balanced slots, zero horizontal overflow) */}
      <nav
        aria-label="底部导航"
        className="fixed inset-x-0 bottom-0 z-30 grid grid-cols-5 items-center gap-1 border-t border-[var(--color-border)] bg-[var(--color-surface)]/95 px-1.5 pt-1.5 pb-[max(0.5rem,env(safe-area-inset-bottom))] backdrop-blur-lg md:hidden"
      >
        {MOBILE_PRIMARY_ITEMS.map((item) => {
          const Icon = item.icon
          return (
            <NavLink
              key={item.to}
              to={item.to}
              end={item.to === '/'}
              className={({ isActive }) =>
                cn(
                  'flex min-h-11 min-w-0 flex-col items-center justify-center gap-0.5 rounded-xl px-1 py-1 text-[11px] font-medium transition-colors',
                  isActive ? 'text-[var(--color-accent)]' : 'text-[var(--color-muted)]',
                )
              }
            >
              <Icon className="h-5 w-5 shrink-0" />
              <span className="truncate">{item.mobileLabel}</span>
            </NavLink>
          )
        })}
        <button
          type="button"
          onClick={() => moreDlgRef.current?.showModal()}
          aria-label="更多功能导航"
          className={cn(
            'flex min-h-11 min-w-0 cursor-pointer flex-col items-center justify-center gap-0.5 rounded-xl px-1 py-1 text-[11px] font-medium transition-colors',
            isMoreActive ? 'text-[var(--color-accent)]' : 'text-[var(--color-muted)]',
          )}
        >
          <LayoutGrid className="h-5 w-5 shrink-0" />
          <span className="truncate">更多</span>
        </button>
      </nav>

      {/* Mobile More Navigation Dialog */}
      <dialog
        ref={moreDlgRef}
        aria-label="更多功能菜单"
        closedby="any"
        className="app-dialog w-[min(92vw,24rem)]"
      >
        <div className="space-y-3 p-4">
          <div className="flex items-center justify-between border-b border-[var(--color-border)] pb-2.5">
            <h2 className="text-base font-semibold">更多功能</h2>
            <Button
              type="button"
              variant="ghost"
              size="sm"
              aria-label="关闭更多菜单"
              onClick={() => moreDlgRef.current?.close()}
            >
              <X className="h-4 w-4" />
            </Button>
          </div>
          <div className="grid grid-cols-2 gap-2">
            {MOBILE_MORE_ITEMS.map((item) => {
              const Icon = item.icon
              const active =
                location.pathname === item.to || location.pathname.startsWith(`${item.to}/`)
              return (
                <button
                  key={item.to}
                  type="button"
                  onClick={() => {
                    moreDlgRef.current?.close()
                    navigate(item.to)
                  }}
                  className={cn(
                    'flex min-h-12 cursor-pointer items-center gap-2.5 rounded-xl border px-3 py-2.5 text-left text-sm font-medium transition-colors',
                    active
                      ? 'border-[var(--color-accent)] bg-[var(--color-accent)] text-white shadow-sm'
                      : 'border-[var(--color-border)] bg-[var(--color-elevated)]/70 text-[var(--color-text)] hover:border-[var(--color-accent)]',
                  )}
                >
                  <Icon className="h-4 w-4 shrink-0" />
                  <span className="truncate">{item.label}</span>
                </button>
              )
            })}
            <button
              type="button"
              onClick={openLogConsole}
              className="col-span-2 flex min-h-11 cursor-pointer items-center justify-center gap-2 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/70 px-3 py-2 text-sm font-medium text-[var(--color-text)] transition-colors hover:border-[var(--color-accent)]"
            >
              <Terminal className="h-4 w-4 shrink-0 text-[var(--color-accent)]" />
              <span>打开实时日志控制台</span>
            </button>
          </div>
        </div>
      </dialog>
      <LogDrawer />
    </div>
  )
}

function StatusPill({
  to,
  label,
  configured,
  online,
  detail,
}: {
  to: string
  label: string
  configured: boolean
  online: boolean
  detail: string
}) {
  return (
    <Link
      to={to}
      className="inline-flex items-center gap-2 rounded-full border border-[var(--color-border)] bg-[var(--color-elevated)]/70 px-3 py-1 text-xs transition-colors hover:border-[var(--color-accent)]"
    >
      <span
        className={cn(
          'h-2 w-2 rounded-full',
          !configured ? 'bg-slate-400' : online ? 'bg-emerald-500' : 'bg-rose-500',
        )}
      />
      <span className="font-medium">{label}</span>
      <span className="text-[var(--color-muted)]">{detail}</span>
    </Link>
  )
}
