import { FormEvent, useCallback, useId, useMemo, useRef, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Archive,
  ArrowDown,
  ArrowUp,
  BookmarkPlus,
  CheckCircle2,
  CheckSquare,
  Download,
  ExternalLink,
  Eye,
  Film,
  History,
  Lightbulb,
  LightbulbOff,
  ListChecks,
  Pause,
  Pencil,
  Play,
  Plus,
  RefreshCw,
  RotateCcw,
  Rss,
  Search,
  Settings2,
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
  SubscribeCompletedHistoryItem,
  SubscribeDefaultSettings,
  SubscribeIndexerPreviewItem,
  SubscribeIndexerPreviewResponse,
  SubscribeMissingReport,
  SubscribeQuickPreset,
  SubscribeSearchCandidate,
  apiRequest,
} from '@/lib/api'
import { formatBytes, formatRelativeTime } from '@/lib/format'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { FloatingToastItem, FloatingToastStack } from '@/components/ui/floating-toast'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { cn } from '@/lib/utils'

type SubTab = 'media' | 'completed' | 'rss' | 'history'
type DetailTab = 'base' | 'preview' | 'missing'
type PreviewStatusFilter = 'all' | 'will_download' | 'downloaded' | 'skipped' | 'filtered'

function matchSubgroupLive(title: string, subgroup: string): boolean {
  const sg = subgroup.trim()
  if (!sg) return true
  const lower = title.toLowerCase()
  const parts = sg
    .split(/[|,，、;；]+/)
    .map((p) => p.trim())
    .filter(Boolean)
  if (parts.length === 0) return true
  if (parts.some((p) => lower.includes(p.toLowerCase()))) return true
  try {
    return new RegExp(sg, 'i').test(title)
  } catch {
    return false
  }
}

function matchQuickAndCustomLive(
  title: string,
  sizeBytes: number,
  subgroup: string,
  quickKeys: string[],
  presets: SubscribeQuickPreset[],
  includeRule: string,
  excludeRule: string,
  minSizeMb: number,
  maxSizeMb: number,
): { ok: boolean; reason: string } {
  if (!matchSubgroupLive(title, subgroup)) {
    return { ok: false, reason: `未命中字幕组：${subgroup.trim()}` }
  }
  for (const key of quickKeys) {
    const preset = presets.find((p) => p.key === key)
    if (!preset) continue
    try {
      if (!new RegExp(preset.pattern, 'i').test(title)) {
        return { ok: false, reason: `未命中快捷过滤：${preset.label}` }
      }
    } catch {
      // ignore invalid preset regex
    }
  }
  const inc = includeRule.trim()
  if (inc) {
    try {
      if (!new RegExp(inc, 'i').test(title)) {
        return { ok: false, reason: '未命中自定义包含词' }
      }
    } catch {
      if (!title.toLowerCase().includes(inc.toLowerCase())) {
        return { ok: false, reason: '未命中自定义包含词' }
      }
    }
  }
  const exc = excludeRule.trim()
  if (exc) {
    try {
      if (new RegExp(exc, 'i').test(title)) {
        return { ok: false, reason: '命中自定义排除词' }
      }
    } catch {
      if (title.toLowerCase().includes(exc.toLowerCase())) {
        return { ok: false, reason: '命中自定义排除词' }
      }
    }
  }
  if (sizeBytes > 0) {
    const mb = sizeBytes / (1024 * 1024)
    if (minSizeMb > 0 && mb < minSizeMb) {
      return { ok: false, reason: `体积小于 ${minSizeMb} MB` }
    }
    if (maxSizeMb > 0 && mb > maxSizeMb) {
      return { ok: false, reason: `体积大于 ${maxSizeMb} MB` }
    }
  }
  return { ok: true, reason: '' }
}

function appendSubgroupToken(current: string, token: string): string {
  const clean = token.trim()
  if (!clean) return current
  const parts = current
    .split(/[|,，、;；]+/)
    .map((p) => p.trim())
    .filter(Boolean)
  if (parts.some((p) => p.toLowerCase() === clean.toLowerCase())) {
    return parts.join('|')
  }
  return [...parts, clean].join('|')
}

function SubgroupHistoryPills({
  value,
  history,
  onSelect,
  onRemove,
  onClear,
}: {
  value: string
  history: string[]
  onSelect: (nextValue: string) => void
  onRemove: (token: string) => void
  onClear: () => void
}) {
  if (history.length === 0 && !value.trim()) return null
  const activeTokens = new Set(
    value
      .split(/[|,，、;；]+/)
      .map((p) => p.trim().toLowerCase())
      .filter(Boolean),
  )
  return (
    <div className="mt-1.5 flex flex-wrap items-center gap-1.5">
      {history.length > 0 ? (
        <span className="text-[11px] text-[var(--color-muted)]">常用字幕组：</span>
      ) : null}
      {history.map((sg) => {
        const active = activeTokens.has(sg.toLowerCase())
        return (
          <span
            key={sg}
            className={cn(
              'inline-flex items-center overflow-hidden rounded-full border text-[11px] transition-colors',
              active
                ? 'border-[var(--color-accent)] bg-[var(--color-accent)]/15 text-[var(--color-accent)]'
                : 'border-[var(--color-border)] bg-[var(--color-elevated)] text-[var(--color-text)]',
            )}
          >
            <button
              type="button"
              onClick={() => onSelect(appendSubgroupToken(value, sg))}
              className="cursor-pointer px-2 py-0.5 hover:bg-[var(--color-accent)]/10"
              title={`点击填入或追加「${sg}」`}
            >
              {sg}
            </button>
            <button
              type="button"
              onClick={() => onRemove(sg)}
              aria-label={`从常用中移除 ${sg}`}
              title="从常用胶囊中移除"
              className="cursor-pointer border-l border-current/15 px-1.5 py-0.5 opacity-60 hover:bg-rose-500/15 hover:text-rose-500 hover:opacity-100"
            >
              <X className="h-2.5 w-2.5" />
            </button>
          </span>
        )
      })}
      {value.trim() ? (
        <button
          type="button"
          onClick={onClear}
          className="cursor-pointer text-[11px] text-[var(--color-muted)] hover:text-rose-500 hover:underline"
        >
          清空
        </button>
      ) : null}
    </div>
  )
}

export function SubscribePage() {
  const qc = useQueryClient()
  const [tab, setTab] = useState<SubTab>('media')
  const [mediaFilter, setMediaFilter] = useState<'all' | 'movie' | 'tv'>('all')
  const [showHidden, setShowHidden] = useState(false)
  const [batchMode, setBatchMode] = useState(false)
  const [selectedIds, setSelectedIds] = useState<number[]>([])
  const [toasts, setToasts] = useState<FloatingToastItem[]>([])
  const toastIdRef = useRef(1)

  // Add Media Subscription Dialog
  const addDlgRef = useRef<HTMLDialogElement>(null)
  const addTitleId = useId()
  const [addForm, setAddForm] = useState({
    mediaType: 'tv' as 'movie' | 'tv',
    name: '',
    year: '',
    tmdbId: 0,
    season: 1,
    startEpisode: 1,
    totalEpisodesInput: '',
    keyword: '',
    subgroup: '',
    quickIncludes: [] as string[],
    includeRule: '',
    excludeRule: '',
    minSizeMb: 0,
    maxSizeMb: 0,
    savePath: '',
    downloaderId: '',
    overEdition: false,
    enabled: true,
    autoComplete: true,
    intervalMinutes: 120,
    note: '',
  })
  const [searchResults, setSearchResults] = useState<SubscribeSearchCandidate[] | null>(null)

  // Global Defaults Dialog
  const defaultsDlgRef = useRef<HTMLDialogElement>(null)
  const defaultsTitleId = useId()
  const [defaultsForm, setDefaultsForm] = useState<SubscribeDefaultSettings>({
    defaultEnableDownload: true,
    globalIntervalEnable: false,
    intervalMinutes: 120,
    autoComplete: true,
    defaultDownloaderId: '',
    defaultSavePath: '',
    defaultQuickIncludes: [],
    defaultSubgroup: '',
    recentSubgroups: [],
    defaultIncludeRule: '',
    defaultExcludeRule: '',
  })

  // 3-Tab Detail / Filter / Episodes Dialog
  const detailDlgRef = useRef<HTMLDialogElement>(null)
  const detailTitleId = useId()
  const [activeSub, setActiveSub] = useState<MediaSubscription | null>(null)
  const [editSub, setEditSub] = useState<MediaSubscription | null>(null)
  const [detailTab, setDetailTab] = useState<DetailTab>('base')
  const [previewFilter, setPreviewFilter] = useState<PreviewStatusFilter>('all')
  const [previewSortOrder, setPreviewSortOrder] = useState<'asc' | 'desc'>('asc')
  const [selectedPreviewSites, setSelectedPreviewSites] = useState<string[]>([])
  const [previewForceTick, setPreviewForceTick] = useState(0)
  const [inspectSeason, setInspectSeason] = useState<number>(1)

  // Dedicated Generic RSS Resource Browser Dialog
  const rssBrowseDlgRef = useRef<HTMLDialogElement>(null)
  const rssBrowseTitleId = useId()
  const [browsingRssTask, setBrowsingRssTask] = useState<RSSTask | null>(null)
  const [rssBrowseSearch, setRssBrowseSearch] = useState('')
  const [rssBrowseFilter, setRssBrowseFilter] = useState<'all' | 'match' | 'processed' | 'excluded'>('all')
  const [rssBrowseSort, setRssBrowseSort] = useState<'newest' | 'oldest'>('newest')

  // Add/Edit Custom RSS Task dialog
  const rssDlgRef = useRef<HTMLDialogElement>(null)
  const rssTitleId = useId()
  const [rssForm, setRssForm] = useState<Partial<RSSTask>>({
    id: 0,
    name: '',
    rssUrl: '',
    format: 'xml',
    mode: 'N',
    recognizeEnabled: false,
    includeRule: '',
    excludeRule: '',
    minSizeMb: 0,
    maxSizeMb: 0,
    intervalMinutes: 120,
    savePath: '',
    useProxy: false,
    enabled: true,
    notifyEnabled: true,
    notifyIntervalDays: 1,
  })
  const [rssPreview, setRssPreview] = useState<RSSPreviewItem[] | null>(null)

  const subsQuery = useQuery({
    queryKey: ['subscribe-items'],
    queryFn: () => apiRequest<{ items: MediaSubscription[] }>('/api/subscribe/items'),
  })
  const presetsQuery = useQuery({
    queryKey: ['subscribe-presets'],
    queryFn: () => apiRequest<{ items: SubscribeQuickPreset[] }>('/api/subscribe/presets'),
    staleTime: 60 * 60 * 1000,
  })
  const defaultsQuery = useQuery({
    queryKey: ['subscribe-defaults'],
    queryFn: () => apiRequest<SubscribeDefaultSettings>('/api/subscribe/defaults'),
  })
  const dlSettingsQuery = useQuery({
    queryKey: ['settings-downloaders'],
    queryFn: () => apiRequest<MultiDownloadersResponse>('/api/settings/downloaders'),
  })
  const completedHistoryQuery = useQuery({
    queryKey: ['subscribe-completed-history'],
    queryFn: () => apiRequest<{ items: SubscribeCompletedHistoryItem[] }>('/api/subscribe/history'),
    enabled: tab === 'completed',
  })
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

  const previewQuery = useQuery({
    queryKey: ['subscribe-preview', activeSub?.id, previewForceTick],
    queryFn: () =>
      apiRequest<SubscribeIndexerPreviewResponse>(`/api/subscribe/items/${activeSub?.id}/preview`, {
        method: 'POST',
        body: JSON.stringify({ force: previewForceTick > 0 }),
      }),
    enabled: Boolean(activeSub?.id) && detailTab === 'preview',
    staleTime: 10 * 60 * 1000,
  })

  const missingQuery = useQuery({
    queryKey: ['subscribe-missing', activeSub?.id, inspectSeason],
    queryFn: () =>
      apiRequest<SubscribeMissingReport>(
        `/api/subscribe/items/${activeSub?.id}/missing?season=${inspectSeason}`,
      ),
    enabled: Boolean(activeSub?.id) && activeSub?.mediaType === 'tv' && detailTab === 'missing',
    staleTime: 5 * 60 * 1000,
  })

  const presets = presetsQuery.data?.items ?? []
  const defaults = defaultsQuery.data
  const recentSubgroups = defaults?.recentSubgroups ?? []
  const dlClients = dlSettingsQuery.data?.clients || []

  const dismissToast = useCallback((id: number) => {
    setToasts((prev) => prev.filter((t) => t.id !== id))
  }, [])

  function pushToast(type: 'success' | 'error', message: string) {
    const id = toastIdRef.current++
    setToasts((prev) => [...prev.slice(-2), { id, type, message }])
  }

  function flash(msg: string) {
    pushToast('success', msg)
  }

  function flashErr(err: unknown) {
    pushToast('error', err instanceof Error ? err.message : '操作失败')
  }

  const removeRecentSubgroupMutation = useMutation({
    mutationFn: (token: string) => {
      const base: SubscribeDefaultSettings = defaults ?? defaultsForm
      const nextRecent = (base.recentSubgroups ?? []).filter(
        (s) => s.toLowerCase() !== token.toLowerCase(),
      )
      return apiRequest<SubscribeDefaultSettings>('/api/subscribe/defaults', {
        method: 'PUT',
        body: JSON.stringify({
          ...base,
          recentSubgroups: nextRecent,
        }),
      })
    },
    onSuccess: (saved) => {
      qc.setQueryData(['subscribe-defaults'], saved)
      setDefaultsForm((prev) => ({ ...prev, recentSubgroups: saved.recentSubgroups ?? [] }))
    },
  })

  function syncUpdatedSub(updated: MediaSubscription, keepFilterInputs = false) {
    if (updated.archived) {
      detailDlgRef.current?.close()
      setActiveSub(null)
      setEditSub(null)
      void qc.invalidateQueries({ queryKey: ['subscribe-items'] })
      void qc.invalidateQueries({ queryKey: ['subscribe-completed-history'] })
      void qc.invalidateQueries({ queryKey: ['subscribe-calendar'] })
      void qc.invalidateQueries({ queryKey: ['subscribe-missing'] })
      return
    }
    setActiveSub(updated)
    setEditSub((prev) =>
      keepFilterInputs && prev
        ? {
            ...updated,
            subgroup: prev.subgroup,
            quickIncludes: prev.quickIncludes,
            includeRule: prev.includeRule,
            excludeRule: prev.excludeRule,
            minSizeMb: prev.minSizeMb,
            maxSizeMb: prev.maxSizeMb,
          }
        : { ...updated },
    )
    void qc.invalidateQueries({ queryKey: ['subscribe-items'] })
    void qc.invalidateQueries({ queryKey: ['subscribe-calendar'] })
    void qc.invalidateQueries({ queryKey: ['subscribe-missing'] })
  }

  const searchTMDBMutation = useMutation({
    mutationFn: () =>
      apiRequest<{ items: SubscribeSearchCandidate[] }>(
        `/api/subscribe/search?q=${encodeURIComponent(addForm.name)}&type=${addForm.mediaType}`,
      ),
    onSuccess: (res) => setSearchResults(res.items),
    onError: flashErr,
  })

  const createSubMutation = useMutation({
    mutationFn: () => {
      const rawTotal = addForm.totalEpisodesInput.trim()
      const hasExplicitTotal = rawTotal !== ''
      const parsedTotal = hasExplicitTotal ? Math.max(0, Number(rawTotal) || 0) : 0
      const { totalEpisodesInput: _unused, ...rest } = addForm
      void _unused
      return apiRequest<MediaSubscription>('/api/subscribe/items', {
        method: 'POST',
        body: JSON.stringify({
          ...rest,
          startEpisode: Math.max(1, addForm.startEpisode || 1),
          totalEpisodes: parsedTotal,
          manualTotalOverride: hasExplicitTotal ? true : false,
          enabledOverride: addForm.enabled,
          autoCompleteOverride: addForm.autoComplete,
        }),
      })
    },
    onSuccess: (saved) => {
      void qc.invalidateQueries({ queryKey: ['subscribe-items'] })
      void qc.invalidateQueries({ queryKey: ['subscribe-calendar'] })
      void qc.invalidateQueries({ queryKey: ['subscribe-completed-history'] })
      void qc.invalidateQueries({ queryKey: ['subscribe-defaults'] })
      addDlgRef.current?.close()
      flash(`已添加订阅《${saved.name}》`)
    },
    onError: flashErr,
  })

  const saveEditSubMutation = useMutation({
    mutationFn: async (opts: { closeOnDone: boolean; label?: string }) => {
      if (!editSub) throw new Error('无待保存数据')
      const saved = await apiRequest<MediaSubscription>(`/api/subscribe/items/${editSub.id}`, {
        method: 'PUT',
        body: JSON.stringify({
          ...editSub,
          enabledOverride: editSub.enabled,
          autoCompleteOverride: editSub.autoComplete,
        }),
      })
      return { saved, closeOnDone: opts.closeOnDone, label: opts.label }
    },
    onSuccess: ({ saved, closeOnDone, label }) => {
      syncUpdatedSub(saved)
      void qc.invalidateQueries({ queryKey: ['subscribe-defaults'] })
      if (saved.archived) {
        flash(`《${saved.name}》已集齐并自动归档至「完结历史」`)
        return
      }
      if (closeOnDone) {
        detailDlgRef.current?.close()
      }
      flash(`已保存《${saved.name}》${label || '配置'}`)
    },
    onError: flashErr,
  })

  const toggleSubModeMutation = useMutation({
    mutationFn: (item: MediaSubscription) =>
      apiRequest<MediaSubscription>(`/api/subscribe/items/${item.id}`, {
        method: 'PUT',
        body: JSON.stringify({
          ...item,
          enabled: !item.enabled,
          enabledOverride: !item.enabled,
          state: !item.enabled ? 'active' : 'paused',
        }),
      }),
    onSuccess: (saved) => {
      void qc.invalidateQueries({ queryKey: ['subscribe-items'] })
      void qc.invalidateQueries({ queryKey: ['subscribe-completed-history'] })
      void qc.invalidateQueries({ queryKey: ['subscribe-calendar'] })
      if (saved.archived) {
        flash(`《${saved.name}》已集齐并自动归档至「完结历史」`)
        return
      }
      flash(`《${saved.name}》已切换为「${saved.enabled ? '订阅和下载' : '仅订阅'}」`)
    },
    onError: flashErr,
  })

  const checkSubMutation = useMutation({
    mutationFn: (id: number) =>
      apiRequest<MediaSubscription>(`/api/subscribe/items/${id}/check`, { method: 'POST' }),
    onSuccess: (res) => {
      void qc.invalidateQueries({ queryKey: ['subscribe-items'] })
      void qc.invalidateQueries({ queryKey: ['subscribe-completed-history'] })
      void qc.invalidateQueries({ queryKey: ['subscribe-calendar'] })
      flash(
        res.archived
          ? `《${res.name}》已集齐并自动归档至「完结历史」`
          : res.state === 'completed'
            ? `《${res.name}》已集齐并完成检查`
            : `已刷新《${res.name}》媒体库与缺集状态`,
      )
    },
    onError: flashErr,
  })

  const deleteSubMutation = useMutation({
    mutationFn: (id: number) => apiRequest(`/api/subscribe/items/${id}`, { method: 'DELETE' }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['subscribe-items'] })
      void qc.invalidateQueries({ queryKey: ['subscribe-calendar'] })
      flash('已删除订阅条目')
    },
    onError: flashErr,
  })

  const batchMutation = useMutation({
    mutationFn: (action: string) =>
      apiRequest<{ ok: boolean; affected: number }>('/api/subscribe/items/batch', {
        method: 'POST',
        body: JSON.stringify({ ids: selectedIds, action }),
      }),
    onSuccess: (res, action) => {
      void qc.invalidateQueries({ queryKey: ['subscribe-items'] })
      void qc.invalidateQueries({ queryKey: ['subscribe-calendar'] })
      void qc.invalidateQueries({ queryKey: ['subscribe-completed-history'] })
      setSelectedIds([])
      if (action === 'delete') setBatchMode(false)
      flash(`批量操作已完成（共处理 ${res.affected} 项）`)
    },
    onError: flashErr,
  })

  const saveDefaultsMutation = useMutation({
    mutationFn: () =>
      apiRequest<SubscribeDefaultSettings>('/api/subscribe/defaults', {
        method: 'PUT',
        body: JSON.stringify(defaultsForm),
      }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['subscribe-defaults'] })
      defaultsDlgRef.current?.close()
      flash('影视订阅全局设置已保存')
    },
    onError: flashErr,
  })

  const downloadPreviewItemMutation = useMutation({
    mutationFn: (item: SubscribeIndexerPreviewItem) => {
      if (!activeSub) throw new Error('无活动订阅')
      return apiRequest<{ ok: boolean; subscription: MediaSubscription }>(
        `/api/subscribe/items/${activeSub.id}/download`,
        {
          method: 'POST',
          body: JSON.stringify({
            enclosure: item.enclosure,
            title: item.title,
            siteName: item.siteName || '',
            sizeBytes: item.sizeBytes,
          }),
        },
      )
    },
    onSuccess: (res, item) => {
      if (res.subscription) {
        syncUpdatedSub(res.subscription, true)
      }
      void qc.invalidateQueries({ queryKey: ['rss-history'] })
      if (res.subscription?.archived) {
        flash(`已推送下载，《${res.subscription.name}》已集齐并自动归档至「完结历史」`)
        return
      }
      flash(`已推送下载：${item.title}`)
    },
    onError: flashErr,
  })

  const markEpisodeMutation = useMutation({
    mutationFn: (payload: { action: string; episode?: number }) => {
      if (!activeSub) throw new Error('无活动订阅')
      return apiRequest<{ ok: boolean; subscription: MediaSubscription }>(
        `/api/subscribe/items/${activeSub.id}/mark`,
        {
          method: 'POST',
          body: JSON.stringify({ action: payload.action, episode: payload.episode ?? 0 }),
        },
      )
    },
    onSuccess: (res) => {
      if (res.subscription) {
        syncUpdatedSub(res.subscription, true)
      }
      if (res.subscription?.archived) {
        flash(`《${res.subscription.name}》已集齐并自动归档至「完结历史」`)
        return
      }
      flash('分集下载状态已更新')
    },
    onError: flashErr,
  })

  const setSubSeasonMutation = useMutation({
    mutationFn: (seasonNum: number) => {
      if (!activeSub) throw new Error('无活动订阅')
      return apiRequest<MediaSubscription>(`/api/subscribe/items/${activeSub.id}`, {
        method: 'PUT',
        body: JSON.stringify({
          ...activeSub,
          season: seasonNum,
          startEpisode: 0,
          totalEpisodes: 0,
          manualTotalOverride: false,
          enabledOverride: activeSub.enabled,
          autoCompleteOverride: activeSub.autoComplete,
        }),
      })
    },
    onSuccess: (saved) => {
      setInspectSeason(saved.season || 1)
      syncUpdatedSub(saved)
      void qc.invalidateQueries({ queryKey: ['subscribe-preview', saved.id] })
      const epInfo =
        (saved.startEpisode ?? 1) > 1
          ? `起始第 ${saved.startEpisode} 集 / 共 ${saved.totalEpisodes} 集`
          : `共 ${saved.totalEpisodes} 集`
      flash(`已将当前订阅季切换为第 ${saved.season} 季（${epInfo}）`)
    },
    onError: flashErr,
  })

  const resubscribeHistoryMutation = useMutation({
    mutationFn: (id: number) =>
      apiRequest<MediaSubscription>(`/api/subscribe/history/${id}/resubscribe`, { method: 'POST' }),
    onSuccess: (saved) => {
      void qc.invalidateQueries({ queryKey: ['subscribe-items'] })
      void qc.invalidateQueries({ queryKey: ['subscribe-completed-history'] })
      void qc.invalidateQueries({ queryKey: ['subscribe-calendar'] })
      flash(`已重新订阅《${saved.name}》`)
    },
    onError: flashErr,
  })

  const deleteCompletedHistoryMutation = useMutation({
    mutationFn: (id: number) => apiRequest(`/api/subscribe/history/${id}`, { method: 'DELETE' }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['subscribe-completed-history'] })
      flash('已删除完结历史记录')
    },
    onError: flashErr,
  })

  // Custom RSS Task mutations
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

  const rssBrowseQuery = useQuery({
    queryKey: ['rss-task-browse', browsingRssTask?.id],
    enabled: Boolean(browsingRssTask?.id),
    staleTime: 60_000,
    queryFn: () =>
      apiRequest<{ items: RSSPreviewItem[]; task?: RSSTask }>(
        `/api/rss/tasks/${browsingRssTask!.id}/preview?skipRecognize=1`,
        { method: 'POST' },
      ),
  })

  const rssBrowseDownloadMutation = useMutation({
    mutationFn: (it: RSSPreviewItem) => {
      if (!browsingRssTask) throw new Error('未选择 RSS 任务')
      return apiRequest<{ ok: boolean; message: string }>(
        `/api/rss/tasks/${browsingRssTask.id}/download`,
        {
          method: 'POST',
          body: JSON.stringify({
            title: it.title,
            enclosure: it.enclosure,
            link: it.link,
            sizeBytes: it.sizeBytes,
          }),
        },
      )
    },
    onSuccess: (_res, it) => {
      if (browsingRssTask) {
        qc.setQueryData<{ items: RSSPreviewItem[]; task?: RSSTask }>(
          ['rss-task-browse', browsingRssTask.id],
          (old) =>
            old
              ? {
                  ...old,
                  items: old.items.map((x) =>
                    x.enclosure === it.enclosure && x.title === it.title
                      ? { ...x, processed: true }
                      : x,
                  ),
                }
              : old,
        )
      }
      void qc.invalidateQueries({ queryKey: ['rss-history'] })
      flash(`已推送《${it.title}》到下载器`)
    },
    onError: flashErr,
  })

  function openBrowseRssTask(task: RSSTask) {
    setBrowsingRssTask(task)
    setRssBrowseSearch('')
    setRssBrowseFilter('all')
    setRssBrowseSort('newest')
    rssBrowseDlgRef.current?.showModal()
  }

  function openAddMedia() {
    setAddForm({
      mediaType: 'tv',
      name: '',
      year: '',
      tmdbId: 0,
      season: 1,
      startEpisode: 1,
      totalEpisodesInput: '',
      keyword: '',
      subgroup: defaults?.defaultSubgroup || '',
      quickIncludes: defaults?.defaultQuickIncludes ? [...defaults.defaultQuickIncludes] : [],
      includeRule: defaults?.defaultIncludeRule || '',
      excludeRule: defaults?.defaultExcludeRule || '',
      minSizeMb: 0,
      maxSizeMb: 0,
      savePath: defaults?.defaultSavePath || '',
      downloaderId: defaults?.defaultDownloaderId || '',
      overEdition: false,
      enabled: defaults?.defaultEnableDownload ?? true,
      autoComplete: defaults?.autoComplete ?? true,
      intervalMinutes: defaults?.intervalMinutes || 120,
      note: '',
    })
    setSearchResults(null)
    addDlgRef.current?.showModal()
  }

  function openDefaults() {
    if (defaults) {
      setDefaultsForm({
        ...defaults,
        defaultSubgroup: defaults.defaultSubgroup || '',
        recentSubgroups: defaults.recentSubgroups ? [...defaults.recentSubgroups] : [],
        defaultQuickIncludes: defaults.defaultQuickIncludes ? [...defaults.defaultQuickIncludes] : [],
      })
    }
    defaultsDlgRef.current?.showModal()
  }

  function openDetail(item: MediaSubscription, initialTab: DetailTab = 'base') {
    setActiveSub(item)
    setEditSub({
      ...item,
      startEpisode: Math.max(1, item.startEpisode || 1),
      quickIncludes: item.quickIncludes ? [...item.quickIncludes] : [],
    })
    setDetailTab(initialTab)
    setPreviewFilter('all')
    setPreviewSortOrder('asc')
    setSelectedPreviewSites([])
    setPreviewForceTick(0)
    setInspectSeason(item.season || 1)
    detailDlgRef.current?.showModal()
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
        mode: 'N',
        recognizeEnabled: false,
        includeRule: '',
        excludeRule: '',
        minSizeMb: 0,
        maxSizeMb: 0,
        intervalMinutes: 120,
        savePath: '',
        useProxy: false,
        enabled: true,
        notifyEnabled: true,
        notifyIntervalDays: 1,
      })
    }
    rssDlgRef.current?.showModal()
  }

  const allSubs = subsQuery.data?.items ?? []
  const hiddenCount = allSubs.filter((s) => s.hidden).length
  const visibleSubs = allSubs.filter((s) => (showHidden ? true : !s.hidden))
  const filteredSubs =
    mediaFilter === 'all' ? visibleSubs : visibleSubs.filter((s) => s.mediaType === mediaFilter)

  const completedHistory = completedHistoryQuery.data?.items ?? []
  const tasks = tasksQuery.data?.items ?? []
  const history = historyQuery.data?.items ?? []

  // Live re-evaluated indexer preview items using unsaved editSub filters & latest activeSub downloaded state
  const livePreviewItems = useMemo(() => {
    const raw = previewQuery.data?.items ?? []
    if (!activeSub || !editSub) return raw
    const dlEncSet = new Set(activeSub.downloadedEnclosures ?? [])
    const dlEpSet = new Set(activeSub.downloadedEpisodes ?? [])
    const lackSet = new Set(activeSub.lackEpisodes ?? [])

    return raw.map((it): SubscribeIndexerPreviewItem => {
      const rule = matchQuickAndCustomLive(
        it.title,
        it.sizeBytes,
        editSub.subgroup ?? '',
        editSub.quickIncludes ?? [],
        presets,
        editSub.includeRule ?? '',
        editSub.excludeRule ?? '',
        editSub.minSizeMb ?? 0,
        editSub.maxSizeMb ?? 0,
      )
      const isDl =
        it.downloaded ||
        dlEncSet.has(it.enclosure) ||
        (activeSub.mediaType === 'tv' && it.episodes?.length === 1 && dlEpSet.has(it.episodes[0]))

      const startEp = Math.max(1, editSub.startEpisode || 1)
      const eps = it.episodes ?? []
      const allBelowStart =
        activeSub.mediaType === 'tv' && startEp > 1 && eps.length > 0 && eps.every((e) => e < startEp)

      let status: SubscribeIndexerPreviewItem['status'] = 'will_download'
      let filterReason = rule.reason
      if (isDl) {
        status = 'downloaded'
      } else if (!rule.ok) {
        status = 'filtered'
      } else if (!it.matchedShow) {
        status = 'skipped'
        if (!filterReason) filterReason = '片名或季号不匹配当前订阅'
      } else if (allBelowStart) {
        status = 'skipped'
        filterReason = `低于起始集数（从第 ${startEp} 集起）`
      } else if (
        activeSub.mediaType === 'tv' &&
        eps.length > 0 &&
        !activeSub.overEdition
      ) {
        const needsAny = eps.some(
          (ep) =>
            ep >= startEp &&
            (lackSet.has(ep) || (activeSub.lackEpisodes?.length ?? 0) === 0 || activeSub.totalEpisodes === 0),
        )
        if (!needsAny) {
          status = 'skipped'
          filterReason = '该集已在库或已推送'
        }
      }
      return {
        ...it,
        downloaded: isDl,
        filterMatch: rule.ok,
        filterReason,
        status,
      }
    })
  }, [previewQuery.data?.items, activeSub, editSub, presets])

  const previewSiteCounts = useMemo(() => {
    const map = new Map<string, number>()
    for (const it of livePreviewItems) {
      const site = (it.siteName || '未知站点').trim()
      map.set(site, (map.get(site) ?? 0) + 1)
    }
    return Array.from(map.entries())
      .map(([site, count]) => ({ site, count }))
      .sort((a, b) => b.count - a.count || a.site.localeCompare(b.site))
  }, [livePreviewItems])

  const siteFilteredPreviewItems = useMemo(() => {
    if (selectedPreviewSites.length === 0) return livePreviewItems
    const allowed = new Set(selectedPreviewSites)
    return livePreviewItems.filter((it) => allowed.has((it.siteName || '未知站点').trim()))
  }, [livePreviewItems, selectedPreviewSites])

  const previewCounts = useMemo(() => {
    const counts = { will_download: 0, downloaded: 0, skipped: 0, filtered: 0 }
    for (const it of siteFilteredPreviewItems) {
      counts[it.status]++
    }
    return counts
  }, [siteFilteredPreviewItems])

  const shownPreviewItems = useMemo(() => {
    const base =
      previewFilter === 'all'
        ? siteFilteredPreviewItems
        : siteFilteredPreviewItems.filter((it) => it.status === previewFilter)
    const groupOrder: Record<SubscribeIndexerPreviewItem['status'], number> = {
      will_download: 0,
      downloaded: 1,
      skipped: 2,
      filtered: 3,
    }
    const dir = previewSortOrder === 'asc' ? 1 : -1
    return base
      .map((it, idx) => ({ it, idx }))
      .sort((a, b) => {
        if (groupOrder[a.it.status] !== groupOrder[b.it.status]) {
          return groupOrder[a.it.status] - groupOrder[b.it.status]
        }
        if (activeSub?.mediaType === 'tv') {
          const epA = a.it.episodes && a.it.episodes.length > 0 ? a.it.episodes[0] : 999999
          const epB = b.it.episodes && b.it.episodes.length > 0 ? b.it.episodes[0] : 999999
          if (epA !== epB) return (epA - epB) * dir
        }
        return (a.idx - b.idx) * dir
      })
      .map((x) => x.it)
  }, [siteFilteredPreviewItems, previewFilter, previewSortOrder, activeSub?.mediaType])

  const rssBrowseItems = useMemo(() => {
    const raw = rssBrowseQuery.data?.items ?? []
    const q = rssBrowseSearch.trim().toLowerCase()
    const filtered = raw.filter((it) => {
      if (q && !it.title.toLowerCase().includes(q)) return false
      if (rssBrowseFilter === 'processed') return it.processed
      if (rssBrowseFilter === 'match') return it.filterMatch && !it.processed
      if (rssBrowseFilter === 'excluded') return !it.filterMatch && !it.processed
      return true
    })
    return rssBrowseSort === 'newest' ? filtered : [...filtered].reverse()
  }, [rssBrowseQuery.data?.items, rssBrowseSearch, rssBrowseFilter, rssBrowseSort])

  const rssBrowseCounts = useMemo(() => {
    const raw = rssBrowseQuery.data?.items ?? []
    let match = 0
    let processed = 0
    let excluded = 0
    for (const it of raw) {
      if (it.processed) processed++
      else if (it.filterMatch) match++
      else excluded++
    }
    return { total: raw.length, match, processed, excluded }
  }, [rssBrowseQuery.data?.items])

  const toggleSelect = (id: number) => {
    setSelectedIds((prev) => (prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]))
  }

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-2xl font-bold tracking-tight">影视订阅与通用 RSS</h1>
          <p className="text-sm text-[var(--color-muted)]">
            支持仅订阅 / 订阅和下载双模式、内建索引器预览与手动下载、TMDB 分集状态与自动完结归档
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button variant="outline" size="sm" onClick={openDefaults}>
            <Settings2 className="h-4 w-4" />
            全局设置
          </Button>
          <Button
            variant={batchMode ? 'default' : 'outline'}
            size="sm"
            onClick={() => {
              setBatchMode((v) => !v)
              setSelectedIds([])
            }}
          >
            <CheckSquare className="h-4 w-4" />
            {batchMode ? '退出批量' : '批量选择'}
          </Button>
          <Button variant="outline" size="sm" onClick={() => openAddTask()}>
            <Rss className="h-4 w-4" />
            添加 RSS 任务
          </Button>
          <Button size="sm" onClick={openAddMedia}>
            <Plus className="h-4 w-4" />
            添加订阅
          </Button>
          <button
            type="button"
            onClick={() => setShowHidden((v) => !v)}
            aria-label={showHidden ? '隐藏已隐藏的订阅' : '显示已隐藏的订阅'}
            title={
              showHidden
                ? `已点亮：正在显示隐藏订阅（共 ${hiddenCount} 项），点击关闭`
                : `显示被隐藏的订阅（当前隐藏 ${hiddenCount} 项）`
            }
            className={cn(
              'inline-flex h-8 w-8 items-center justify-center rounded-xl border transition-colors cursor-pointer',
              showHidden
                ? 'border-amber-400 bg-amber-400 text-slate-950 shadow-sm hover:bg-amber-300'
                : 'border-[var(--color-border)] bg-[var(--color-surface)] text-[var(--color-muted)] hover:border-amber-400/70 hover:text-amber-500',
            )}
          >
            {showHidden ? <Lightbulb className="h-4 w-4" /> : <LightbulbOff className="h-4 w-4" />}
          </button>
        </div>
      </div>

      <FloatingToastStack items={toasts} onDismiss={dismissToast} />

      {batchMode && tab === 'media' ? (
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-2xl border border-[var(--color-accent)]/40 bg-[var(--color-accent)]/10 px-4 py-2.5 text-xs">
          <div className="flex items-center gap-2">
            <span className="font-semibold">已选 {selectedIds.length} 项</span>
            <Button
              size="sm"
              variant="outline"
              onClick={() =>
                setSelectedIds(
                  selectedIds.length === filteredSubs.length ? [] : filteredSubs.map((s) => s.id),
                )
              }
            >
              {selectedIds.length === filteredSubs.length ? '取消全选' : '全选当前'}
            </Button>
          </div>
          <div className="flex flex-wrap items-center gap-1.5">
            <Button
              size="sm"
              variant="outline"
              disabled={selectedIds.length === 0 || batchMutation.isPending}
              onClick={() => batchMutation.mutate('enable')}
            >
              开下载
            </Button>
            <Button
              size="sm"
              variant="outline"
              disabled={selectedIds.length === 0 || batchMutation.isPending}
              onClick={() => batchMutation.mutate('disable')}
            >
              仅订阅
            </Button>
            <Button
              size="sm"
              variant="outline"
              disabled={selectedIds.length === 0 || batchMutation.isPending}
              onClick={() => batchMutation.mutate('hide')}
            >
              隐藏
            </Button>
            <Button
              size="sm"
              variant="outline"
              disabled={selectedIds.length === 0 || batchMutation.isPending}
              onClick={() => batchMutation.mutate('unhide')}
            >
              取消隐藏
            </Button>
            <Button
              size="sm"
              variant="outline"
              disabled={selectedIds.length === 0 || batchMutation.isPending}
              onClick={() => batchMutation.mutate('check')}
            >
              批量检查
            </Button>
            <Button
              size="sm"
              variant="outline"
              disabled={selectedIds.length === 0 || batchMutation.isPending}
              onClick={() => batchMutation.mutate('delete')}
              className="text-rose-500 hover:border-rose-500"
            >
              批量删除
            </Button>
          </div>
        </div>
      ) : null}

      <div
        role="tablist"
        aria-label="订阅管理视图"
        className="grid grid-cols-2 gap-1.5 sm:flex sm:flex-wrap sm:gap-2"
      >
        <button
          type="button"
          role="tab"
          aria-selected={tab === 'media'}
          onClick={() => setTab('media')}
          className={cn(
            'inline-flex min-w-0 cursor-pointer items-center justify-center gap-1.5 rounded-xl border px-3 py-2 text-xs font-medium transition-colors sm:justify-start sm:px-3.5 sm:text-sm',
            tab === 'media'
              ? 'border-[var(--color-accent)] bg-[var(--color-accent)]/12 text-[var(--color-accent)]'
              : 'border-[var(--color-border)] bg-[var(--color-surface)] text-[var(--color-muted)] hover:text-[var(--color-text)]',
          )}
        >
          <BookmarkPlus className="h-4 w-4 shrink-0" />
          <span className="truncate">影视订阅 ({visibleSubs.length})</span>
        </button>
        <button
          type="button"
          role="tab"
          aria-selected={tab === 'completed'}
          onClick={() => setTab('completed')}
          className={cn(
            'inline-flex min-w-0 cursor-pointer items-center justify-center gap-1.5 rounded-xl border px-3 py-2 text-xs font-medium transition-colors sm:justify-start sm:px-3.5 sm:text-sm',
            tab === 'completed'
              ? 'border-[var(--color-accent)] bg-[var(--color-accent)]/12 text-[var(--color-accent)]'
              : 'border-[var(--color-border)] bg-[var(--color-surface)] text-[var(--color-muted)] hover:text-[var(--color-text)]',
          )}
        >
          <Archive className="h-4 w-4 shrink-0" />
          <span className="truncate">完结历史</span>
        </button>
        <button
          type="button"
          role="tab"
          aria-selected={tab === 'rss'}
          onClick={() => setTab('rss')}
          className={cn(
            'inline-flex min-w-0 cursor-pointer items-center justify-center gap-1.5 rounded-xl border px-3 py-2 text-xs font-medium transition-colors sm:justify-start sm:px-3.5 sm:text-sm',
            tab === 'rss'
              ? 'border-[var(--color-accent)] bg-[var(--color-accent)]/12 text-[var(--color-accent)]'
              : 'border-[var(--color-border)] bg-[var(--color-surface)] text-[var(--color-muted)] hover:text-[var(--color-text)]',
          )}
        >
          <Rss className="h-4 w-4 shrink-0" />
          <span className="truncate">通用 RSS 任务</span>
        </button>
        <button
          type="button"
          role="tab"
          aria-selected={tab === 'history'}
          onClick={() => setTab('history')}
          className={cn(
            'inline-flex min-w-0 cursor-pointer items-center justify-center gap-1.5 rounded-xl border px-3 py-2 text-xs font-medium transition-colors sm:justify-start sm:px-3.5 sm:text-sm',
            tab === 'history'
              ? 'border-[var(--color-accent)] bg-[var(--color-accent)]/12 text-[var(--color-accent)]'
              : 'border-[var(--color-border)] bg-[var(--color-surface)] text-[var(--color-muted)] hover:text-[var(--color-text)]',
          )}
        >
          <History className="h-4 w-4 shrink-0" />
          <span className="truncate">RSS 推送历史</span>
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
              const checked = selectedIds.includes(item.id)
              return (
                <article
                  key={item.id}
                  className={cn(
                    'media-card flex gap-4 rounded-2xl border bg-[var(--color-surface)] p-4 transition-colors',
                    checked
                      ? 'border-[var(--color-accent)] bg-[var(--color-accent)]/5'
                      : 'border-[var(--color-border)]',
                  )}
                >
                  <div className="relative w-24 shrink-0">
                    {batchMode ? (
                      <input
                        type="checkbox"
                        checked={checked}
                        onChange={() => toggleSelect(item.id)}
                        aria-label={`选择 ${item.name}`}
                        className="absolute top-1.5 left-1.5 z-10 h-4 w-4 cursor-pointer accent-[var(--color-accent)]"
                      />
                    ) : null}
                    <button
                      type="button"
                      onClick={() => (batchMode ? toggleSelect(item.id) : openDetail(item, 'base'))}
                      className="block w-full cursor-pointer text-left"
                    >
                      {item.posterUrl ? (
                        <img
                          src={item.posterUrl}
                          alt={item.name}
                          className={cn(
                            'aspect-[2/3] w-full rounded-xl bg-[var(--color-elevated)] object-cover transition-all',
                            !item.enabled && item.state !== 'completed' && 'grayscale opacity-75',
                          )}
                          loading="lazy"
                        />
                      ) : (
                        <div
                          className={cn(
                            'flex aspect-[2/3] w-full items-center justify-center rounded-xl bg-[var(--color-elevated)] text-xs text-[var(--color-muted)] transition-all',
                            !item.enabled && item.state !== 'completed' && 'grayscale opacity-75',
                          )}
                        >
                          {item.mediaType === 'movie' ? (
                            <Film className="h-6 w-6" />
                          ) : (
                            <Tv className="h-6 w-6" />
                          )}
                        </div>
                      )}
                    </button>
                  </div>

                  <div className="flex min-w-0 flex-1 flex-col justify-between gap-2">
                    <div>
                      <button
                        type="button"
                        onClick={() => openDetail(item, 'base')}
                        className="block max-w-full cursor-pointer truncate text-left text-base font-semibold hover:text-[var(--color-accent)]"
                      >
                        {item.name} {item.year ? `(${item.year})` : ''}
                      </button>
                      <div className="mt-1.5 flex flex-wrap items-center gap-1.5 text-xs">
                        <Badge variant="outline">
                          {item.mediaType === 'movie'
                            ? '电影'
                            : `S${String(item.season || 1).padStart(2, '0')}`}
                        </Badge>
                        {item.state === 'completed' ? (
                          <Badge variant="success">已完成</Badge>
                        ) : item.enabled ? (
                          <Badge variant="success">订阅和下载</Badge>
                        ) : (
                          <Badge variant="danger">仅订阅</Badge>
                        )}
                        {item.subgroup ? <Badge variant="default">{item.subgroup}</Badge> : null}
                        {item.hidden ? <Badge variant="warning">已隐藏</Badge> : null}
                        {item.tmdbId > 0 ? <Badge variant="outline">TMDB {item.tmdbId}</Badge> : null}
                        {item.overEdition ? <Badge variant="warning">洗版</Badge> : null}
                        {item.mediaType === 'tv' && item.totalEpisodes === 0 && item.manualTotalEpisodes ? (
                          <Badge variant="outline">无限集</Badge>
                        ) : null}
                      </div>

                      <div className="mt-2.5 space-y-1 text-xs text-[var(--color-muted)]">
                        {item.mediaType === 'tv' ? (() => {
                          const startEp = Math.max(1, item.startEpisode || 1)
                          const rawDl = item.downloadedEpisodes ?? []
                          const dlAfterStart =
                            startEp > 1
                              ? rawDl.filter(
                                  (ep) => ep >= startEp && (item.totalEpisodes <= 0 || ep <= item.totalEpisodes),
                                ).length
                              : rawDl.length
                          const effectiveDone =
                            item.totalEpisodes > 0
                              ? Math.min(item.totalEpisodes, Math.min(item.totalEpisodes, startEp - 1) + dlAfterStart)
                              : rawDl.length
                          const pct =
                            item.totalEpisodes > 0
                              ? Math.min(100, Math.round((effectiveDone / item.totalEpisodes) * 100))
                              : 0
                          return (
                            <>
                              <div className="flex items-center justify-between gap-2">
                                <span>
                                  {item.totalEpisodes > 0
                                    ? `已下载 ${effectiveDone} / ${item.totalEpisodes} 集`
                                    : `已下载 ${effectiveDone} 集`}
                                </span>
                                <span>
                                  缺集{' '}
                                  <span
                                    className={cn(
                                      'font-semibold',
                                      (item.lackEpisodes?.length ?? 0) > 0
                                        ? 'text-rose-500'
                                        : 'text-emerald-500',
                                    )}
                                  >
                                    {item.lackEpisodes?.length ?? 0}
                                  </span>
                                </span>
                              </div>
                              {item.totalEpisodes > 0 ? (
                                <div className="h-1.5 w-full overflow-hidden rounded-full bg-[var(--color-elevated)]">
                                  <div
                                    className={cn(
                                      'h-full rounded-full transition-all',
                                      item.enabled || item.state === 'completed'
                                        ? 'bg-[var(--color-accent)]'
                                        : 'bg-rose-400/75',
                                    )}
                                    style={{ width: `${pct}%` }}
                                  />
                                </div>
                              ) : null}
                            </>
                          )
                        })() : (
                          <p>
                            状态：{item.state === 'completed' ? '已在媒体库或完成' : item.enabled ? '自动检索并等待入库' : '仅记录订阅（未自动下载）'}
                          </p>
                        )}
                        <p className="truncate">
                          {defaults?.globalIntervalEnable
                            ? `全局每 ${defaults.intervalMinutes} 分钟`
                            : `每 ${item.intervalMinutes || 120} 分钟`}
                          {item.lastCheckAt ? ` · 上次 ${formatRelativeTime(item.lastCheckAt)}` : ' · 尚未检查'}
                        </p>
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
                        检查
                      </Button>
                      <Button size="sm" onClick={() => openDetail(item, 'base')}>
                        <Pencil className="h-3.5 w-3.5" />
                        编辑
                      </Button>
                      <Button
                        size="sm"
                        variant="outline"
                        onClick={() => toggleSubModeMutation.mutate(item)}
                        disabled={toggleSubModeMutation.isPending}
                        title={item.enabled ? '切换为「仅订阅」（海报变灰，不自动下载）' : '切换为「订阅和下载」'}
                      >
                        {item.enabled ? (
                          <>
                            <Pause className="h-3.5 w-3.5" />
                            仅订阅
                          </>
                        ) : (
                          <>
                            <Play className="h-3.5 w-3.5" />
                            下载
                          </>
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

      {/* Tab 2: Completed Archive History */}
      <div role="tabpanel" hidden={tab !== 'completed'}>
        {completedHistory.length === 0 ? (
          <Card>
            <CardContent className="py-12 text-center text-sm text-[var(--color-muted)]">
              暂无已完结归档的影视订阅。开启「完结自动归档」后，电影入库或剧集集齐会自动移入此处。
            </CardContent>
          </Card>
        ) : (
          <div className="table-wrapper">
            <table className="responsive-table">
              <thead>
                <tr>
                  <th>影视名称</th>
                  <th>类型 / 季集</th>
                  <th>归档时间</th>
                  <th>操作</th>
                </tr>
              </thead>
              <tbody>
                {completedHistory.map((h) => (
                  <tr key={h.id}>
                    <td data-label="影视名称">
                      <div className="flex items-center gap-2.5">
                        {h.posterUrl ? (
                          <img
                            src={h.posterUrl}
                            alt={h.name}
                            className="h-11 w-8 shrink-0 rounded object-cover"
                            loading="lazy"
                          />
                        ) : null}
                        <div className="min-w-0">
                          <div className="truncate font-semibold">
                            {h.name} {h.year ? `(${h.year})` : ''}
                          </div>
                          {h.tmdbId > 0 ? (
                            <div className="text-xs text-[var(--color-muted)]">TMDB {h.tmdbId}</div>
                          ) : null}
                        </div>
                      </div>
                    </td>
                    <td data-label="类型 / 季集" className="whitespace-nowrap">
                      <Badge variant="outline">
                        {h.mediaType === 'movie'
                          ? '电影'
                          : `S${String(h.season || 1).padStart(2, '0')} · 共 ${h.totalEpisodes || h.downloadedCount} 集`}
                      </Badge>
                    </td>
                    <td data-label="归档时间" className="whitespace-nowrap text-xs text-[var(--color-muted)]">
                      {formatRelativeTime(h.finishedAt)}
                    </td>
                    <td data-label="操作" className="whitespace-nowrap">
                      <div className="flex items-center gap-1.5">
                        <Button
                          size="sm"
                          variant="outline"
                          onClick={() => resubscribeHistoryMutation.mutate(h.id)}
                          disabled={resubscribeHistoryMutation.isPending}
                        >
                          <RotateCcw className="h-3.5 w-3.5" />
                          重新订阅
                        </Button>
                        <Button
                          size="sm"
                          variant="ghost"
                          onClick={() => deleteCompletedHistoryMutation.mutate(h.id)}
                        >
                          <Trash2 className="h-3.5 w-3.5 text-rose-500" />
                        </Button>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>

      {/* Tab 3: Custom RSS Tasks */}
      <div role="tabpanel" hidden={tab !== 'rss'}>
        {tasks.length === 0 ? (
          <Card>
            <CardContent className="py-12 text-center text-sm text-[var(--color-muted)]">
              暂无通用 RSS 任务。可点击右上角「添加 RSS 任务」配置 RSS 订阅链接定时匹配。
            </CardContent>
          </Card>
        ) : (
          <div className="space-y-3">
            {tasks.map((t) => (
              <Card key={t.id}>
                <CardContent className="flex flex-wrap items-center justify-between gap-4 p-4">
                  <div className="min-w-0 flex-1 space-y-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <button
                        type="button"
                        onClick={() => openBrowseRssTask(t)}
                        className="cursor-pointer text-left font-semibold hover:text-[var(--color-accent)]"
                        title="点击浏览 RSS 全部资源"
                      >
                        {t.name}
                      </button>
                      <Badge variant={t.enabled ? 'success' : 'outline'}>
                        {!t.enabled
                          ? '仅手动浏览'
                          : t.mode === 'N'
                            ? '定时监控通知'
                            : '定时自动下载'}
                      </Badge>
                      <Badge variant="outline">
                        {t.mode === 'N'
                          ? '仅通知不下载'
                          : t.mode === 'R'
                            ? '仅匹配我的订阅'
                            : '符合规则即下载'}
                      </Badge>
                      {t.notifyEnabled ? (
                        <Badge variant="outline">
                          {t.notifyIntervalDays === 0
                            ? '有更新即通知'
                            : `每 ${t.notifyIntervalDays} 天汇总通知`}
                          {t.pendingNotifyCount ? `（待发 ${t.pendingNotifyCount}）` : ''}
                        </Badge>
                      ) : null}
                      {t.enabled ? <Badge variant="outline">每 {t.intervalMinutes} 分钟巡检</Badge> : null}
                    </div>
                    <p className="truncate font-mono text-xs text-[var(--color-muted)]">{t.rssUrl}</p>
                    <p className="text-xs text-[var(--color-muted)]">
                      {t.lastRunAt ? `上次巡检：${formatRelativeTime(t.lastRunAt)}` : '尚未自动巡检'}
                      {t.lastStatus ? ` · ${t.lastStatus}` : ''}
                    </p>
                  </div>

                  <div className="flex flex-wrap items-center gap-2">
                    <Button size="sm" onClick={() => openBrowseRssTask(t)}>
                      <Eye className="h-3.5 w-3.5" />
                      浏览资源
                    </Button>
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
                      <Pencil className="h-3.5 w-3.5" />
                      编辑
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

      {/* Tab 4: RSS Push History */}
      <div role="tabpanel" hidden={tab !== 'history'}>
        <div className="table-wrapper">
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
                    <td data-label="任务" className="whitespace-nowrap">
                      {h.taskName}
                    </td>
                    <td data-label="标题" className="max-w-md truncate font-medium" title={h.title}>
                      {h.title}
                    </td>
                    <td data-label="TMDB / 季集" className="whitespace-nowrap">
                      {h.tmdbId ? `TMDB ${h.tmdbId}` : '-'}{' '}
                      {h.season ? `S${String(h.season).padStart(2, '0')}` : ''}
                      {h.episode ? `E${String(h.episode).padStart(2, '0')}` : ''}
                    </td>
                    <td data-label="大小" className="whitespace-nowrap">
                      {h.sizeBytes > 0 ? formatBytes(h.sizeBytes) : '-'}
                    </td>
                    <td data-label="时间" className="whitespace-nowrap">
                      {formatRelativeTime(h.createdAt)}
                    </td>
                    <td data-label="操作" className="whitespace-nowrap">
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

      {/* Global Defaults Dialog */}
      <dialog
        ref={defaultsDlgRef}
        aria-labelledby={defaultsTitleId}
        closedby="any"
        className="app-dialog w-[min(94vw,42rem)]"
      >
        <form
          onSubmit={(e: FormEvent) => {
            e.preventDefault()
            saveDefaultsMutation.mutate()
          }}
          className="space-y-4 p-5"
        >
          <div className="flex items-center justify-between border-b border-[var(--color-border)] pb-3">
            <h2 id={defaultsTitleId} className="text-lg font-semibold">
              影视订阅 · 全局设置
            </h2>
            <Button type="button" variant="ghost" size="sm" onClick={() => defaultsDlgRef.current?.close()}>
              <X className="h-4 w-4" />
            </Button>
          </div>

          <div className="space-y-2.5">
            <div className="flex items-center justify-between rounded-xl border border-[var(--color-border)] px-3.5 py-2.5">
              <div>
                <p className="text-sm font-medium">新增订阅默认开启下载</p>
                <p className="text-xs text-[var(--color-muted)]">
                  关闭后新增影视默认为「仅订阅」（仅显示日历与缺集，不自动搜索推送下载）
                </p>
              </div>
              <Switch
                checked={defaultsForm.defaultEnableDownload}
                onCheckedChange={(v) => setDefaultsForm({ ...defaultsForm, defaultEnableDownload: v })}
              />
            </div>

            <div className="flex items-center justify-between rounded-xl border border-[var(--color-border)] px-3.5 py-2.5">
              <div>
                <p className="text-sm font-medium">完结自动归档至「完结历史」</p>
                <p className="text-xs text-[var(--color-muted)]">
                  电影入库或剧集集齐后自动移出主列表并保留归档记录
                </p>
              </div>
              <Switch
                checked={defaultsForm.autoComplete}
                onCheckedChange={(v) => setDefaultsForm({ ...defaultsForm, autoComplete: v })}
              />
            </div>

            <div className="flex items-center justify-between rounded-xl border border-[var(--color-border)] px-3.5 py-2.5">
              <div>
                <p className="text-sm font-medium">启用全局统一巡检间隔</p>
                <p className="text-xs text-[var(--color-muted)]">
                  开启后所有影视订阅统一按下方分钟数巡检，覆盖单条订阅设置
                </p>
              </div>
              <Switch
                checked={defaultsForm.globalIntervalEnable}
                onCheckedChange={(v) => setDefaultsForm({ ...defaultsForm, globalIntervalEnable: v })}
              />
            </div>
          </div>

          <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
            <div>
              <label className="mb-1 block text-xs text-[var(--color-muted)]">默认巡检间隔（分钟）</label>
              <Input
                type="number"
                min={10}
                max={1440}
                value={defaultsForm.intervalMinutes}
                onChange={(e) =>
                  setDefaultsForm({
                    ...defaultsForm,
                    intervalMinutes: Math.max(10, Number(e.target.value) || 120),
                  })
                }
              />
            </div>
            <div>
              <label className="mb-1 block text-xs text-[var(--color-muted)]">默认下载器</label>
              <select
                value={defaultsForm.defaultDownloaderId}
                onChange={(e) =>
                  setDefaultsForm({ ...defaultsForm, defaultDownloaderId: e.target.value })
                }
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
              <label className="mb-1 block text-xs text-[var(--color-muted)]">默认保存目录</label>
              <Input
                value={defaultsForm.defaultSavePath}
                onChange={(e) => setDefaultsForm({ ...defaultsForm, defaultSavePath: e.target.value })}
                placeholder="留空用下载器默认路径"
              />
            </div>
          </div>

          <div>
            <span className="mb-1.5 block text-xs text-[var(--color-muted)]">默认快捷过滤</span>
            <div className="flex flex-wrap gap-1.5">
              {presets.map((p) => {
                const active = defaultsForm.defaultQuickIncludes.includes(p.key)
                return (
                  <button
                    key={p.key}
                    type="button"
                    onClick={() => {
                      const next = active
                        ? defaultsForm.defaultQuickIncludes.filter((k) => k !== p.key)
                        : [...defaultsForm.defaultQuickIncludes, p.key]
                      setDefaultsForm({ ...defaultsForm, defaultQuickIncludes: next })
                    }}
                    className={cn(
                      'cursor-pointer rounded-full border px-2.5 py-1 text-xs transition-colors',
                      active
                        ? 'border-[var(--color-accent)] bg-[var(--color-accent)] text-white'
                        : 'border-[var(--color-border)] bg-[var(--color-elevated)] hover:border-[var(--color-accent)]',
                    )}
                  >
                    {p.label}
                  </button>
                )
              })}
            </div>
          </div>

          <div>
            <label className="mb-1 block text-xs text-[var(--color-muted)]">
              默认过滤字幕组（可选，留空则新增订阅不自动预填）
            </label>
            <Input
              value={defaultsForm.defaultSubgroup}
              onChange={(e) => setDefaultsForm({ ...defaultsForm, defaultSubgroup: e.target.value })}
              placeholder="例如：LoliHouse|桜都字幕组（留空不限）"
            />
          </div>

          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div>
              <label className="mb-1 block text-xs text-[var(--color-muted)]">默认包含词（正则）</label>
              <Input
                value={defaultsForm.defaultIncludeRule}
                onChange={(e) => setDefaultsForm({ ...defaultsForm, defaultIncludeRule: e.target.value })}
                placeholder="例如：1080p|2160p"
              />
            </div>
            <div>
              <label className="mb-1 block text-xs text-[var(--color-muted)]">默认排除词（正则）</label>
              <Input
                value={defaultsForm.defaultExcludeRule}
                onChange={(e) => setDefaultsForm({ ...defaultsForm, defaultExcludeRule: e.target.value })}
                placeholder="例如：CAM|TS|抢先版"
              />
            </div>
          </div>

          <div className="flex justify-end gap-2 border-t border-[var(--color-border)] pt-3">
            <Button type="button" variant="ghost" onClick={() => defaultsDlgRef.current?.close()}>
              取消
            </Button>
            <Button type="submit" disabled={saveDefaultsMutation.isPending}>
              {saveDefaultsMutation.isPending ? '保存中...' : '保存全局设置'}
            </Button>
          </div>
        </form>
      </dialog>

      {/* Add Media Subscription Dialog */}
      <dialog
        ref={addDlgRef}
        aria-labelledby={addTitleId}
        closedby="any"
        className="app-dialog w-[min(94vw,44rem)]"
      >
        <form
          onSubmit={(e: FormEvent) => {
            e.preventDefault()
            createSubMutation.mutate()
          }}
          className="space-y-4 p-5"
        >
          <div className="flex items-center justify-between border-b border-[var(--color-border)] pb-3">
            <h2 id={addTitleId} className="text-lg font-semibold">
              添加影视订阅
            </h2>
            <Button type="button" variant="ghost" size="sm" onClick={() => addDlgRef.current?.close()}>
              <X className="h-4 w-4" />
            </Button>
          </div>

          <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
            <div>
              <label className="mb-1 block text-xs text-[var(--color-muted)]">类型</label>
              <select
                value={addForm.mediaType}
                onChange={(e) =>
                  setAddForm({ ...addForm, mediaType: e.target.value as 'movie' | 'tv' })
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
                  value={addForm.name}
                  onChange={(e) => setAddForm({ ...addForm, name: e.target.value })}
                />
                <Button
                  type="button"
                  variant="outline"
                  onClick={() => searchTMDBMutation.mutate()}
                  disabled={!addForm.name.trim() || searchTMDBMutation.isPending}
                >
                  <Search className="h-4 w-4" />
                  查 TMDB
                </Button>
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
                      setAddForm({
                        ...addForm,
                        mediaType: c.mediaType,
                        name: c.title,
                        year: c.year,
                        tmdbId: c.id,
                      })
                      setSearchResults(null)
                    }}
                    className="flex w-full cursor-pointer items-center justify-between gap-2 rounded-xl border border-transparent bg-[var(--color-surface)] p-2 text-left text-xs hover:border-[var(--color-accent)]"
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
                value={addForm.tmdbId || ''}
                onChange={(e) => setAddForm({ ...addForm, tmdbId: Number(e.target.value) || 0 })}
                placeholder="自动匹配"
              />
            </div>
            <div>
              <label className="mb-1 block text-xs text-[var(--color-muted)]">年份</label>
              <Input
                value={addForm.year}
                onChange={(e) => setAddForm({ ...addForm, year: e.target.value })}
                placeholder="如 2024"
              />
            </div>
            {addForm.mediaType === 'tv' ? (
              <>
                <div>
                  <label className="mb-1 block text-xs text-[var(--color-muted)]">季号</label>
                  <Input
                    type="number"
                    min={1}
                    value={addForm.season}
                    onChange={(e) => setAddForm({ ...addForm, season: Number(e.target.value) || 1 })}
                  />
                </div>
                <div>
                  <label className="mb-1 block text-xs text-[var(--color-muted)]">起始集数</label>
                  <Input
                    type="number"
                    min={1}
                    value={addForm.startEpisode}
                    onChange={(e) =>
                      setAddForm({ ...addForm, startEpisode: Math.max(1, Number(e.target.value) || 1) })
                    }
                  />
                </div>
                <div>
                  <label className="mb-1 block text-xs text-[var(--color-muted)]">总集数（0无限）</label>
                  <Input
                    type="number"
                    min={0}
                    placeholder="自动"
                    value={addForm.totalEpisodesInput}
                    onChange={(e) => setAddForm({ ...addForm, totalEpisodesInput: e.target.value })}
                  />
                </div>
              </>
            ) : null}
          </div>

          <div>
            <label className="mb-1 block text-xs text-[var(--color-muted)]">
              过滤字幕组（可选，多个用 | 分隔）
            </label>
            <Input
              value={addForm.subgroup}
              onChange={(e) => setAddForm({ ...addForm, subgroup: e.target.value })}
              placeholder="例如：LoliHouse|桜都字幕组（留空不限）"
            />
            <SubgroupHistoryPills
              value={addForm.subgroup}
              history={recentSubgroups}
              onSelect={(next) => setAddForm({ ...addForm, subgroup: next })}
              onRemove={(sg) => removeRecentSubgroupMutation.mutate(sg)}
              onClear={() => setAddForm({ ...addForm, subgroup: '' })}
            />
          </div>

          <div>
            <span className="mb-1.5 block text-xs text-[var(--color-muted)]">快捷过滤（可选）</span>
            <div className="flex flex-wrap gap-1.5">
              {presets.map((p) => {
                const active = addForm.quickIncludes.includes(p.key)
                return (
                  <button
                    key={p.key}
                    type="button"
                    onClick={() => {
                      const next = active
                        ? addForm.quickIncludes.filter((k) => k !== p.key)
                        : [...addForm.quickIncludes, p.key]
                      setAddForm({ ...addForm, quickIncludes: next })
                    }}
                    className={cn(
                      'cursor-pointer rounded-full border px-2.5 py-1 text-xs transition-colors',
                      active
                        ? 'border-[var(--color-accent)] bg-[var(--color-accent)] text-white'
                        : 'border-[var(--color-border)] bg-[var(--color-elevated)] hover:border-[var(--color-accent)]',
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
              <label className="mb-1 block text-xs text-[var(--color-muted)]">包含过滤词（正则）</label>
              <Input
                value={addForm.includeRule}
                onChange={(e) => setAddForm({ ...addForm, includeRule: e.target.value })}
                placeholder="例如：2160p|WEB-DL"
              />
            </div>
            <div>
              <label className="mb-1 block text-xs text-[var(--color-muted)]">排除过滤词（正则）</label>
              <Input
                value={addForm.excludeRule}
                onChange={(e) => setAddForm({ ...addForm, excludeRule: e.target.value })}
                placeholder="例如：HDR|DV"
              />
            </div>
          </div>

          <div className="flex flex-wrap gap-5 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/40 px-3.5 py-2.5 text-sm">
            <label className="flex items-center gap-2">
              <Switch
                checked={addForm.enabled}
                onCheckedChange={(v) => setAddForm({ ...addForm, enabled: v })}
              />
              <span>{addForm.enabled ? '订阅和下载' : '仅订阅（不自动下载）'}</span>
            </label>
            <label className="flex items-center gap-2">
              <Switch
                checked={addForm.autoComplete}
                onCheckedChange={(v) => setAddForm({ ...addForm, autoComplete: v })}
              />
              <span>完结自动归档</span>
            </label>
            <label className="flex items-center gap-2">
              <Switch
                checked={addForm.overEdition}
                onCheckedChange={(v) => setAddForm({ ...addForm, overEdition: v })}
              />
              <span>洗版模式</span>
            </label>
          </div>

          <div className="flex justify-end gap-2 border-t border-[var(--color-border)] pt-3">
            <Button type="button" variant="ghost" onClick={() => addDlgRef.current?.close()}>
              取消
            </Button>
            <Button type="submit" disabled={createSubMutation.isPending}>
              {createSubMutation.isPending ? '添加中...' : '添加订阅'}
            </Button>
          </div>
        </form>
      </dialog>

      {/* 3-Tab Detail / Filter Preview / TMDB Episodes Dialog (Mikan Parity) */}
      <dialog
        ref={detailDlgRef}
        aria-labelledby={detailTitleId}
        closedby="any"
        className="app-dialog w-[min(96vw,54rem)]"
      >
        {activeSub && editSub ? (
          <div className="space-y-4 p-4 sm:p-5">
            <div className="sticky top-0 z-10 -mx-4 -mt-4 flex items-start justify-between gap-3 border-b border-[var(--color-border)] bg-[var(--color-elevated)] px-4 pt-4 pb-3 sm:-mx-5 sm:-mt-5 sm:px-5 sm:pt-5">
              <div className="min-w-0">
                <h2 id={detailTitleId} className="truncate text-lg font-semibold">
                  {activeSub.name}{' '}
                  {activeSub.mediaType === 'tv'
                    ? `· S${String(activeSub.season || 1).padStart(2, '0')}`
                    : activeSub.year
                      ? `(${activeSub.year})`
                      : ''}
                </h2>
                <div className="mt-1 flex flex-wrap items-center gap-2 text-xs text-[var(--color-muted)]">
                  <span>{activeSub.enabled ? '订阅和下载' : '仅订阅'}</span>
                  {activeSub.tmdbId > 0 ? (
                    <a
                      href={`https://www.themoviedb.org/${activeSub.mediaType === 'movie' ? 'movie' : 'tv'}/${activeSub.tmdbId}`}
                      target="_blank"
                      rel="noreferrer"
                      className="inline-flex items-center gap-1 text-[var(--color-accent)] hover:underline"
                    >
                      TMDB {activeSub.tmdbId}
                      <ExternalLink className="h-3 w-3" />
                    </a>
                  ) : null}
                </div>
              </div>
              <Button
                type="button"
                variant="ghost"
                size="sm"
                onClick={() => detailDlgRef.current?.close()}
                aria-label="关闭弹窗"
                className="shrink-0"
              >
                <X className="h-4 w-4" />
              </Button>
            </div>

            <div
              className={cn(
                'grid border-b border-[var(--color-border)] sm:flex sm:gap-1',
                activeSub.mediaType === 'tv' ? 'grid-cols-3' : 'grid-cols-2',
              )}
              role="tablist"
            >
              <button
                type="button"
                role="tab"
                aria-selected={detailTab === 'base'}
                onClick={() => setDetailTab('base')}
                className={cn(
                  'relative min-w-0 cursor-pointer truncate px-1.5 py-2 text-center text-xs font-medium transition-colors sm:px-4 sm:py-2.5 sm:text-sm',
                  detailTab === 'base'
                    ? 'text-[var(--color-accent)] after:absolute after:inset-x-0 after:bottom-0 after:border-b-[3px] after:border-[var(--color-accent)]'
                    : 'text-[var(--color-muted)] hover:text-[var(--color-text)]',
                )}
              >
                <span className="sm:hidden">基础设置</span>
                <span className="hidden sm:inline">基础与 TMDB 设置</span>
              </button>
              <button
                type="button"
                role="tab"
                aria-selected={detailTab === 'preview'}
                onClick={() => setDetailTab('preview')}
                className={cn(
                  'relative min-w-0 cursor-pointer truncate px-1.5 py-2 text-center text-xs font-medium transition-colors sm:px-4 sm:py-2.5 sm:text-sm',
                  detailTab === 'preview'
                    ? 'text-[var(--color-accent)] after:absolute after:inset-x-0 after:bottom-0 after:border-b-[3px] after:border-[var(--color-accent)]'
                    : 'text-[var(--color-muted)] hover:text-[var(--color-text)]',
                )}
              >
                <span className="sm:hidden">过滤预览</span>
                <span className="hidden sm:inline">资源搜索与过滤预览</span>
              </button>
              {activeSub.mediaType === 'tv' ? (
                <button
                  type="button"
                  role="tab"
                  aria-selected={detailTab === 'missing'}
                  onClick={() => setDetailTab('missing')}
                  className={cn(
                    'relative min-w-0 cursor-pointer truncate px-1.5 py-2 text-center text-xs font-medium transition-colors sm:px-4 sm:py-2.5 sm:text-sm',
                    detailTab === 'missing'
                      ? 'text-[var(--color-accent)] after:absolute after:inset-x-0 after:bottom-0 after:border-b-[3px] after:border-[var(--color-accent)]'
                      : 'text-[var(--color-muted)] hover:text-[var(--color-text)]',
                  )}
                >
                  <span className="sm:hidden">分集({activeSub.lackEpisodes?.length ?? 0})</span>
                  <span className="hidden sm:inline-flex sm:items-center sm:gap-1">
                    <ListChecks className="h-3.5 w-3.5" />
                    缺集与 TMDB 分集 ({activeSub.lackEpisodes?.length ?? 0})
                  </span>
                </button>
              ) : null}
            </div>

            {/* Detail Tab 1: Base & TMDB Settings */}
            {detailTab === 'base' ? (
              <form
                onSubmit={(e) => {
                  e.preventDefault()
                  saveEditSubMutation.mutate({ closeOnDone: true })
                }}
                className="space-y-4"
              >
                <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
                  <div className="sm:col-span-2">
                    <label className="mb-1 block text-xs text-[var(--color-muted)]">片名</label>
                    <Input
                      value={editSub.name}
                      onChange={(e) => setEditSub({ ...editSub, name: e.target.value })}
                    />
                  </div>
                  <div>
                    <label className="mb-1 block text-xs text-[var(--color-muted)]">年份</label>
                    <Input
                      value={editSub.year}
                      onChange={(e) => setEditSub({ ...editSub, year: e.target.value })}
                    />
                  </div>
                </div>

                <div className="grid grid-cols-2 gap-3 sm:grid-cols-5">
                  <div>
                    <label className="mb-1 block text-xs text-[var(--color-muted)]">TMDB ID</label>
                    <Input
                      type="number"
                      value={editSub.tmdbId || ''}
                      onChange={(e) =>
                        setEditSub({ ...editSub, tmdbId: Number(e.target.value) || 0 })
                      }
                    />
                  </div>
                  {editSub.mediaType === 'tv' ? (
                    <>
                      <div>
                        <label className="mb-1 block text-xs text-[var(--color-muted)]">订阅季号</label>
                        <Input
                          type="number"
                          min={1}
                          value={editSub.season || 1}
                          onChange={(e) =>
                            setEditSub({ ...editSub, season: Number(e.target.value) || 1 })
                          }
                        />
                      </div>
                      <div>
                        <label className="mb-1 block text-xs text-[var(--color-muted)]">起始集数</label>
                        <Input
                          type="number"
                          min={1}
                          value={editSub.startEpisode || 1}
                          onChange={(e) =>
                            setEditSub({
                              ...editSub,
                              startEpisode: Math.max(1, Number(e.target.value) || 1),
                            })
                          }
                        />
                      </div>
                      <div>
                        <div className="mb-1 flex items-center justify-between gap-1 text-xs text-[var(--color-muted)]">
                          <span title="填 0 为无限集（不自动完结）">总集数</span>
                          {editSub.manualTotalEpisodes ? (
                            <button
                              type="button"
                              onClick={() =>
                                setEditSub({
                                  ...editSub,
                                  totalEpisodes: 0,
                                  manualTotalEpisodes: false,
                                  manualTotalOverride: false,
                                })
                              }
                              className="cursor-pointer truncate text-[11px] text-[var(--color-accent)] hover:underline"
                              title="取消手动固定，保存后将立即从 TMDB 自动拉取"
                            >
                              {editSub.totalEpisodes === 0 ? '无限 · 恢复自动' : '恢复自动'}
                            </button>
                          ) : (
                            <span className="truncate text-[11px]" title="未手动固定时每 6 天自动校对一次，最多 3 次">
                              校对 {Math.min(editSub.tmdbEpCheckCount || 0, 3)}/3
                            </span>
                          )}
                        </div>
                        <Input
                          type="number"
                          min={0}
                          placeholder="自动"
                          value={
                            !editSub.manualTotalEpisodes && editSub.totalEpisodes === 0
                              ? ''
                              : editSub.totalEpisodes
                          }
                          onChange={(e) => {
                            const raw = e.target.value.trim()
                            if (raw === '') {
                              setEditSub({
                                ...editSub,
                                totalEpisodes: 0,
                                manualTotalEpisodes: false,
                                manualTotalOverride: false,
                              })
                              return
                            }
                            const val = Math.max(0, Number(raw) || 0)
                            setEditSub({
                              ...editSub,
                              totalEpisodes: val,
                              manualTotalEpisodes: true,
                              manualTotalOverride: true,
                            })
                          }}
                        />
                      </div>
                    </>
                  ) : null}
                  <div className={editSub.mediaType === 'tv' ? '' : 'sm:col-span-4'}>
                    <label className="mb-1 block text-xs text-[var(--color-muted)]">
                      搜索关键词（可选）
                    </label>
                    <Input
                      value={editSub.keyword}
                      onChange={(e) => setEditSub({ ...editSub, keyword: e.target.value })}
                      placeholder="替代片名检索"
                    />
                  </div>
                </div>

                <div>
                  <label className="mb-1 block text-xs text-[var(--color-muted)]">
                    过滤字幕组（可选，多个用 | 分隔）
                  </label>
                  <Input
                    value={editSub.subgroup ?? ''}
                    onChange={(e) => setEditSub({ ...editSub, subgroup: e.target.value })}
                    placeholder="例如：LoliHouse|桜都字幕组（留空不限）"
                  />
                  <SubgroupHistoryPills
                    value={editSub.subgroup ?? ''}
                    history={recentSubgroups}
                    onSelect={(next) => setEditSub({ ...editSub, subgroup: next })}
                    onRemove={(sg) => removeRecentSubgroupMutation.mutate(sg)}
                    onClear={() => setEditSub({ ...editSub, subgroup: '' })}
                  />
                </div>

                <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
                  <div>
                    <label className="mb-1 block text-xs text-[var(--color-muted)]">推送下载器</label>
                    <select
                      value={editSub.downloaderId || ''}
                      onChange={(e) => setEditSub({ ...editSub, downloaderId: e.target.value })}
                      className="h-9 w-full rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)] px-2.5 text-sm"
                    >
                      <option value="">跟随全局/系统默认</option>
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
                      value={editSub.savePath}
                      onChange={(e) => setEditSub({ ...editSub, savePath: e.target.value })}
                      placeholder="留空用默认路径"
                    />
                  </div>
                  <div>
                    <label className="mb-1 block text-xs text-[var(--color-muted)]">
                      独立检查间隔（分钟）
                    </label>
                    <Input
                      type="number"
                      min={10}
                      disabled={Boolean(defaults?.globalIntervalEnable)}
                      value={
                        defaults?.globalIntervalEnable
                          ? defaults.intervalMinutes
                          : editSub.intervalMinutes || 120
                      }
                      onChange={(e) =>
                        setEditSub({ ...editSub, intervalMinutes: Number(e.target.value) || 120 })
                      }
                    />
                    {defaults?.globalIntervalEnable ? (
                      <span className="text-[11px] text-[var(--color-muted)]">已启用全局巡检间隔</span>
                    ) : null}
                  </div>
                </div>

                <div className="grid grid-cols-2 gap-3 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/40 p-3 text-sm sm:grid-cols-4">
                  <label className="flex items-center gap-2">
                    <Switch
                      checked={editSub.enabled}
                      onCheckedChange={(v) => setEditSub({ ...editSub, enabled: v })}
                    />
                    <span>{editSub.enabled ? '订阅和下载' : '仅订阅'}</span>
                  </label>
                  <label className="flex items-center gap-2">
                    <Switch
                      checked={editSub.autoComplete}
                      onCheckedChange={(v) => setEditSub({ ...editSub, autoComplete: v })}
                    />
                    <span>完结自动归档</span>
                  </label>
                  <label className="flex items-center gap-2">
                    <Switch
                      checked={editSub.hidden}
                      onCheckedChange={(v) => setEditSub({ ...editSub, hidden: v })}
                    />
                    <span>隐藏此订阅</span>
                  </label>
                  <label className="flex items-center gap-2">
                    <Switch
                      checked={editSub.overEdition}
                      onCheckedChange={(v) => setEditSub({ ...editSub, overEdition: v })}
                    />
                    <span>洗版模式</span>
                  </label>
                </div>

                <div className="flex justify-end gap-2 border-t border-[var(--color-border)] pt-3">
                  <Button type="button" variant="ghost" onClick={() => detailDlgRef.current?.close()}>
                    取消
                  </Button>
                  <Button
                    type="button"
                    variant="outline"
                    disabled={saveEditSubMutation.isPending}
                    onClick={() => saveEditSubMutation.mutate({ closeOnDone: false, label: '配置' })}
                  >
                    {saveEditSubMutation.isPending ? '保存中...' : '保存'}
                  </Button>
                  <Button type="submit" disabled={saveEditSubMutation.isPending}>
                    {saveEditSubMutation.isPending ? '保存中...' : '保存退出'}
                  </Button>
                </div>
              </form>
            ) : null}

            {/* Detail Tab 2: Live Indexer Resource Preview & Quick Filter */}
            {detailTab === 'preview' ? (
              <div className="space-y-4">
                <div className="space-y-3 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/40 p-3.5">
                  <div>
                    <span className="mb-1.5 block text-xs text-[var(--color-muted)]">
                      影视快捷过滤（点选即时刷新下方命中状态，选定后请点「保存过滤规则」）
                    </span>
                    <div className="flex flex-wrap gap-1.5">
                      {presets.map((p) => {
                        const active = (editSub.quickIncludes ?? []).includes(p.key)
                        return (
                          <button
                            key={p.key}
                            type="button"
                            onClick={() => {
                              const cur = editSub.quickIncludes ?? []
                              const next = active ? cur.filter((k) => k !== p.key) : [...cur, p.key]
                              setEditSub({ ...editSub, quickIncludes: next })
                            }}
                            className={cn(
                              'cursor-pointer rounded-full border px-2.5 py-1 text-xs transition-colors',
                              active
                                ? 'border-[var(--color-accent)] bg-[var(--color-accent)] text-white'
                                : 'border-[var(--color-border)] bg-[var(--color-surface)] hover:border-[var(--color-accent)]',
                            )}
                          >
                            {p.label}
                          </button>
                        )
                      })}
                    </div>
                  </div>

                  <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-3">
                    <div>
                      <label className="mb-1 block text-xs text-[var(--color-muted)]">过滤字幕组（多个用 | 分隔）</label>
                      <Input
                        value={editSub.subgroup ?? ''}
                        onChange={(e) => setEditSub({ ...editSub, subgroup: e.target.value })}
                        placeholder="例如：LoliHouse|桜都字幕组"
                      />
                      <SubgroupHistoryPills
                        value={editSub.subgroup ?? ''}
                        history={recentSubgroups}
                        onSelect={(next) => setEditSub({ ...editSub, subgroup: next })}
                        onRemove={(sg) => removeRecentSubgroupMutation.mutate(sg)}
                        onClear={() => setEditSub({ ...editSub, subgroup: '' })}
                      />
                    </div>
                    <div>
                      <label className="mb-1 block text-xs text-[var(--color-muted)]">自定义包含词（正则）</label>
                      <Input
                        value={editSub.includeRule}
                        onChange={(e) => setEditSub({ ...editSub, includeRule: e.target.value })}
                        placeholder="例如：2160p|WEB-DL|中字"
                      />
                    </div>
                    <div>
                      <label className="mb-1 block text-xs text-[var(--color-muted)]">自定义排除词（正则）</label>
                      <Input
                        value={editSub.excludeRule}
                        onChange={(e) => setEditSub({ ...editSub, excludeRule: e.target.value })}
                        placeholder="例如：CAM|TS|HDR"
                      />
                    </div>
                  </div>

                  {previewSiteCounts.length > 0 ? (
                    <div className="flex flex-wrap items-center gap-1.5 text-xs">
                      <span className="text-[var(--color-muted)]">站点筛选（可多选）：</span>
                      {previewSiteCounts.map(({ site, count }) => {
                        const active = selectedPreviewSites.includes(site)
                        return (
                          <button
                            key={site}
                            type="button"
                            onClick={() =>
                              setSelectedPreviewSites((prev) =>
                                prev.includes(site) ? prev.filter((x) => x !== site) : [...prev, site],
                              )
                            }
                            className={cn(
                              'cursor-pointer rounded-full border px-2.5 py-0.5 font-medium transition-colors',
                              active
                                ? 'border-[var(--color-accent)] bg-[var(--color-accent)] text-white'
                                : 'border-[var(--color-border)] bg-[var(--color-surface)] hover:border-[var(--color-accent)]',
                            )}
                          >
                            {site} ({count})
                          </button>
                        )
                      })}
                      {selectedPreviewSites.length > 0 ? (
                        <button
                          type="button"
                          onClick={() => setSelectedPreviewSites([])}
                          className="cursor-pointer px-1 text-[11px] text-[var(--color-muted)] hover:text-[var(--color-accent)] hover:underline"
                        >
                          显示全部站点
                        </button>
                      ) : null}
                    </div>
                  ) : null}

                  <div className="flex flex-wrap items-center justify-between gap-2 pt-1">
                    <div className="flex flex-wrap items-center gap-1.5 text-xs">
                      <button
                        type="button"
                        onClick={() =>
                          setPreviewFilter((f) => (f === 'will_download' ? 'all' : 'will_download'))
                        }
                        className={cn(
                          'cursor-pointer rounded-full border px-2.5 py-0.5 font-medium transition-colors',
                          previewFilter === 'will_download'
                            ? 'border-emerald-500 bg-emerald-500 text-white'
                            : 'border-emerald-500/30 bg-emerald-500/15 text-[light-dark(#047857,#6ee7b7)]',
                        )}
                      >
                        会下载 {previewCounts.will_download}
                      </button>
                      <button
                        type="button"
                        onClick={() =>
                          setPreviewFilter((f) => (f === 'downloaded' ? 'all' : 'downloaded'))
                        }
                        className={cn(
                          'cursor-pointer rounded-full border px-2.5 py-0.5 font-medium transition-colors',
                          previewFilter === 'downloaded'
                            ? 'border-sky-500 bg-sky-500 text-white'
                            : 'border-sky-500/30 bg-sky-500/15 text-[light-dark(#0369a1,#7dd3fc)]',
                        )}
                      >
                        已下载 {previewCounts.downloaded}
                      </button>
                      <button
                        type="button"
                        onClick={() =>
                          setPreviewFilter((f) => (f === 'skipped' ? 'all' : 'skipped'))
                        }
                        className={cn(
                          'cursor-pointer rounded-full border px-2.5 py-0.5 font-medium transition-colors',
                          previewFilter === 'skipped'
                            ? 'border-amber-500 bg-amber-500 text-white'
                            : 'border-amber-500/30 bg-amber-500/15 text-[light-dark(#b45309,#fcd34d)]',
                        )}
                      >
                        已跳过 {previewCounts.skipped}
                      </button>
                      <button
                        type="button"
                        onClick={() =>
                          setPreviewFilter((f) => (f === 'filtered' ? 'all' : 'filtered'))
                        }
                        className={cn(
                          'cursor-pointer rounded-full border px-2.5 py-0.5 font-medium transition-colors',
                          previewFilter === 'filtered'
                            ? 'border-[var(--color-text)] bg-[var(--color-text)] text-[var(--color-surface)]'
                            : 'border-[var(--color-border)] bg-[var(--color-surface)] text-[var(--color-muted)]',
                        )}
                      >
                        过滤排除 {previewCounts.filtered}
                      </button>
                    </div>

                    <div className="flex flex-wrap items-center gap-2">
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        onClick={() => setPreviewSortOrder((o) => (o === 'asc' ? 'desc' : 'asc'))}
                        title={
                          activeSub.mediaType === 'tv'
                            ? '切换各状态组内的集号升序 / 倒序'
                            : '切换正序 / 倒序显示'
                        }
                      >
                        {previewSortOrder === 'asc' ? (
                          <ArrowUp className="h-3.5 w-3.5" />
                        ) : (
                          <ArrowDown className="h-3.5 w-3.5" />
                        )}
                        {activeSub.mediaType === 'tv'
                          ? previewSortOrder === 'asc'
                            ? '集号升序'
                            : '集号倒序'
                          : previewSortOrder === 'asc'
                            ? '正序'
                            : '倒序'}
                      </Button>
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        disabled={previewQuery.isFetching}
                        onClick={() => setPreviewForceTick((t) => t + 1)}
                      >
                        <RefreshCw className={cn('h-3.5 w-3.5', previewQuery.isFetching && 'animate-spin')} />
                        重新搜索
                      </Button>
                      <Button
                        type="button"
                        size="sm"
                        disabled={saveEditSubMutation.isPending}
                        onClick={() =>
                          saveEditSubMutation.mutate({ closeOnDone: false, label: '过滤规则' })
                        }
                      >
                        保存过滤规则
                      </Button>
                    </div>
                  </div>
                </div>

                {previewQuery.isPending ? (
                  <p className="py-10 text-center text-sm text-[var(--color-muted)]">
                    正在通过内建索引器检索相关种子...
                  </p>
                ) : (
                  <div className="space-y-2 sm:max-h-96 sm:overflow-y-auto sm:pr-1">
                    {previewQuery.data?.warning ? (
                      <p className="rounded-xl border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-xs text-[light-dark(#b45309,#fcd34d)]">
                        {previewQuery.data.warning}
                      </p>
                    ) : null}
                    {shownPreviewItems.length === 0 ? (
                      <p className="py-8 text-center text-xs text-[var(--color-muted)]">
                        当前筛选条件下暂无种子条目
                      </p>
                    ) : (
                      shownPreviewItems.map((it, idx) => (
                        <div
                          key={`${it.enclosure}-${idx}`}
                          className={cn(
                            'flex flex-col gap-2 rounded-xl border px-3 py-2.5 text-xs sm:flex-row sm:items-center sm:justify-between',
                            it.status === 'will_download'
                              ? 'border-emerald-500/30 bg-emerald-500/5'
                              : it.status === 'downloaded'
                                ? 'border-sky-500/30 bg-sky-500/5'
                                : it.status === 'skipped'
                                  ? 'border-amber-500/25 bg-amber-500/5'
                                  : 'border-[var(--color-border)] bg-[var(--color-surface)] opacity-75',
                          )}
                        >
                          <div className="min-w-0 flex-1 space-y-1">
                            <p className="break-words font-medium leading-snug line-clamp-2 sm:truncate" title={it.title}>
                              {it.title}
                            </p>
                            <div className="flex flex-wrap items-center gap-1.5 text-[11px] text-[var(--color-muted)]">
                              {it.siteName ? <Badge variant="outline">{it.siteName}</Badge> : null}
                              {it.episodeLabel ? <Badge variant="outline">{it.episodeLabel}</Badge> : null}
                              <Badge
                                variant={
                                  it.status === 'will_download'
                                    ? 'success'
                                    : it.status === 'skipped'
                                      ? 'warning'
                                      : 'outline'
                                }
                              >
                                {it.status === 'will_download'
                                  ? '会下载'
                                  : it.status === 'downloaded'
                                    ? '已下载'
                                    : it.status === 'skipped'
                                      ? '已跳过'
                                      : '已过滤'}
                              </Badge>
                              {it.sizeBytes > 0 ? <span>{formatBytes(it.sizeBytes)}</span> : null}
                              {it.filterReason ? (
                                <span className="truncate">{it.filterReason}</span>
                              ) : null}
                            </div>
                          </div>

                          <div className="flex shrink-0 items-center justify-end gap-1.5 sm:justify-start">
                            {it.link ? (
                              <a
                                href={it.link}
                                target="_blank"
                                rel="noreferrer"
                                className="inline-flex h-8 items-center rounded-lg border border-[var(--color-border)] px-2 text-xs hover:border-[var(--color-accent)]"
                                title="打开种子原页面"
                              >
                                <ExternalLink className="h-3.5 w-3.5" />
                              </a>
                            ) : null}
                            <Button
                              type="button"
                              size="sm"
                              variant={it.status === 'downloaded' ? 'outline' : 'default'}
                              disabled={downloadPreviewItemMutation.isPending}
                              onClick={() => downloadPreviewItemMutation.mutate(it)}
                            >
                              <Download className="h-3.5 w-3.5" />
                              {it.status === 'downloaded' ? '重新下载' : '下载'}
                            </Button>
                          </div>
                        </div>
                      ))
                    )}
                  </div>
                )}
              </div>
            ) : null}

            {/* Detail Tab 3: TMDB Episode Table (Replaces Old E01 Pill Grid) */}
            {detailTab === 'missing' && activeSub.mediaType === 'tv' ? (
              <div className="space-y-3">
                {missingQuery.isPending ? (
                  <p className="py-10 text-center text-sm text-[var(--color-muted)]">
                    正在比对 TMDB 与媒体库分集状态...
                  </p>
                ) : missingQuery.data ? (
                  <>
                    {missingQuery.data.warning ? (
                      <p className="rounded-xl border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-xs text-[light-dark(#b45309,#fcd34d)]">
                        {missingQuery.data.warning}
                      </p>
                    ) : null}

                    {(() => {
                      const effectiveInspectSeason = missingQuery.data.season
                      const subSeasonExists =
                        !missingQuery.data.seasons?.length ||
                        missingQuery.data.seasons.some(
                          (s) => s.seasonNumber === (activeSub.season || 1),
                        )
                      const firstRegularSeason =
                        missingQuery.data.seasons?.find((s) => s.seasonNumber > 0)?.seasonNumber ?? 1
                      const canToggleSubscribeEp =
                        effectiveInspectSeason === (activeSub.season || 1) ||
                        (missingQuery.data.fallbackFromSeason ?? 0) > 0 ||
                        (!subSeasonExists && effectiveInspectSeason === firstRegularSeason)
                      return (
                        <>
                          <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/40 px-3.5 py-2.5 text-xs">
                            <div className="flex flex-wrap items-center gap-3">
                              <span>
                                TMDB 已播：{missingQuery.data.airedEpisodes}/{missingQuery.data.totalEpisodes}
                              </span>
                              <span>已推送：{missingQuery.data.downloadedCount}</span>
                              <span>
                                媒体库已入库：{missingQuery.data.mediaOnline ? missingQuery.data.libraryCount : '离线'}
                              </span>
                              <span className="font-semibold text-rose-500">
                                待补缺集：{missingQuery.data.missingEpisodes.length}
                              </span>
                            </div>
                            <div className="flex flex-wrap items-center gap-1.5">
                              {effectiveInspectSeason !== (activeSub.season || 1) &&
                              effectiveInspectSeason > 0 ? (
                                <Button
                                  type="button"
                                  size="sm"
                                  onClick={() => setSubSeasonMutation.mutate(effectiveInspectSeason)}
                                  disabled={setSubSeasonMutation.isPending}
                                >
                                  设为订阅季 (S{String(effectiveInspectSeason).padStart(2, '0')})
                                </Button>
                              ) : null}
                              {canToggleSubscribeEp ? (
                                <>
                                  <Button
                                    type="button"
                                    size="sm"
                                    variant="outline"
                                    onClick={() =>
                                      markEpisodeMutation.mutate({ action: 'mark_all_downloaded' })
                                    }
                                    disabled={markEpisodeMutation.isPending}
                                  >
                                    全部标为已下
                                  </Button>
                                  <Button
                                    type="button"
                                    size="sm"
                                    variant="outline"
                                    onClick={() =>
                                      markEpisodeMutation.mutate({ action: 'clear_downloaded' })
                                    }
                                    disabled={markEpisodeMutation.isPending}
                                  >
                                    清空已下
                                  </Button>
                                </>
                              ) : null}
                              <Button
                                type="button"
                                size="sm"
                                variant="outline"
                                onClick={() => void missingQuery.refetch()}
                              >
                                <RefreshCw className="h-3.5 w-3.5" />
                                刷新分集
                              </Button>
                            </div>
                          </div>

                          {missingQuery.data.seasons && missingQuery.data.seasons.length > 1 ? (
                            <div className="flex flex-wrap gap-1.5">
                              {missingQuery.data.seasons.map((ss) => (
                                <button
                                  key={ss.seasonNumber}
                                  type="button"
                                  onClick={() => setInspectSeason(ss.seasonNumber)}
                                  className={cn(
                                    'cursor-pointer rounded-full border px-3 py-1 text-xs font-medium transition-colors',
                                    effectiveInspectSeason === ss.seasonNumber
                                      ? 'border-[var(--color-accent)] bg-[var(--color-accent)] text-white'
                                      : 'border-[var(--color-border)] bg-[var(--color-elevated)] hover:border-[var(--color-accent)]',
                                  )}
                                >
                                  {ss.seasonNumber === 0 ? '特别篇 S00' : `第 ${ss.seasonNumber} 季`} (
                                  {ss.episodeCount} 集)
                                </button>
                              ))}
                            </div>
                          ) : null}

                          <div className="table-wrapper max-h-80">
                            <table className="responsive-table">
                              <thead>
                                <tr>
                                  <th>集号</th>
                                  <th>TMDB 分集标题</th>
                                  <th>首播日期</th>
                                  <th>状态</th>
                                  {canToggleSubscribeEp ? <th>操作</th> : null}
                                </tr>
                              </thead>
                              <tbody>
                                {missingQuery.data.episodes.map((ep) => (
                                  <tr key={ep.episodeNumber}>
                                    <td data-label="集号" className="whitespace-nowrap font-mono text-xs">
                                      E{String(ep.episodeNumber).padStart(2, '0')}
                                    </td>
                                    <td data-label="分集标题" className="max-w-xs truncate" title={ep.name}>
                                      {ep.name || `第 ${ep.episodeNumber} 集`}
                                    </td>
                                    <td
                                      data-label="首播日期"
                                      className="whitespace-nowrap text-xs text-[var(--color-muted)]"
                                    >
                                      {ep.airDate || '-'}
                                    </td>
                                    <td data-label="状态" className="whitespace-nowrap">
                                      {ep.inLibrary ? (
                                        <Badge variant="success">已入库</Badge>
                                      ) : ep.downloaded ? (
                                        <Badge variant="default">已推送</Badge>
                                      ) : ep.missing ? (
                                        <Badge variant="danger">缺失</Badge>
                                      ) : ep.aired ? (
                                        <span
                                          className="inline-flex items-center rounded-full border border-amber-500/35 bg-amber-500/15 px-2 py-0.5 text-[11px] font-medium text-amber-600 dark:text-amber-400"
                                          title="小于当前设定的起始集数，不计入待补缺集"
                                        >
                                          已跳过
                                        </span>
                                      ) : (
                                        <Badge variant="outline">未开播</Badge>
                                      )}
                                    </td>
                                    {canToggleSubscribeEp ? (
                                      <td data-label="操作" className="whitespace-nowrap">
                                        <Button
                                          type="button"
                                          size="sm"
                                          variant="outline"
                                          disabled={markEpisodeMutation.isPending}
                                          onClick={() =>
                                            markEpisodeMutation.mutate({
                                              action: ep.downloaded
                                                ? 'unmark_downloaded'
                                                : 'mark_downloaded',
                                              episode: ep.episodeNumber,
                                            })
                                          }
                                        >
                                          {ep.downloaded ? '取消已下' : '标为已下'}
                                        </Button>
                                      </td>
                                    ) : null}
                                  </tr>
                                ))}
                              </tbody>
                            </table>
                          </div>
                        </>
                      )
                    })()}
                  </>
                ) : null}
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
                value={rssForm.mode ?? 'N'}
                onChange={(e) => {
                  const nextMode = e.target.value as 'N' | 'D' | 'R'
                  setRssForm({
                    ...rssForm,
                    mode: nextMode,
                    notifyEnabled: nextMode === 'N' ? true : rssForm.notifyEnabled,
                  })
                }}
                className="h-9 w-full rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)] px-3 text-sm"
              >
                <option value="N">仅检查更新并通知（不自动下载）</option>
                <option value="R">仅下载命中我影视订阅的条目（需开启识别 TMDB）</option>
                <option value="D">符合过滤规则即直接下载</option>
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

          <div className="space-y-3 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/40 p-3.5">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <label className="flex items-center gap-2 text-sm font-medium">
                <Switch
                  checked={rssForm.notifyEnabled ?? false}
                  onCheckedChange={(v) => setRssForm({ ...rssForm, notifyEnabled: v })}
                />
                发现新资源时推送通知
              </label>
              <span className="text-[11px] text-[var(--color-muted)]">
                复用系统消息通知的「订阅 / 完结」渠道
              </span>
            </div>

            {rssForm.notifyEnabled ? (
              <div className="space-y-2 border-t border-[var(--color-border)]/70 pt-2.5">
                <div className="flex flex-wrap items-center gap-2">
                  <label className="text-xs text-[var(--color-muted)]">通知频率（天，0 = 有更新即发）：</label>
                  <Input
                    type="number"
                    min={0}
                    className="h-8 w-24"
                    value={rssForm.notifyIntervalDays ?? 1}
                    onChange={(e) =>
                      setRssForm({
                        ...rssForm,
                        notifyIntervalDays: Math.max(0, Number(e.target.value) || 0),
                      })
                    }
                  />
                  <div className="flex flex-wrap items-center gap-1.5">
                    {[
                      { days: 0, label: '有更新即发' },
                      { days: 1, label: '每 1 天' },
                      { days: 3, label: '每 3 天' },
                      { days: 7, label: '每 7 天' },
                    ].map((opt) => (
                      <button
                        key={opt.days}
                        type="button"
                        onClick={() => setRssForm({ ...rssForm, notifyIntervalDays: opt.days })}
                        className={cn(
                          'cursor-pointer rounded-full border px-2.5 py-0.5 text-xs transition-colors',
                          (rssForm.notifyIntervalDays ?? 1) === opt.days
                            ? 'border-[var(--color-accent)] bg-[var(--color-accent)] text-white'
                            : 'border-[var(--color-border)] bg-[var(--color-surface)] hover:border-[var(--color-accent)]',
                        )}
                      >
                        {opt.label}
                      </button>
                    ))}
                  </div>
                </div>
                <p className="text-[11px] text-[var(--color-muted)]">
                  首次巡检仅记录当前列表为基线，不会把历史老资源当新更新推送；后续有新发布按频率汇总通知，无更新不打扰。
                </p>
              </div>
            ) : null}
          </div>

          <div className="flex flex-wrap gap-6">
            <label className="flex items-center gap-2 text-sm">
              <Switch
                checked={rssForm.recognizeEnabled ?? false}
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
              启用后台定时巡检（关闭则暂停自动下载与通知，仅手动浏览）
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
                    {it.processed ? <CheckCircle2 className="h-3.5 w-3.5 text-emerald-500" /> : null}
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
      {/* Dedicated Generic RSS Full Resource Browser Dialog */}
      <dialog
        ref={rssBrowseDlgRef}
        aria-labelledby={rssBrowseTitleId}
        closedby="any"
        onClose={() => setBrowsingRssTask(null)}
        className="app-dialog w-[min(96vw,64rem)]"
      >
        {browsingRssTask ? (
          <div className="space-y-4 p-5">
            <div className="flex items-start justify-between gap-3 border-b border-[var(--color-border)] pb-3">
              <div className="min-w-0">
                <div className="flex flex-wrap items-center gap-2">
                  <h2 id={rssBrowseTitleId} className="truncate text-lg font-semibold">
                    {browsingRssTask.name} · 资源浏览
                  </h2>
                  <Badge variant={browsingRssTask.enabled ? 'success' : 'outline'}>
                    {!browsingRssTask.enabled
                      ? '仅手动浏览'
                      : browsingRssTask.mode === 'N'
                        ? '定时监控通知'
                        : '定时自动下载'}
                  </Badge>
                </div>
                <p className="mt-0.5 truncate font-mono text-xs text-[var(--color-muted)]">
                  {browsingRssTask.rssUrl}
                </p>
              </div>
              <Button
                type="button"
                variant="ghost"
                size="sm"
                onClick={() => rssBrowseDlgRef.current?.close()}
              >
                <X className="h-4 w-4" />
              </Button>
            </div>

            <div className="space-y-3 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/40 p-3">
              <div className="flex flex-wrap items-center gap-2">
                <div className="relative min-w-52 flex-1">
                  <Search className="pointer-events-none absolute top-2.5 left-2.5 h-4 w-4 text-[var(--color-muted)]" />
                  <Input
                    value={rssBrowseSearch}
                    onChange={(e) => setRssBrowseSearch(e.target.value)}
                    placeholder="按标题关键词筛选（例如番剧名、1080p、字幕组）..."
                    className="pl-8"
                  />
                </div>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  onClick={() =>
                    setRssBrowseSort((s) => (s === 'newest' ? 'oldest' : 'newest'))
                  }
                >
                  {rssBrowseSort === 'newest' ? (
                    <ArrowDown className="h-3.5 w-3.5" />
                  ) : (
                    <ArrowUp className="h-3.5 w-3.5" />
                  )}
                  {rssBrowseSort === 'newest' ? '最新在前' : '最早在前'}
                </Button>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={rssBrowseQuery.isFetching}
                  onClick={() => void rssBrowseQuery.refetch()}
                >
                  <RefreshCw
                    className={cn('h-3.5 w-3.5', rssBrowseQuery.isFetching && 'animate-spin')}
                  />
                  刷新列表
                </Button>
              </div>

              <div className="flex flex-wrap items-center gap-1.5 text-xs">
                <button
                  type="button"
                  onClick={() => setRssBrowseFilter('all')}
                  className={cn(
                    'cursor-pointer rounded-full border px-2.5 py-0.5 font-medium transition-colors',
                    rssBrowseFilter === 'all'
                      ? 'border-[var(--color-accent)] bg-[var(--color-accent)] text-white'
                      : 'border-[var(--color-border)] bg-[var(--color-surface)] text-[var(--color-muted)]',
                  )}
                >
                  全部 {rssBrowseCounts.total}
                </button>
                <button
                  type="button"
                  onClick={() =>
                    setRssBrowseFilter((f) => (f === 'match' ? 'all' : 'match'))
                  }
                  className={cn(
                    'cursor-pointer rounded-full border px-2.5 py-0.5 font-medium transition-colors',
                    rssBrowseFilter === 'match'
                      ? 'border-emerald-500 bg-emerald-500 text-white'
                      : 'border-emerald-500/30 bg-emerald-500/15 text-[light-dark(#047857,#6ee7b7)]',
                  )}
                >
                  规则命中 {rssBrowseCounts.match}
                </button>
                <button
                  type="button"
                  onClick={() =>
                    setRssBrowseFilter((f) => (f === 'processed' ? 'all' : 'processed'))
                  }
                  className={cn(
                    'cursor-pointer rounded-full border px-2.5 py-0.5 font-medium transition-colors',
                    rssBrowseFilter === 'processed'
                      ? 'border-sky-500 bg-sky-500 text-white'
                      : 'border-sky-500/30 bg-sky-500/15 text-[light-dark(#0369a1,#7dd3fc)]',
                  )}
                >
                  已下载 {rssBrowseCounts.processed}
                </button>
                <button
                  type="button"
                  onClick={() =>
                    setRssBrowseFilter((f) => (f === 'excluded' ? 'all' : 'excluded'))
                  }
                  className={cn(
                    'cursor-pointer rounded-full border px-2.5 py-0.5 font-medium transition-colors',
                    rssBrowseFilter === 'excluded'
                      ? 'border-[var(--color-text)] bg-[var(--color-text)] text-[var(--color-surface)]'
                      : 'border-[var(--color-border)] bg-[var(--color-surface)] text-[var(--color-muted)]',
                  )}
                >
                  规则排除 {rssBrowseCounts.excluded}
                </button>
              </div>
            </div>

            {rssBrowseQuery.isPending ? (
              <p className="py-12 text-center text-sm text-[var(--color-muted)]">
                正在拉取 RSS 全部资源条目...
              </p>
            ) : rssBrowseQuery.isError ? (
              <p className="rounded-xl border border-rose-500/30 bg-rose-500/10 px-4 py-3 text-sm text-rose-500">
                拉取失败：{(rssBrowseQuery.error as Error)?.message || '请检查 RSS 地址或网络代理设置'}
              </p>
            ) : rssBrowseItems.length === 0 ? (
              <p className="py-10 text-center text-sm text-[var(--color-muted)]">
                当前筛选条件下暂无条目
              </p>
            ) : (
              <div className="max-h-[60vh] space-y-2 overflow-y-auto pr-1">
                {rssBrowseItems.map((it, idx) => (
                  <div
                    key={`${it.enclosure || it.link}-${idx}`}
                    className={cn(
                      'flex flex-wrap items-center justify-between gap-3 rounded-xl border px-3.5 py-2.5 text-xs',
                      it.processed
                        ? 'border-sky-500/30 bg-sky-500/5'
                        : it.filterMatch
                          ? 'border-emerald-500/30 bg-emerald-500/5'
                          : 'border-[var(--color-border)] bg-[var(--color-surface)] opacity-80',
                    )}
                  >
                    <div className="min-w-0 flex-1 space-y-1">
                      <p className="break-all font-medium" title={it.title}>
                        {it.title}
                      </p>
                      <div className="flex flex-wrap items-center gap-1.5 text-[11px] text-[var(--color-muted)]">
                        {it.processed ? (
                          <Badge variant="outline">已下载</Badge>
                        ) : it.filterMatch ? (
                          <Badge variant="success">规则命中</Badge>
                        ) : (
                          <Badge variant="outline">{it.filterReason || '规则排除'}</Badge>
                        )}
                        {it.sizeBytes > 0 ? <span>{formatBytes(it.sizeBytes)}</span> : null}
                        {it.pubDate ? <span>{it.pubDate}</span> : null}
                      </div>
                    </div>

                    <div className="flex shrink-0 items-center gap-1.5">
                      {it.link ? (
                        <a
                          href={it.link}
                          target="_blank"
                          rel="noreferrer"
                          className="inline-flex h-8 items-center gap-1 rounded-lg border border-[var(--color-border)] px-2.5 text-xs font-medium hover:border-[var(--color-accent)]"
                          title="在新标签页打开资源原网页"
                        >
                          <ExternalLink className="h-3.5 w-3.5" />
                          打开网址
                        </a>
                      ) : null}
                      <Button
                        type="button"
                        size="sm"
                        variant={it.processed ? 'outline' : 'default'}
                        disabled={
                          rssBrowseDownloadMutation.isPending || (!it.enclosure && !it.link)
                        }
                        onClick={() => rssBrowseDownloadMutation.mutate(it)}
                      >
                        <Download className="h-3.5 w-3.5" />
                        {it.processed ? '重新下载' : '下载'}
                      </Button>
                    </div>
                  </div>
                ))}
              </div>
            )}
          </div>
        ) : null}
      </dialog>
    </div>
  )
}
