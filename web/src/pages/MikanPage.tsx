import { FormEvent, useCallback, useEffect, useId, useMemo, useRef, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import {
  ArrowDown,
  ArrowUp,
  Calendar,
  Check,
  CheckSquare,
  Citrus,
  Code2,
  Copy,
  Download,
  ExternalLink,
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
  Settings2,
  SlidersHorizontal,
  Sparkles,
  Trash2,
  Tv,
  X,
} from 'lucide-react'
import {
  MikanAccountSyncConfig,
  MikanAccountSyncResult,
  MikanDefaultSettings,
  MikanHistoryItem,
  MikanMissingReport,
  MikanQuickPreset,
  MikanRSSPreviewItem,
  MikanSubscription,
  MikanTMDBEpisodesResponse,
  MultiDownloadersResponse,
  apiRequest,
  copyTextWithFallback,
} from '@/lib/api'
import { MikanAccountSyncPanel } from '@/components/MikanAccountSyncPanel'
import { formatBytes, formatRelativeTime } from '@/lib/format'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { FloatingToastItem, FloatingToastStack } from '@/components/ui/floating-toast'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { cn } from '@/lib/utils'

type MikanTab = 'subs' | 'calendar' | 'history'
type PreviewStatusKey =
  | 'will_download'
  | 'failed'
  | 'downloaded'
  | 'skipped'
  | 'unrecognized'
  | 'filtered'

const RSS_PREVIEW_STALE_MS = 10 * 60 * 1000 // 10 minutes cooldown
const MISSING_STALE_MS = 5 * 60 * 1000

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

function safeRegexTest(pattern: string, text: string): boolean {
  const p = pattern.trim()
  if (!p) return false
  try {
    return new RegExp(p, 'i').test(text)
  } catch {
    return text.toLowerCase().includes(p.toLowerCase())
  }
}

function evaluateFilterLive(
  title: string,
  quickIncludes: string[],
  customInclude: string,
  customExclude: string,
  presets: MikanQuickPreset[],
): { ok: boolean; reason: string } {
  const presetMap = new Map(presets.map((p) => [p.key, p]))
  for (const key of quickIncludes) {
    const p = presetMap.get(key)
    if (!p) continue
    if (!safeRegexTest(p.pattern, title)) {
      return { ok: false, reason: `不含「${p.label}」` }
    }
  }
  if (customInclude.trim() && !safeRegexTest(customInclude, title)) {
    return { ok: false, reason: '未命中自定义包含' }
  }
  if (customExclude.trim() && safeRegexTest(customExclude, title)) {
    return { ok: false, reason: '命中自定义排除' }
  }
  return { ok: true, reason: '匹配通过' }
}

function parseEpisodeSortTuple(epKey: string, season: number, episode: number): [number, number] {
  const m = /^S(\d+)E(\d+)/i.exec((epKey || '').trim())
  if (m) {
    return [Number.parseInt(m[1], 10) || 0, Number.parseInt(m[2], 10) || 0]
  }
  if (episode > 0) {
    return [season || 1, episode]
  }
  return [9999, 9999]
}

function buildMikanBangumiUrl(sub: MikanSubscription, customDomain?: string): string {
  if (sub.bangumiUrl) return sub.bangumiUrl
  if (!sub.bangumiId) return ''
  let base = 'https://mikanani.me'
  const d = (customDomain || '').trim().replace(/\/+$/, '')
  if (d) {
    base = d.includes('://') ? d : `https://${d}`
  }
  return `${base}/Home/Bangumi/${sub.bangumiId}`
}

export function MikanPage() {
  const qc = useQueryClient()
  const [tab, setTab] = useState<MikanTab>('subs')
  const [toasts, setToasts] = useState<FloatingToastItem[]>([])
  const toastIdRef = useRef(1)
  const [selectMode, setSelectMode] = useState(false)
  const [selectedIds, setSelectedIds] = useState<string[]>([])
  const [showHidden, setShowHidden] = useState(false)

  // Add subscription modal
  const addDlgRef = useRef<HTMLDialogElement>(null)
  const addTitleId = useId()
  const [addForm, setAddForm] = useState({
    rssUrl: '',
    name: '',
    season: 1,
    disableOffset: false,
    skipNoEpisode: true,
    enabled: false,
    quickIncludes: [] as string[],
    customInclude: '',
    customExclude: '',
    intervalMinutes: 120,
  })
  const [addPreview, setAddPreview] = useState<MikanRSSPreviewItem[] | null>(null)

  // Global Settings modal
  const settingsDlgRef = useRef<HTMLDialogElement>(null)
  const settingsTitleId = useId()
  const [settingsDraft, setSettingsDraft] = useState<MikanDefaultSettings | null>(null)

  // Unified "Mikan 账号" modal (Tab 1: 蜜柑账号同步, Tab 2: 油猴脚本)
  const scriptDlgRef = useRef<HTMLDialogElement>(null)
  const scriptTitleId = useId()
  const [mikanAddOpen, setMikanAddOpen] = useState(false)
  const [mikanAddTab, setMikanAddTab] = useState<'sync' | 'userscript'>('sync')
  const [scriptOrigin, setScriptOrigin] = useState(() => window.location.origin)
  const [copiedScript, setCopiedScript] = useState(false)
  const [copyErr, setCopyErr] = useState('')

  // Detail / Edit / Filter & Preview / TMDB Episodes modal
  const detailDlgRef = useRef<HTMLDialogElement>(null)
  const detailTitleId = useId()
  const [activeSub, setActiveSub] = useState<MikanSubscription | null>(null)
  const [detailTab, setDetailTab] = useState<'edit' | 'preview' | 'missing'>('edit')
  const [editSub, setEditSub] = useState<MikanSubscription | null>(null)
  const [rescrapeTMDBId, setRescrapeTMDBId] = useState('')
  const [rescrapeSeason, setRescrapeSeason] = useState('1')
  const [viewedTMDBSeason, setViewedTMDBSeason] = useState<number>(1)
  const [previewStatusFilter, setPreviewStatusFilter] = useState<'all' | PreviewStatusKey>('all')
  const [previewSortOrder, setPreviewSortOrder] = useState<'asc' | 'desc'>('asc')

  const presetsQuery = useQuery({
    queryKey: ['mikan-presets'],
    queryFn: () => apiRequest<{ presets: MikanQuickPreset[] }>('/api/mikan/presets'),
  })

  const settingsQuery = useQuery({
    queryKey: ['mikan-settings'],
    queryFn: () => apiRequest<MikanDefaultSettings>('/api/mikan/settings'),
  })

  const accountSyncConfigQuery = useQuery({
    queryKey: ['mikan-account-sync-config'],
    queryFn: () => apiRequest<MikanAccountSyncConfig>('/api/mikan/account-sync/config'),
  })

  const quickSyncMutation = useMutation({
    mutationFn: () =>
      apiRequest<MikanAccountSyncResult>('/api/mikan/account-sync/sync', {
        method: 'POST',
        body: JSON.stringify({ mode: 'incremental' }),
      }),
    onSuccess: (res) => {
      qc.setQueryData(['mikan-account-sync-config'], res.config)
      if (res.needsInit) {
        setMikanAddTab('sync')
        setMikanAddOpen(true)
        scriptDlgRef.current?.showModal()
        flash(res.message || '首次使用请先选择导入方式')
        return
      }
      void qc.invalidateQueries({ queryKey: ['mikan-subs'] })
      void qc.invalidateQueries({ queryKey: ['mikan-account-sync-preview'] })
      flash(res.message || '同步完成')
    },
    onError: flashErr,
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
      apiRequest<{ apiKey: string; pushUrl: string; installUrl: string; script: string }>(
        `/api/mikan/userscript?origin=${encodeURIComponent(window.location.origin)}`,
      ),
    enabled: false,
  })

  // Only fetched when user opens the TMDB Episodes tab, with 5-minute cooldown cache per season
  const missingQuery = useQuery({
    queryKey: ['mikan-missing', activeSub?.id, viewedTMDBSeason],
    queryFn: () =>
      apiRequest<MikanMissingReport>(
        `/api/mikan/subs/${activeSub?.id}/missing?season=${viewedTMDBSeason}`,
      ),
    enabled: Boolean(activeSub?.id) && detailTab === 'missing',
    staleTime: MISSING_STALE_MS,
  })

  const tmdbEpisodesQuery = useQuery({
    queryKey: ['mikan-tmdb-episodes', activeSub?.id, viewedTMDBSeason],
    queryFn: () =>
      apiRequest<MikanTMDBEpisodesResponse>(
        `/api/mikan/subs/${activeSub?.id}/tmdb-episodes?season=${viewedTMDBSeason}`,
      ),
    enabled: Boolean(activeSub?.id && activeSub.tmdbId > 0) && detailTab === 'missing',
    staleTime: MISSING_STALE_MS,
  })

  // Only fetched when user switches to Filter & Live Preview tab, cached with 10-minute cooldown!
  const previewQuery = useQuery({
    queryKey: ['mikan-preview', activeSub?.id],
    queryFn: () =>
      apiRequest<{ items: MikanRSSPreviewItem[] }>(`/api/mikan/subs/${activeSub?.id}/preview`, {
        method: 'POST',
        body: JSON.stringify({}),
      }),
    enabled: Boolean(activeSub?.id) && detailTab === 'preview',
    staleTime: RSS_PREVIEW_STALE_MS,
    gcTime: RSS_PREVIEW_STALE_MS * 2,
  })

  useEffect(() => {
    if (settingsQuery.data && !settingsDraft) {
      setSettingsDraft(settingsQuery.data)
    }
  }, [settingsQuery.data, settingsDraft])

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
    const msg = err instanceof Error ? err.message : '操作失败'
    pushToast('error', msg)
  }

  function syncSubDownloadState(updated: MikanSubscription) {
    setActiveSub(updated)
    setEditSub((prev) =>
      prev && prev.id === updated.id
        ? {
            ...prev,
            downloadedEnclosures: updated.downloadedEnclosures,
            downloadedEpisodes: updated.downloadedEpisodes,
            episodeVersions: updated.episodeVersions,
            failedEnclosures: updated.failedEnclosures,
            downloadCount: updated.downloadCount,
            updatedAt: updated.updatedAt,
          }
        : updated,
    )
  }

  const createMutation = useMutation({
    mutationFn: () =>
      apiRequest<{ duplicate: boolean; item: MikanSubscription }>('/api/mikan/subs', {
        method: 'POST',
        body: JSON.stringify({
          rssUrl: addForm.rssUrl,
          name: addForm.name,
          season: addForm.season,
          disableOffset: addForm.disableOffset,
          skipNoEpisodeOverride: addForm.skipNoEpisode,
          enabledOverride: addForm.enabled,
          quickIncludes: addForm.quickIncludes,
          customInclude: addForm.customInclude,
          customExclude: addForm.customExclude,
          intervalMinutes: addForm.intervalMinutes,
        }),
      }),
    onSuccess: (res) => {
      void qc.invalidateQueries({ queryKey: ['mikan-subs'] })
      void qc.invalidateQueries({ queryKey: ['subscribe-calendar'] })
      addDlgRef.current?.close()
      setAddPreview(null)
      flash(
        res.duplicate
          ? `《${res.item.name}》已在订阅列表中`
          : `已添加订阅：《${res.item.name}》（${res.item.enabled ? '订阅和下载' : '仅订阅'}）`,
      )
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
          disableOffset: addForm.disableOffset,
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
      void qc.invalidateQueries({ queryKey: ['subscribe-calendar'] })
      if (activeSub?.id) {
        void qc.invalidateQueries({ queryKey: ['mikan-missing', activeSub.id] })
      }
      flash(`检查完成，新推送 ${res.downloaded} 集到下载器`)
    },
    onError: flashErr,
  })

  const quickUpdateSubMutation = useMutation({
    mutationFn: (sub: MikanSubscription) =>
      apiRequest<MikanSubscription>(`/api/mikan/subs/${sub.id}`, {
        method: 'PUT',
        body: JSON.stringify(sub),
      }),
    onSuccess: (updated) => {
      if (activeSub?.id === updated.id) {
        setActiveSub(updated)
        setEditSub(updated)
      }
      void qc.invalidateQueries({ queryKey: ['mikan-subs'] })
      void qc.invalidateQueries({ queryKey: ['subscribe-calendar'] })
      flash(`《${updated.name}》已切换为「${updated.enabled ? '订阅和下载' : '仅订阅'}」`)
    },
    onError: flashErr,
  })

  const deleteSubMutation = useMutation({
    mutationFn: (id: string) => apiRequest(`/api/mikan/subs/${id}`, { method: 'DELETE' }),
    onSuccess: (_, id) => {
      if (activeSub?.id === id) {
        detailDlgRef.current?.close()
        setActiveSub(null)
      }
      void qc.invalidateQueries({ queryKey: ['mikan-subs'] })
      void qc.invalidateQueries({ queryKey: ['subscribe-calendar'] })
      flash('已删除该 Mikan 订阅')
    },
    onError: flashErr,
  })

  const batchMutation = useMutation({
    mutationFn: (
      action:
        | 'enable'
        | 'disable'
        | 'hide'
        | 'unhide'
        | 'disable_offset'
        | 'enable_offset'
        | 'delete'
        | 'check',
    ) =>
      apiRequest<{ affected: number }>('/api/mikan/subs/batch', {
        method: 'POST',
        body: JSON.stringify({ ids: selectedIds, action }),
      }),
    onSuccess: (res, action) => {
      const labelMap: Record<string, string> = {
        enable: '设为订阅和下载',
        disable: '设为仅订阅',
        hide: '隐藏海报',
        unhide: '取消隐藏',
        disable_offset: '禁用季集偏移',
        enable_offset: '启用季集偏移',
        check: '立即检查',
        delete: '批量删除',
      }
      setSelectedIds([])
      void qc.invalidateQueries({ queryKey: ['mikan-subs'] })
      void qc.invalidateQueries({ queryKey: ['subscribe-calendar'] })
      flash(`批量「${labelMap[action] || action}」完成，影响 ${res.affected} 项`)
    },
    onError: flashErr,
  })

  const updateSubMutation = useMutation({
    mutationFn: (vars: { sub: MikanSubscription; closeOnSuccess?: boolean; label?: string }) =>
      apiRequest<MikanSubscription>(`/api/mikan/subs/${vars.sub.id}`, {
        method: 'PUT',
        body: JSON.stringify(vars.sub),
      }),
    onSuccess: (updated, vars) => {
      const rssChanged = Boolean(activeSub && activeSub.rssUrl !== vars.sub.rssUrl)
      setActiveSub(updated)
      setEditSub(updated)
      setRescrapeSeason(String(updated.season || 1))
      void qc.invalidateQueries({ queryKey: ['mikan-subs'] })
      void qc.invalidateQueries({ queryKey: ['mikan-missing', updated.id] })
      void qc.invalidateQueries({ queryKey: ['subscribe-calendar'] })
      if (rssChanged) {
        void qc.invalidateQueries({ queryKey: ['mikan-preview', updated.id] })
      }
      const suffix = vars.label || '配置'
      if (vars.closeOnSuccess) {
        detailDlgRef.current?.close()
      }
      flash(`已保存《${updated.name}》${suffix}`)
    },
    onError: flashErr,
  })

  const rescrapeMutation = useMutation({
    mutationFn: (override?: { tmdbId?: number; season?: number }) =>
      apiRequest<MikanSubscription>(`/api/mikan/subs/${activeSub?.id}/rescrape`, {
        method: 'POST',
        body: JSON.stringify({
          tmdbId: override?.tmdbId ?? (Number(rescrapeTMDBId) || 0),
          season: override?.season ?? (Number(rescrapeSeason) || 1),
        }),
      }),
    onSuccess: (updated) => {
      setActiveSub(updated)
      setEditSub(updated)
      setRescrapeTMDBId(updated.tmdbId > 0 ? String(updated.tmdbId) : '')
      setRescrapeSeason(String(updated.season || 1))
      setViewedTMDBSeason(updated.season || 1)
      void qc.invalidateQueries({ queryKey: ['mikan-subs'] })
      void qc.invalidateQueries({ queryKey: ['mikan-missing', updated.id] })
      void qc.invalidateQueries({ queryKey: ['mikan-tmdb-episodes', updated.id] })
      void qc.invalidateQueries({ queryKey: ['mikan-preview', updated.id] })
      void qc.invalidateQueries({ queryKey: ['subscribe-calendar'] })
      const epInfo =
        (updated.startEpisode ?? 1) > 1
          ? `起始第 ${updated.startEpisode} 集 / 共 ${updated.totalEpisodes} 集`
          : `共 ${updated.totalEpisodes} 集`
      flash(
        `已重新匹配 TMDB：《${updated.name}》S${String(updated.season).padStart(2, '0')}（${epInfo}）`,
      )
    },
    onError: flashErr,
  })

  const markEpisodeMutation = useMutation({
    mutationFn: (vars: {
      action: 'mark_downloaded' | 'unmark_downloaded' | 'reset_failed' | 'clear_history'
      episodeKey?: string
      enclosure?: string
      episodeKeys?: string[]
      enclosures?: string[]
    }) =>
      apiRequest<MikanSubscription>(`/api/mikan/subs/${activeSub?.id}/episode`, {
        method: 'POST',
        body: JSON.stringify(vars),
      }),
    onSuccess: (updated, vars) => {
      syncSubDownloadState(updated)
      void qc.invalidateQueries({ queryKey: ['mikan-subs'] })
      void qc.invalidateQueries({ queryKey: ['mikan-missing', updated.id] })
      void qc.invalidateQueries({ queryKey: ['subscribe-calendar'] })
      if (vars.action === 'clear_history') {
        flash(`已清空《${updated.name}》的已下记录，下次检查可重新下载`)
      } else if (vars.action === 'reset_failed') {
        flash('已重置下载失败重试计数')
      } else if (vars.action === 'mark_downloaded') {
        flash(vars.episodeKeys && vars.episodeKeys.length > 1 ? '已批量标记为已下载' : '已标记为已下载')
      } else if (vars.action === 'unmark_downloaded') {
        flash(vars.episodeKeys && vars.episodeKeys.length > 1 ? '已批量取消已下载标记' : '已取消已下载标记')
      }
    },
    onError: flashErr,
  })

  const downloadItemMutation = useMutation({
    mutationFn: (vars: { enclosure: string; title: string }) =>
      apiRequest<{ ok: boolean; subscription?: MikanSubscription }>(`/api/mikan/subs/${activeSub?.id}/download`, {
        method: 'POST',
        body: JSON.stringify(vars),
      }),
    onSuccess: (res) => {
      if (res.subscription) {
        syncSubDownloadState(res.subscription)
      }
      void qc.invalidateQueries({ queryKey: ['mikan-subs'] })
      void qc.invalidateQueries({ queryKey: ['mikan-missing', activeSub?.id] })
      void qc.invalidateQueries({ queryKey: ['mikan-tmdb-episodes', activeSub?.id] })
      void qc.invalidateQueries({ queryKey: ['subscribe-calendar'] })
      flash('已推送单集下载任务到下载器并标记为已下载')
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
      flash('已保存 Mikan 全局设置')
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

  const resubscribeHistoryMutation = useMutation({
    mutationFn: (id: string) =>
      apiRequest<{ ok: boolean; item: MikanSubscription }>(`/api/mikan/history/${id}/resubscribe`, {
        method: 'POST',
      }),
    onSuccess: (res) => {
      void qc.invalidateQueries({ queryKey: ['mikan-history'] })
      void qc.invalidateQueries({ queryKey: ['mikan-subs'] })
      void qc.invalidateQueries({ queryKey: ['subscribe-calendar'] })
      flash(`已重新订阅：《${res.item.name}》（${res.item.enabled ? '订阅和下载' : '仅订阅'}）`)
    },
    onError: flashErr,
  })

  const refreshTMDBEpisodesMutation = useMutation({
    mutationFn: () =>
      apiRequest<MikanTMDBEpisodesResponse>(
        `/api/mikan/subs/${activeSub?.id}/tmdb-episodes?season=${viewedTMDBSeason}&refresh=1`,
      ),
    onSuccess: (data) => {
      qc.setQueryData(['mikan-tmdb-episodes', activeSub?.id, viewedTMDBSeason], data)
      void missingQuery.refetch()
      flash('已刷新 TMDB 分集与入库状态')
    },
    onError: flashErr,
  })

  function openDetail(sub: MikanSubscription, initialTab: 'edit' | 'preview' | 'missing' = 'edit') {
    setActiveSub(sub)
    setEditSub(sub)
    setRescrapeTMDBId(sub.tmdbId > 0 ? String(sub.tmdbId) : '')
    setRescrapeSeason(String(sub.season || 1))
    setViewedTMDBSeason(sub.season || 1)
    setPreviewStatusFilter('all')
    setDetailTab(initialTab)
    detailDlgRef.current?.showModal()
  }

  function togglePreset(list: string[], key: string): string[] {
    return list.includes(key) ? list.filter((x) => x !== key) : [...list, key]
  }

  const presets = presetsQuery.data?.presets ?? []
  const subs = subsQuery.data?.items ?? []
  const historyItems = historyQuery.data?.items ?? []
  const hiddenCount = subs.filter((s) => s.hidden).length
  const visibleSubs = useMemo(
    () => (showHidden ? subs : subs.filter((s) => !s.hidden)),
    [subs, showHidden],
  )

  // Live userscript code synchronized with editable server origin.
  const cleanOrigin = (scriptOrigin.trim() || window.location.origin).replace(/\/+$/, '')
  const displayedScript = useMemo(() => {
    const raw = scriptQuery.data?.script || ''
    if (!raw) return ''
    return raw.replace(/const SERVER_URL = "[^"]*";/, `const SERVER_URL = ${JSON.stringify(cleanOrigin)};`)
  }, [scriptQuery.data?.script, cleanOrigin])
  const directInstallUrl = `/mikan.user.js?origin=${encodeURIComponent(cleanOrigin)}`
  const downloadUserscriptUrl = `/mikan.user.js?download=1&origin=${encodeURIComponent(cleanOrigin)}`

  // Live client-side filter evaluation + legacy group-first & episode asc/desc sorting!
  const livePreviewRows = useMemo(() => {
    const rawItems = previewQuery.data?.items ?? []
    if (!editSub) return []
    const dlEnc = new Set(activeSub?.downloadedEnclosures ?? [])
    const dlEps = new Set(activeSub?.downloadedEpisodes ?? [])
    const epVers = activeSub?.episodeVersions ?? {}
    const failed = activeSub?.failedEnclosures ?? {}

    const evals = rawItems.map((it, origIdx) => {
      const f = evaluateFilterLive(
        it.title,
        editSub.quickIncludes ?? [],
        editSub.customInclude ?? '',
        editSub.customExclude ?? '',
        presets,
      )
      return { it, origIdx, filterOk: f.ok, filterReason: f.reason }
    })

    // First pass: find exact-downloaded episodes & highest revision per episode among non-downloaded matching items
    const bestRevByEp = new Map<string, number>()
    const hasExactDlByEp = new Set<string>()
    for (const row of evals) {
      if (row.it.isRecap) continue
      const isEncDl = Boolean(row.it.enclosure && dlEnc.has(row.it.enclosure))
      if (isEncDl && row.it.episodeKey) {
        hasExactDlByEp.add(row.it.episodeKey)
      }
      if (!row.filterOk || !row.it.episodeKey) continue
      const recVer = epVers[row.it.episodeKey] ?? 0
      const isEpDl = dlEps.has(row.it.episodeKey) && (recVer === 0 || recVer >= (row.it.revision || 1))
      if (isEncDl || isEpDl) continue
      const rev = row.it.revision || 1
      if (rev > (bestRevByEp.get(row.it.episodeKey) ?? 0)) {
        bestRevByEp.set(row.it.episodeKey, rev)
      }
    }

    const seenActiveEp = new Set<string>()
    const firstSkippedUnmarkByEp = new Set<string>()
    const groupOrderMap: Record<PreviewStatusKey, number> = {
      will_download: 0,
      failed: 1,
      downloaded: 2,
      skipped: 3,
      unrecognized: 4,
      filtered: 5,
    }

    const skipNoEp = editSub.skipNoEpisode !== false
    const rows = evals.map(({ it, origIdx, filterOk, filterReason }) => {
      const rev = it.revision || 1
      const recordedVer = it.episodeKey ? epVers[it.episodeKey] ?? 0 : 0
      const failCount = failed[it.enclosure] ?? it.failedCount ?? 0
      const isEncDownloaded = Boolean(it.enclosure && dlEnc.has(it.enclosure))
      const isEpSkipped = Boolean(
        !isEncDownloaded &&
          it.episodeKey &&
          dlEps.has(it.episodeKey) &&
          (recordedVer === 0 || recordedVer >= rev),
      )

      const startEp = Math.max(1, editSub.startEpisode || 1)
      const belowStart = Boolean(startEp > 1 && it.episode > 0 && it.episode < startEp)
      const isNoEpOrBatch = Boolean(it.isBatch || !it.episodeKey || it.episode <= 0)

      let state: PreviewStatusKey
      let label: string
      let showUnmark = false
      let hideMarkBtn = false
      if (isEncDownloaded) {
        state = 'downloaded'
        label = '已下载'
        showUnmark = true
      } else if (it.isRecap) {
        state = 'skipped'
        label = '已跳过 (总集篇)'
      } else if (isEpSkipped) {
        state = 'skipped'
        label = '已跳过 (同一集)'
        hideMarkBtn = true
        if (it.episodeKey && !hasExactDlByEp.has(it.episodeKey) && !firstSkippedUnmarkByEp.has(it.episodeKey)) {
          firstSkippedUnmarkByEp.add(it.episodeKey)
          showUnmark = true
        }
      } else if (belowStart) {
        state = 'skipped'
        label = `已跳过 (低于第${startEp}集)`
      } else if (!filterOk) {
        state = 'filtered'
        label = filterReason
      } else if (skipNoEp && isNoEpOrBatch) {
        state = 'unrecognized'
        label = it.isBatch ? '未识别 (合集)' : '未识别 (无集号)'
      } else if (it.episodeKey && rev < (bestRevByEp.get(it.episodeKey) ?? 1)) {
        state = 'skipped'
        label = '已跳过 (有新版)'
      } else if (failCount >= 3) {
        state = 'failed'
        label = `下载失败 (${failCount}/3)`
      } else if (it.episodeKey && seenActiveEp.has(it.episodeKey)) {
        state = 'skipped'
        label = '已跳过 (同集重复)'
      } else {
        state = 'will_download'
        if (it.episodeKey) seenActiveEp.add(it.episodeKey)
        if (failCount > 0) {
          label = `会下载 (重试 ${failCount}/3)`
        } else if (rev > 1 && recordedVer > 0) {
          label = `会下载 (v${rev} 修正)`
        } else if (rev > 1) {
          label = `会下载 (v${rev})`
        } else {
          label = '会下载'
        }
      }
      const [sea, ep] = parseEpisodeSortTuple(it.episodeKey, it.season, it.episode)
      return {
        it,
        origIdx,
        state,
        label,
        showUnmark,
        hideMarkBtn,
        failCount,
        groupOrder: groupOrderMap[state],
        sea,
        ep,
        rev,
      }
    })

    const dir = previewSortOrder === 'asc' ? 1 : -1
    rows.sort((a, b) => {
      if (a.groupOrder !== b.groupOrder) return a.groupOrder - b.groupOrder
      if (a.sea !== b.sea) return (a.sea - b.sea) * dir
      if (a.ep !== b.ep) return (a.ep - b.ep) * dir
      if (a.rev !== b.rev) return b.rev - a.rev
      return a.origIdx - b.origIdx
    })
    return rows
  }, [previewQuery.data?.items, editSub, activeSub, presets, previewSortOrder])

  const livePreviewStats = useMemo(() => {
    const s = {
      will_download: 0,
      failed: 0,
      downloaded: 0,
      skipped: 0,
      unrecognized: 0,
      filtered: 0,
    }
    for (const r of livePreviewRows) {
      s[r.state]++
    }
    return s
  }, [livePreviewRows])

  const filteredPreviewRows = useMemo(() => {
    if (previewStatusFilter === 'all') return livePreviewRows
    return livePreviewRows.filter((r) => r.state === previewStatusFilter)
  }, [livePreviewRows, previewStatusFilter])

  // Map episodeNumber -> three-way status for the active season inside TMDB Episode Table
  const missingByEpNum = useMemo(() => {
    const map = new Map<number, MikanMissingReport['episodes'][number]>()
    for (const ep of missingQuery.data?.episodes ?? []) {
      map.set(ep.episodeNumber, ep)
    }
    return map
  }, [missingQuery.data?.episodes])

  // Live filter evaluation for Add Dialog preview
  const liveAddPreviewRows = useMemo(() => {
    if (!addPreview) return null
    return addPreview.map((it) => {
      const f = evaluateFilterLive(
        it.title,
        addForm.quickIncludes,
        addForm.customInclude,
        addForm.customExclude,
        presets,
      )
      const isNoEpOrBatch = Boolean(it.isBatch || !it.episodeKey || it.episode <= 0)
      if (it.isRecap) {
        return { it, ok: false, unrecognized: false, reason: '总集篇跳过' }
      }
      if (!f.ok) {
        return { it, ok: false, unrecognized: false, reason: f.reason }
      }
      if (addForm.skipNoEpisode && isNoEpOrBatch) {
        return {
          it,
          ok: false,
          unrecognized: true,
          reason: it.isBatch ? '未识别 (合集)' : '未识别 (无集号)',
        }
      }
      return { it, ok: true, unrecognized: false, reason: f.reason }
    })
  }, [
    addPreview,
    addForm.quickIncludes,
    addForm.customInclude,
    addForm.customExclude,
    addForm.skipNoEpisode,
    presets,
  ])

  const allVisibleSelected =
    visibleSubs.length > 0 && visibleSubs.every((s) => selectedIds.includes(s.id))

  const effectiveTMDBSeason =
    tmdbEpisodesQuery.data?.viewedSeason ?? missingQuery.data?.season ?? viewedTMDBSeason
  const subSeasonExistsOnTMDB =
    !tmdbEpisodesQuery.data?.seasons?.length ||
    tmdbEpisodesQuery.data.seasons.some((s) => s.seasonNumber === (activeSub?.season || 1))
  const firstRegularTMDBSeason =
    tmdbEpisodesQuery.data?.seasons?.find((s) => s.seasonNumber > 0)?.seasonNumber ?? 1
  const canToggleTMDBEpisode =
    Boolean(activeSub) &&
    (effectiveTMDBSeason === (activeSub?.season || 1) ||
      (missingQuery.data?.fallbackFromSeason ?? 0) > 0 ||
      (tmdbEpisodesQuery.data?.fallbackFromSeason ?? 0) > 0 ||
      (!subSeasonExistsOnTMDB && effectiveTMDBSeason === firstRegularTMDBSeason))

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-2xl font-bold tracking-tight">Mikan 订阅</h1>
          <p className="text-sm text-[var(--color-muted)]">
            油猴一键推送 · 仅订阅 / 订阅和下载双模式 · 实时过滤预览与智能季集偏移
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button
            variant="outline"
            size="sm"
            onClick={() => {
              setSettingsDraft(settingsQuery.data ?? null)
              settingsDlgRef.current?.showModal()
            }}
          >
            <Settings2 className="h-4 w-4" />
            全局设置
          </Button>
          <Button
            variant={selectMode ? 'default' : 'outline'}
            size="sm"
            onClick={() => {
              setSelectMode((v) => !v)
              if (selectMode) setSelectedIds([])
            }}
          >
            <CheckSquare className="h-4 w-4" />
            {selectMode ? '退出批量' : '批量选择'}
          </Button>
          <Button
            variant="outline"
            size="sm"
            onClick={() => {
              setScriptOrigin(window.location.origin)
              setCopiedScript(false)
              setCopyErr('')
              setMikanAddTab('sync')
              setMikanAddOpen(true)
              void scriptQuery.refetch()
              scriptDlgRef.current?.showModal()
            }}
          >
            <Citrus className="h-4 w-4 text-orange-500" />
            Mikan 账号
          </Button>
          <Button
            size="sm"
            onClick={() => {
              const def = settingsQuery.data
              setAddForm({
                rssUrl: '',
                name: '',
                season: 1,
                disableOffset: false,
                skipNoEpisode: def?.skipNoEpisode !== false,
                enabled: Boolean(def?.defaultEnableDownload),
                quickIncludes: [],
                customInclude: '',
                customExclude: '',
                intervalMinutes: def?.intervalMinutes ?? 120,
              })
              setAddPreview(null)
              addDlgRef.current?.showModal()
            }}
          >
            <Plus className="h-4 w-4" />
            添加订阅
          </Button>
          <button
            type="button"
            onClick={() => setShowHidden((v) => !v)}
            aria-label={showHidden ? '隐藏已隐藏的番剧海报' : '显示已隐藏的番剧海报'}
            title={
              showHidden
                ? `已点亮：正在显示隐藏海报（共 ${hiddenCount} 部），点击关闭`
                : `显示被隐藏的番剧海报（当前隐藏 ${hiddenCount} 部）`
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
          {(() => {
            const syncCfg = accountSyncConfigQuery.data
            const canSync = Boolean(syncCfg?.enabled && syncCfg?.token)
            return (
              <button
                type="button"
                disabled={!canSync || quickSyncMutation.isPending}
                onClick={() => {
                  if (!canSync) return
                  if (!syncCfg?.initialized) {
                    setMikanAddTab('sync')
                    setMikanAddOpen(true)
                    scriptDlgRef.current?.showModal()
                    flash('首次同步请先选择：跳过旧番，或先导入本季新番')
                    return
                  }
                  quickSyncMutation.mutate()
                }}
                aria-label="同步蜜柑账号新订阅"
                title={
                  canSync
                    ? syncCfg?.lastSyncAt
                      ? `同步蜜柑新订阅（上次同步：${formatRelativeTime(syncCfg.lastSyncAt)}）`
                      : '点击同步蜜柑账号新订阅'
                    : '未开启蜜柑账号同步，请先在「Mikan 账号」中配置个人订阅 Token 并开启'
                }
                className={cn(
                  'inline-flex h-8 w-8 items-center justify-center rounded-xl border transition-colors',
                  canSync
                    ? 'border-[var(--color-border)] bg-[var(--color-surface)] text-[var(--color-muted)] hover:border-[var(--color-accent)] hover:text-[var(--color-accent)] cursor-pointer'
                    : 'border-[var(--color-border)] bg-[var(--color-surface)]/50 text-[var(--color-muted)]/40 opacity-50 cursor-not-allowed',
                )}
              >
                <RefreshCw className={cn('h-4 w-4', quickSyncMutation.isPending && 'animate-spin')} />
              </button>
            )
          })()}
        </div>
      </div>

      <FloatingToastStack items={toasts} onDismiss={dismissToast} />

      <div className="tablist-scroll" role="tablist" aria-label="Mikan 订阅视图">
        <button
          type="button"
          role="tab"
          aria-selected={tab === 'subs'}
          onClick={() => setTab('subs')}
          className="inline-flex items-center gap-1.5"
        >
          <Tv className="h-4 w-4" />
          订阅列表 ({visibleSubs.length})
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
        {selectMode || selectedIds.length > 0 ? (
          <div className="mb-4 flex flex-wrap items-center justify-between gap-2 rounded-xl border border-[var(--color-accent)]/30 bg-[var(--color-accent)]/10 px-4 py-2.5">
            <div className="flex items-center gap-2">
              <Button
                size="sm"
                variant="outline"
                onClick={() =>
                  setSelectedIds(allVisibleSelected ? [] : visibleSubs.map((s) => s.id))
                }
              >
                {allVisibleSelected ? '反选清空' : '全选当前'}
              </Button>
              <span className="text-sm font-medium">已选 {selectedIds.length} 项</span>
            </div>
            <div className="flex flex-wrap gap-1.5">
              <Button
                size="sm"
                variant="outline"
                disabled={selectedIds.length === 0 || batchMutation.isPending}
                onClick={() => batchMutation.mutate('enable')}
              >
                订阅和下载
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
                onClick={() => batchMutation.mutate('disable_offset')}
              >
                禁用偏移
              </Button>
              <Button
                size="sm"
                variant="outline"
                disabled={selectedIds.length === 0 || batchMutation.isPending}
                onClick={() => batchMutation.mutate('enable_offset')}
              >
                启用偏移
              </Button>
              <Button
                size="sm"
                variant="outline"
                disabled={selectedIds.length === 0 || batchMutation.isPending}
                onClick={() => batchMutation.mutate('check')}
              >
                立即检查
              </Button>
              <Button
                size="sm"
                variant="outline"
                disabled={selectedIds.length === 0 || batchMutation.isPending}
                className="border-rose-500/40 text-rose-500 hover:bg-rose-500/10"
                onClick={() => batchMutation.mutate('delete')}
              >
                批量删除
              </Button>
            </div>
          </div>
        ) : null}

        {visibleSubs.length === 0 ? (
          <Card>
            <CardContent className="py-12 text-center text-sm text-[var(--color-muted)]">
              {subs.length > 0
                ? `当前共有 ${hiddenCount} 条订阅处于隐藏状态，点击右上角灯泡图标即可查看。`
                : '暂无 Mikan 订阅。可点击右上角「添加订阅」或安装「油猴脚本」在蜜柑网站点击「+ nastool-R」一键推送。'}
            </CardContent>
          </Card>
        ) : (
          <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
            {visibleSubs.map((sub) => {
              const checked = selectedIds.includes(sub.id)
              const startEp = Math.max(1, sub.startEpisode || 1)
              const rawDl = sub.downloadedEpisodes ?? []
              const dlAfterStart =
                startEp > 1
                  ? rawDl.filter((k) => {
                      const m = /E(\d+)/i.exec(k) || /(\d+)/.exec(k)
                      if (!m) return true
                      const ep = Number(m[1])
                      return ep >= startEp && (sub.totalEpisodes <= 0 || ep <= sub.totalEpisodes)
                    }).length
                  : rawDl.length
              const effectiveDone =
                sub.totalEpisodes > 0
                  ? Math.min(sub.totalEpisodes, Math.min(sub.totalEpisodes, startEp - 1) + dlAfterStart)
                  : rawDl.length
              const pct =
                sub.totalEpisodes > 0 ? Math.min(100, Math.round((effectiveDone / sub.totalEpisodes) * 100)) : 0
              return (
                <article
                  key={sub.id}
                  className={cn(
                    'media-card flex gap-4 rounded-2xl border bg-[var(--color-surface)] p-4 transition-colors',
                    checked ? 'border-[var(--color-accent)]' : 'border-[var(--color-border)]',
                    sub.hidden && 'border-dashed opacity-85',
                  )}
                >
                  <div className="relative w-24 shrink-0">
                    <button
                      type="button"
                      onClick={() => openDetail(sub, 'edit')}
                      className="block w-full cursor-pointer text-left"
                      title="点击编辑订阅"
                    >
                      {sub.posterUrl ? (
                        <img
                          src={sub.posterUrl}
                          alt={sub.name}
                          className={cn(
                            'aspect-[2/3] w-full rounded-xl bg-[var(--color-elevated)] object-cover transition-all',
                            !sub.enabled && 'grayscale opacity-75',
                          )}
                          loading="lazy"
                        />
                      ) : (
                        <div
                          className={cn(
                            'flex aspect-[2/3] w-full items-center justify-center rounded-xl bg-[var(--color-elevated)] text-xs text-[var(--color-muted)]',
                            !sub.enabled && 'grayscale opacity-75',
                          )}
                        >
                          暂无海报
                        </div>
                      )}
                    </button>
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
                          <button
                            type="button"
                            onClick={() => openDetail(sub, 'edit')}
                            className="block max-w-full cursor-pointer truncate text-left text-base font-semibold hover:text-[var(--color-accent)]"
                          >
                            {sub.name}
                          </button>
                          <div className="mt-1.5 flex flex-wrap items-center gap-1.5 text-xs">
                            <Badge variant="outline">S{String(sub.season || 1).padStart(2, '0')}</Badge>
                            {sub.subgroupName ? <Badge>{sub.subgroupName}</Badge> : null}
                            {sub.enabled ? (
                              <Badge variant="success">订阅和下载</Badge>
                            ) : (
                              <Badge variant="danger">仅订阅</Badge>
                            )}
                            {sub.hidden ? <Badge variant="warning">已隐藏</Badge> : null}
                            {sub.totalEpisodes === 0 && sub.manualTotalEpisodes ? (
                              <Badge variant="outline">无限集</Badge>
                            ) : null}
                            {sub.disableOffset ? <Badge variant="outline">禁用偏移</Badge> : null}
                            {sub.tmdbId > 0 ? <Badge variant="outline">TMDB {sub.tmdbId}</Badge> : null}
                          </div>
                        </div>
                      </header>

                      <div className="mt-2.5 space-y-1">
                        <div className="flex flex-wrap items-center justify-between gap-x-2 gap-y-0.5 text-xs text-[var(--color-muted)]">
                          <span className="whitespace-nowrap">
                            {sub.totalEpisodes > 0
                              ? `已下载 ${effectiveDone} / ${sub.totalEpisodes} 集`
                              : `已下载 ${effectiveDone} 集`}
                          </span>
                          <span className="whitespace-nowrap">
                            {sub.lastCheckAt ? `上次检查 ${formatRelativeTime(sub.lastCheckAt)}` : '尚未检查'}
                          </span>
                        </div>
                        {sub.totalEpisodes > 0 ? (
                          <div className="h-1.5 w-full overflow-hidden rounded-full bg-[var(--color-elevated)]">
                            <div
                              className={cn(
                                'h-full rounded-full transition-all',
                                sub.enabled ? 'bg-[var(--color-accent)]' : 'bg-rose-400/75',
                              )}
                              style={{ width: `${pct}%` }}
                            />
                          </div>
                        ) : null}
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
                      <Button size="sm" onClick={() => openDetail(sub, 'edit')}>
                        <Pencil className="h-3.5 w-3.5" />
                        编辑
                      </Button>
                      <Button
                        size="sm"
                        variant="outline"
                        onClick={() => quickUpdateSubMutation.mutate({ ...sub, enabled: !sub.enabled })}
                        disabled={quickUpdateSubMutation.isPending}
                        title={sub.enabled ? '切换为「仅订阅」（海报变灰，不自动下载）' : '切换为「订阅和下载」'}
                      >
                        {sub.enabled ? <Pause className="h-3.5 w-3.5" /> : <Play className="h-3.5 w-3.5" />}
                        <span>{sub.enabled ? '仅订阅' : '下载'}</span>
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
            按番剧每周更新时间分组展示（含「仅订阅」与「订阅和下载」）；完整月历请前往「订阅日历」页查看
          </span>
          <Link to="/calendar" className="font-medium text-[var(--color-accent)] hover:underline">
            打开完整订阅日历 →
          </Link>
        </div>

        <div className="grid grid-cols-1 gap-4 md:grid-cols-2 lg:grid-cols-4">
          {WEEKDAYS.map((day) => {
            const list = visibleSubs.filter((s) => (s.airWeekday ?? -1) === day.id)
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
                        onClick={() => openDetail(s, 'edit')}
                        className="flex w-full items-center gap-2.5 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/60 p-2 text-left transition-colors hover:border-[var(--color-accent)] cursor-pointer"
                      >
                        {s.posterUrl ? (
                          <img
                            src={s.posterUrl}
                            alt={s.name}
                            className={cn(
                              'h-12 w-9 shrink-0 rounded-md object-cover',
                              !s.enabled && 'grayscale opacity-75',
                            )}
                          />
                        ) : null}
                        <div className="min-w-0 flex-1 space-y-1">
                          <p className="truncate text-xs font-semibold">{s.name}</p>
                          <div className="flex flex-wrap items-center gap-1 text-[10px]">
                            <Badge variant="outline" className="px-1.5 py-0 text-[10px]">
                              S{String(s.season || 1).padStart(2, '0')}
                            </Badge>
                            {s.subgroupName ? (
                              <Badge className="px-1.5 py-0 text-[10px]">{s.subgroupName}</Badge>
                            ) : null}
                            {s.hidden ? (
                              <Badge variant="warning" className="px-1.5 py-0 text-[10px]">
                                已隐藏
                              </Badge>
                            ) : null}
                          </div>
                          <p className="text-[11px] text-[var(--color-muted)]">
                            {s.downloadedEpisodes?.length ?? 0}/{s.totalEpisodes || '?'} 集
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
        <div className="table-wrapper rounded-2xl bg-[var(--color-surface)]">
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
                          onClick={() => deleteHistoryMutation.mutate(h.id)}
                        >
                          <Trash2 className="h-3.5 w-3.5 text-rose-500" />
                        </Button>
                      </div>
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
        className="app-dialog w-[min(94vw,44rem)]"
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

            <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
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
                  独立检查间隔（分钟）
                  {settingsQuery.data?.globalIntervalEnable ? '（已启用全局设置）' : ''}
                </label>
                <Input
                  type="number"
                  min={10}
                  disabled={Boolean(settingsQuery.data?.globalIntervalEnable)}
                  value={addForm.intervalMinutes}
                  onChange={(e) =>
                    setAddForm({ ...addForm, intervalMinutes: Number(e.target.value) || 120 })
                  }
                />
              </div>
            </div>

            <div className="flex flex-wrap gap-5 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/40 px-3.5 py-2.5 text-sm">
              <label className="flex items-center gap-2">
                <Switch
                  checked={addForm.enabled}
                  onCheckedChange={(v) => setAddForm({ ...addForm, enabled: v })}
                />
                <span>订阅和下载（关闭则为「仅订阅」）</span>
              </label>
              <label className="flex items-center gap-2">
                <Switch
                  checked={addForm.disableOffset}
                  onCheckedChange={(v) => setAddForm({ ...addForm, disableOffset: v })}
                />
                <span>禁用自动季集偏移</span>
              </label>
              <label className="flex items-center gap-2">
                <Switch
                  checked={addForm.skipNoEpisode}
                  onCheckedChange={(v) => setAddForm({ ...addForm, skipNoEpisode: v })}
                />
                <span>跳过无集号与合集</span>
              </label>
            </div>

            <div>
              <span className="mb-1.5 block text-xs font-medium text-[var(--color-muted)]">
                快捷包含过滤（选中项须同时命中，与下方实时预览联动）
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
                        'rounded-lg border px-2.5 py-1 text-xs transition-colors cursor-pointer',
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
                  自定义包含词
                </label>
                <Input
                  placeholder="例如：简日内封 或 CHS|JPSC"
                  value={addForm.customInclude}
                  onChange={(e) => setAddForm({ ...addForm, customInclude: e.target.value })}
                />
              </div>
              <div>
                <label className="mb-1 block text-xs font-medium text-[var(--color-muted)]">
                  自定义排除词
                </label>
                <Input
                  placeholder="例如：繁日|BIG5|合集|SP"
                  value={addForm.customExclude}
                  onChange={(e) => setAddForm({ ...addForm, customExclude: e.target.value })}
                />
              </div>
            </div>

            {liveAddPreviewRows ? (
              <div className="max-h-48 space-y-1.5 overflow-y-auto rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/60 p-3">
                <p className="text-xs font-semibold">
                  RSS 实时预览（共 {liveAddPreviewRows.length} 条，命中{' '}
                  {liveAddPreviewRows.filter((x) => x.ok).length} 条）
                </p>
                {liveAddPreviewRows.slice(0, 15).map((row, idx) => (
                  <div key={idx} className="flex items-center justify-between gap-2 text-xs">
                    <span className="truncate">{row.it.title}</span>
                    {row.unrecognized ? (
                      <span className="inline-flex shrink-0 items-center rounded-full border border-violet-500/35 bg-violet-500/15 px-2 py-0.5 text-[11px] font-medium text-violet-700 dark:text-violet-300">
                        {row.reason}
                      </span>
                    ) : (
                      <Badge variant={row.ok ? 'success' : 'outline'}>
                        {row.ok ? row.it.episodeKey || '会下载' : row.reason}
                      </Badge>
                    )}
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
              {previewRawMutation.isPending ? '拉取中...' : '拉取 RSS 实时预览'}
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

      {/* Global Settings Dialog */}
      <dialog
        ref={settingsDlgRef}
        aria-labelledby={settingsTitleId}
        closedby="any"
        className="app-dialog w-[min(94vw,40rem)]"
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
                Mikan 全局设置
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

            <div className="space-y-2.5">
              <div className="flex items-center justify-between gap-3 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/40 px-3.5 py-2.5">
                <div>
                  <p className="text-sm font-medium">新传入订阅默认设为「订阅和下载」</p>
                  <p className="text-xs text-[var(--color-muted)]">
                    关闭时，手动添加和油猴脚本推送的新番默认为「仅订阅」（海报变黑白灰，不自动推送下载）
                  </p>
                </div>
                <Switch
                  checked={Boolean(settingsDraft.defaultEnableDownload)}
                  onCheckedChange={(v) =>
                    setSettingsDraft({ ...settingsDraft, defaultEnableDownload: v })
                  }
                />
              </div>

              <div className="flex items-center justify-between gap-3 rounded-xl border border-[var(--color-border)] px-3.5 py-2.5">
                <div>
                  <p className="text-sm font-medium">下满总集数后自动移入「完结历史」并删除订阅</p>
                  <p className="text-xs text-[var(--color-muted)]">
                    完结后可随时在「完结历史」中一键重新订阅
                  </p>
                </div>
                <Switch
                  checked={settingsDraft.autoComplete}
                  onCheckedChange={(v) => setSettingsDraft({ ...settingsDraft, autoComplete: v })}
                />
              </div>

              <div className="flex items-center justify-between gap-3 rounded-xl border border-[var(--color-border)] px-3.5 py-2.5">
                <div>
                  <p className="text-sm font-medium">默认跳过无集号与合集资源（特别篇 / SP / 合集等）</p>
                  <p className="text-xs text-[var(--color-muted)]">
                    开启后，无法识别单集集号或合集的资源归入「未识别」不自动下载；关闭则允许自动下载
                  </p>
                </div>
                <Switch
                  checked={settingsDraft.skipNoEpisode !== false}
                  onCheckedChange={(v) =>
                    setSettingsDraft({ ...settingsDraft, skipNoEpisode: v })
                  }
                />
              </div>

              <div className="space-y-2 rounded-xl border border-[var(--color-border)] p-3.5">
                <div className="flex items-center justify-between gap-3">
                  <div>
                    <p className="text-sm font-medium">启用 Mikan 全局统一检查间隔</p>
                    <p className="text-xs text-[var(--color-muted)]">
                      开启后所有「订阅和下载」状态的番剧统一按此间隔巡检，独立间隔置灰不生效
                    </p>
                  </div>
                  <Switch
                    checked={Boolean(settingsDraft.globalIntervalEnable)}
                    onCheckedChange={(v) =>
                      setSettingsDraft({ ...settingsDraft, globalIntervalEnable: v })
                    }
                  />
                </div>
                <div>
                  <label className="mb-1 block text-xs font-medium text-[var(--color-muted)]">
                    全局检查间隔（分钟）
                  </label>
                  <Input
                    type="number"
                    min={5}
                    disabled={!settingsDraft.globalIntervalEnable}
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
            </div>

            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div>
                <label className="mb-1 block text-xs font-medium text-[var(--color-muted)]">
                  默认下载器
                </label>
                <select
                  value={settingsDraft.defaultDownloaderId || ''}
                  onChange={(e) =>
                    setSettingsDraft({ ...settingsDraft, defaultDownloaderId: e.target.value })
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
                <label className="mb-1 block text-xs font-medium text-[var(--color-muted)]">
                  默认下载保存路径（可留空）
                </label>
                <Input
                  value={settingsDraft.defaultSavePath || ''}
                  placeholder="例如：/downloads/anime"
                  onChange={(e) =>
                    setSettingsDraft({ ...settingsDraft, defaultSavePath: e.target.value })
                  }
                />
              </div>
            </div>

            <div>
              <label className="mb-1 block text-xs font-medium text-[var(--color-muted)]">
                自定义 Mikan 镜像域名（可选，留空保持原链接域名，同时同步至油猴脚本）
              </label>
              <Input
                value={settingsDraft.mikanDomain || ''}
                placeholder="例如：https://mikanime.tv"
                onChange={(e) => setSettingsDraft({ ...settingsDraft, mikanDomain: e.target.value })}
              />
            </div>

            <div className="flex items-center justify-between gap-3 rounded-xl border border-[var(--color-border)] px-3.5 py-2.5">
              <div>
                <p className="text-sm font-medium">访问 Mikan 时使用系统设置中的网络代理</p>
              </div>
              <Switch
                checked={settingsDraft.useProxy}
                onCheckedChange={(v) => setSettingsDraft({ ...settingsDraft, useProxy: v })}
              />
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

      {/* Unified Mikan Account Dialog: Tab 1 Account Sync | Tab 2 Userscript */}
      <dialog
        ref={scriptDlgRef}
        aria-labelledby={scriptTitleId}
        closedby="any"
        onClose={() => setMikanAddOpen(false)}
        className="app-dialog w-[min(96vw,54rem)]"
      >
        <div className="space-y-4 p-5">
          <div className="flex items-center justify-between border-b border-[var(--color-border)] pb-3">
            <h2 id={scriptTitleId} className="inline-flex items-center gap-2 text-lg font-semibold">
              <Citrus className="h-5 w-5 text-orange-500" />
              Mikan 账号
            </h2>
            <Button type="button" variant="ghost" size="sm" onClick={() => scriptDlgRef.current?.close()}>
              <X className="h-4 w-4" />
            </Button>
          </div>

          <div className="flex flex-wrap gap-2 border-b border-[var(--color-border)] pb-2.5" role="tablist">
            <button
              type="button"
              role="tab"
              aria-selected={mikanAddTab === 'sync'}
              onClick={() => setMikanAddTab('sync')}
              className={cn(
                'inline-flex items-center gap-1.5 rounded-xl border px-3.5 py-1.5 text-sm font-medium transition-colors cursor-pointer',
                mikanAddTab === 'sync'
                  ? 'border-[var(--color-accent)] bg-[var(--color-accent)]/15 text-[var(--color-accent)]'
                  : 'border-[var(--color-border)] bg-[var(--color-surface)] text-[var(--color-muted)] hover:text-[var(--color-text)]',
              )}
            >
              <RefreshCw className="h-4 w-4" />
              蜜柑账号同步
              {accountSyncConfigQuery.data?.enabled && accountSyncConfigQuery.data?.token ? (
                <span className="h-2 w-2 rounded-full bg-emerald-500" />
              ) : null}
            </button>
            <button
              type="button"
              role="tab"
              aria-selected={mikanAddTab === 'userscript'}
              onClick={() => setMikanAddTab('userscript')}
              className={cn(
                'inline-flex items-center gap-1.5 rounded-xl border px-3.5 py-1.5 text-sm font-medium transition-colors cursor-pointer',
                mikanAddTab === 'userscript'
                  ? 'border-[var(--color-accent)] bg-[var(--color-accent)]/15 text-[var(--color-accent)]'
                  : 'border-[var(--color-border)] bg-[var(--color-surface)] text-[var(--color-muted)] hover:text-[var(--color-text)]',
              )}
            >
              <Code2 className="h-4 w-4" />
              油猴脚本
            </button>
          </div>

          {mikanAddTab === 'sync' ? (
            <MikanAccountSyncPanel
              active={mikanAddOpen && mikanAddTab === 'sync'}
              onFlash={flash}
              onError={flashErr}
            />
          ) : (
            <div className="space-y-4">
              <p className="text-sm text-[var(--color-muted)]">
                脚本已内置当前服务地址与专属 API Key。安装后打开蜜柑计划（mikanani.me / mikanime.tv 或自定义镜像域名，兼容新旧两版网页），点击「+ nastool-R」即可推送至本系统（默认仅订阅）。
              </p>

              <div>
                <label className="mb-1 block text-xs font-medium text-[var(--color-muted)]">
                  Nastool Remake 访问地址（自动填入当前浏览器地址，如需外网反代地址可直接修改，脚本与安装链接实时同步）
                </label>
                <Input
                  value={scriptOrigin}
                  onChange={(e) => setScriptOrigin(e.target.value)}
                  placeholder="http://192.168.1.10:3000"
                />
              </div>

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

              <div>
                <div className="mb-1.5 flex items-center justify-between text-xs">
                  <span className="text-[var(--color-muted)]">
                    脚本代码（也可复制粘贴至 Tampermonkey「添加新脚本」中保存）
                  </span>
                  {copiedScript ? (
                    <span className="font-semibold text-emerald-500">✓ 已复制到剪贴板！</span>
                  ) : copyErr ? (
                    <span className="text-rose-500">{copyErr}</span>
                  ) : null}
                </div>
                <pre className="max-h-60 overflow-auto rounded-xl border border-[var(--color-border)] bg-black/85 p-3 font-mono text-xs text-slate-200 select-all">
                  {displayedScript || '正在生成脚本...'}
                </pre>
              </div>

              <div className="flex flex-wrap items-center justify-between gap-2 border-t border-[var(--color-border)] pt-3">
                <a
                  href={directInstallUrl}
                  target="_blank"
                  rel="noreferrer"
                  className="inline-flex h-9 items-center gap-2 rounded-xl border border-[var(--color-accent)] bg-[var(--color-accent)]/10 px-4 text-sm font-medium text-[var(--color-accent)] hover:bg-[var(--color-accent)]/20"
                >
                  <ExternalLink className="h-4 w-4" />
                  浏览器直接唤起油猴安装
                </a>
                <div className="flex flex-wrap gap-2">
                  <a
                    href={downloadUserscriptUrl}
                    className="inline-flex h-9 items-center gap-2 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)] px-3.5 text-sm font-medium hover:border-[var(--color-accent)]"
                  >
                    <Download className="h-4 w-4" />
                    下载 .user.js 文件
                  </a>
                  <Button
                    type="button"
                    onClick={async () => {
                      if (!displayedScript) return
                      setCopyErr('')
                      const ok = await copyTextWithFallback(displayedScript)
                      if (ok) {
                        setCopiedScript(true)
                        setTimeout(() => setCopiedScript(false), 2500)
                      } else {
                        setCopyErr('浏览器拦截了自动复制，请点击上方代码框全选手动复制')
                      }
                    }}
                  >
                    {copiedScript ? <Check className="h-4 w-4" /> : <Copy className="h-4 w-4" />}
                    {copiedScript ? '已复制' : '一键复制脚本代码'}
                  </Button>
                </div>
              </div>
            </div>
          )}
        </div>
      </dialog>

      {/* Edit / Detail Dialog: 1) Basic & TMDB  2) Filter & Live RSS Preview  3) TMDB Episodes */}
      <dialog
        ref={detailDlgRef}
        aria-labelledby={detailTitleId}
        closedby="any"
        className="app-dialog w-[min(96vw,58rem)]"
      >
        {activeSub ? (
          <div className="space-y-4 p-4 sm:p-5">
            {/* Dialog Header: Sticky top so title & Close X stay reachable while scrolling */}
            <div className="sticky top-0 z-10 -mx-4 -mt-4 border-b border-[var(--color-border)] bg-[var(--color-elevated)] px-4 pt-4 pb-3 sm:-mx-5 sm:-mt-5 sm:px-5 sm:pt-5">
              <div className="flex items-start justify-between gap-3">
                <div className="min-w-0">
                  <h2 id={detailTitleId} className="truncate text-lg font-semibold">
                    {activeSub.name} · S{String(activeSub.season || 1).padStart(2, '0')}
                  </h2>
                  <p className="mt-0.5 text-xs text-[var(--color-muted)]">
                    {activeSub.subgroupName || '默认字幕组'} · TMDB: {activeSub.tmdbId || '未绑定'} ·{' '}
                    {activeSub.enabled ? '订阅和下载' : '仅订阅'}
                  </p>
                </div>
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  aria-label="关闭弹窗"
                  className="shrink-0"
                  onClick={() => detailDlgRef.current?.close()}
                >
                  <X className="h-4 w-4" />
                </Button>
              </div>
              <div className="mt-2.5 flex flex-wrap items-center gap-2">
                {buildMikanBangumiUrl(activeSub, settingsQuery.data?.mikanDomain) ? (
                  <a
                    href={buildMikanBangumiUrl(activeSub, settingsQuery.data?.mikanDomain)}
                    target="_blank"
                    rel="noreferrer"
                    className="inline-flex h-7 items-center gap-1 rounded-lg border border-[var(--color-border)] px-2.5 text-xs font-medium hover:border-[var(--color-accent)]"
                  >
                    打开蜜柑页 <ExternalLink className="h-3 w-3" />
                  </a>
                ) : null}
                {activeSub.tmdbId > 0 ? (
                  <a
                    href={`https://www.themoviedb.org/tv/${activeSub.tmdbId}`}
                    target="_blank"
                    rel="noreferrer"
                    className="inline-flex h-7 items-center gap-1 rounded-lg border border-[var(--color-border)] px-2.5 text-xs font-medium hover:border-[var(--color-accent)]"
                  >
                    打开 TMDB 页 <ExternalLink className="h-3 w-3" />
                  </a>
                ) : null}
              </div>
            </div>

            <div
              className="grid grid-cols-3 border-b border-[var(--color-border)] sm:flex sm:gap-1"
              role="tablist"
              aria-label="番剧编辑页签"
            >
              {(
                [
                  { id: 'edit', shortLabel: '基础设置', fullLabel: '基础与 TMDB 设置' },
                  { id: 'preview', shortLabel: '过滤预览', fullLabel: '过滤与实时预览' },
                  { id: 'missing', shortLabel: 'TMDB 分集', fullLabel: 'TMDB 分集' },
                ] as const
              ).map((t) => (
                <button
                  key={t.id}
                  type="button"
                  role="tab"
                  aria-selected={detailTab === t.id}
                  onClick={() => setDetailTab(t.id)}
                  className={cn(
                    'relative min-w-0 cursor-pointer truncate px-1.5 py-2 text-center text-xs font-medium transition-colors sm:px-4 sm:py-2.5 sm:text-sm',
                    detailTab === t.id
                      ? 'text-[var(--color-accent)] after:absolute after:inset-x-0 after:bottom-0 after:border-b-[3px] after:border-[var(--color-accent)]'
                      : 'text-[var(--color-muted)] hover:text-[var(--color-text)]',
                  )}
                >
                  <span className="sm:hidden">{t.shortLabel}</span>
                  <span className="hidden sm:inline">{t.fullLabel}</span>
                </button>
              ))}
            </div>

            {/* Tab 1 (Default): Basic & TMDB Edit Panel */}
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
                      onClick={() => rescrapeMutation.mutate(undefined)}
                      disabled={rescrapeMutation.isPending}
                    >
                      <Sparkles className="h-4 w-4" />
                      重新刮削 TMDB
                    </Button>
                  </div>

                  <div>
                    <label className="mb-1 block text-xs text-[var(--color-muted)]">字幕组 RSS 链接</label>
                    <Input
                      value={editSub.rssUrl}
                      onChange={(e) => setEditSub({ ...editSub, rssUrl: e.target.value })}
                      placeholder="https://mikanani.me/RSS/Bangumi?bangumiId=...&subgroupid=..."
                    />
                  </div>

                  <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
                    <div>
                      <label className="mb-1 block text-xs text-[var(--color-muted)]">番剧名称</label>
                      <Input
                        value={editSub.name}
                        onChange={(e) => setEditSub({ ...editSub, name: e.target.value })}
                      />
                    </div>
                    <div>
                      <label className="mb-1 block text-xs text-[var(--color-muted)]">字幕组名称</label>
                      <Input
                        value={editSub.subgroupName}
                        onChange={(e) => setEditSub({ ...editSub, subgroupName: e.target.value })}
                      />
                    </div>
                    <div className="grid grid-cols-2 gap-2">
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
                    </div>
                  </div>

                  <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
                    <div>
                      <label className="mb-1 block text-xs text-[var(--color-muted)]">推送下载器</label>
                      <select
                        value={editSub.downloaderId || ''}
                        onChange={(e) => setEditSub({ ...editSub, downloaderId: e.target.value })}
                        className="h-9 w-full rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)] px-2.5 text-sm"
                      >
                        <option value="">跟随 Mikan 全局设置</option>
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
                        placeholder="留空跟随全局设置"
                      />
                    </div>
                    <div>
                      <label className="mb-1 block text-xs text-[var(--color-muted)]">
                        独立检查间隔（分钟）
                        {settingsQuery.data?.globalIntervalEnable ? (
                          <span className="ml-1 text-amber-500">（已启用全局设置）</span>
                        ) : null}
                      </label>
                      <Input
                        type="number"
                        min={10}
                        disabled={Boolean(settingsQuery.data?.globalIntervalEnable)}
                        value={
                          settingsQuery.data?.globalIntervalEnable
                            ? settingsQuery.data.intervalMinutes
                            : editSub.intervalMinutes
                        }
                        onChange={(e) =>
                          setEditSub({ ...editSub, intervalMinutes: Number(e.target.value) || 120 })
                        }
                      />
                    </div>
                  </div>

                  <div className="grid grid-cols-1 gap-2.5 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/35 p-3.5 sm:grid-cols-2">
                    <label className="flex items-center justify-between gap-2 text-xs">
                      <span>订阅和下载（关闭为「仅订阅」）</span>
                      <Switch
                        checked={editSub.enabled}
                        onCheckedChange={(v) => setEditSub({ ...editSub, enabled: v })}
                      />
                    </label>
                    <label className="flex items-center justify-between gap-2 text-xs">
                      <span>完结后自动移入历史并删除</span>
                      <Switch
                        checked={editSub.autoComplete}
                        onCheckedChange={(v) => setEditSub({ ...editSub, autoComplete: v })}
                      />
                    </label>
                    <label className="flex items-center justify-between gap-2 text-xs">
                      <span>隐藏此番剧海报</span>
                      <Switch
                        checked={Boolean(editSub.hidden)}
                        onCheckedChange={(v) => setEditSub({ ...editSub, hidden: v })}
                      />
                    </label>
                    <label className="flex items-center justify-between gap-2 text-xs">
                      <span>
                        禁用自动季集偏移
                        {!editSub.disableOffset && editSub.cachedEpOffset?.offset ? (
                          <span className="ml-1 text-[var(--color-muted)]">
                            （当前自动偏移 {editSub.cachedEpOffset.offset > 0 ? '+' : ''}
                            {editSub.cachedEpOffset.offset}）
                          </span>
                        ) : null}
                      </span>
                      <Switch
                        checked={editSub.disableOffset}
                        onCheckedChange={(v) => setEditSub({ ...editSub, disableOffset: v })}
                      />
                    </label>
                    <label className="flex items-center justify-between gap-2 text-xs sm:col-span-2">
                      <span>跳过无集号与合集资源（特别篇 / 合集等，关闭则允许自动下载）</span>
                      <Switch
                        checked={editSub.skipNoEpisode !== false}
                        onCheckedChange={(v) => setEditSub({ ...editSub, skipNoEpisode: v })}
                      />
                    </label>
                  </div>

                  <div className="flex flex-wrap items-center justify-between gap-2 border-t border-[var(--color-border)] pt-3">
                    <div className="flex flex-wrap gap-2">
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        className="border-rose-500/40 text-rose-500 hover:bg-rose-500/10"
                        onClick={() => {
                          if (window.confirm(`确定删除《${editSub.name}》吗？`)) {
                            deleteSubMutation.mutate(editSub.id)
                          }
                        }}
                      >
                        <Trash2 className="h-3.5 w-3.5" />
                        删除订阅
                      </Button>
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        onClick={() => {
                          if (window.confirm('清空该订阅已记录的下载集数以便重新下载？')) {
                            markEpisodeMutation.mutate({ action: 'clear_history' })
                          }
                        }}
                      >
                        <RotateCcw className="h-3.5 w-3.5" />
                        重置已下记录
                      </Button>
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        onClick={() => markEpisodeMutation.mutate({ action: 'reset_failed' })}
                      >
                        <SlidersHorizontal className="h-3.5 w-3.5" />
                        重置失败计数
                      </Button>
                    </div>
                    <div className="flex flex-wrap gap-2">
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        onClick={() => checkOneMutation.mutate(editSub.id)}
                        disabled={checkOneMutation.isPending}
                      >
                        <RefreshCw className="h-3.5 w-3.5" />
                        立即检查下载
                      </Button>
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        onClick={() =>
                          updateSubMutation.mutate({
                            sub: editSub,
                            closeOnSuccess: false,
                            label: '配置',
                          })
                        }
                        disabled={updateSubMutation.isPending}
                      >
                        保存
                      </Button>
                      <Button
                        type="button"
                        size="sm"
                        onClick={() =>
                          updateSubMutation.mutate({
                            sub: editSub,
                            closeOnSuccess: true,
                            label: '配置',
                          })
                        }
                        disabled={updateSubMutation.isPending}
                      >
                        保存退出
                      </Button>
                    </div>
                  </div>
                </div>
              ) : null}
            </div>

            {/* Tab 2: Combined Filter & Live RSS Preview (on-demand + 10 min cooldown + clickable pills + asc/desc) */}
            <div role="tabpanel" hidden={detailTab !== 'preview'} className="space-y-3">
              {editSub ? (
                <div className="space-y-3 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/40 p-3.5">
                  <div>
                    <span className="mb-1.5 block text-xs font-medium text-[var(--color-muted)]">
                      快捷包含过滤（点击即时更新下方命中状态；RSS 列表本地缓存 10 分钟，点「重新拉取 RSS」可强制刷新）
                    </span>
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
                              'rounded-lg border px-2.5 py-1 text-xs transition-colors cursor-pointer',
                              active
                                ? 'border-[var(--color-accent)] bg-[var(--color-accent)] text-white'
                                : 'border-[var(--color-border)] bg-[var(--color-surface)]',
                            )}
                          >
                            {p.label}
                          </button>
                        )
                      })}
                    </div>
                  </div>

                  <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
                    <div>
                      <label className="mb-1 block text-xs text-[var(--color-muted)]">自定义包含词</label>
                      <Input
                        placeholder="例如：简日内封 或 CHS|JPSC"
                        value={editSub.customInclude}
                        onChange={(e) => setEditSub({ ...editSub, customInclude: e.target.value })}
                      />
                    </div>
                    <div>
                      <label className="mb-1 block text-xs text-[var(--color-muted)]">自定义排除词</label>
                      <Input
                        placeholder="例如：繁日|BIG5|合集|SP"
                        value={editSub.customExclude}
                        onChange={(e) => setEditSub({ ...editSub, customExclude: e.target.value })}
                      />
                    </div>
                  </div>

                  {/* Clickable status filter capsules + sort toggle + bulk actions */}
                  <div className="flex flex-wrap items-center justify-between gap-2 pt-1">
                    <div className="flex flex-wrap items-center gap-1.5 text-xs">
                      <button
                        type="button"
                        onClick={() =>
                          setPreviewStatusFilter((cur) =>
                            cur === 'will_download' ? 'all' : 'will_download',
                          )
                        }
                        className={cn(
                          'inline-flex items-center rounded-full border px-2.5 py-0.5 text-xs font-medium transition-all cursor-pointer',
                          previewStatusFilter === 'will_download'
                            ? 'border-emerald-600 bg-emerald-600 text-white shadow-sm'
                            : 'border-emerald-500/35 bg-emerald-500/15 text-emerald-700 dark:text-emerald-300 hover:bg-emerald-500/25',
                        )}
                      >
                        会下载 {livePreviewStats.will_download}
                      </button>
                      <button
                        type="button"
                        onClick={() =>
                          setPreviewStatusFilter((cur) => (cur === 'failed' ? 'all' : 'failed'))
                        }
                        className={cn(
                          'inline-flex items-center rounded-full border px-2.5 py-0.5 text-xs font-medium transition-all cursor-pointer',
                          previewStatusFilter === 'failed'
                            ? 'border-rose-600 bg-rose-600 text-white shadow-sm'
                            : 'border-rose-500/35 bg-rose-500/15 text-rose-700 dark:text-rose-300 hover:bg-rose-500/25',
                        )}
                      >
                        下载失败 {livePreviewStats.failed}
                      </button>
                      <button
                        type="button"
                        onClick={() =>
                          setPreviewStatusFilter((cur) =>
                            cur === 'downloaded' ? 'all' : 'downloaded',
                          )
                        }
                        className={cn(
                          'inline-flex items-center rounded-full border px-2.5 py-0.5 text-xs font-medium transition-all cursor-pointer',
                          previewStatusFilter === 'downloaded'
                            ? 'border-sky-600 bg-sky-600 text-white shadow-sm'
                            : 'border-sky-500/35 bg-sky-500/15 text-sky-700 dark:text-sky-300 hover:bg-sky-500/25',
                        )}
                      >
                        已下载 {livePreviewStats.downloaded}
                      </button>
                      <button
                        type="button"
                        onClick={() =>
                          setPreviewStatusFilter((cur) => (cur === 'skipped' ? 'all' : 'skipped'))
                        }
                        className={cn(
                          'inline-flex items-center rounded-full border px-2.5 py-0.5 text-xs font-medium transition-all cursor-pointer',
                          previewStatusFilter === 'skipped'
                            ? 'border-amber-500 bg-amber-500 text-slate-950 shadow-sm'
                            : 'border-amber-500/35 bg-amber-500/15 text-amber-700 dark:text-amber-300 hover:bg-amber-500/25',
                        )}
                      >
                        已跳过 {livePreviewStats.skipped}
                      </button>
                      <button
                        type="button"
                        onClick={() =>
                          setPreviewStatusFilter((cur) =>
                            cur === 'unrecognized' ? 'all' : 'unrecognized',
                          )
                        }
                        className={cn(
                          'inline-flex items-center rounded-full border px-2.5 py-0.5 text-xs font-medium transition-all cursor-pointer',
                          previewStatusFilter === 'unrecognized'
                            ? 'border-violet-600 bg-violet-600 text-white shadow-sm'
                            : 'border-violet-500/35 bg-violet-500/15 text-violet-700 dark:text-violet-300 hover:bg-violet-500/25',
                        )}
                      >
                        未识别 {livePreviewStats.unrecognized}
                      </button>
                      <button
                        type="button"
                        onClick={() =>
                          setPreviewStatusFilter((cur) => (cur === 'filtered' ? 'all' : 'filtered'))
                        }
                        className={cn(
                          'inline-flex items-center rounded-full border px-2.5 py-0.5 text-xs font-medium transition-all cursor-pointer',
                          previewStatusFilter === 'filtered'
                            ? 'border-[var(--color-text)] bg-[var(--color-text)] text-[var(--color-surface)] shadow-sm'
                            : 'border-[var(--color-border)] bg-transparent text-[var(--color-muted)] hover:border-[var(--color-text)]/40',
                        )}
                      >
                        过滤排除 {livePreviewStats.filtered}
                      </button>
                    </div>

                    <div className="flex flex-wrap gap-1.5">
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        onClick={() =>
                          setPreviewSortOrder((o) => (o === 'asc' ? 'desc' : 'asc'))
                        }
                        title="切换同分组内的集号升序 / 倒序"
                      >
                        {previewSortOrder === 'asc' ? (
                          <ArrowUp className="h-3.5 w-3.5" />
                        ) : (
                          <ArrowDown className="h-3.5 w-3.5" />
                        )}
                        {previewSortOrder === 'asc' ? '集号升序' : '集号倒序'}
                      </Button>
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        onClick={() => {
                          let targets = livePreviewRows.filter(
                            (r) => r.state === 'will_download' || r.state === 'failed',
                          )
                          if (targets.length === 0) {
                            const seenEp = new Set<string>()
                            targets = livePreviewRows.filter((r) => {
                              if (
                                r.state === 'downloaded' ||
                                r.state === 'unrecognized' ||
                                r.it.isRecap ||
                                r.hideMarkBtn
                              ) {
                                return false
                              }
                              if (r.it.episodeKey) {
                                if (seenEp.has(r.it.episodeKey)) return false
                                seenEp.add(r.it.episodeKey)
                              }
                              return true
                            })
                          }
                          const enclosures = targets.map((r) => r.it.enclosure).filter(Boolean)
                          const episodeKeys = targets.map((r) => r.it.episodeKey).filter(Boolean)
                          if (enclosures.length === 0 && episodeKeys.length === 0) return
                          markEpisodeMutation.mutate({
                            action: 'mark_downloaded',
                            enclosures,
                            episodeKeys,
                          })
                        }}
                        disabled={livePreviewRows.length === 0 || markEpisodeMutation.isPending}
                      >
                        全部标为已下
                      </Button>
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        onClick={() => {
                          const enclosures = livePreviewRows.map((r) => r.it.enclosure).filter(Boolean)
                          const episodeKeys = livePreviewRows.map((r) => r.it.episodeKey).filter(Boolean)
                          markEpisodeMutation.mutate({
                            action: 'unmark_downloaded',
                            enclosures,
                            episodeKeys,
                          })
                        }}
                        disabled={livePreviewRows.length === 0 || markEpisodeMutation.isPending}
                      >
                        全部取消已下
                      </Button>
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        onClick={() => void previewQuery.refetch()}
                        disabled={previewQuery.isFetching}
                      >
                        <RefreshCw className={cn('h-3.5 w-3.5', previewQuery.isFetching && 'animate-spin')} />
                        重新拉取 RSS
                      </Button>
                      <Button
                        type="button"
                        size="sm"
                        onClick={() =>
                          updateSubMutation.mutate({
                            sub: editSub,
                            closeOnSuccess: false,
                            label: '过滤规则',
                          })
                        }
                        disabled={updateSubMutation.isPending}
                      >
                        保存过滤规则
                      </Button>
                    </div>
                  </div>
                </div>
              ) : null}

              <div className="space-y-2 sm:max-h-72 sm:overflow-y-auto">
                {previewQuery.isPending ? (
                  <p className="py-8 text-center text-sm text-[var(--color-muted)]">正在读取 RSS...</p>
                ) : filteredPreviewRows.length === 0 ? (
                  <p className="py-8 text-center text-sm text-[var(--color-muted)]">
                    {livePreviewRows.length === 0 ? 'RSS 列表为空' : '当前筛选状态下暂无条目（再次点击上方胶囊可显示全部）'}
                  </p>
                ) : (
                  filteredPreviewRows.map(({ it, state, label, showUnmark, hideMarkBtn }, idx) => (
                    <div
                      key={`${it.enclosure || it.title}-${idx}`}
                      className={cn(
                        'flex flex-col gap-2 rounded-xl border px-3 py-2 text-xs sm:flex-row sm:items-center sm:justify-between',
                        state === 'will_download'
                          ? 'border-emerald-500/35 bg-emerald-500/5'
                          : state === 'failed'
                            ? 'border-rose-500/35 bg-rose-500/5'
                            : state === 'downloaded'
                              ? 'border-sky-500/30 bg-sky-500/5'
                              : state === 'skipped'
                                ? 'border-amber-500/30 bg-amber-500/5'
                                : state === 'unrecognized'
                                  ? 'border-violet-500/35 bg-violet-500/5'
                                  : 'border-[var(--color-border)] bg-[var(--color-elevated)]/40 opacity-80',
                      )}
                    >
                      <div className="min-w-0 flex-1">
                        <p className="break-words font-medium leading-snug line-clamp-2 sm:truncate" title={it.title}>
                          {it.title}
                        </p>
                        <div className="mt-1 flex flex-wrap items-center gap-1.5 text-[11px] text-[var(--color-muted)]">
                          {it.episodeKey ? <Badge variant="outline">{it.episodeKey}</Badge> : null}
                          {it.rawEpisodeKey && it.rawEpisodeKey !== it.episodeKey ? (
                            <span title="自动季集偏移换算前原集号">原 {it.rawEpisodeKey}</span>
                          ) : null}
                          {it.revision > 1 ? <Badge>v{it.revision}</Badge> : null}
                          {state === 'will_download' ? (
                            <Badge variant="success">{label}</Badge>
                          ) : state === 'failed' ? (
                            <span className="inline-flex items-center rounded-full border border-rose-500/35 bg-rose-500/15 px-2 py-0.5 text-[11px] font-medium whitespace-nowrap text-rose-600 dark:text-rose-400">
                              {label}
                            </span>
                          ) : state === 'downloaded' ? (
                            <span className="inline-flex items-center rounded-full border border-sky-500/35 bg-sky-500/15 px-2 py-0.5 text-[11px] font-medium whitespace-nowrap text-sky-600 dark:text-sky-400">
                              {label}
                            </span>
                          ) : state === 'skipped' ? (
                            <Badge variant="warning">{label}</Badge>
                          ) : state === 'unrecognized' ? (
                            <span className="inline-flex items-center rounded-full border border-violet-500/35 bg-violet-500/15 px-2 py-0.5 text-[11px] font-medium whitespace-nowrap text-violet-700 dark:text-violet-300">
                              {label}
                            </span>
                          ) : (
                            <Badge variant="outline">{label}</Badge>
                          )}
                          {it.sizeBytes > 0 ? <span className="whitespace-nowrap">{formatBytes(it.sizeBytes)}</span> : null}
                        </div>
                      </div>
                      <div className="flex flex-wrap items-center justify-end gap-1.5 sm:shrink-0 sm:justify-start">
                        {showUnmark ? (
                          <Button
                            size="sm"
                            variant="outline"
                            onClick={() =>
                              markEpisodeMutation.mutate({
                                action: 'unmark_downloaded',
                                episodeKey: it.episodeKey,
                                enclosure: it.enclosure,
                              })
                            }
                            disabled={markEpisodeMutation.isPending}
                          >
                            取消已下
                          </Button>
                        ) : !hideMarkBtn ? (
                          <Button
                            size="sm"
                            variant="outline"
                            onClick={() =>
                              markEpisodeMutation.mutate({
                                action: 'mark_downloaded',
                                episodeKey: it.episodeKey,
                                enclosure: it.enclosure,
                              })
                            }
                            disabled={markEpisodeMutation.isPending}
                          >
                            标为已下
                          </Button>
                        ) : null}
                        {state === 'failed' ? (
                          <Button
                            size="sm"
                            variant="outline"
                            onClick={() =>
                              markEpisodeMutation.mutate({
                                action: 'reset_failed',
                                enclosure: it.enclosure,
                              })
                            }
                            disabled={markEpisodeMutation.isPending}
                          >
                            重试
                          </Button>
                        ) : null}
                        <Button
                          size="sm"
                          variant="outline"
                          onClick={() =>
                            downloadItemMutation.mutate({ enclosure: it.enclosure, title: it.title })
                          }
                          disabled={!it.enclosure || downloadItemMutation.isPending}
                        >
                          <Download className="h-3.5 w-3.5" />
                          下载
                        </Button>
                      </div>
                    </div>
                  ))
                )}
              </div>
            </div>

            {/* Tab 3: TMDB Episode Table with integrated three-way status (no oversized pill grid) */}
            <div role="tabpanel" hidden={detailTab !== 'missing'} className="space-y-3">
              {missingQuery.data ? (
                <>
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
                </>
              ) : null}

              <div className="space-y-2.5 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/35 p-3.5">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex flex-wrap items-center gap-2 text-sm font-semibold">
                    <ListChecks className="h-4 w-4 text-[var(--color-accent)]" />
                    <span>TMDB 分集表</span>
                    <div className="flex flex-wrap items-center gap-2 text-[11px] font-normal text-[var(--color-muted)]">
                      <span className="inline-flex items-center gap-1">
                        <span className="h-2 w-2 rounded-full bg-emerald-500" /> 已入库
                      </span>
                      <span className="inline-flex items-center gap-1">
                        <span className="h-2 w-2 rounded-full bg-sky-500" /> 已推送待入库
                      </span>
                      <span className="inline-flex items-center gap-1">
                        <span className="h-2 w-2 rounded-full bg-rose-500" /> 已播缺失
                      </span>
                      <span className="inline-flex items-center gap-1">
                        <span className="h-2 w-2 rounded-full bg-amber-500" /> 已跳过
                      </span>
                      <span className="inline-flex items-center gap-1">
                        <span className="h-2 w-2 rounded-full bg-slate-400" /> 未开播
                      </span>
                    </div>
                  </div>
                  <div className="flex flex-wrap items-center gap-1.5">
                    {tmdbEpisodesQuery.data &&
                    tmdbEpisodesQuery.data.viewedSeason !== activeSub.season &&
                    tmdbEpisodesQuery.data.viewedSeason > 0 ? (
                      <Button
                        size="sm"
                        onClick={() =>
                          rescrapeMutation.mutate({
                            tmdbId: activeSub.tmdbId,
                            season: tmdbEpisodesQuery.data.viewedSeason,
                          })
                        }
                        disabled={rescrapeMutation.isPending}
                      >
                        设为订阅季（S{String(tmdbEpisodesQuery.data.viewedSeason).padStart(2, '0')}）
                      </Button>
                    ) : null}
                    <Button
                      size="sm"
                      variant="outline"
                      onClick={() => refreshTMDBEpisodesMutation.mutate()}
                      disabled={refreshTMDBEpisodesMutation.isPending || activeSub.tmdbId <= 0}
                    >
                      <RefreshCw
                        className={cn('h-3.5 w-3.5', refreshTMDBEpisodesMutation.isPending && 'animate-spin')}
                      />
                      刷新分集
                    </Button>
                  </div>
                </div>

                {activeSub.tmdbId <= 0 ? (
                  <p className="py-6 text-center text-xs text-[var(--color-muted)]">
                    尚未绑定 TMDB ID，请先在「基础与 TMDB 设置」中填写 TMDB ID 并重新刮削。
                  </p>
                ) : (
                  <>
                    {tmdbEpisodesQuery.data?.seasons && tmdbEpisodesQuery.data.seasons.length > 0 ? (
                      <div className="flex flex-wrap gap-1.5">
                        {tmdbEpisodesQuery.data.seasons.map((sea) => {
                          const active = sea.seasonNumber === effectiveTMDBSeason
                          return (
                            <button
                              key={sea.seasonNumber}
                              type="button"
                              onClick={() => setViewedTMDBSeason(sea.seasonNumber)}
                              className={cn(
                                'rounded-lg border px-2.5 py-1 text-xs transition-colors cursor-pointer',
                                active
                                  ? 'border-[var(--color-accent)] bg-[var(--color-accent)] text-white'
                                  : 'border-[var(--color-border)] bg-[var(--color-surface)]',
                              )}
                            >
                              {sea.seasonNumber === 0 ? '特别篇 S00' : `第 ${sea.seasonNumber} 季`} (
                              {sea.episodeCount} 集)
                            </button>
                          )
                        })}
                      </div>
                    ) : null}

                    <div className="table-wrapper max-h-80 rounded-lg bg-[var(--color-surface)]">
                      {tmdbEpisodesQuery.isPending ? (
                        <p className="py-6 text-center text-xs text-[var(--color-muted)]">
                          正在加载 TMDB 分集...
                        </p>
                      ) : (tmdbEpisodesQuery.data?.episodes ?? []).length === 0 ? (
                        <p className="py-6 text-center text-xs text-[var(--color-muted)]">该季暂无分集数据</p>
                      ) : (
                        <table className="responsive-table text-xs">
                          <thead>
                            <tr>
                              <th className="w-16">集号</th>
                              <th className="w-28">状态</th>
                              <th>TMDB 分集标题</th>
                              <th className="w-28">首播日期</th>
                              {canToggleTMDBEpisode ? <th className="w-24 text-right">操作</th> : null}
                            </tr>
                          </thead>
                          <tbody>
                            {tmdbEpisodesQuery.data?.episodes.map((row) => {
                              const epStatus = missingByEpNum.get(row.episodeNumber)
                              const epKey =
                                epStatus?.key ||
                                `S${String(effectiveTMDBSeason).padStart(2, '0')}E${String(row.episodeNumber).padStart(2, '0')}`
                              return (
                                <tr
                                  key={row.episodeNumber}
                                  className={cn(
                                    epStatus?.inLibrary
                                      ? 'bg-emerald-500/5'
                                      : epStatus?.downloaded
                                        ? 'bg-sky-500/5'
                                        : epStatus?.missing
                                          ? 'bg-rose-500/5'
                                          : '',
                                  )}
                                >
                                  <td data-label="集号" className="font-mono font-medium">
                                    E{String(row.episodeNumber).padStart(2, '0')}
                                  </td>
                                  <td data-label="状态">
                                    {missingQuery.isPending ? (
                                      <Badge variant="outline">检测中</Badge>
                                    ) : epStatus?.inLibrary ? (
                                      <Badge variant="success">已入库</Badge>
                                    ) : epStatus?.downloaded ? (
                                      <span className="inline-flex items-center rounded-full border border-sky-500/35 bg-sky-500/15 px-2 py-0.5 text-[11px] font-medium whitespace-nowrap text-sky-600 dark:text-sky-400">
                                        已推送待入库
                                      </span>
                                    ) : epStatus?.missing ? (
                                      <span className="inline-flex items-center rounded-full border border-rose-500/35 bg-rose-500/15 px-2 py-0.5 text-[11px] font-medium whitespace-nowrap text-rose-600 dark:text-rose-400">
                                        已播缺失
                                      </span>
                                    ) : epStatus?.aired ? (
                                      <span
                                        className="inline-flex items-center rounded-full border border-amber-500/35 bg-amber-500/15 px-2 py-0.5 text-[11px] font-medium whitespace-nowrap text-amber-600 dark:text-amber-400"
                                        title="小于当前设定的起始集数，不计入待补缺集"
                                      >
                                        已跳过
                                      </span>
                                    ) : (
                                      <Badge variant="outline">未开播</Badge>
                                    )}
                                  </td>
                                  <td data-label="分集标题">{row.name || '-'}</td>
                                  <td data-label="首播日期" className="text-[var(--color-muted)]">
                                    {row.airDate || '-'}
                                  </td>
                                  {canToggleTMDBEpisode ? (
                                    <td data-label="操作" className="text-right">
                                      <button
                                        type="button"
                                        onClick={() =>
                                          markEpisodeMutation.mutate({
                                            action: epStatus?.downloaded
                                              ? 'unmark_downloaded'
                                              : 'mark_downloaded',
                                            episodeKey: epKey,
                                          })
                                        }
                                        disabled={markEpisodeMutation.isPending}
                                        className="cursor-pointer whitespace-nowrap rounded-lg border border-[var(--color-border)] px-2 py-0.5 text-[11px] hover:border-[var(--color-accent)]"
                                      >
                                        {epStatus?.downloaded ? '取消已下' : '标为已下'}
                                      </button>
                                    </td>
                                  ) : null}
                                </tr>
                              )
                            })}
                          </tbody>
                        </table>
                      )}
                    </div>
                  </>
                )}
              </div>
            </div>
          </div>
        ) : null}
      </dialog>
    </div>
  )
}
