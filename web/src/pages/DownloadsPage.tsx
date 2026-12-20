import { FormEvent, useEffect, useMemo, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  AlertTriangle,
  ArrowDown,
  ArrowUp,
  FastForward,
  HardDrive,
  Pause,
  Play,
  Plus,
  RefreshCw,
  Search,
  Settings,
  Trash2,
  Wifi,
} from 'lucide-react'
import {
  ApiError,
  DownloaderDashboardData,
  DownloaderStatus,
  MultiDownloadersResponse,
  TorrentItem,
  apiRequest,
} from '@/lib/api'
import { formatBytes, formatETA, formatSpeed } from '@/lib/format'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { cn } from '@/lib/utils'

const FILTERS = [
  { id: 'all', label: '全部' },
  { id: 'downloading', label: '下载中' },
  { id: 'seeding', label: '做种中' },
  { id: 'paused', label: '已暂停' },
  { id: 'completed', label: '已完成' },
] as const

export function DownloadsPage() {
  const queryClient = useQueryClient()
  const [selectedClientId, setSelectedClientId] = useState('')
  const [filter, setFilter] = useState<string>('all')
  const [ignoreIsolation, setIgnoreIsolation] = useState(false)
  const [searchText, setSearchText] = useState('')
  const [showAddForm, setShowAddForm] = useState(false)
  const [addUrl, setAddUrl] = useState('')
  const [addSavePath, setAddSavePath] = useState('')
  const [addCategory, setAddCategory] = useState('')
  const [addPaused, setAddPaused] = useState(false)
  const [deleteFiles, setDeleteFiles] = useState(false)
  const [feedback, setFeedback] = useState<{ ok: boolean; msg: string } | null>(null)
  const [lastFreeDisk, setLastFreeDisk] = useState(0)
  const refreshTimersRef = useRef<number[]>([])

  useEffect(() => {
    return () => {
      for (const t of refreshTimersRef.current) {
        window.clearTimeout(t)
      }
      refreshTimersRef.current = []
    }
  }, [])

  const scheduleTorrentRefresh = () => {
    const trigger = () => {
      void queryClient.invalidateQueries({ queryKey: ['downloader-overview'], refetchType: 'active' })
      void queryClient.invalidateQueries({ queryKey: ['downloader-stats'], refetchType: 'active' })
    }
    // qBittorrent / libtorrent transitions torrent state asynchronously (~200-800ms),
    // so run an immediate invalidation plus two short follow-up syncs.
    trigger()
    for (const delay of [650, 1800]) {
      const id = window.setTimeout(() => {
        refreshTimersRef.current = refreshTimersRef.current.filter((x) => x !== id)
        trigger()
      }, delay)
      refreshTimersRef.current.push(id)
    }
  }

  const dlSettingsQuery = useQuery({
    queryKey: ['settings-downloaders'],
    queryFn: () => apiRequest<MultiDownloadersResponse>('/api/settings/downloaders'),
  })
  const multiCfg = dlSettingsQuery.data
  const clients = multiCfg?.clients || []
  const torrentPollSec = multiCfg?.torrentPollSeconds ?? 120

  useEffect(() => {
    if (!selectedClientId && multiCfg?.defaultId) {
      setSelectedClientId(multiCfg.defaultId)
    }
  }, [multiCfg?.defaultId, selectedClientId])

  const activeClientId = selectedClientId || multiCfg?.defaultId || ''
  const activeClient = clients.find((c) => c.id === activeClientId) || clients[0]
  const speedPollSec = multiCfg?.speedPollSeconds ?? 10

  // Lightweight stats query decoupled from torrent list filter so top cards never vanish when switching filters.
  const statsQuery = useQuery({
    queryKey: ['downloader-stats', activeClientId],
    queryFn: () => {
      const qs = activeClientId ? `?id=${encodeURIComponent(activeClientId)}` : ''
      return apiRequest<DownloaderStatus>(`/api/downloader/stats${qs}`)
    },
    placeholderData: keepPreviousData,
    refetchInterval: speedPollSec > 0 ? speedPollSec * 1000 : false,
  })

  const dlQuery = useQuery({
    queryKey: ['downloader-overview', activeClientId, filter, ignoreIsolation],
    queryFn: () => {
      const qs = new URLSearchParams()
      if (activeClientId) qs.set('id', activeClientId)
      qs.set('filter', filter)
      if (ignoreIsolation) qs.set('ignoreIsolation', '1')
      return apiRequest<DownloaderDashboardData>(`/api/downloader/overview?${qs.toString()}`)
    },
    placeholderData: keepPreviousData,
    refetchInterval: torrentPollSec > 0 ? torrentPollSec * 1000 : false,
  })

  const reconnectMutation = useMutation({
    mutationFn: () =>
      apiRequest<{ ok: boolean; message: string }>('/api/downloader/reconnect', {
        method: 'POST',
        body: JSON.stringify({ id: activeClientId }),
      }),
    onSuccess: async (res) => {
      setFeedback({ ok: true, msg: res.message || '下载器已重新连接' })
      await queryClient.invalidateQueries({ queryKey: ['downloader-overview'] })
      await queryClient.invalidateQueries({ queryKey: ['downloader-stats'] })
    },
    onError: (err) => {
      setFeedback({ ok: false, msg: err instanceof ApiError ? err.message : '重连失败' })
      void queryClient.invalidateQueries({ queryKey: ['downloader-overview'] })
    },
  })

  const actionMutation = useMutation({
    mutationFn: (payload: {
      downloaderId: string
      action: 'pause' | 'resume' | 'force_start' | 'unforce_start' | 'delete'
      hashes: string[]
      deleteFiles?: boolean
    }) =>
      apiRequest('/api/downloader/torrents/action', {
        method: 'POST',
        body: JSON.stringify(payload),
      }),
    onSuccess: (_, vars) => {
      const hashSet = new Set(vars.hashes)
      // Optimistically update visible torrent rows right away, then sync real qBittorrent state.
      queryClient.setQueriesData<DownloaderDashboardData>(
        { queryKey: ['downloader-overview'] },
        (old) => {
          if (!old?.torrents) return old
          if (vars.action === 'delete') {
            return {
              ...old,
              torrents: old.torrents.filter((t) => !hashSet.has(t.hash)),
            }
          }
          return {
            ...old,
            torrents: old.torrents.map((t) => {
              if (!hashSet.has(t.hash)) return t
              const done = t.progress >= 100
              switch (vars.action) {
                case 'pause':
                  return { ...t, forceStart: false, state: done ? 'stoppedUP' : 'stoppedDL', dlSpeed: 0, upSpeed: 0 }
                case 'resume':
                  return { ...t, forceStart: false, state: done ? 'stalledUP' : 'downloading' }
                case 'force_start':
                  return { ...t, forceStart: true, state: done ? 'forcedUP' : 'forcedDL' }
                case 'unforce_start':
                  return { ...t, forceStart: false, state: done ? 'stalledUP' : 'downloading' }
                default:
                  return t
              }
            }),
          }
        },
      )
      scheduleTorrentRefresh()
    },
    onError: (err) => {
      setFeedback({ ok: false, msg: err instanceof ApiError ? err.message : '操作失败' })
    },
  })

  const addMutation = useMutation({
    mutationFn: () =>
      apiRequest<{ ok: boolean; message: string }>('/api/downloader/torrents/add', {
        method: 'POST',
        body: JSON.stringify({
          downloaderId: activeClientId,
          urls: addUrl,
          savePath: addSavePath,
          category: addCategory,
          paused: addPaused,
        }),
      }),
    onSuccess: (res) => {
      setAddUrl('')
      setShowAddForm(false)
      setFeedback({ ok: true, msg: res.message || '已添加下载任务' })
      scheduleTorrentRefresh()
    },
    onError: (err) => {
      setFeedback({ ok: false, msg: err instanceof ApiError ? err.message : '推送失败' })
    },
  })

  useEffect(() => {
    setLastFreeDisk(0)
  }, [activeClientId])

  useEffect(() => {
    const free = dlQuery.data?.status?.freeDiskBytes ?? 0
    if (free > 0) {
      setLastFreeDisk(free)
    }
  }, [dlQuery.data?.status?.freeDiskBytes])

  const status: DownloaderStatus | undefined = useMemo(() => {
    const ovSt = dlQuery.data?.status
    const spSt = statsQuery.data
    if (!ovSt && !spSt) return undefined
    const base = ovSt ?? spSt!
    return {
      ...base,
      online: spSt ? spSt.online : base.online,
      downloadSpeed: spSt && spSt.online ? spSt.downloadSpeed : base.downloadSpeed,
      uploadSpeed: spSt && spSt.online ? spSt.uploadSpeed : base.uploadSpeed,
      freeDiskBytes: (ovSt?.freeDiskBytes ?? 0) > 0 ? ovSt!.freeDiskBytes : lastFreeDisk,
    }
  }, [dlQuery.data?.status, statsQuery.data, lastFreeDisk])
  const filteredTorrents = useMemo(() => {
    const list = dlQuery.data?.torrents || []
    const q = searchText.trim().toLowerCase()
    if (!q) return list
    return list.filter(
      (t) =>
        t.name.toLowerCase().includes(q) ||
        t.category.toLowerCase().includes(q) ||
        t.tags.toLowerCase().includes(q),
    )
  }, [dlQuery.data?.torrents, searchText])

  const handleAddSubmit = (e: FormEvent) => {
    e.preventDefault()
    setFeedback(null)
    addMutation.mutate()
  }

  return (
    <div className="flex flex-col gap-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <div className="flex flex-wrap items-center gap-2">
            <h1 className="text-2xl font-bold tracking-tight">下载任务</h1>
            {activeClient?.onlyNastool ? (
              <Badge variant="outline">
                标签隔离: {activeClient.isolationTag || activeClient.defaultTags || 'nastool_R'}
              </Badge>
            ) : null}
            {activeClient?.matchPath ? <Badge variant="outline">目录隔离</Badge> : null}
            {activeClient?.monitor ? <Badge variant="success">监控转移中</Badge> : null}
          </div>
          <p className="text-sm text-[var(--color-muted)]">
            {torrentPollSec > 0
              ? `每 ${torrentPollSec} 秒自动刷新下载任务`
              : '已关闭自动刷新，可点击右侧「立即刷新」手动更新'}
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {clients.length > 1 ? (
            <select
              aria-label="选择下载器"
              value={activeClientId}
              onChange={(e) => setSelectedClientId(e.target.value)}
              className="h-8 rounded-xl border border-[var(--color-border)] bg-[var(--color-surface)] px-2.5 text-xs font-medium"
            >
              {clients.map((c) => (
                <option key={c.id} value={c.id}>
                  {c.name}
                  {c.id === multiCfg?.defaultId ? '（默认）' : ''}
                  {!c.enable ? ' [停用]' : ''}
                </option>
              ))}
            </select>
          ) : null}
          <Button
            variant="outline"
            size="sm"
            onClick={() => {
              void statsQuery.refetch()
              void dlQuery.refetch()
            }}
            disabled={dlQuery.isFetching}
          >
            <RefreshCw className={`h-4 w-4 ${dlQuery.isFetching ? 'animate-spin' : ''}`} />
            立即刷新
          </Button>
          <Button variant="outline" size="sm" onClick={() => setShowAddForm((v) => !v)}>
            <Plus className="h-4 w-4" />
            添加种子/磁力
          </Button>
          <Button
            variant="outline"
            size="sm"
            onClick={() => reconnectMutation.mutate()}
            disabled={reconnectMutation.isPending}
          >
            <Wifi className="h-4 w-4" />
            {reconnectMutation.isPending ? '重连中...' : '立即重连'}
          </Button>
          <Link
            to="/settings?tab=downloader"
            className="inline-flex h-8 items-center gap-1.5 rounded-xl border border-[var(--color-border)] bg-[var(--color-surface)] px-3 text-xs font-medium hover:bg-[var(--color-elevated)]"
          >
            <Settings className="h-3.5 w-3.5" />
            下载器设置
          </Link>
        </div>
      </div>

      {feedback ? (
        <div
          className={cn(
            'rounded-xl border p-3 text-sm',
            feedback.ok
              ? 'border-emerald-500/30 bg-emerald-500/10 text-[light-dark(#047857,#6ee7b7)]'
              : 'border-rose-500/30 bg-rose-500/10 text-[light-dark(#be123c,#fda4af)]',
          )}
        >
          {feedback.msg}
        </div>
      ) : null}

      {status && (!status.configured || !status.enabled) ? (
        <Card>
          <CardHeader>
            <CardTitle>尚未启用下载器</CardTitle>
            <CardDescription>先去设置中配置 qBittorrent 地址和账号密码，即可实时管理任务。</CardDescription>
          </CardHeader>
          <CardContent>
            <Link
              to="/settings?tab=downloader"
              className="inline-flex h-9 items-center gap-2 rounded-xl bg-[var(--color-accent)] px-4 text-sm font-medium text-white"
            >
              前往配置 qBittorrent
            </Link>
          </CardContent>
        </Card>
      ) : null}

      {status && status.configured && status.enabled && !status.online ? (
        <div
          role="alert"
          className="flex flex-wrap items-center justify-between gap-3 rounded-2xl border border-amber-500/30 bg-amber-500/10 p-4 text-sm text-[light-dark(#b45309,#fcd34d)]"
        >
          <div className="flex items-start gap-2.5">
            <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" />
            <div>
              <p className="font-medium">{status.name || 'qBittorrent'} 当前离线</p>
              <p className="text-xs opacity-90">{status.error || '连接失败'}</p>
            </div>
          </div>
          <Button
            size="sm"
            variant="outline"
            onClick={() => reconnectMutation.mutate()}
            disabled={reconnectMutation.isPending}
          >
            <RefreshCw className={`h-3.5 w-3.5 ${reconnectMutation.isPending ? 'animate-spin' : ''}`} />
            立即重连（清除冷却）
          </Button>
        </div>
      ) : null}

      {status?.online ? (
        <section className="grid gap-3 sm:grid-cols-3">
          <Card className="p-4">
            <div className="flex items-center justify-between text-xs text-[var(--color-muted)]">
              <span>下载速率</span>
              <ArrowDown className="h-4 w-4 text-emerald-500" />
            </div>
            <p className="mt-1 font-mono text-xl font-bold">{formatSpeed(status.downloadSpeed)}</p>
          </Card>
          <Card className="p-4">
            <div className="flex items-center justify-between text-xs text-[var(--color-muted)]">
              <span>上传速率</span>
              <ArrowUp className="h-4 w-4 text-sky-500" />
            </div>
            <p className="mt-1 font-mono text-xl font-bold">{formatSpeed(status.uploadSpeed)}</p>
          </Card>
          <Card className="p-4">
            <div className="flex items-center justify-between text-xs text-[var(--color-muted)]">
              <span>qB 所在磁盘剩余</span>
              <HardDrive className="h-4 w-4 text-[var(--color-accent)]" />
            </div>
            <p className="mt-1 font-mono text-xl font-bold">
              {status.freeDiskBytes > 0 ? formatBytes(status.freeDiskBytes) : '-'}
            </p>
          </Card>
        </section>
      ) : null}

      {showAddForm ? (
        <Card>
          <CardHeader>
            <CardTitle>推送下载任务到「{activeClient?.name || 'qBittorrent'}」</CardTitle>
            <CardDescription>留空目录、分类和标签时自动使用该下载器的默认模板</CardDescription>
          </CardHeader>
          <CardContent>
            <form onSubmit={handleAddSubmit} className="grid gap-3 sm:grid-cols-2">
              <div className="sm:col-span-2">
                <Input
                  value={addUrl}
                  onChange={(e) => setAddUrl(e.target.value)}
                  placeholder="粘贴 magnet:? 或种子 URL（每行一个）"
                  required
                />
              </div>
              <Input
                value={addSavePath}
                onChange={(e) => setAddSavePath(e.target.value)}
                placeholder="保存路径（可选，默认用模板）"
              />
              <Input
                value={addCategory}
                onChange={(e) => setAddCategory(e.target.value)}
                placeholder="分类名称（可选）"
              />
              <div className="flex items-center justify-between rounded-xl border border-[var(--color-border)] px-3 py-2 sm:col-span-2">
                <span className="text-sm">添加后先暂停</span>
                <Switch checked={addPaused} onCheckedChange={setAddPaused} label="添加后先暂停" />
              </div>
              <div className="flex gap-2 sm:col-span-2">
                <Button type="submit" disabled={addMutation.isPending}>
                  {addMutation.isPending ? '推送中...' : '确认推送'}
                </Button>
                <Button type="button" variant="outline" onClick={() => setShowAddForm(false)}>
                  取消
                </Button>
              </div>
            </form>
          </CardContent>
        </Card>
      ) : null}

      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap gap-1.5">
          {FILTERS.map((f) => (
            <Button
              key={f.id}
              size="sm"
              variant={filter === f.id ? 'default' : 'outline'}
              onClick={() => setFilter(f.id)}
            >
              {f.label}
            </Button>
          ))}
        </div>

        <div className="flex flex-wrap items-center gap-3">
          {activeClient?.onlyNastool || activeClient?.matchPath ? (
            <label className="flex cursor-pointer items-center gap-1.5 text-xs text-[var(--color-muted)]">
              <input
                type="checkbox"
                checked={ignoreIsolation}
                onChange={(e) => setIgnoreIsolation(e.target.checked)}
                className="rounded"
              />
              显示全部任务（忽略隔离）
            </label>
          ) : null}
          <label className="flex cursor-pointer items-center gap-1.5 text-xs text-[var(--color-muted)]">
            <input
              type="checkbox"
              checked={deleteFiles}
              onChange={(e) => setDeleteFiles(e.target.checked)}
              className="rounded"
            />
            删除时同时删本地文件
          </label>
          <div className="relative w-56">
            <Search className="pointer-events-none absolute top-2.5 left-3 h-4 w-4 text-[var(--color-muted)]" />
            <Input
              value={searchText}
              onChange={(e) => setSearchText(e.target.value)}
              placeholder="搜索种子名称或标签"
              className="h-9 pl-9 text-xs"
            />
          </div>
        </div>
      </div>

      <div className="flex flex-col gap-2.5">
        {dlQuery.isPending ? (
          <Card className="p-6 text-sm text-[var(--color-muted)]">正在获取下载列表...</Card>
        ) : filteredTorrents.length === 0 ? (
          <Card className="p-8 text-center text-sm text-[var(--color-muted)]">
            {status?.online ? '当前筛选条件下没有下载任务' : '暂无可显示的任务'}
          </Card>
        ) : (
          filteredTorrents.map((t) => (
            <TorrentRow
              key={t.hash}
              torrent={t}
              busy={actionMutation.isPending}
              onAction={(action) =>
                actionMutation.mutate({
                  downloaderId: activeClientId,
                  action,
                  hashes: [t.hash],
                  deleteFiles,
                })
              }
            />
          ))
        )}
      </div>
    </div>
  )
}

function TorrentRow({
  torrent,
  busy,
  onAction,
}: {
  torrent: TorrentItem
  busy: boolean
  onAction: (action: 'pause' | 'resume' | 'force_start' | 'unforce_start' | 'delete') => void
}) {
  const lowerState = torrent.state.toLowerCase()
  const isPaused = lowerState.includes('paused') || lowerState.includes('stopped')
  const isForced = Boolean(torrent.forceStart) || lowerState.startsWith('forced')
  const pct = Math.min(100, Math.max(0, torrent.progress))

  return (
    <Card className="p-4">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-2">
            <p className="truncate font-medium text-sm" title={torrent.name}>
              {torrent.name}
            </p>
            {torrent.category ? <Badge variant="outline">{torrent.category}</Badge> : null}
            {torrent.tags ? (
              <Badge variant="outline" className="text-[11px]">
                {torrent.tags}
              </Badge>
            ) : null}
            {isPaused ? (
              <Badge variant="warning">{torrent.state}</Badge>
            ) : isForced ? (
              <Badge
                variant="outline"
                className="border-indigo-500/40 bg-indigo-500/15 text-indigo-600 dark:border-indigo-400/40 dark:bg-indigo-500/20 dark:text-indigo-300"
              >
                {torrent.state}
              </Badge>
            ) : (
              <Badge variant={pct >= 100 ? 'success' : 'default'}>{torrent.state}</Badge>
            )}
          </div>
          <div className="mt-2 h-2 w-full overflow-hidden rounded-full bg-[var(--color-border)]">
            <div
              className="h-full rounded-full bg-[var(--color-accent)] transition-all"
              style={{ width: `${pct.toFixed(1)}%` }}
            />
          </div>
          <div className="mt-2 flex flex-wrap gap-x-4 gap-y-1 font-mono text-xs text-[var(--color-muted)]">
            <span>{pct.toFixed(1)}%</span>
            <span>大小 {formatBytes(torrent.size)}</span>
            <span>↓ {formatSpeed(torrent.dlSpeed)}</span>
            <span>↑ {formatSpeed(torrent.upSpeed)}</span>
            {pct < 100 ? <span>剩余 {formatETA(torrent.eta)}</span> : null}
          </div>
        </div>

        <div className="flex shrink-0 items-center gap-1.5">
          {isPaused ? (
            <Button size="icon" variant="outline" disabled={busy} onClick={() => onAction('resume')} title="继续">
              <Play className="h-4 w-4" />
            </Button>
          ) : (
            <Button size="icon" variant="outline" disabled={busy} onClick={() => onAction('pause')} title="暂停">
              <Pause className="h-4 w-4" />
            </Button>
          )}
          <Button
            size="icon"
            variant={isForced ? 'default' : 'outline'}
            disabled={busy}
            onClick={() => onAction(isForced ? 'unforce_start' : 'force_start')}
            title={isForced ? '取消强制继续（恢复普通排队/做种）' : '强制继续（强制下载/做种）'}
            aria-pressed={isForced}
          >
            <FastForward className="h-4 w-4" />
          </Button>
          <Button
            size="icon"
            variant="outline"
            disabled={busy}
            onClick={() => onAction('delete')}
            title="删除任务"
          >
            <Trash2 className="h-4 w-4 text-rose-500" />
          </Button>
        </div>
      </div>
    </Card>
  )
}
