import { ReactNode } from 'react'
import { Link, NavLink, useNavigate } from 'react-router-dom'
import {
  BookmarkPlus,
  Calendar,
  Download,
  ExternalLink,
  Film,
  FolderSync,
  LayoutDashboard,
  LogOut,
  ServerCog,
  Settings,
  ShieldCheck,
  Tv,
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

export function AppShell({ authStatus, siteTitle = 'Nastool Remake', children }: AppShellProps) {
  const navigate = useNavigate()
  const queryClient = useQueryClient()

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
            <div className="flex h-10 w-10 items-center justify-center rounded-2xl bg-[var(--color-accent)] text-white shadow-sm">
              <Film className="h-5 w-5" />
            </div>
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
        <header className="sticky top-0 z-20 flex items-center justify-between border-b border-[var(--color-border)] bg-[var(--color-surface)]/90 px-4 py-3 backdrop-blur-md md:hidden">
          <div className="flex items-center gap-2.5">
            <div className="flex h-8 w-8 items-center justify-center rounded-xl bg-[var(--color-accent)] text-white">
              <Film className="h-4 w-4" />
            </div>
            <span className="text-sm font-bold">{siteTitle}</span>
            {appVersion ? (
              <a
                href={GITHUB_REPO_URL}
                target="_blank"
                rel="noopener noreferrer"
                title="前往 GitHub 项目主页"
                className="inline-flex items-center gap-0.5 rounded-md border border-[var(--color-border)] px-1.5 py-0.5 font-mono text-[10px] text-[var(--color-muted)] hover:text-[var(--color-accent)]"
              >
                {appVersion}
                <ExternalLink className="h-2.5 w-2.5" aria-hidden="true" />
              </a>
            ) : null}
          </div>
          <div className="flex items-center gap-2">
            <span
              className={cn(
                'h-2.5 w-2.5 rounded-full',
                mediaStatus?.online ? 'bg-emerald-500' : 'bg-slate-400',
              )}
              title="媒体服务器状态"
            />
            <span
              className={cn(
                'h-2.5 w-2.5 rounded-full',
                dlStatus?.online ? 'bg-emerald-500' : 'bg-slate-400',
              )}
              title="下载器状态"
            />
            <Button
              variant="ghost"
              size="sm"
              onClick={() => logoutMutation.mutate()}
              disabled={logoutMutation.isPending}
            >
              <LogOut className="h-4 w-4" />
            </Button>
          </div>
        </header>

        <main className="mx-auto w-full max-w-6xl flex-1 px-4 py-6 sm:px-8">{children}</main>
      </div>

      {/* Mobile Bottom Navigation */}
      <nav
        aria-label="底部导航"
        className="fixed inset-x-0 bottom-0 z-30 flex items-center gap-1 overflow-x-auto border-t border-[var(--color-border)] bg-[var(--color-surface)]/95 px-2 pt-1.5 pb-[max(0.5rem,env(safe-area-inset-bottom))] backdrop-blur-lg md:hidden"
      >
        {NAV_ITEMS.map((item) => {
          const Icon = item.icon
          return (
            <NavLink
              key={item.to}
              to={item.to}
              end={item.to === '/'}
              className={({ isActive }) =>
                cn(
                  'flex min-h-11 min-w-13 shrink-0 flex-1 flex-col items-center justify-center gap-0.5 rounded-xl px-2 py-1 text-[11px] font-medium transition-colors',
                  isActive ? 'text-[var(--color-accent)]' : 'text-[var(--color-muted)]',
                )
              }
            >
              <Icon className="h-5 w-5" />
              <span>{item.mobileLabel}</span>
            </NavLink>
          )
        })}
      </nav>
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
