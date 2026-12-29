import { FormEvent, useEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Activity,
  ArrowDown,
  ArrowRight,
  ArrowUp,
  ExternalLink,
  Film,
  HardDrive,
  LayoutGrid,
  RefreshCw,
  Server,
  Tv,
  Wifi,
  X,
} from 'lucide-react'
import {
  AuthStatusResponse,
  DashboardDisplaySettings,
  DownloaderDashboardData,
  DownloaderSpeedStats,
  MediaDashboardData,
  MultiDownloadersResponse,
  StorageInfoResponse,
  apiRequest,
} from '@/lib/api'
import { formatBytes, formatSpeed } from '@/lib/format'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'

interface DashboardPageProps {
  authStatus: AuthStatusResponse
}

const DEFAULT_DISPLAY: DashboardDisplaySettings = {
  showTopStats: true,
  showResume: true,
  showLatest: true,
  showDownloader: true,
}

export function DashboardPage({ authStatus }: DashboardPageProps) {
  const queryClient = useQueryClient()
  const displayDialogRef = useRef<HTMLDialogElement>(null)
  const [draftDisplay, setDraftDisplay] = useState<DashboardDisplaySettings>(DEFAULT_DISPLAY)

  const displayQuery = useQuery({
    queryKey: ['settings-dashboard'],
    queryFn: () => apiRequest<DashboardDisplaySettings>('/api/settings/dashboard'),
  })
  const disp = displayQuery.data ?? DEFAULT_DISPLAY

  const dlSettingsQuery = useQuery({
    queryKey: ['settings-downloaders'],
    queryFn: () => apiRequest<MultiDownloadersResponse>('/api/settings/downloaders'),
    staleTime: 60_000,
  })
  const speedPollSec = dlSettingsQuery.data?.speedPollSeconds ?? 10
  const torrentPollSec = dlSettingsQuery.data?.torrentPollSeconds ?? 120

  const needMedia = disp.showTopStats || disp.showResume || disp.showLatest
  const mediaQuery = useQuery({
    queryKey: ['media-dashboard'],
    queryFn: () => apiRequest<MediaDashboardData>('/api/media/dashboard'),
    enabled: needMedia,
  })

  const statsQuery = useQuery({
    queryKey: ['downloader-stats', 'default'],
    queryFn: () => apiRequest<DownloaderSpeedStats>('/api/downloader/stats'),
    enabled: disp.showTopStats && speedPollSec > 0,
    refetchInterval: disp.showTopStats && speedPollSec > 0 ? speedPollSec * 1000 : false,
  })

  const dlOverviewQuery = useQuery({
    queryKey: ['downloader-overview', 'default', 'all', false],
    queryFn: () => apiRequest<DownloaderDashboardData>('/api/downloader/overview'),
    enabled: disp.showDownloader,
    refetchInterval: disp.showDownloader && torrentPollSec > 0 ? torrentPollSec * 1000 : false,
  })

  const storageQuery = useQuery({
    queryKey: ['system-storage'],
    queryFn: () => apiRequest<StorageInfoResponse>('/api/system/storage'),
    enabled: disp.showTopStats,
  })

  const refreshLibMutation = useMutation({
    mutationFn: () => apiRequest('/api/media/refresh', { method: 'POST' }),
  })

  const reconnectDlMutation = useMutation({
    mutationFn: () => apiRequest('/api/downloader/reconnect', { method: 'POST' }),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['downloader-overview'] })
      void queryClient.invalidateQueries({ queryKey: ['downloader-stats'] })
    },
    onError: () => {
      void queryClient.invalidateQueries({ queryKey: ['downloader-overview'] })
      void queryClient.invalidateQueries({ queryKey: ['downloader-stats'] })
    },
  })

  const saveDisplayMutation = useMutation({
    mutationFn: (next: DashboardDisplaySettings) =>
      apiRequest<{ ok: boolean; settings: DashboardDisplaySettings }>('/api/settings/dashboard', {
        method: 'PUT',
        body: JSON.stringify(next),
      }),
    onSuccess: async () => {
      displayDialogRef.current?.close()
      await queryClient.invalidateQueries({ queryKey: ['settings-dashboard'] })
      await queryClient.invalidateQueries({ queryKey: ['media-dashboard'] })
    },
  })

  useEffect(() => {
    if (displayQuery.data) {
      setDraftDisplay(displayQuery.data)
    }
  }, [displayQuery.data])

  const openDisplayModal = () => {
    setDraftDisplay(disp)
    displayDialogRef.current?.showModal()
  }

  const handleSaveDisplay = (e: FormEvent) => {
    e.preventDefault()
    saveDisplayMutation.mutate(draftDisplay)
  }

  const media = mediaQuery.data
  const dl = dlOverviewQuery.data
  const liveStats = statsQuery.data ?? (dl?.status
    ? {
        id: dl.status.id,
        name: dl.status.name,
        configured: dl.status.configured,
        enabled: dl.status.enabled,
        online: dl.status.online,
        inCooldown: dl.status.inCooldown,
        retryAfterSeconds: dl.status.retryAfterSeconds,
        downloadSpeed: dl.status.downloadSpeed,
        uploadSpeed: dl.status.uploadSpeed,
        error: dl.status.error,
      }
    : undefined)
  const customDiskActive = Boolean(storageQuery.data?.customPath && (storageQuery.data?.freeBytes || 0) > 0)
  const diskFree = customDiskActive
    ? storageQuery.data?.freeBytes || 0
    : dl?.status.online && dl.status.freeDiskBytes > 0
      ? dl.status.freeDiskBytes
      : storageQuery.data?.freeBytes || 0

  const showAnyMediaCards = disp.showResume || disp.showLatest
  const anyVisible = disp.showTopStats || showAnyMediaCards || disp.showDownloader

  return (
    <div className="flex flex-col gap-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-2xl font-bold tracking-tight">首页看板</h1>
          <p className="text-sm text-[var(--color-muted)]">
            可通过「显示管理」自由开关首页展示模块
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <Button variant="outline" size="sm" onClick={openDisplayModal}>
            <LayoutGrid className="h-3.5 w-3.5" />
            显示管理
          </Button>
          {media?.status.online && showAnyMediaCards ? (
            <Button
              variant="outline"
              size="sm"
              onClick={() => refreshLibMutation.mutate()}
              disabled={refreshLibMutation.isPending}
            >
              <RefreshCw
                className={`h-3.5 w-3.5 ${refreshLibMutation.isPending ? 'animate-spin' : ''}`}
              />
              {refreshLibMutation.isSuccess ? '已触发扫描' : '刷新媒体库'}
            </Button>
          ) : null}
          <Button
            variant="outline"
            size="sm"
            title="仅重新拉取本页显示的看板统计、海报与下载器状态（不会触发 Emby / Jellyfin 扫盘）"
            onClick={() => {
              if (needMedia) void mediaQuery.refetch()
              if (disp.showTopStats) {
                void statsQuery.refetch()
                void storageQuery.refetch()
              }
              if (disp.showDownloader) void dlOverviewQuery.refetch()
            }}
          >
            <RefreshCw className="h-3.5 w-3.5" />
            刷新全部
          </Button>
        </div>
      </div>

      {!anyVisible ? (
        <Card className="p-8 text-center">
          <p className="text-sm text-[var(--color-muted)]">
            当前已隐藏所有看板模块，请点击右上角「显示管理」重新勾选需要展示的内容。
          </p>
        </Card>
      ) : null}

      {/* Top KPI Summary */}
      {disp.showTopStats ? (
        <section className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
          <Card className="p-4">
            <div className="flex items-center justify-between text-xs text-[var(--color-muted)]">
              <span>电影 / 剧集收录</span>
              <Film className="h-4 w-4 text-[var(--color-accent)]" />
            </div>
            <p className="mt-1.5 font-mono text-xl font-bold">
              {media?.status.online
                ? `${media.counts.movieCount} 部 · ${media.counts.seriesCount} 剧`
                : '-'}
            </p>
            <p className="mt-1 text-xs text-[var(--color-muted)]">
              {media?.status.online ? `共 ${media.counts.episodeCount} 集` : '等待媒体服务器连接'}
            </p>
          </Card>

          <Card className="p-4">
            <div className="flex items-center justify-between text-xs text-[var(--color-muted)]">
              <span>下载器实时速率</span>
              <Activity className="h-4 w-4 text-emerald-500" />
            </div>
            <div className="mt-1.5 flex items-baseline gap-3 font-mono text-base font-bold">
              <span className="inline-flex items-center gap-1">
                <ArrowDown className="h-3.5 w-3.5 text-emerald-500" />
                {liveStats?.online ? formatSpeed(liveStats.downloadSpeed) : '0 B/s'}
              </span>
              <span className="inline-flex items-center gap-1 text-sm text-[var(--color-muted)]">
                <ArrowUp className="h-3.5 w-3.5 text-sky-500" />
                {liveStats?.online ? formatSpeed(liveStats.uploadSpeed) : '0 B/s'}
              </span>
            </div>
            <p className="mt-1 text-xs text-[var(--color-muted)]">
              {speedPollSec === 0
                ? '速率自动刷新已关闭'
                : liveStats?.online
                  ? `${liveStats.name || 'qBittorrent'} · 每 ${speedPollSec}s 刷新`
                  : liveStats?.inCooldown
                    ? '离线冷却中'
                    : '未连接下载器'}
            </p>
          </Card>

          <Card className="p-4">
            <div className="flex items-center justify-between text-xs text-[var(--color-muted)]">
              <span>可用存储空间</span>
              <HardDrive className="h-4 w-4 text-[var(--color-accent)]" />
            </div>
            <p className="mt-1.5 font-mono text-xl font-bold">
              {diskFree > 0 ? formatBytes(diskFree) : '-'}
            </p>
            <p className="mt-1 truncate text-xs text-[var(--color-muted)]" title={storageQuery.data?.path || ''}>
              {customDiskActive
                ? `来自自定义路径 (${storageQuery.data?.path})`
                : dl?.status.online && dl.status.freeDiskBytes > 0
                  ? '来自 qBittorrent 磁盘统计'
                  : '来自服务数据目录磁盘'}
            </p>
          </Card>

          <Card className="p-4">
            <div className="flex items-center justify-between text-xs text-[var(--color-muted)]">
              <span>安全与登录模式</span>
              <Server className="h-4 w-4 text-[var(--color-accent)]" />
            </div>
            <div className="mt-1.5 flex items-center gap-2">
              <span className="font-mono text-lg font-bold">{authStatus.username || 'admin'}</span>
              <Badge variant={authStatus.disableLocalLogin ? 'success' : 'outline'}>
                {authStatus.disableLocalLogin ? '仅 Authentik' : '双模式'}
              </Badge>
            </div>
            <Link
              to="/settings?tab=authentik"
              className="mt-1 inline-flex items-center gap-1 text-xs text-[var(--color-accent)] hover:underline"
            >
              查看认证绑定 <ArrowRight className="h-3 w-3" />
            </Link>
          </Card>
        </section>
      ) : null}

      {/* Media Server Section (Resume & Latest only; My Libraries removed) */}
      {showAnyMediaCards ? (
        <section className="flex flex-col gap-4">
          {mediaQuery.isPending ? (
            <MediaSkeleton />
          ) : !media?.status.configured || !media.status.enabled ? (
            <Card>
              <CardHeader>
                <CardTitle className="flex items-center gap-2">
                  <Tv className="h-4 w-4 text-[var(--color-accent)]" />
                  尚未连接 Emby / Jellyfin
                </CardTitle>
                <CardDescription>
                  配置后可在首页查看「正在观看」和「最新入库」海报墙。
                </CardDescription>
              </CardHeader>
              <CardContent>
                <Link
                  to="/settings?tab=media"
                  className="inline-flex h-9 items-center gap-2 rounded-xl bg-[var(--color-accent)] px-4 text-sm font-medium text-white"
                >
                  去配置媒体服务器
                </Link>
              </CardContent>
            </Card>
          ) : !media.status.online ? (
            <Card className="border-amber-500/30 bg-amber-500/5">
              <CardHeader>
                <CardTitle className="flex items-center justify-between">
                  <span className="flex items-center gap-2">
                    <Tv className="h-4 w-4 text-amber-500" />
                    媒体服务器当前离线或休眠中
                  </span>
                  <Badge variant="warning">离线</Badge>
                </CardTitle>
                <CardDescription>{media.status.error || '无法连接 Emby / Jellyfin'}</CardDescription>
              </CardHeader>
            </Card>
          ) : (
            <>
              {disp.showResume && media.resume.length > 0 ? (
                <div className="flex flex-col gap-3">
                  <div className="flex items-center justify-between">
                    <h2 className="text-lg font-semibold">正在观看</h2>
                    <Badge variant="success">
                      {media.status.serverName || media.status.type} · 在线
                    </Badge>
                  </div>
                  <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
                    {media.resume.map((item) => (
                      <a
                        key={item.id}
                        href={item.playUrl}
                        target="_blank"
                        rel="noreferrer"
                        className="group overflow-hidden rounded-2xl border border-[var(--color-border)] bg-[var(--color-surface)] transition-colors hover:border-[var(--color-accent)]"
                      >
                        <div className="relative aspect-video overflow-hidden bg-[var(--color-elevated)]">
                          {item.imageUrl ? (
                            <img
                              src={item.imageUrl}
                              alt={item.name}
                              className="h-full w-full object-cover transition-transform duration-300 group-hover:scale-105"
                            />
                          ) : null}
                          {typeof item.percent === 'number' && item.percent > 0 ? (
                            <div className="absolute inset-x-0 bottom-0 h-1 bg-black/40">
                              <div
                                className="h-full bg-[var(--color-accent)]"
                                style={{ width: `${Math.min(100, item.percent)}%` }}
                              />
                            </div>
                          ) : null}
                        </div>
                        <div className="flex items-center justify-between gap-2 p-3">
                          <p className="truncate text-sm font-medium">{item.name}</p>
                          <ExternalLink className="h-3.5 w-3.5 shrink-0 text-[var(--color-muted)] opacity-0 transition-opacity group-hover:opacity-100" />
                        </div>
                      </a>
                    ))}
                  </div>
                </div>
              ) : null}

              {disp.showLatest && media.latest.length > 0 ? (
                <div className="flex flex-col gap-3">
                  <h2 className="text-lg font-semibold">最新入库</h2>
                  <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-6">
                    {media.latest.map((item) => (
                      <a
                        key={item.id}
                        href={item.playUrl}
                        target="_blank"
                        rel="noreferrer"
                        className="group overflow-hidden rounded-2xl border border-[var(--color-border)] bg-[var(--color-surface)] transition-colors hover:border-[var(--color-accent)]"
                      >
                        <div className="aspect-[2/3] overflow-hidden bg-[var(--color-elevated)]">
                          {item.imageUrl ? (
                            <img
                              src={item.imageUrl}
                              alt={item.name}
                              loading="lazy"
                              className="h-full w-full object-cover transition-transform duration-300 group-hover:scale-105"
                            />
                          ) : null}
                        </div>
                        <div className="p-2.5">
                          <p className="truncate text-xs font-medium" title={item.name}>
                            {item.name}
                          </p>
                        </div>
                      </a>
                    ))}
                  </div>
                </div>
              ) : null}
            </>
          )}
        </section>
      ) : null}

      {/* Downloader Summary Card */}
      {disp.showDownloader ? (
        <Card>
          <CardHeader className="flex-row flex-wrap items-center justify-between gap-3">
            <div className="min-w-0">
              <CardTitle>下载器状态（{dl?.status.name || 'qBittorrent'}）</CardTitle>
              <CardDescription>
                {dl?.status.online
                  ? `版本 ${dl.status.version} · 共 ${dl.status.totalCount} 个任务 · 任务列表${torrentPollSec > 0 ? `每 ${torrentPollSec} 秒刷新` : '已关闭自动刷新'}`
                  : dl?.status.error || '未连接下载器'}
              </CardDescription>
            </div>
            <div className="flex shrink-0 items-center gap-2">
              {dl?.status.configured && dl.status.enabled && !dl.status.online ? (
                <Button
                  size="sm"
                  variant="outline"
                  onClick={() => reconnectDlMutation.mutate()}
                  disabled={reconnectDlMutation.isPending}
                >
                  <Wifi className="h-3.5 w-3.5" />
                  立即重连
                </Button>
              ) : null}
              <Link
                to="/downloads"
                className="inline-flex h-8 shrink-0 items-center gap-1 whitespace-nowrap rounded-xl border border-[var(--color-border)] px-3 text-xs font-medium hover:bg-[var(--color-elevated)]"
              >
                管理任务 <ArrowRight className="h-3.5 w-3.5" />
              </Link>
            </div>
          </CardHeader>
          {dl?.status.online && dl.torrents.length > 0 ? (
            <CardContent className="flex flex-col gap-2">
              {dl.torrents.slice(0, 4).map((t) => (
                <div
                  key={t.hash}
                  className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/50 px-3 py-2 text-xs"
                >
                  <span className="max-w-md truncate font-medium">{t.name}</span>
                  <div className="flex items-center gap-3 font-mono text-[var(--color-muted)]">
                    <span>{t.progress.toFixed(1)}%</span>
                    <span>↓ {formatSpeed(t.dlSpeed)}</span>
                  </div>
                </div>
              ))}
            </CardContent>
          ) : null}
        </Card>
      ) : null}

      {/* Dashboard Display Visibility Modal */}
      <dialog
        ref={displayDialogRef}
        aria-labelledby="dashboard-display-title"
        className="app-dialog w-[min(92vw,28rem)] rounded-2xl border border-[var(--color-border)] bg-[var(--color-surface)] p-0 text-[var(--color-text)] shadow-xl"
      >
        <form onSubmit={handleSaveDisplay} className="flex flex-col">
          <div className="flex items-center justify-between border-b border-[var(--color-border)] px-5 py-4">
            <h2 id="dashboard-display-title" className="text-base font-semibold">
              首页显示管理
            </h2>
            <button
              type="button"
              onClick={() => displayDialogRef.current?.close()}
              aria-label="关闭窗口"
              className="rounded-lg p-1 text-[var(--color-muted)] hover:bg-[var(--color-elevated)]"
            >
              <X className="h-4 w-4" />
            </button>
          </div>
          <div className="space-y-3 p-5 text-sm">
            <p className="text-xs text-[var(--color-muted)]">
              勾选需要在首页看板展示的模块，关闭隐藏的模块同时会减少对 Emby / 下载器的请求。
            </p>
            {(
              [
                {
                  id: 'disp-top-stats',
                  key: 'showTopStats',
                  label: '顶部统计卡片',
                  desc: '收录数、下载器实时速率、可用存储空间、安全与登录模式',
                },
                {
                  id: 'disp-resume',
                  key: 'showResume',
                  label: '正在观看',
                  desc: '来自 Emby / Jellyfin 的继续观看进度墙',
                },
                {
                  id: 'disp-latest',
                  key: 'showLatest',
                  label: '最新入库',
                  desc: '来自 Emby / Jellyfin 的近期新增海报墙',
                },
                {
                  id: 'disp-downloader',
                  key: 'showDownloader',
                  label: '下载器状态摘要',
                  desc: '展示默认下载器版本、任务数量及最近活跃任务',
                },
              ] as const
            ).map((opt) => (
              <label
                key={opt.key}
                htmlFor={opt.id}
                className="flex cursor-pointer items-start gap-3 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/40 px-3.5 py-2.5 hover:border-[var(--color-accent)]"
              >
                <input
                  id={opt.id}
                  type="checkbox"
                  checked={draftDisplay[opt.key]}
                  onChange={(e) =>
                    setDraftDisplay((prev) => ({ ...prev, [opt.key]: e.target.checked }))
                  }
                  className="mt-0.5 h-4 w-4 rounded accent-[var(--color-accent)]"
                />
                <span className="min-w-0 flex-1">
                  <span className="block font-medium">{opt.label}</span>
                  <span className="block text-xs text-[var(--color-muted)]">{opt.desc}</span>
                </span>
              </label>
            ))}
          </div>
          <div className="flex justify-end gap-2 border-t border-[var(--color-border)] px-5 py-3.5">
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => displayDialogRef.current?.close()}
            >
              取消
            </Button>
            <Button type="submit" size="sm" disabled={saveDisplayMutation.isPending}>
              {saveDisplayMutation.isPending ? '保存中...' : '保存设置'}
            </Button>
          </div>
        </form>
      </dialog>
    </div>
  )
}

function MediaSkeleton() {
  return (
    <div className="skeleton-surface flex flex-col gap-3" aria-busy="true">
      <p className="sr-only" role="status">
        正在加载媒体库数据
      </p>
      <div className="h-6 w-36 rounded-lg skeleton-box" />
      <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 md:grid-cols-6">
        {Array.from({ length: 6 }).map((_, idx) => (
          <div key={idx} className="overflow-hidden rounded-2xl border border-[var(--color-border)]">
            <div className="aspect-[2/3] w-full skeleton-box" />
            <div className="p-2.5">
              <div className="h-4 w-4/5 rounded skeleton-box" />
            </div>
          </div>
        ))}
      </div>
    </div>
  )
}
