import { Link } from 'react-router-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Activity,
  ArrowDown,
  ArrowRight,
  ArrowUp,
  ExternalLink,
  Film,
  FolderOpen,
  HardDrive,
  RefreshCw,
  Server,
  Tv,
  Wifi,
} from 'lucide-react'
import {
  AuthStatusResponse,
  DownloaderDashboardData,
  MediaDashboardData,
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

export function DashboardPage({ authStatus }: DashboardPageProps) {
  const queryClient = useQueryClient()

  const mediaQuery = useQuery({
    queryKey: ['media-dashboard'],
    queryFn: () => apiRequest<MediaDashboardData>('/api/media/dashboard'),
  })

  const dlQuery = useQuery({
    queryKey: ['downloader-overview', 'all'],
    queryFn: () => apiRequest<DownloaderDashboardData>('/api/downloader/overview'),
    refetchInterval: 10_000,
  })

  const storageQuery = useQuery({
    queryKey: ['system-storage'],
    queryFn: () => apiRequest<StorageInfoResponse>('/api/system/storage'),
  })

  const refreshLibMutation = useMutation({
    mutationFn: () => apiRequest('/api/media/refresh', { method: 'POST' }),
  })

  const reconnectDlMutation = useMutation({
    mutationFn: () => apiRequest('/api/downloader/reconnect', { method: 'POST' }),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['downloader-overview'] })
    },
    onError: () => {
      void queryClient.invalidateQueries({ queryKey: ['downloader-overview'] })
    },
  })

  const media = mediaQuery.data
  const dl = dlQuery.data
  const diskFree =
    dl?.status.online && dl.status.freeDiskBytes > 0
      ? dl.status.freeDiskBytes
      : storageQuery.data?.freeBytes || 0

  return (
    <div className="flex flex-col gap-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-2xl font-bold tracking-tight">首页看板</h1>
          <p className="text-sm text-[var(--color-muted)]">
            各模块异步独立加载；媒体服务器休眠或下载器离线时页面依然秒开。
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {media?.status.online ? (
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
            onClick={() => {
              void mediaQuery.refetch()
              void dlQuery.refetch()
            }}
          >
            <RefreshCw className="h-3.5 w-3.5" />
            刷新全部
          </Button>
        </div>
      </div>

      {/* Top KPI Summary */}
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
              {dl?.status.online ? formatSpeed(dl.status.downloadSpeed) : '0 B/s'}
            </span>
            <span className="inline-flex items-center gap-1 text-sm text-[var(--color-muted)]">
              <ArrowUp className="h-3.5 w-3.5 text-sky-500" />
              {dl?.status.online ? formatSpeed(dl.status.uploadSpeed) : '0 B/s'}
            </span>
          </div>
          <p className="mt-1 text-xs text-[var(--color-muted)]">
            {dl?.status.online
              ? `活跃 ${dl.status.activeCount} / 共 ${dl.status.totalCount} 个任务`
              : dl?.status.inCooldown
                ? '离线冷却中'
                : '未连接 qBittorrent'}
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
          <p className="mt-1 text-xs text-[var(--color-muted)]">
            {dl?.status.online && dl.status.freeDiskBytes > 0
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

      {/* Media Server Section */}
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
                配置后可在首页查看「我的媒体库」、「正在观看」和「最新入库」海报墙（海报仅内存缓存不写盘）。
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
            {media.libraries.length > 0 ? (
              <div className="flex flex-col gap-3">
                <div className="flex items-center justify-between">
                  <h2 className="flex items-center gap-2 text-lg font-semibold">
                    <FolderOpen className="h-4 w-4 text-[var(--color-accent)]" />
                    我的媒体库
                  </h2>
                  <Badge variant="success">
                    {media.status.serverName || media.status.type} · 在线
                  </Badge>
                </div>
                <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-5">
                  {media.libraries.map((lib) => (
                    <Card key={lib.id} className="overflow-hidden">
                      <div className="aspect-video bg-[var(--color-elevated)]">
                        {lib.imageUrl ? (
                          <img
                            src={lib.imageUrl}
                            alt={lib.name}
                            className="h-full w-full object-cover"
                            loading="lazy"
                          />
                        ) : null}
                      </div>
                      <div className="p-2.5">
                        <p className="truncate text-sm font-medium">{lib.name}</p>
                      </div>
                    </Card>
                  ))}
                </div>
              </div>
            ) : null}

            {media.resume.length > 0 ? (
              <div className="flex flex-col gap-3">
                <h2 className="text-lg font-semibold">正在观看</h2>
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

            {media.latest.length > 0 ? (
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

      {/* Downloader Summary Card */}
      <Card>
        <CardHeader className="flex-row items-center justify-between gap-3">
          <div>
            <CardTitle>下载器状态（qBittorrent）</CardTitle>
            <CardDescription>
              {dl?.status.online
                ? `版本 ${dl.status.version} · 共 ${dl.status.totalCount} 个任务`
                : dl?.status.error || '未连接下载器'}
            </CardDescription>
          </div>
          <div className="flex items-center gap-2">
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
              className="inline-flex h-8 items-center gap-1 rounded-xl border border-[var(--color-border)] px-3 text-xs font-medium hover:bg-[var(--color-elevated)]"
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
