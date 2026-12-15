import { FormEvent, useEffect, useId, useRef, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import {
  Calendar,
  Check,
  Code2,
  Copy,
  Download,
  ExternalLink,
  History,
  ListChecks,
  Pause,
  Play,
  Plus,
  RefreshCw,
  Settings2,
  SlidersHorizontal,
  Sparkles,
  Trash2,
  Tv,
  X,
} from 'lucide-react'
import {
  MikanDefaultSettings,
  MikanHistoryItem,
  MikanMissingReport,
  MikanQuickPreset,
  MikanRSSPreviewItem,
  MikanSubscription,
  MultiDownloadersResponse,
  apiRequest,
} from '@/lib/api'
import { formatBytes, formatRelativeTime } from '@/lib/format'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { cn } from '@/lib/utils'

type MikanTab = 'subs' | 'calendar' | 'history'

const WEEKDAYS: { id: number; label: string }[] = [
  { id: 1, label: '星期一' },
  { id: 2, label: '星期二' },
  { id: 3, label: '星期三' },
  { id: 4, label: '星期四' },
  { id: 5, label: '星期五' },
  { id: 6, label: '星期六' },
  { id: 0, label: '星期日' },
  { id: -1, label: '未知 / 待定' },
]

export function MikanPage() {
  const qc = useQueryClient()
  const [tab, setTab] = useState<MikanTab>('subs')
  const [notice, setNotice] = useState('')
  const [errorMsg, setErrorMsg] = useState('')
  const [selectedIds, setSelectedIds] = useState<string[]>([])

  // Add subscription modal
  const addDlgRef = useRef<HTMLDialogElement>(null)
  const addTitleId = useId()
  const [addForm, setAddForm] = useState({
    rssUrl: '',
    name: '',
    season: 1,
    offsetValue: 0,
    quickIncludes: [] as string[],
    customInclude: '',
    customExclude: '',
    intervalMinutes: 120,
  })
  const [addPreview, setAddPreview] = useState<MikanRSSPreviewItem[] | null>(null)

  // Settings modal
  const settingsDlgRef = useRef<HTMLDialogElement>(null)
  const settingsTitleId = useId()
  const [settingsDraft, setSettingsDraft] = useState<MikanDefaultSettings | null>(null)

  // Userscript modal
  const scriptDlgRef = useRef<HTMLDialogElement>(null)
  const scriptTitleId = useId()
  const [copiedScript, setCopiedScript] = useState(false)

  // Detail / Missing / RSS Preview / Edit modal
  const detailDlgRef = useRef<HTMLDialogElement>(null)
  const detailTitleId = useId()
  const [activeSub, setActiveSub] = useState<MikanSubscription | null>(null)
  const [detailTab, setDetailTab] = useState<'missing' | 'preview' | 'edit'>('missing')
  const [editSub, setEditSub] = useState<MikanSubscription | null>(null)
  const [rescrapeTMDBId, setRescrapeTMDBId] = useState('')
  const [rescrapeSeason, setRescrapeSeason] = useState('1')

  const presetsQuery = useQuery({
    queryKey: ['mikan-presets'],
    queryFn: () => apiRequest<{ presets: MikanQuickPreset[] }>('/api/mikan/presets'),
  })

  const settingsQuery = useQuery({
    queryKey: ['mikan-settings'],
    queryFn: () => apiRequest<MikanDefaultSettings>('/api/mikan/settings'),
  })

  const subsQuery = useQuery({
    queryKey: ['mikan-subs'],
    queryFn: () => apiRequest<{ items: MikanSubscription[] }>('/api/mikan/subs'),
  })
  const dlSettingsQuery = useQuery({
    queryKey: ['settings-downloaders'],
    queryFn: () => apiRequest<MultiDownloadersResponse>('/api/settings/downloaders'),
  })
  const dlClients = dlSettingsQuery.data?.clients || []

  const historyQuery = useQuery({
    queryKey: ['mikan-history'],
    queryFn: () => apiRequest<{ items: MikanHistoryItem[] }>('/api/mikan/history'),
    enabled: tab === 'history',
  })

  const scriptQuery = useQuery({
    queryKey: ['mikan-userscript'],
    queryFn: () =>
      apiRequest<{ apiKey: string; pushUrl: string; script: string }>(
        `/api/mikan/userscript?origin=${encodeURIComponent(window.location.origin)}`,
      ),
    enabled: false,
  })

  const missingQuery = useQuery({
    queryKey: ['mikan-missing', activeSub?.id],
    queryFn: () => apiRequest<MikanMissingReport>(`/api/mikan/subs/${activeSub?.id}/missing`),
    enabled: Boolean(activeSub?.id) && detailTab === 'missing',
  })

  const previewQuery = useQuery({
    queryKey: ['mikan-preview', activeSub?.id],
    queryFn: () =>
      apiRequest<{ items: MikanRSSPreviewItem[] }>(`/api/mikan/subs/${activeSub?.id}/preview`, {
        method: 'POST',
        body: JSON.stringify({}),
      }),
    enabled: Boolean(activeSub?.id) && detailTab === 'preview',
  })

  useEffect(() => {
    if (settingsQuery.data && !settingsDraft) {
      setSettingsDraft(settingsQuery.data)
    }
  }, [settingsQuery.data, settingsDraft])

  function flash(msg: string) {
    setErrorMsg('')
    setNotice(msg)
  }

  function flashErr(err: unknown) {
    setNotice('')
    setErrorMsg(err instanceof Error ? err.message : '操作失败')
  }

  const createMutation = useMutation({
    mutationFn: () =>
      apiRequest<{ duplicate: boolean; item: MikanSubscription }>('/api/mikan/subs', {
        method: 'POST',
        body: JSON.stringify(addForm),
      }),
    onSuccess: (res) => {
      void qc.invalidateQueries({ queryKey: ['mikan-subs'] })
      addDlgRef.current?.close()
      setAddPreview(null)
      flash(res.duplicate ? `《${res.item.name}》已在订阅列表中` : `已添加订阅：《${res.item.name}》`)
    },
    onError: flashErr,
  })

  const previewRawMutation = useMutation({
    mutationFn: () =>
      apiRequest<{ items: MikanRSSPreviewItem[] }>('/api/mikan/preview', {
        method: 'POST',
        body: JSON.stringify({
          rssUrl: addForm.rssUrl,
          season: addForm.season,
          offsetValue: addForm.offsetValue,
          quickIncludes: addForm.quickIncludes,
          customInclude: addForm.customInclude,
          customExclude: addForm.customExclude,
        }),
      }),
    onSuccess: (res) => setAddPreview(res.items),
    onError: flashErr,
  })

  const checkOneMutation = useMutation({
    mutationFn: (id: string) =>
      apiRequest<{ ok: boolean; downloaded: number }>(`/api/mikan/subs/${id}/check`, {
        method: 'POST',
      }),
    onSuccess: (res) => {
      void qc.invalidateQueries({ queryKey: ['mikan-subs'] })
      void qc.invalidateQueries({ queryKey: ['mikan-history'] })
      flash(`巡检完成，新推送 ${res.downloaded} 集到下载器`)
    },
    onError: flashErr,
  })

  const toggleSubMutation = useMutation({
    mutationFn: (sub: MikanSubscription) =>
      apiRequest<MikanSubscription>(`/api/mikan/subs/${sub.id}`, {
        method: 'PUT',
        body: JSON.stringify({ ...sub, enabled: !sub.enabled }),
      }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ['mikan-subs'] }),
    onError: flashErr,
  })

  const deleteSubMutation = useMutation({
    mutationFn: (id: string) => apiRequest(`/api/mikan/subs/${id}`, { method: 'DELETE' }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['mikan-subs'] })
      flash('已删除该追番订阅')
    },
    onError: flashErr,
  })

  const batchMutation = useMutation({
    mutationFn: (action: 'enable' | 'disable' | 'delete' | 'check') =>
      apiRequest<{ affected: number }>('/api/mikan/subs/batch', {
        method: 'POST',
        body: JSON.stringify({ ids: selectedIds, action }),
      }),
    onSuccess: (res, action) => {
      setSelectedIds([])
      void qc.invalidateQueries({ queryKey: ['mikan-subs'] })
      flash(`批量操作 (${action}) 完成，影响 ${res.affected} 项`)
    },
    onError: flashErr,
  })

  const updateSubMutation = useMutation({
    mutationFn: (sub: MikanSubscription) =>
      apiRequest<MikanSubscription>(`/api/mikan/subs/${sub.id}`, {
        method: 'PUT',
        body: JSON.stringify(sub),
      }),
    onSuccess: (updated) => {
      setActiveSub(updated)
      setEditSub(updated)
      void qc.invalidateQueries({ queryKey: ['mikan-subs'] })
      void qc.invalidateQueries({ queryKey: ['mikan-missing', updated.id] })
      flash(`已保存《${updated.name}》配置`)
    },
    onError: flashErr,
  })

  const rescrapeMutation = useMutation({
    mutationFn: () =>
      apiRequest<MikanSubscription>(`/api/mikan/subs/${activeSub?.id}/rescrape`, {
        method: 'POST',
        body: JSON.stringify({
          tmdbId: Number(rescrapeTMDBId) || 0,
          season: Number(rescrapeSeason) || 1,
        }),
      }),
    onSuccess: (updated) => {
      setActiveSub(updated)
      setEditSub(updated)
      void qc.invalidateQueries({ queryKey: ['mikan-subs'] })
      void qc.invalidateQueries({ queryKey: ['mikan-missing', updated.id] })
      flash(`已重新匹配 TMDB：${updated.name}（共 ${updated.totalEpisodes} 集）`)
    },
    onError: flashErr,
  })

  const markEpisodeMutation = useMutation({
    mutationFn: (vars: { action: 'mark_downloaded' | 'unmark_downloaded' | 'reset_failed'; episodeKey: string }) =>
      apiRequest<MikanSubscription>(`/api/mikan/subs/${activeSub?.id}/episode`, {
        method: 'POST',
        body: JSON.stringify(vars),
      }),
    onSuccess: (updated) => {
      setActiveSub(updated)
      void qc.invalidateQueries({ queryKey: ['mikan-subs'] })
      void qc.invalidateQueries({ queryKey: ['mikan-missing', updated.id] })
      void qc.invalidateQueries({ queryKey: ['mikan-preview', updated.id] })
    },
    onError: flashErr,
  })

  const downloadItemMutation = useMutation({
    mutationFn: (vars: { enclosure: string; title: string }) =>
      apiRequest(`/api/mikan/subs/${activeSub?.id}/download`, {
        method: 'POST',
        body: JSON.stringify(vars),
      }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['mikan-subs'] })
      void qc.invalidateQueries({ queryKey: ['mikan-missing', activeSub?.id] })
      void qc.invalidateQueries({ queryKey: ['mikan-preview', activeSub?.id] })
      flash('已推送单集下载任务到 qBittorrent')
    },
    onError: flashErr,
  })

  const saveSettingsMutation = useMutation({
    mutationFn: (cfg: MikanDefaultSettings) =>
      apiRequest<MikanDefaultSettings>('/api/mikan/settings', {
        method: 'PUT',
        body: JSON.stringify(cfg),
      }),
    onSuccess: (saved) => {
      setSettingsDraft(saved)
      void qc.invalidateQueries({ queryKey: ['mikan-settings'] })
      settingsDlgRef.current?.close()
      flash('已保存 Mikan 全局追番设置')
    },
    onError: flashErr,
  })

  const regenKeyMutation = useMutation({
    mutationFn: () =>
      apiRequest<MikanDefaultSettings>('/api/mikan/settings/apikey', { method: 'POST' }),
    onSuccess: (saved) => {
      setSettingsDraft(saved)
      void qc.invalidateQueries({ queryKey: ['mikan-settings'] })
      void scriptQuery.refetch()
      flash('已重新生成油猴推送 API Key')
    },
    onError: flashErr,
  })

  const deleteHistoryMutation = useMutation({
    mutationFn: (id: string) => apiRequest(`/api/mikan/history/${id}`, { method: 'DELETE' }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['mikan-history'] })
      flash('已删除历史记录')
    },
    onError: flashErr,
  })

  function openDetail(sub: MikanSubscription, initialTab: 'missing' | 'preview' | 'edit' = 'missing') {
    setActiveSub(sub)
    setEditSub(sub)
    setRescrapeTMDBId(sub.tmdbId > 0 ? String(sub.tmdbId) : '')
    setRescrapeSeason(String(sub.season || 1))
    setDetailTab(initialTab)
    detailDlgRef.current?.showModal()
  }

  function togglePreset(list: string[], key: string): string[] {
    return list.includes(key) ? list.filter((x) => x !== key) : [...list, key]
  }

  const presets = presetsQuery.data?.presets ?? []
  const subs = subsQuery.data?.items ?? []
  const historyItems = historyQuery.data?.items ?? []

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-2xl font-bold tracking-tight">Mikan 订阅</h1>
          <p className="text-sm text-[var(--color-muted)]">
            油猴一键推送 + 快捷/正则过滤 + TMDB 与媒体库三方缺集检测（默认 120 分钟自动巡检）
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button
            variant="outline"
            size="sm"
            onClick={() => {
              void scriptQuery.refetch()
              scriptDlgRef.current?.showModal()
            }}
          >
            <Code2 className="h-4 w-4" />
            油猴脚本
          </Button>
          <Button
            variant="outline"
            size="sm"
            onClick={() => {
              setSettingsDraft(settingsQuery.data ?? null)
              settingsDlgRef.current?.showModal()
            }}
          >
            <Settings2 className="h-4 w-4" />
            默认规则
          </Button>
          <Button
            size="sm"
            onClick={() => {
              const def = settingsQuery.data
              setAddForm({
                rssUrl: '',
                name: '',
                season: 1,
                offsetValue: 0,
                quickIncludes: def?.defaultQuickIncludes ?? [],
                customInclude: def?.defaultCustomInclude ?? '',
                customExclude: def?.defaultCustomExclude ?? '',
                intervalMinutes: def?.intervalMinutes ?? 120,
              })
              setAddPreview(null)
              addDlgRef.current?.showModal()
            }}
          >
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

      <div className="tablist-scroll" role="tablist" aria-label="Mikan 订阅视图">
        <button
          type="button"
          role="tab"
          aria-selected={tab === 'subs'}
          onClick={() => setTab('subs')}
          className="inline-flex items-center gap-1.5"
        >
          <Tv className="h-4 w-4" />
          订阅列表 ({subs.length})
        </button>
        <button
          type="button"
          role="tab"
          aria-selected={tab === 'calendar'}
          onClick={() => setTab('calendar')}
          className="inline-flex items-center gap-1.5"
        >
          <Calendar className="h-4 w-4" />
          每周排期
        </button>
        <button
          type="button"
          role="tab"
          aria-selected={tab === 'history'}
          onClick={() => setTab('history')}
          className="inline-flex items-center gap-1.5"
        >
          <History className="h-4 w-4" />
          完结历史
        </button>
      </div>

      {/* Tab 1: Subscriptions */}
      <div role="tabpanel" hidden={tab !== 'subs'}>
        {selectedIds.length > 0 ? (
          <div className="mb-4 flex flex-wrap items-center justify-between gap-2 rounded-xl border border-[var(--color-accent)]/30 bg-[var(--color-accent)]/10 px-4 py-2.5">
            <span className="text-sm font-medium">已选择 {selectedIds.length} 项</span>
            <div className="flex flex-wrap gap-2">
              <Button size="sm" variant="outline" onClick={() => batchMutation.mutate('check')}>
                批量巡检
              </Button>
              <Button size="sm" variant="outline" onClick={() => batchMutation.mutate('enable')}>
                批量启用
              </Button>
              <Button size="sm" variant="outline" onClick={() => batchMutation.mutate('disable')}>
                批量暂停
              </Button>
              <Button
                size="sm"
                variant="outline"
                className="border-rose-500/40 text-rose-500 hover:bg-rose-500/10"
                onClick={() => batchMutation.mutate('delete')}
              >
                批量删除
              </Button>
            </div>
          </div>
        ) : null}

        {subs.length === 0 ? (
          <Card>
            <CardContent className="py-12 text-center text-sm text-[var(--color-muted)]">
              暂无 Mikan 订阅。可点击右上角「添加订阅」或安装「油猴脚本」在蜜柑网站一键推送。
            </CardContent>
          </Card>
        ) : (
          <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
            {subs.map((sub) => {
              const checked = selectedIds.includes(sub.id)
              const dlCount = sub.downloadedEpisodes?.length ?? 0
              const pct =
                sub.totalEpisodes > 0 ? Math.min(100, Math.round((dlCount / sub.totalEpisodes) * 100)) : 0
              return (
                <article
                  key={sub.id}
                  className={cn(
                    'media-card flex gap-4 rounded-2xl border bg-[var(--color-surface)] p-4 transition-colors',
                    checked ? 'border-[var(--color-accent)]' : 'border-[var(--color-border)]',
                  )}
                >
                  <div className="relative w-24 shrink-0">
                    {sub.posterUrl ? (
                      <img
                        src={sub.posterUrl}
                        alt={sub.name}
                        className="aspect-[2/3] w-full rounded-xl bg-[var(--color-elevated)] object-cover"
                        loading="lazy"
                      />
                    ) : (
                      <div className="flex aspect-[2/3] w-full items-center justify-center rounded-xl bg-[var(--color-elevated)] text-xs text-[var(--color-muted)]">
                        暂无海报
                      </div>
                    )}
                    <label className="absolute top-1.5 left-1.5 flex h-5 w-5 cursor-pointer items-center justify-center rounded-md bg-black/55 text-white">
                      <input
                        type="checkbox"
                        checked={checked}
                        aria-label={`选择 ${sub.name}`}
                        onChange={() =>
                          setSelectedIds((prev) =>
                            prev.includes(sub.id) ? prev.filter((x) => x !== sub.id) : [...prev, sub.id],
                          )
                        }
                      />
                    </label>
                  </div>

                  <div className="flex min-w-0 flex-1 flex-col justify-between gap-2">
                    <div>
                      <header className="flex items-start justify-between gap-2">
                        <div className="min-w-0">
                          <h3 className="truncate text-base font-semibold">{sub.name}</h3>
                          <div className="mt-1 flex flex-wrap items-center gap-1.5 text-xs">
                            <Badge variant="outline">S{String(sub.season || 1).padStart(2, '0')}</Badge>
                            {sub.subgroupName ? <Badge>{sub.subgroupName}</Badge> : null}
                            {sub.enabled ? (
                              <Badge variant="success">追更中</Badge>
                            ) : (
                              <Badge variant="warning">已暂停</Badge>
                            )}
                            {sub.tmdbId > 0 ? <Badge variant="outline">TMDB {sub.tmdbId}</Badge> : null}
                          </div>
                        </div>
                      </header>

                      <div className="mt-2.5 space-y-1">
                        <div className="flex items-center justify-between text-xs text-[var(--color-muted)]">
                          <span>
                            已下 {dlCount} / {sub.totalEpisodes > 0 ? `${sub.totalEpisodes} 集` : '未知总集数'}
                          </span>
                          <span>
                            {sub.lastCheckAt ? `上次巡检 ${formatRelativeTime(sub.lastCheckAt)}` : '尚未巡检'}
                          </span>
                        </div>
                        <div className="h-1.5 w-full overflow-hidden rounded-full bg-[var(--color-elevated)]">
                          <div
                            className="h-full rounded-full bg-[var(--color-accent)] transition-all"
                            style={{ width: `${pct}%` }}
                          />
                        </div>
                        {sub.lastError ? (
                          <p className="truncate text-xs text-rose-500" title={sub.lastError}>
                            异常：{sub.lastError}
                          </p>
                        ) : null}
                      </div>
                    </div>

                    <footer className="flex flex-wrap items-center gap-1.5 pt-1">
                      <Button
                        size="sm"
                        variant="outline"
                        onClick={() => checkOneMutation.mutate(sub.id)}
                        disabled={checkOneMutation.isPending}
                      >
                        <RefreshCw className="h-3.5 w-3.5" />
                        检查
                      </Button>
                      <Button size="sm" onClick={() => openDetail(sub, 'missing')}>
                        <ListChecks className="h-3.5 w-3.5" />
                        缺集 / 详情
                      </Button>
                      <Button
                        size="sm"
                        variant="outline"
                        onClick={() => toggleSubMutation.mutate(sub)}
                        aria-label={sub.enabled ? '暂停' : '启用'}
                      >
                        {sub.enabled ? <Pause className="h-3.5 w-3.5" /> : <Play className="h-3.5 w-3.5" />}
                      </Button>
                      <Button
                        size="sm"
                        variant="ghost"
                        onClick={() => deleteSubMutation.mutate(sub.id)}
                        aria-label={`删除 ${sub.name}`}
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

      {/* Tab 2: Weekly Schedule */}
      <div role="tabpanel" hidden={tab !== 'calendar'} className="space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-[var(--color-border)] bg-[var(--color-surface)] px-3.5 py-2.5 text-xs">
          <span className="text-[var(--color-muted)]">
            按番剧每周更新时间分组展示；完整月历（含电影/电视剧首播日期）请前往「订阅日历」页查看
          </span>
          <Link to="/calendar" className="font-medium text-[var(--color-accent)] hover:underline">
            打开完整订阅日历 →
          </Link>
        </div>

        <div className="grid grid-cols-1 gap-4 md:grid-cols-2 lg:grid-cols-4">
          {WEEKDAYS.map((day) => {
            const list = subs.filter((s) => (s.airWeekday ?? -1) === day.id)
            return (
              <Card key={day.id}>
                <CardHeader className="pb-2">
                  <CardTitle className="flex items-center justify-between text-sm">
                    <span>{day.label}</span>
                    <Badge variant="outline">{list.length}</Badge>
                  </CardTitle>
                </CardHeader>
                <CardContent className="space-y-2">
                  {list.length === 0 ? (
                    <p className="text-xs text-[var(--color-muted)]">无更新番剧</p>
                  ) : (
                    list.map((s) => (
                      <button
                        key={s.id}
                        type="button"
                        onClick={() => openDetail(s, 'missing')}
                        className="flex w-full items-center gap-2.5 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/60 p-2 text-left transition-colors hover:border-[var(--color-accent)] cursor-pointer"
                      >
                        {s.posterUrl ? (
                          <img
                            src={s.posterUrl}
                            alt={s.name}
                            className="h-12 w-9 shrink-0 rounded-md object-cover"
                          />
                        ) : null}
                        <div className="min-w-0 flex-1">
                          <p className="truncate text-xs font-semibold">{s.name}</p>
                          <p className="text-[11px] text-[var(--color-muted)]">
                            {s.subgroupName || '未知字幕组'} · {s.downloadedEpisodes?.length ?? 0}/
                            {s.totalEpisodes || '?'} 集
                          </p>
                        </div>
                      </button>
                    ))
                  )}
                </CardContent>
              </Card>
            )
          })}
        </div>
      </div>

      {/* Tab 3: History */}
      <div role="tabpanel" hidden={tab !== 'history'}>
        <div className="table-container rounded-2xl border border-[var(--color-border)] bg-[var(--color-surface)]">
          <table className="responsive-table">
            <thead>
              <tr>
                <th>番剧</th>
                <th>字幕组</th>
                <th>季 / 集数</th>
                <th>TMDB</th>
                <th>完结归档时间</th>
                <th>操作</th>
              </tr>
            </thead>
            <tbody>
              {historyItems.length === 0 ? (
                <tr>
                  <td colSpan={6} className="py-10 text-center text-sm text-[var(--color-muted)]">
                    暂无完结归档记录
                  </td>
                </tr>
              ) : (
                historyItems.map((h) => (
                  <tr key={h.id}>
                    <td data-label="番剧" className="font-medium">
                      {h.name} {h.year ? `(${h.year})` : ''}
                    </td>
                    <td data-label="字幕组">{h.subgroupName || '-'}</td>
                    <td data-label="季 / 集数">
                      S{String(h.season).padStart(2, '0')} · {h.downloadedCount}/{h.totalEpisodes} 集
                    </td>
                    <td data-label="TMDB">{h.tmdbId || '-'}</td>
                    <td data-label="归档时间">{formatRelativeTime(h.finishedAt)}</td>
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

      {/* Add Mikan Dialog */}
      <dialog
        ref={addDlgRef}
        aria-labelledby={addTitleId}
        closedby="any"
        className="app-dialog w-[min(94vw,42rem)]"
      >
        <form
          onSubmit={(e: FormEvent) => {
            e.preventDefault()
            createMutation.mutate()
          }}
          className="space-y-4 p-5"
        >
          <div className="flex items-center justify-between border-b border-[var(--color-border)] pb-3">
            <h2 id={addTitleId} className="text-lg font-semibold">
              添加 Mikan 订阅
            </h2>
            <Button type="button" variant="ghost" size="sm" onClick={() => addDlgRef.current?.close()}>
              <X className="h-4 w-4" />
            </Button>
          </div>

          <div className="space-y-3">
            <div>
              <label className="mb-1 block text-xs font-medium text-[var(--color-muted)]">
                Mikan RSS 地址 *
              </label>
              <Input
                required
                placeholder="https://mikanani.me/RSS/Bangumi?bangumiId=...&subgroupid=..."
                value={addForm.rssUrl}
                onChange={(e) => setAddForm({ ...addForm, rssUrl: e.target.value })}
              />
            </div>

            <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
              <div>
                <label className="mb-1 block text-xs font-medium text-[var(--color-muted)]">
                  番剧名称（留空则自动提取）
                </label>
                <Input
                  placeholder="可选"
                  value={addForm.name}
                  onChange={(e) => setAddForm({ ...addForm, name: e.target.value })}
                />
              </div>
              <div>
                <label className="mb-1 block text-xs font-medium text-[var(--color-muted)]">季号</label>
                <Input
                  type="number"
                  min={1}
                  value={addForm.season}
                  onChange={(e) => setAddForm({ ...addForm, season: Number(e.target.value) || 1 })}
                />
              </div>
              <div>
                <label className="mb-1 block text-xs font-medium text-[var(--color-muted)]">
                  集数偏移（如 -12）
                </label>
                <Input
                  type="number"
                  value={addForm.offsetValue}
                  onChange={(e) => setAddForm({ ...addForm, offsetValue: Number(e.target.value) || 0 })}
                />
              </div>
              <div>
                <label className="mb-1 block text-xs font-medium text-[var(--color-muted)]">
                  巡检间隔（分钟）
                </label>
                <Input
                  type="number"
                  min={10}
                  value={addForm.intervalMinutes}
                  onChange={(e) =>
                    setAddForm({ ...addForm, intervalMinutes: Number(e.target.value) || 120 })
                  }
                />
              </div>
            </div>

            <div>
              <span className="mb-1.5 block text-xs font-medium text-[var(--color-muted)]">
                快捷过滤标签
              </span>
              <div className="flex flex-wrap gap-1.5">
                {presets.map((p) => {
                  const active = addForm.quickIncludes.includes(p.key)
                  return (
                    <button
                      key={p.key}
                      type="button"
                      onClick={() =>
                        setAddForm({ ...addForm, quickIncludes: togglePreset(addForm.quickIncludes, p.key) })
                      }
                      className={cn(
                        'rounded-lg border px-2.5 py-1 text-xs transition-colors',
                        active
                          ? 'border-[var(--color-accent)] bg-[var(--color-accent)] text-white'
                          : 'border-[var(--color-border)] bg-[var(--color-elevated)] text-[var(--color-text)]',
                      )}
                    >
                      {p.label}
                    </button>
                  )
                })}
              </div>
            </div>

            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div>
                <label className="mb-1 block text-xs font-medium text-[var(--color-muted)]">
                  包含正则/关键词
                </label>
                <Input
                  placeholder="例如：1080p|Baha"
                  value={addForm.customInclude}
                  onChange={(e) => setAddForm({ ...addForm, customInclude: e.target.value })}
                />
              </div>
              <div>
                <label className="mb-1 block text-xs font-medium text-[var(--color-muted)]">
                  排除正则/关键词
                </label>
                <Input
                  placeholder="例如：BIG5|合集"
                  value={addForm.customExclude}
                  onChange={(e) => setAddForm({ ...addForm, customExclude: e.target.value })}
                />
              </div>
            </div>

            {addPreview ? (
              <div className="max-h-44 space-y-1.5 overflow-y-auto rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/60 p-3">
                <p className="text-xs font-semibold">
                  RSS 预览（共 {addPreview.length} 条，命中{' '}
                  {addPreview.filter((x) => x.filterMatch).length} 条）
                </p>
                {addPreview.slice(0, 12).map((it, idx) => (
                  <div key={idx} className="flex items-center justify-between gap-2 text-xs">
                    <span className="truncate">{it.title}</span>
                    <Badge variant={it.filterMatch ? 'success' : 'outline'}>
                      {it.filterMatch ? it.episodeKey || '通过' : it.filterReason}
                    </Badge>
                  </div>
                ))}
              </div>
            ) : null}
          </div>

          <div className="flex flex-wrap items-center justify-between gap-2 border-t border-[var(--color-border)] pt-3">
            <Button
              type="button"
              variant="outline"
              onClick={() => previewRawMutation.mutate()}
              disabled={!addForm.rssUrl || previewRawMutation.isPending}
            >
              预览 RSS 匹配
            </Button>
            <div className="flex gap-2">
              <Button type="button" variant="ghost" onClick={() => addDlgRef.current?.close()}>
                取消
              </Button>
              <Button type="submit" disabled={createMutation.isPending}>
                确认添加
              </Button>
            </div>
          </div>
        </form>
      </dialog>

      {/* Default Settings Dialog */}
      <dialog
        ref={settingsDlgRef}
        aria-labelledby={settingsTitleId}
        closedby="any"
        className="app-dialog w-[min(94vw,38rem)]"
      >
        {settingsDraft ? (
          <form
            onSubmit={(e) => {
              e.preventDefault()
              saveSettingsMutation.mutate(settingsDraft)
            }}
            className="space-y-4 p-5"
          >
            <div className="flex items-center justify-between border-b border-[var(--color-border)] pb-3">
              <h2 id={settingsTitleId} className="text-lg font-semibold">
                Mikan 全局默认设置
              </h2>
              <Button
                type="button"
                variant="ghost"
                size="sm"
                onClick={() => settingsDlgRef.current?.close()}
              >
                <X className="h-4 w-4" />
              </Button>
            </div>

            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div>
                <label className="mb-1 block text-xs font-medium text-[var(--color-muted)]">
                  Mikan 访问域名（镜像可改）
                </label>
                <Input
                  value={settingsDraft.mikanDomain}
                  onChange={(e) => setSettingsDraft({ ...settingsDraft, mikanDomain: e.target.value })}
                />
              </div>
              <div>
                <label className="mb-1 block text-xs font-medium text-[var(--color-muted)]">
                  默认自动巡检间隔（分钟）
                </label>
                <Input
                  type="number"
                  min={10}
                  value={settingsDraft.intervalMinutes}
                  onChange={(e) =>
                    setSettingsDraft({
                      ...settingsDraft,
                      intervalMinutes: Number(e.target.value) || 120,
                    })
                  }
                />
              </div>
            </div>

            <div className="flex flex-wrap gap-6">
              <label className="flex items-center gap-2 text-sm">
                <Switch
                  checked={settingsDraft.autoComplete}
                  onCheckedChange={(v) => setSettingsDraft({ ...settingsDraft, autoComplete: v })}
                />
                追满总集数后自动归档至历史
              </label>
              <label className="flex items-center gap-2 text-sm">
                <Switch
                  checked={settingsDraft.useProxy}
                  onCheckedChange={(v) => setSettingsDraft({ ...settingsDraft, useProxy: v })}
                />
                抓取 Mikan RSS 走系统代理
              </label>
            </div>

            <div>
              <span className="mb-1.5 block text-xs font-medium text-[var(--color-muted)]">
                新番默认快捷过滤预设
              </span>
              <div className="flex flex-wrap gap-1.5">
                {presets.map((p) => {
                  const active = settingsDraft.defaultQuickIncludes?.includes(p.key)
                  return (
                    <button
                      key={p.key}
                      type="button"
                      onClick={() =>
                        setSettingsDraft({
                          ...settingsDraft,
                          defaultQuickIncludes: togglePreset(
                            settingsDraft.defaultQuickIncludes ?? [],
                            p.key,
                          ),
                        })
                      }
                      className={cn(
                        'rounded-lg border px-2.5 py-1 text-xs',
                        active
                          ? 'border-[var(--color-accent)] bg-[var(--color-accent)] text-white'
                          : 'border-[var(--color-border)] bg-[var(--color-elevated)]',
                      )}
                    >
                      {p.label}
                    </button>
                  )
                })}
              </div>
            </div>

            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div>
                <label className="mb-1 block text-xs font-medium text-[var(--color-muted)]">
                  默认包含正则
                </label>
                <Input
                  value={settingsDraft.defaultCustomInclude}
                  onChange={(e) =>
                    setSettingsDraft({ ...settingsDraft, defaultCustomInclude: e.target.value })
                  }
                />
              </div>
              <div>
                <label className="mb-1 block text-xs font-medium text-[var(--color-muted)]">
                  默认排除正则
                </label>
                <Input
                  value={settingsDraft.defaultCustomExclude}
                  onChange={(e) =>
                    setSettingsDraft({ ...settingsDraft, defaultCustomExclude: e.target.value })
                  }
                />
              </div>
            </div>

            <div className="flex justify-end gap-2 border-t border-[var(--color-border)] pt-3">
              <Button type="button" variant="ghost" onClick={() => settingsDlgRef.current?.close()}>
                取消
              </Button>
              <Button type="submit" disabled={saveSettingsMutation.isPending}>
                保存设置
              </Button>
            </div>
          </form>
        ) : null}
      </dialog>

      {/* Userscript Dialog */}
      <dialog
        ref={scriptDlgRef}
        aria-labelledby={scriptTitleId}
        closedby="any"
        className="app-dialog w-[min(94vw,44rem)]"
      >
        <div className="space-y-4 p-5">
          <div className="flex items-center justify-between border-b border-[var(--color-border)] pb-3">
            <h2 id={scriptTitleId} className="text-lg font-semibold">
              Mikan 油猴脚本（Tampermonkey）
            </h2>
            <Button type="button" variant="ghost" size="sm" onClick={() => scriptDlgRef.current?.close()}>
              <X className="h-4 w-4" />
            </Button>
          </div>

          <p className="text-sm text-[var(--color-muted)]">
            脚本已内置当前服务地址与专属 API Key。安装后打开蜜柑计划（mikanani.me / mikanime.tv），在任意 RSS
            按钮旁点击「+ 追番」即可推送到本系统。
          </p>

          <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/70 px-3 py-2 text-xs">
            <span className="font-mono break-all">API Key: {scriptQuery.data?.apiKey || '...'}</span>
            <Button
              size="sm"
              variant="outline"
              onClick={() => regenKeyMutation.mutate()}
              disabled={regenKeyMutation.isPending}
            >
              重新生成 Key
            </Button>
          </div>

          <pre className="max-h-64 overflow-auto rounded-xl border border-[var(--color-border)] bg-black/85 p-3 font-mono text-xs text-slate-200">
            {scriptQuery.data?.script || '正在生成脚本...'}
          </pre>

          <div className="flex flex-wrap justify-end gap-2">
            <Button
              variant="outline"
              onClick={async () => {
                if (!scriptQuery.data?.script) return
                await navigator.clipboard.writeText(scriptQuery.data.script)
                setCopiedScript(true)
                setTimeout(() => setCopiedScript(false), 2000)
              }}
            >
              {copiedScript ? <Check className="h-4 w-4 text-emerald-500" /> : <Copy className="h-4 w-4" />}
              {copiedScript ? '已复制' : '复制脚本'}
            </Button>
            <a
              href={`/api/mikan/userscript?download=1&origin=${encodeURIComponent(window.location.origin)}`}
              className="inline-flex h-9 items-center gap-2 rounded-xl bg-[var(--color-accent)] px-4 text-sm font-medium text-white hover:opacity-90"
            >
              <Download className="h-4 w-4" />
              下载 .user.js
            </a>
          </div>
        </div>
      </dialog>

      {/* Detail Dialog: Missing Episodes / RSS Preview / Edit */}
      <dialog
        ref={detailDlgRef}
        aria-labelledby={detailTitleId}
        closedby="any"
        className="app-dialog w-[min(96vw,54rem)]"
      >
        {activeSub ? (
          <div className="space-y-4 p-5">
            <div className="flex items-start justify-between gap-3 border-b border-[var(--color-border)] pb-3">
              <div className="min-w-0">
                <h2 id={detailTitleId} className="truncate text-lg font-semibold">
                  {activeSub.name} · S{String(activeSub.season || 1).padStart(2, '0')}
                </h2>
                <p className="text-xs text-[var(--color-muted)]">
                  {activeSub.subgroupName || '默认字幕组'} · TMDB: {activeSub.tmdbId || '未绑定'}
                </p>
              </div>
              <Button type="button" variant="ghost" size="sm" onClick={() => detailDlgRef.current?.close()}>
                <X className="h-4 w-4" />
              </Button>
            </div>

            <div className="tablist-scroll" role="tablist" aria-label="番剧详情页签">
              <button
                type="button"
                role="tab"
                aria-selected={detailTab === 'missing'}
                onClick={() => setDetailTab('missing')}
              >
                缺集检测 ({missingQuery.data?.missingEpisodes.length ?? '-'})
              </button>
              <button
                type="button"
                role="tab"
                aria-selected={detailTab === 'preview'}
                onClick={() => setDetailTab('preview')}
              >
                RSS 预览与单集下载
              </button>
              <button
                type="button"
                role="tab"
                aria-selected={detailTab === 'edit'}
                onClick={() => setDetailTab('edit')}
              >
                规则与 TMDB 调整
              </button>
            </div>

            {/* Missing Episodes Panel */}
            <div role="tabpanel" hidden={detailTab !== 'missing'}>
              {missingQuery.isPending ? (
                <p className="py-8 text-center text-sm text-[var(--color-muted)]">
                  正在对比 TMDB 总集数、Mikan 下载记录与媒体库...
                </p>
              ) : missingQuery.data ? (
                <div className="space-y-3">
                  {missingQuery.data.warning ? (
                    <div className="rounded-xl border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-xs text-amber-500">
                      {missingQuery.data.warning}
                    </div>
                  ) : null}

                  <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/60 px-3 py-2 text-xs">
                    <div className="flex flex-wrap gap-3">
                      <span>TMDB 已播：{missingQuery.data.airedEpisodes}/{missingQuery.data.totalEpisodes}</span>
                      <span>已推送：{missingQuery.data.downloadedCount}</span>
                      <span>
                        媒体库已入库：{missingQuery.data.mediaOnline ? missingQuery.data.libraryCount : '离线'}
                      </span>
                      <span className="font-semibold text-rose-500">
                        待补缺集：{missingQuery.data.missingEpisodes.length}
                      </span>
                    </div>
                    {missingQuery.data.libraryPlayUrl ? (
                      <a
                        href={missingQuery.data.libraryPlayUrl}
                        target="_blank"
                        rel="noreferrer"
                        className="inline-flex items-center gap-1 text-[var(--color-accent)] hover:underline"
                      >
                        在媒体库打开 <ExternalLink className="h-3 w-3" />
                      </a>
                    ) : null}
                  </div>

                  <div className="flex flex-wrap gap-2 text-[11px] text-[var(--color-muted)]">
                    <span className="inline-flex items-center gap-1">
                      <span className="h-2.5 w-2.5 rounded-sm bg-emerald-500" /> 已入库
                    </span>
                    <span className="inline-flex items-center gap-1">
                      <span className="h-2.5 w-2.5 rounded-sm bg-sky-500" /> 已推送待入库
                    </span>
                    <span className="inline-flex items-center gap-1">
                      <span className="h-2.5 w-2.5 rounded-sm bg-rose-500" /> 已播缺失
                    </span>
                    <span className="inline-flex items-center gap-1">
                      <span className="h-2.5 w-2.5 rounded-sm bg-slate-400/40" /> 未开播
                    </span>
                    <span className="ml-auto">点击剧集格子可切换「已下载」状态</span>
                  </div>

                  <div className="grid max-h-64 grid-cols-5 gap-2 overflow-y-auto sm:grid-cols-8">
                    {missingQuery.data.episodes.map((ep) => {
                      const tone = ep.inLibrary
                        ? 'border-emerald-500/40 bg-emerald-500/15 text-emerald-500'
                        : ep.downloaded
                          ? 'border-sky-500/40 bg-sky-500/15 text-sky-500'
                          : ep.missing
                            ? 'border-rose-500/50 bg-rose-500/15 text-rose-500'
                            : 'border-[var(--color-border)] bg-[var(--color-elevated)] text-[var(--color-muted)]'
                      return (
                        <button
                          key={ep.episodeNumber}
                          type="button"
                          title={`${ep.key} ${ep.name || ''} ${ep.airDate ? `(${ep.airDate})` : ''}`}
                          onClick={() =>
                            markEpisodeMutation.mutate({
                              action: ep.downloaded ? 'unmark_downloaded' : 'mark_downloaded',
                              episodeKey: ep.key,
                            })
                          }
                          className={cn(
                            'rounded-xl border px-2 py-2 text-center text-xs font-semibold transition-opacity hover:opacity-80',
                            tone,
                          )}
                        >
                          <div>E{String(ep.episodeNumber).padStart(2, '0')}</div>
                          <div className="truncate text-[10px] font-normal opacity-80">
                            {ep.inLibrary ? '已入库' : ep.downloaded ? '已推送' : ep.aired ? '缺失' : '未播'}
                          </div>
                        </button>
                      )
                    })}
                  </div>
                </div>
              ) : null}
            </div>

            {/* RSS Preview Panel */}
            <div role="tabpanel" hidden={detailTab !== 'preview'}>
              <div className="max-h-80 space-y-2 overflow-y-auto">
                {previewQuery.isPending ? (
                  <p className="py-8 text-center text-sm text-[var(--color-muted)]">正在读取 RSS...</p>
                ) : (previewQuery.data?.items ?? []).length === 0 ? (
                  <p className="py-8 text-center text-sm text-[var(--color-muted)]">RSS 列表为空</p>
                ) : (
                  (previewQuery.data?.items ?? []).map((it, idx) => (
                    <div
                      key={idx}
                      className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/50 px-3 py-2 text-xs"
                    >
                      <div className="min-w-0 flex-1">
                        <p className="truncate font-medium" title={it.title}>
                          {it.title}
                        </p>
                        <div className="mt-1 flex flex-wrap items-center gap-1.5 text-[11px] text-[var(--color-muted)]">
                          {it.episodeKey ? <Badge variant="outline">{it.episodeKey}</Badge> : null}
                          {it.revision > 1 ? <Badge>v{it.revision}</Badge> : null}
                          <Badge variant={it.filterMatch ? 'success' : 'outline'}>{it.filterReason}</Badge>
                          {it.downloaded ? <Badge variant="success">已下载</Badge> : null}
                          {it.sizeBytes > 0 ? <span>{formatBytes(it.sizeBytes)}</span> : null}
                        </div>
                      </div>
                      <Button
                        size="sm"
                        variant="outline"
                        onClick={() =>
                          downloadItemMutation.mutate({ enclosure: it.enclosure, title: it.title })
                        }
                        disabled={!it.enclosure || downloadItemMutation.isPending}
                      >
                        <Download className="h-3.5 w-3.5" />
                        推送下载
                      </Button>
                    </div>
                  ))
                )}
              </div>
            </div>

            {/* Edit & TMDB Rescrape Panel */}
            <div role="tabpanel" hidden={detailTab !== 'edit'}>
              {editSub ? (
                <div className="space-y-4">
                  <div className="flex flex-wrap items-end gap-2 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/50 p-3">
                    <div className="w-36">
                      <label className="mb-1 block text-xs text-[var(--color-muted)]">
                        TMDB ID（留空自动）
                      </label>
                      <Input
                        value={rescrapeTMDBId}
                        onChange={(e) => setRescrapeTMDBId(e.target.value)}
                        placeholder="如 209867"
                      />
                    </div>
                    <div className="w-24">
                      <label className="mb-1 block text-xs text-[var(--color-muted)]">季号</label>
                      <Input
                        type="number"
                        min={1}
                        value={rescrapeSeason}
                        onChange={(e) => setRescrapeSeason(e.target.value)}
                      />
                    </div>
                    <Button
                      type="button"
                      variant="outline"
                      onClick={() => rescrapeMutation.mutate()}
                      disabled={rescrapeMutation.isPending}
                    >
                      <Sparkles className="h-4 w-4" />
                      重新刮削 TMDB
                    </Button>
                  </div>

                  <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
                    <div>
                      <label className="mb-1 block text-xs text-[var(--color-muted)]">剧名</label>
                      <Input
                        value={editSub.name}
                        onChange={(e) => setEditSub({ ...editSub, name: e.target.value })}
                      />
                    </div>
                    <div>
                      <label className="mb-1 block text-xs text-[var(--color-muted)]">总集数</label>
                      <Input
                        type="number"
                        min={0}
                        value={editSub.totalEpisodes}
                        onChange={(e) =>
                          setEditSub({
                            ...editSub,
                            totalEpisodes: Number(e.target.value) || 0,
                            manualTotalEpisodes: true,
                          })
                        }
                      />
                    </div>
                    <div>
                      <label className="mb-1 block text-xs text-[var(--color-muted)]">
                        集数偏移（如 -12）
                      </label>
                      <Input
                        type="number"
                        value={editSub.offsetValue}
                        onChange={(e) =>
                          setEditSub({ ...editSub, offsetValue: Number(e.target.value) || 0 })
                        }
                      />
                    </div>
                  </div>

                  <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                    <div>
                      <label className="mb-1 block text-xs text-[var(--color-muted)]">包含规则</label>
                      <Input
                        value={editSub.customInclude}
                        onChange={(e) => setEditSub({ ...editSub, customInclude: e.target.value })}
                      />
                    </div>
                    <div>
                      <label className="mb-1 block text-xs text-[var(--color-muted)]">排除规则</label>
                      <Input
                        value={editSub.customExclude}
                        onChange={(e) => setEditSub({ ...editSub, customExclude: e.target.value })}
                      />
                    </div>
                  </div>

                  <div>
                    <span className="mb-1.5 block text-xs text-[var(--color-muted)]">快捷过滤</span>
                    <div className="flex flex-wrap gap-1.5">
                      {presets.map((p) => {
                        const active = editSub.quickIncludes?.includes(p.key)
                        return (
                          <button
                            key={p.key}
                            type="button"
                            onClick={() =>
                              setEditSub({
                                ...editSub,
                                quickIncludes: togglePreset(editSub.quickIncludes ?? [], p.key),
                              })
                            }
                            className={cn(
                              'rounded-lg border px-2.5 py-1 text-xs',
                              active
                                ? 'border-[var(--color-accent)] bg-[var(--color-accent)] text-white'
                                : 'border-[var(--color-border)] bg-[var(--color-elevated)]',
                            )}
                          >
                            {p.label}
                          </button>
                        )
                      })}
                    </div>
                  </div>

                  <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
                    <div>
                      <label className="mb-1 block text-xs text-[var(--color-muted)]">推送下载器</label>
                      <select
                        value={editSub.downloaderId || ''}
                        onChange={(e) => setEditSub({ ...editSub, downloaderId: e.target.value })}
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
                      <label className="mb-1 block text-xs text-[var(--color-muted)]">保存目录覆盖</label>
                      <Input
                        value={editSub.savePath}
                        onChange={(e) => setEditSub({ ...editSub, savePath: e.target.value })}
                        placeholder="留空用下载器默认"
                      />
                    </div>
                    <div>
                      <label className="mb-1 block text-xs text-[var(--color-muted)]">巡检间隔（分钟）</label>
                      <Input
                        type="number"
                        min={10}
                        value={editSub.intervalMinutes}
                        onChange={(e) =>
                          setEditSub({ ...editSub, intervalMinutes: Number(e.target.value) || 120 })
                        }
                      />
                    </div>
                    <div className="flex items-end pb-2">
                      <label className="flex items-center gap-2 text-xs">
                        <Switch
                          checked={editSub.autoComplete}
                          onCheckedChange={(v) => setEditSub({ ...editSub, autoComplete: v })}
                        />
                        完结自动归档
                      </label>
                    </div>
                  </div>

                  <div className="flex justify-end gap-2 pt-2">
                    <Button
                      type="button"
                      variant="outline"
                      onClick={() =>
                        markEpisodeMutation.mutate({ action: 'reset_failed', episodeKey: '' })
                      }
                    >
                      <SlidersHorizontal className="h-3.5 w-3.5" />
                      重置失败计数
                    </Button>
                    <Button
                      type="button"
                      onClick={() => updateSubMutation.mutate(editSub)}
                      disabled={updateSubMutation.isPending}
                    >
                      保存修改
                    </Button>
                  </div>
                </div>
              ) : null}
            </div>
          </div>
        ) : null}
      </dialog>
    </div>
  )
}
