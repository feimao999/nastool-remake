import { FormEvent, useId, useRef, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import {
  BookmarkPlus,
  Calendar,
  CheckCircle2,
  Eye,
  Film,
  History,
  ListChecks,
  Pause,
  Play,
  Plus,
  RefreshCw,
  Rss,
  Search,
  Trash2,
  Tv,
  X,
} from 'lucide-react'
import {
  MediaSubscription,
  MultiDownloadersResponse,
  RSSHistoryItem,
  RSSPreviewItem,
  RSSTask,
  SubscribeMissingReport,
  SubscribeSearchCandidate,
  apiRequest,
} from '@/lib/api'
import { formatBytes, formatRelativeTime } from '@/lib/format'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { cn } from '@/lib/utils'

type SubTab = 'media' | 'rss' | 'history'

export function SubscribePage() {
  const qc = useQueryClient()
  const [tab, setTab] = useState<SubTab>('media')
  const [mediaFilter, setMediaFilter] = useState<'all' | 'movie' | 'tv'>('all')
  const [notice, setNotice] = useState('')
  const [errorMsg, setErrorMsg] = useState('')

  // Add/Edit media subscription dialog
  const subDlgRef = useRef<HTMLDialogElement>(null)
  const subTitleId = useId()
  const [subForm, setSubForm] = useState({
    id: 0,
    mediaType: 'tv' as 'movie' | 'tv',
    name: '',
    year: '',
    tmdbId: 0,
    season: 1,
    totalEpisodes: 0,
    keyword: '',
    includeRule: '',
    excludeRule: '',
    minSizeMb: 0,
    maxSizeMb: 0,
    savePath: '',
    downloaderId: '',
    overEdition: false,
    intervalMinutes: 120,
    note: '',
  })
  const [searchResults, setSearchResults] = useState<SubscribeSearchCandidate[] | null>(null)

  // Missing episodes detail dialog
  const missDlgRef = useRef<HTMLDialogElement>(null)
  const missTitleId = useId()
  const [activeMediaSub, setActiveMediaSub] = useState<MediaSubscription | null>(null)

  // Add/Edit Custom RSS Task dialog
  const rssDlgRef = useRef<HTMLDialogElement>(null)
  const rssTitleId = useId()
  const [rssForm, setRssForm] = useState<Partial<RSSTask>>({
    id: 0,
    name: '',
    rssUrl: '',
    format: 'xml',
    mode: 'R',
    recognizeEnabled: true,
    includeRule: '',
    excludeRule: '',
    minSizeMb: 0,
    maxSizeMb: 0,
    intervalMinutes: 120,
    savePath: '',
    useProxy: false,
    enabled: true,
  })
  const [rssPreview, setRssPreview] = useState<RSSPreviewItem[] | null>(null)

  const subsQuery = useQuery({
    queryKey: ['subscribe-items'],
    queryFn: () => apiRequest<{ items: MediaSubscription[] }>('/api/subscribe/items'),
  })
  const dlSettingsQuery = useQuery({
    queryKey: ['settings-downloaders'],
    queryFn: () => apiRequest<MultiDownloadersResponse>('/api/settings/downloaders'),
  })
  const dlClients = dlSettingsQuery.data?.clients || []

  const tasksQuery = useQuery({
    queryKey: ['rss-tasks'],
    queryFn: () => apiRequest<{ items: RSSTask[] }>('/api/rss/tasks'),
    enabled: tab === 'rss',
  })

  const historyQuery = useQuery({
    queryKey: ['rss-history'],
    queryFn: () => apiRequest<{ items: RSSHistoryItem[] }>('/api/rss/history'),
    enabled: tab === 'history',
  })

  const missingQuery = useQuery({
    queryKey: ['subscribe-missing', activeMediaSub?.id],
    queryFn: () => apiRequest<SubscribeMissingReport>(`/api/subscribe/items/${activeMediaSub?.id}/missing`),
    enabled: Boolean(activeMediaSub?.id) && activeMediaSub?.mediaType === 'tv',
  })

  function flash(msg: string) {
    setErrorMsg('')
    setNotice(msg)
  }

  function flashErr(err: unknown) {
    setNotice('')
    setErrorMsg(err instanceof Error ? err.message : '操作失败')
  }

  const searchTMDBMutation = useMutation({
    mutationFn: () =>
      apiRequest<{ items: SubscribeSearchCandidate[] }>(
        `/api/subscribe/search?q=${encodeURIComponent(subForm.name)}&type=${subForm.mediaType}`,
      ),
    onSuccess: (res) => setSearchResults(res.items),
    onError: flashErr,
  })

  const saveSubMutation = useMutation({
    mutationFn: () => {
      if (subForm.id > 0) {
        return apiRequest<MediaSubscription>(`/api/subscribe/items/${subForm.id}`, {
          method: 'PUT',
          body: JSON.stringify(subForm),
        })
      }
      return apiRequest<MediaSubscription>('/api/subscribe/items', {
        method: 'POST',
        body: JSON.stringify(subForm),
      })
    },
    onSuccess: (saved) => {
      void qc.invalidateQueries({ queryKey: ['subscribe-items'] })
      subDlgRef.current?.close()
      flash(subForm.id > 0 ? `已更新订阅《${saved.name}》` : `已添加订阅《${saved.name}》`)
    },
    onError: flashErr,
  })

  const checkSubMutation = useMutation({
    mutationFn: (id: number) =>
      apiRequest<MediaSubscription>(`/api/subscribe/items/${id}/check`, { method: 'POST' }),
    onSuccess: (res) => {
      void qc.invalidateQueries({ queryKey: ['subscribe-items'] })
      flash(`已刷新《${res.name}》媒体库与缺集状态`)
    },
    onError: flashErr,
  })

  const toggleSubStateMutation = useMutation({
    mutationFn: (item: MediaSubscription) =>
      apiRequest<MediaSubscription>(`/api/subscribe/items/${item.id}`, {
        method: 'PUT',
        body: JSON.stringify({
          ...item,
          state: item.state === 'paused' ? 'active' : 'paused',
        }),
      }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ['subscribe-items'] }),
    onError: flashErr,
  })

  const deleteSubMutation = useMutation({
    mutationFn: (id: number) => apiRequest(`/api/subscribe/items/${id}`, { method: 'DELETE' }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['subscribe-items'] })
      flash('已删除订阅条目')
    },
    onError: flashErr,
  })

  const saveTaskMutation = useMutation({
    mutationFn: () => {
      if (rssForm.id && rssForm.id > 0) {
        return apiRequest<RSSTask>(`/api/rss/tasks/${rssForm.id}`, {
          method: 'PUT',
          body: JSON.stringify(rssForm),
        })
      }
      return apiRequest<RSSTask>('/api/rss/tasks', {
        method: 'POST',
        body: JSON.stringify(rssForm),
      })
    },
    onSuccess: (saved) => {
      void qc.invalidateQueries({ queryKey: ['rss-tasks'] })
      rssDlgRef.current?.close()
      flash(`已保存 RSS 任务「${saved.name}」`)
    },
    onError: flashErr,
  })

  const previewTaskMutation = useMutation({
    mutationFn: () =>
      apiRequest<{ items: RSSPreviewItem[] }>('/api/rss/preview', {
        method: 'POST',
        body: JSON.stringify(rssForm),
      }),
    onSuccess: (res) => setRssPreview(res.items),
    onError: flashErr,
  })

  const runTaskMutation = useMutation({
    mutationFn: (id: number) =>
      apiRequest<{ ok: boolean; pushed: number }>(`/api/rss/tasks/${id}/run`, { method: 'POST' }),
    onSuccess: (res) => {
      void qc.invalidateQueries({ queryKey: ['rss-tasks'] })
      void qc.invalidateQueries({ queryKey: ['rss-history'] })
      void qc.invalidateQueries({ queryKey: ['subscribe-items'] })
      flash(`RSS 任务巡检完成，新推送 ${res.pushed} 条下载`)
    },
    onError: flashErr,
  })

  const deleteTaskMutation = useMutation({
    mutationFn: (id: number) => apiRequest(`/api/rss/tasks/${id}`, { method: 'DELETE' }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['rss-tasks'] })
      flash('已删除 RSS 任务')
    },
    onError: flashErr,
  })

  const deleteHistoryMutation = useMutation({
    mutationFn: (id: number) => apiRequest(`/api/rss/history/${id}`, { method: 'DELETE' }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['rss-history'] })
      flash('已删除历史记录')
    },
    onError: flashErr,
  })

  function openAddMedia() {
    setSubForm({
      id: 0,
      mediaType: 'tv',
      name: '',
      year: '',
      tmdbId: 0,
      season: 1,
      totalEpisodes: 0,
      keyword: '',
      includeRule: '',
      excludeRule: '',
      minSizeMb: 0,
      maxSizeMb: 0,
      savePath: '',
      downloaderId: '',
      overEdition: false,
      intervalMinutes: 120,
      note: '',
    })
    setSearchResults(null)
    subDlgRef.current?.showModal()
  }

  function openEditMedia(item: MediaSubscription) {
    setSubForm({
      id: item.id,
      mediaType: item.mediaType,
      name: item.name,
      year: item.year,
      tmdbId: item.tmdbId,
      season: item.season || 1,
      totalEpisodes: item.totalEpisodes,
      keyword: item.keyword,
      includeRule: item.includeRule,
      excludeRule: item.excludeRule,
      minSizeMb: item.minSizeMb,
      maxSizeMb: item.maxSizeMb,
      savePath: item.savePath,
      downloaderId: item.downloaderId || '',
      overEdition: item.overEdition,
      intervalMinutes: item.intervalMinutes || 120,
      note: item.note,
    })
    setSearchResults(null)
    subDlgRef.current?.showModal()
  }

  function openAddTask(task?: RSSTask) {
    setRssPreview(null)
    if (task) {
      setRssForm(task)
    } else {
      setRssForm({
        id: 0,
        name: '',
        rssUrl: '',
        format: 'xml',
        mode: 'R',
        recognizeEnabled: true,
        includeRule: '',
        excludeRule: '',
        minSizeMb: 0,
        maxSizeMb: 0,
        intervalMinutes: 120,
        savePath: '',
        useProxy: false,
        enabled: true,
      })
    }
    rssDlgRef.current?.showModal()
  }

  const allSubs = subsQuery.data?.items ?? []
  const filteredSubs =
    mediaFilter === 'all' ? allSubs : allSubs.filter((s) => s.mediaType === mediaFilter)
  const tasks = tasksQuery.data?.items ?? []
  const history = historyQuery.data?.items ?? []

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-2xl font-bold tracking-tight">影视订阅与通用 RSS</h1>
          <p className="text-sm text-[var(--color-muted)]">
            按需求手动添加电影 / 电视剧订阅，结合通用 RSS 定时匹配与 Emby/Jellyfin 库缺集过滤（默认 120 分钟巡检）
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Link
            to="/calendar"
            className="inline-flex h-9 items-center gap-1.5 rounded-xl border border-[var(--color-border)] bg-[var(--color-surface)] px-3 text-xs font-medium hover:border-[var(--color-accent)]"
          >
            <Calendar className="h-4 w-4" />
            订阅日历
          </Link>
          <Button variant="outline" size="sm" onClick={() => openAddTask()}>
            <Rss className="h-4 w-4" />
            添加 RSS 任务
          </Button>
          <Button size="sm" onClick={openAddMedia}>
            <Plus className="h-4 w-4" />
            添加订阅
          </Button>
        </div>
      </div>

      {notice ? (
        <div className="rounded-xl border border-emerald-500/30 bg-emerald-500/10 px-4 py-2.5 text-sm text-emerald-500">
          {notice}
        </div>
      ) : null}
      {errorMsg ? (
        <div className="rounded-xl border border-rose-500/30 bg-rose-500/10 px-4 py-2.5 text-sm text-rose-500">
          {errorMsg}
        </div>
      ) : null}

      <div className="tablist-scroll" role="tablist" aria-label="订阅管理视图">
        <button
          type="button"
          role="tab"
          aria-selected={tab === 'media'}
          onClick={() => setTab('media')}
          className="inline-flex items-center gap-1.5"
        >
          <BookmarkPlus className="h-4 w-4" />
          电影 / 剧集订阅 ({allSubs.length})
        </button>
        <button
          type="button"
          role="tab"
          aria-selected={tab === 'rss'}
          onClick={() => setTab('rss')}
          className="inline-flex items-center gap-1.5"
        >
          <Rss className="h-4 w-4" />
          通用 RSS 任务
        </button>
        <button
          type="button"
          role="tab"
          aria-selected={tab === 'history'}
          onClick={() => setTab('history')}
          className="inline-flex items-center gap-1.5"
        >
          <History className="h-4 w-4" />
          RSS 推送历史
        </button>
      </div>

      {/* Tab 1: Movie & TV Subscriptions */}
      <div role="tabpanel" hidden={tab !== 'media'}>
        <div className="mb-4 flex flex-wrap gap-2">
          {(
            [
              { id: 'all', label: '全部' },
              { id: 'tv', label: '电视剧' },
              { id: 'movie', label: '电影' },
            ] as const
          ).map((f) => (
            <Button
              key={f.id}
              size="sm"
              variant={mediaFilter === f.id ? 'default' : 'outline'}
              onClick={() => setMediaFilter(f.id)}
            >
              {f.label}
            </Button>
          ))}
        </div>

        {filteredSubs.length === 0 ? (
          <Card>
            <CardContent className="py-12 text-center text-sm text-[var(--color-muted)]">
              暂无影视订阅。点击右上角「添加订阅」可直接输入片名或匹配 TMDB 条目添加。
            </CardContent>
          </Card>
        ) : (
          <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
            {filteredSubs.map((item) => {
              const stateBadge =
                item.state === 'completed' ? (
                  <Badge variant="success">已完成</Badge>
                ) : item.state === 'paused' ? (
                  <Badge variant="warning">已暂停</Badge>
                ) : (
                  <Badge>订阅中</Badge>
                )
              return (
                <article
                  key={item.id}
                  className="media-card flex gap-4 rounded-2xl border border-[var(--color-border)] bg-[var(--color-surface)] p-4"
                >
                  <div className="w-24 shrink-0">
                    {item.posterUrl ? (
                      <img
                        src={item.posterUrl}
                        alt={item.name}
                        className="aspect-[2/3] w-full rounded-xl bg-[var(--color-elevated)] object-cover"
                        loading="lazy"
                      />
                    ) : (
                      <div className="flex aspect-[2/3] w-full items-center justify-center rounded-xl bg-[var(--color-elevated)] text-xs text-[var(--color-muted)]">
                        {item.mediaType === 'movie' ? (
                          <Film className="h-6 w-6" />
                        ) : (
                          <Tv className="h-6 w-6" />
                        )}
                      </div>
                    )}
                  </div>

                  <div className="flex min-w-0 flex-1 flex-col justify-between gap-2">
                    <div>
                      <h3 className="truncate text-base font-semibold">
                        {item.name} {item.year ? `(${item.year})` : ''}
                      </h3>
                      <div className="mt-1 flex flex-wrap items-center gap-1.5 text-xs">
                        <Badge variant="outline">
                          {item.mediaType === 'movie'
                            ? '电影'
                            : `剧集 S${String(item.season || 1).padStart(2, '0')}`}
                        </Badge>
                        {stateBadge}
                        {item.tmdbId > 0 ? <Badge variant="outline">TMDB {item.tmdbId}</Badge> : null}
                        {item.overEdition ? <Badge variant="warning">洗版</Badge> : null}
                        <Badge variant="outline">每 {item.intervalMinutes || 120} 分钟</Badge>
                      </div>

                      <div className="mt-2.5 space-y-1 text-xs text-[var(--color-muted)]">
                        {item.mediaType === 'tv' ? (
                          <p>
                            总集数：{item.totalEpisodes || '未知'} · 待补缺集：
                            <span
                              className={cn(
                                'ml-1 font-semibold',
                                (item.lackEpisodes?.length ?? 0) > 0
                                  ? 'text-rose-500'
                                  : 'text-emerald-500',
                              )}
                            >
                              {item.lackEpisodes?.length ?? 0} 集
                            </span>
                          </p>
                        ) : (
                          <p>状态：{item.state === 'completed' ? '已在媒体库或完成' : '等待匹配 RSS 下载'}</p>
                        )}
                        {item.includeRule ? (
                          <p className="truncate">包含：{item.includeRule}</p>
                        ) : null}
                      </div>
                    </div>

                    <footer className="flex flex-wrap items-center gap-1.5 pt-1">
                      <Button
                        size="sm"
                        variant="outline"
                        onClick={() => checkSubMutation.mutate(item.id)}
                        disabled={checkSubMutation.isPending}
                      >
                        <RefreshCw className="h-3.5 w-3.5" />
                        检查库
                      </Button>
                      {item.mediaType === 'tv' ? (
                        <Button
                          size="sm"
                          onClick={() => {
                            setActiveMediaSub(item)
                            missDlgRef.current?.showModal()
                          }}
                        >
                          <ListChecks className="h-3.5 w-3.5" />
                          缺集
                        </Button>
                      ) : null}
                      <Button size="sm" variant="outline" onClick={() => openEditMedia(item)}>
                        编辑
                      </Button>
                      <Button
                        size="sm"
                        variant="outline"
                        onClick={() => toggleSubStateMutation.mutate(item)}
                        aria-label={item.state === 'paused' ? '恢复' : '暂停'}
                      >
                        {item.state === 'paused' ? (
                          <Play className="h-3.5 w-3.5" />
                        ) : (
                          <Pause className="h-3.5 w-3.5" />
                        )}
                      </Button>
                      <Button
                        size="sm"
                        variant="ghost"
                        onClick={() => deleteSubMutation.mutate(item.id)}
                        aria-label={`删除 ${item.name}`}
                      >
                        <Trash2 className="h-3.5 w-3.5 text-rose-500" />
                      </Button>
                    </footer>
                  </div>
                </article>
              )
            })}
          </div>
        )}
      </div>

      {/* Tab 2: Custom RSS Tasks */}
      <div role="tabpanel" hidden={tab !== 'rss'}>
        {tasks.length === 0 ? (
          <Card>
            <CardContent className="py-12 text-center text-sm text-[var(--color-muted)]">
              暂无通用 RSS 任务。可点击右上角「添加 RSS 任务」配置 XML/JSON 订阅源定时匹配。
            </CardContent>
          </Card>
        ) : (
          <div className="space-y-3">
            {tasks.map((t) => (
              <Card key={t.id}>
                <CardContent className="flex flex-wrap items-center justify-between gap-4 p-4">
                  <div className="min-w-0 flex-1 space-y-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <h3 className="font-semibold">{t.name}</h3>
                      <Badge variant={t.enabled ? 'success' : 'warning'}>
                        {t.enabled ? '运行中' : '已暂停'}
                      </Badge>
                      <Badge variant="outline">
                        {t.mode === 'R' ? '仅匹配我的订阅' : '符合规则即下载'}
                      </Badge>
                      <Badge variant="outline">每 {t.intervalMinutes} 分钟</Badge>
                    </div>
                    <p className="truncate font-mono text-xs text-[var(--color-muted)]">{t.rssUrl}</p>
                    <p className="text-xs text-[var(--color-muted)]">
                      {t.lastRunAt ? `上次：${formatRelativeTime(t.lastRunAt)}` : '尚未执行'}
                      {t.lastStatus ? ` · ${t.lastStatus}` : ''}
                    </p>
                  </div>

                  <div className="flex flex-wrap items-center gap-2">
                    <Button
                      size="sm"
                      variant="outline"
                      onClick={() => runTaskMutation.mutate(t.id)}
                      disabled={runTaskMutation.isPending}
                    >
                      <Play className="h-3.5 w-3.5" />
                      立即巡检
                    </Button>
                    <Button size="sm" variant="outline" onClick={() => openAddTask(t)}>
                      编辑 / 预览
                    </Button>
                    <Button
                      size="sm"
                      variant="ghost"
                      onClick={() => deleteTaskMutation.mutate(t.id)}
                    >
                      <Trash2 className="h-3.5 w-3.5 text-rose-500" />
                    </Button>
                  </div>
                </CardContent>
              </Card>
            ))}
          </div>
        )}
      </div>

      {/* Tab 3: RSS Push History */}
      <div role="tabpanel" hidden={tab !== 'history'}>
        <div className="table-container rounded-2xl border border-[var(--color-border)] bg-[var(--color-surface)]">
          <table className="responsive-table">
            <thead>
              <tr>
                <th>任务名称</th>
                <th>推送种子标题</th>
                <th>TMDB / 季集</th>
                <th>大小</th>
                <th>时间</th>
                <th>操作</th>
              </tr>
            </thead>
            <tbody>
              {history.length === 0 ? (
                <tr>
                  <td colSpan={6} className="py-10 text-center text-sm text-[var(--color-muted)]">
                    暂无 RSS 推送历史记录
                  </td>
                </tr>
              ) : (
                history.map((h) => (
                  <tr key={h.id}>
                    <td data-label="任务">{h.taskName}</td>
                    <td data-label="标题" className="max-w-md truncate font-medium" title={h.title}>
                      {h.title}
                    </td>
                    <td data-label="TMDB / 季集">
                      {h.tmdbId ? `TMDB ${h.tmdbId}` : '-'}{' '}
                      {h.season ? `S${String(h.season).padStart(2, '0')}` : ''}
                      {h.episode ? `E${String(h.episode).padStart(2, '0')}` : ''}
                    </td>
                    <td data-label="大小">{h.sizeBytes > 0 ? formatBytes(h.sizeBytes) : '-'}</td>
                    <td data-label="时间">{formatRelativeTime(h.createdAt)}</td>
                    <td data-label="操作">
                      <Button
                        size="sm"
                        variant="ghost"
                        onClick={() => deleteHistoryMutation.mutate(h.id)}
                      >
                        <Trash2 className="h-3.5 w-3.5 text-rose-500" />
                      </Button>
                    </td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>
      </div>

      {/* Add / Edit Media Subscription Dialog */}
      <dialog
        ref={subDlgRef}
        aria-labelledby={subTitleId}
        closedby="any"
        className="app-dialog w-[min(94vw,44rem)]"
      >
        <form
          onSubmit={(e: FormEvent) => {
            e.preventDefault()
            saveSubMutation.mutate()
          }}
          className="space-y-4 p-5"
        >
          <div className="flex items-center justify-between border-b border-[var(--color-border)] pb-3">
            <h2 id={subTitleId} className="text-lg font-semibold">
              {subForm.id > 0 ? '编辑影视订阅' : '添加影视订阅'}
            </h2>
            <Button type="button" variant="ghost" size="sm" onClick={() => subDlgRef.current?.close()}>
              <X className="h-4 w-4" />
            </Button>
          </div>

          <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
            <div>
              <label className="mb-1 block text-xs text-[var(--color-muted)]">类型</label>
              <select
                value={subForm.mediaType}
                disabled={subForm.id > 0}
                onChange={(e) =>
                  setSubForm({ ...subForm, mediaType: e.target.value as 'movie' | 'tv' })
                }
                className="h-9 w-full rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)] px-3 text-sm"
              >
                <option value="tv">电视剧 / 动漫</option>
                <option value="movie">电影</option>
              </select>
            </div>
            <div className="sm:col-span-2">
              <label className="mb-1 block text-xs text-[var(--color-muted)]">片名 *</label>
              <div className="flex gap-2">
                <Input
                  required
                  placeholder="输入电影或剧集名称..."
                  value={subForm.name}
                  onChange={(e) => setSubForm({ ...subForm, name: e.target.value })}
                />
                {subForm.id === 0 ? (
                  <Button
                    type="button"
                    variant="outline"
                    onClick={() => searchTMDBMutation.mutate()}
                    disabled={!subForm.name.trim() || searchTMDBMutation.isPending}
                  >
                    <Search className="h-4 w-4" />
                    查 TMDB
                  </Button>
                ) : null}
              </div>
            </div>
          </div>

          {searchResults ? (
            <div className="max-h-52 space-y-2 overflow-y-auto rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/60 p-2.5">
              {searchResults.length === 0 ? (
                <p className="py-2 text-center text-xs text-[var(--color-muted)]">未搜到 TMDB 条目</p>
              ) : (
                searchResults.map((c) => (
                  <button
                    key={`${c.mediaType}-${c.id}`}
                    type="button"
                    onClick={() => {
                      setSubForm({
                        ...subForm,
                        mediaType: c.mediaType,
                        name: c.title,
                        year: c.year,
                        tmdbId: c.id,
                      })
                      setSearchResults(null)
                    }}
                    className="flex w-full items-center justify-between gap-2 rounded-xl border border-transparent bg-[var(--color-surface)] p-2 text-left text-xs hover:border-[var(--color-accent)]"
                  >
                    <div className="flex min-w-0 items-center gap-2.5">
                      {c.posterUrl ? (
                        <img
                          src={c.posterUrl}
                          alt={c.title}
                          className="h-12 w-8 shrink-0 rounded object-cover"
                        />
                      ) : null}
                      <div className="min-w-0">
                        <p className="truncate font-semibold">
                          {c.title} {c.year ? `(${c.year})` : ''}
                        </p>
                        <p className="truncate text-[var(--color-muted)]">
                          TMDB {c.id} · {c.originalTitle}
                        </p>
                      </div>
                    </div>
                    <div className="flex shrink-0 gap-1">
                      {c.inLibrary ? <Badge variant="success">已在库</Badge> : null}
                      {c.subscribed ? <Badge variant="warning">已订阅</Badge> : null}
                    </div>
                  </button>
                ))
              )}
            </div>
          ) : null}

          <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
            <div>
              <label className="mb-1 block text-xs text-[var(--color-muted)]">TMDB ID</label>
              <Input
                type="number"
                value={subForm.tmdbId || ''}
                onChange={(e) => setSubForm({ ...subForm, tmdbId: Number(e.target.value) || 0 })}
                placeholder="自动匹配"
              />
            </div>
            <div>
              <label className="mb-1 block text-xs text-[var(--color-muted)]">年份</label>
              <Input
                value={subForm.year}
                onChange={(e) => setSubForm({ ...subForm, year: e.target.value })}
                placeholder="如 2024"
              />
            </div>
            {subForm.mediaType === 'tv' ? (
              <>
                <div>
                  <label className="mb-1 block text-xs text-[var(--color-muted)]">季号</label>
                  <Input
                    type="number"
                    min={1}
                    value={subForm.season}
                    onChange={(e) =>
                      setSubForm({ ...subForm, season: Number(e.target.value) || 1 })
                    }
                  />
                </div>
                <div>
                  <label className="mb-1 block text-xs text-[var(--color-muted)]">总集数（0自动）</label>
                  <Input
                    type="number"
                    min={0}
                    value={subForm.totalEpisodes}
                    onChange={(e) =>
                      setSubForm({ ...subForm, totalEpisodes: Number(e.target.value) || 0 })
                    }
                  />
                </div>
              </>
            ) : null}
          </div>

          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div>
              <label className="mb-1 block text-xs text-[var(--color-muted)]">包含过滤词（正则）</label>
              <Input
                value={subForm.includeRule}
                onChange={(e) => setSubForm({ ...subForm, includeRule: e.target.value })}
                placeholder="例如：2160p|WEB-DL"
              />
            </div>
            <div>
              <label className="mb-1 block text-xs text-[var(--color-muted)]">排除过滤词（正则）</label>
              <Input
                value={subForm.excludeRule}
                onChange={(e) => setSubForm({ ...subForm, excludeRule: e.target.value })}
                placeholder="例如：HDR|DV"
              />
            </div>
          </div>

          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
            <div>
              <label className="mb-1 block text-xs text-[var(--color-muted)]">推送下载器</label>
              <select
                value={subForm.downloaderId}
                onChange={(e) => setSubForm({ ...subForm, downloaderId: e.target.value })}
                className="h-9 w-full rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)] px-2.5 text-sm"
              >
                <option value="">跟随系统默认下载器</option>
                {dlClients.map((c) => (
                  <option key={c.id} value={c.id}>
                    {c.name}
                  </option>
                ))}
              </select>
            </div>
            <div>
              <label className="mb-1 block text-xs text-[var(--color-muted)]">指定保存目录</label>
              <Input
                value={subForm.savePath}
                onChange={(e) => setSubForm({ ...subForm, savePath: e.target.value })}
                placeholder="留空用下载器默认路径"
              />
            </div>
            <div>
              <label className="mb-1 block text-xs text-[var(--color-muted)]">巡检间隔（分钟）</label>
              <Input
                type="number"
                min={10}
                value={subForm.intervalMinutes}
                onChange={(e) =>
                  setSubForm({ ...subForm, intervalMinutes: Number(e.target.value) || 120 })
                }
              />
            </div>
            <div className="flex items-end pb-2">
              <label className="flex items-center gap-2 text-sm">
                <Switch
                  checked={subForm.overEdition}
                  onCheckedChange={(v) => setSubForm({ ...subForm, overEdition: v })}
                />
                洗版模式
              </label>
            </div>
          </div>

          <div className="flex justify-end gap-2 border-t border-[var(--color-border)] pt-3">
            <Button type="button" variant="ghost" onClick={() => subDlgRef.current?.close()}>
              取消
            </Button>
            <Button type="submit" disabled={saveSubMutation.isPending}>
              保存订阅
            </Button>
          </div>
        </form>
      </dialog>

      {/* Missing Episodes Dialog */}
      <dialog
        ref={missDlgRef}
        aria-labelledby={missTitleId}
        closedby="any"
        className="app-dialog w-[min(95vw,48rem)]"
      >
        {activeMediaSub ? (
          <div className="space-y-4 p-5">
            <div className="flex items-center justify-between border-b border-[var(--color-border)] pb-3">
              <h2 id={missTitleId} className="text-lg font-semibold">
                {activeMediaSub.name} · S{String(activeMediaSub.season || 1).padStart(2, '0')} 缺集详情
              </h2>
              <Button type="button" variant="ghost" size="sm" onClick={() => missDlgRef.current?.close()}>
                <X className="h-4 w-4" />
              </Button>
            </div>

            {missingQuery.isPending ? (
              <p className="py-8 text-center text-sm text-[var(--color-muted)]">
                正在比对 TMDB 与媒体库集数...
              </p>
            ) : missingQuery.data ? (
              <div className="space-y-3">
                {missingQuery.data.warning ? (
                  <p className="rounded-xl border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-xs text-amber-500">
                    {missingQuery.data.warning}
                  </p>
                ) : null}
                <div className="flex flex-wrap gap-4 text-xs text-[var(--color-muted)]">
                  <span>TMDB 已播：{missingQuery.data.airedEpisodes}/{missingQuery.data.totalEpisodes}</span>
                  <span>媒体库已有：{missingQuery.data.mediaOnline ? missingQuery.data.libraryCount : '离线'}</span>
                  <span className="font-semibold text-rose-500">
                    仍缺失：{missingQuery.data.missingEpisodes.length} 集
                  </span>
                </div>
                <div className="grid max-h-72 grid-cols-5 gap-2 overflow-y-auto sm:grid-cols-8">
                  {missingQuery.data.episodes.map((ep) => (
                    <div
                      key={ep.episodeNumber}
                      title={`${ep.name} ${ep.airDate || ''}`}
                      className={cn(
                        'rounded-xl border px-2 py-2 text-center text-xs font-semibold',
                        ep.inLibrary
                          ? 'border-emerald-500/40 bg-emerald-500/15 text-emerald-500'
                          : ep.downloaded
                            ? 'border-sky-500/40 bg-sky-500/15 text-sky-500'
                            : ep.missing
                              ? 'border-rose-500/50 bg-rose-500/15 text-rose-500'
                              : 'border-[var(--color-border)] bg-[var(--color-elevated)] text-[var(--color-muted)]',
                      )}
                    >
                      <div>E{String(ep.episodeNumber).padStart(2, '0')}</div>
                      <div className="text-[10px] font-normal">
                        {ep.inLibrary ? '已入库' : ep.downloaded ? '已推送' : ep.aired ? '缺失' : '未播'}
                      </div>
                    </div>
                  ))}
                </div>
              </div>
            ) : null}
          </div>
        ) : null}
      </dialog>

      {/* Add / Edit Custom RSS Task Dialog */}
      <dialog
        ref={rssDlgRef}
        aria-labelledby={rssTitleId}
        closedby="any"
        className="app-dialog w-[min(95vw,46rem)]"
      >
        <form
          onSubmit={(e) => {
            e.preventDefault()
            saveTaskMutation.mutate()
          }}
          className="space-y-4 p-5"
        >
          <div className="flex items-center justify-between border-b border-[var(--color-border)] pb-3">
            <h2 id={rssTitleId} className="text-lg font-semibold">
              {rssForm.id ? '编辑通用 RSS 任务' : '新增通用 RSS 任务'}
            </h2>
            <Button type="button" variant="ghost" size="sm" onClick={() => rssDlgRef.current?.close()}>
              <X className="h-4 w-4" />
            </Button>
          </div>

          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div>
              <label className="mb-1 block text-xs text-[var(--color-muted)]">任务名称 *</label>
              <Input
                required
                value={rssForm.name ?? ''}
                onChange={(e) => setRssForm({ ...rssForm, name: e.target.value })}
                placeholder="例如：我的剧集 RSS"
              />
            </div>
            <div>
              <label className="mb-1 block text-xs text-[var(--color-muted)]">巡检间隔（分钟）</label>
              <Input
                type="number"
                min={10}
                value={rssForm.intervalMinutes ?? 120}
                onChange={(e) =>
                  setRssForm({ ...rssForm, intervalMinutes: Number(e.target.value) || 120 })
                }
              />
            </div>
          </div>

          <div>
            <label className="mb-1 block text-xs text-[var(--color-muted)]">RSS 订阅地址 *</label>
            <Input
              required
              value={rssForm.rssUrl ?? ''}
              onChange={(e) => setRssForm({ ...rssForm, rssUrl: e.target.value })}
              placeholder="https://example.com/rss.xml"
            />
          </div>

          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div>
              <label className="mb-1 block text-xs text-[var(--color-muted)]">格式</label>
              <select
                value={rssForm.format ?? 'xml'}
                onChange={(e) =>
                  setRssForm({ ...rssForm, format: e.target.value as 'xml' | 'json' })
                }
                className="h-9 w-full rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)] px-3 text-sm"
              >
                <option value="xml">标准 RSS / Atom (XML)</option>
                <option value="json">JSON 接口</option>
              </select>
            </div>
            <div>
              <label className="mb-1 block text-xs text-[var(--color-muted)]">触发模式</label>
              <select
                value={rssForm.mode ?? 'R'}
                onChange={(e) => setRssForm({ ...rssForm, mode: e.target.value as 'D' | 'R' })}
                className="h-9 w-full rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)] px-3 text-sm"
              >
                <option value="R">仅下载命中我影视订阅的条目</option>
                <option value="D">符合过滤规则且未入库即直接下载</option>
              </select>
            </div>
          </div>

          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div>
              <label className="mb-1 block text-xs text-[var(--color-muted)]">包含规则（正则）</label>
              <Input
                value={rssForm.includeRule ?? ''}
                onChange={(e) => setRssForm({ ...rssForm, includeRule: e.target.value })}
              />
            </div>
            <div>
              <label className="mb-1 block text-xs text-[var(--color-muted)]">排除规则（正则）</label>
              <Input
                value={rssForm.excludeRule ?? ''}
                onChange={(e) => setRssForm({ ...rssForm, excludeRule: e.target.value })}
              />
            </div>
          </div>

          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div>
              <label className="mb-1 block text-xs text-[var(--color-muted)]">推送下载器</label>
              <select
                value={rssForm.downloaderId ?? ''}
                onChange={(e) => setRssForm({ ...rssForm, downloaderId: e.target.value })}
                className="h-9 w-full rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)] px-2.5 text-sm"
              >
                <option value="">跟随系统默认下载器</option>
                {dlClients.map((c) => (
                  <option key={c.id} value={c.id}>
                    {c.name}
                  </option>
                ))}
              </select>
            </div>
            <div>
              <label className="mb-1 block text-xs text-[var(--color-muted)]">指定保存目录（可选）</label>
              <Input
                value={rssForm.savePath ?? ''}
                onChange={(e) => setRssForm({ ...rssForm, savePath: e.target.value })}
                placeholder="留空用下载器默认路径"
              />
            </div>
          </div>

          <div className="flex flex-wrap gap-6">
            <label className="flex items-center gap-2 text-sm">
              <Switch
                checked={rssForm.recognizeEnabled ?? true}
                onCheckedChange={(v) => setRssForm({ ...rssForm, recognizeEnabled: v })}
              />
              识别 TMDB 并过滤媒体库已有内容
            </label>
            <label className="flex items-center gap-2 text-sm">
              <Switch
                checked={rssForm.useProxy ?? false}
                onCheckedChange={(v) => setRssForm({ ...rssForm, useProxy: v })}
              />
              使用系统网络代理
            </label>
            <label className="flex items-center gap-2 text-sm">
              <Switch
                checked={rssForm.enabled ?? true}
                onCheckedChange={(v) => setRssForm({ ...rssForm, enabled: v })}
              />
              启用任务
            </label>
          </div>

          {rssPreview ? (
            <div className="max-h-44 space-y-1.5 overflow-y-auto rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/60 p-3">
              <p className="text-xs font-semibold">
                RSS 抓取预览（共 {rssPreview.length} 条，规则命中{' '}
                {rssPreview.filter((x) => x.filterMatch).length} 条）
              </p>
              {rssPreview.slice(0, 12).map((it, idx) => (
                <div key={idx} className="flex items-center justify-between gap-2 text-xs">
                  <span className="truncate">{it.title}</span>
                  <div className="flex shrink-0 items-center gap-1">
                    {it.matchedTitle ? <Badge variant="outline">{it.matchedTitle}</Badge> : null}
                    <Badge variant={it.filterMatch ? 'success' : 'outline'}>
                      {it.filterMatch ? '通过' : it.filterReason}
                    </Badge>
                    {it.processed ? (
                      <CheckCircle2 className="h-3.5 w-3.5 text-emerald-500" />
                    ) : null}
                  </div>
                </div>
              ))}
            </div>
          ) : null}

          <div className="flex flex-wrap items-center justify-between gap-2 border-t border-[var(--color-border)] pt-3">
            <Button
              type="button"
              variant="outline"
              onClick={() => previewTaskMutation.mutate()}
              disabled={!rssForm.rssUrl || previewTaskMutation.isPending}
            >
              <Eye className="h-4 w-4" />
              测试预览
            </Button>
            <div className="flex gap-2">
              <Button type="button" variant="ghost" onClick={() => rssDlgRef.current?.close()}>
                取消
              </Button>
              <Button type="submit" disabled={saveTaskMutation.isPending}>
                保存任务
              </Button>
            </div>
          </div>
        </form>
      </dialog>
    </div>
  )
}
