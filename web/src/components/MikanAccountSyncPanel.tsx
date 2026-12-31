import { useEffect, useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  ChevronDown,
  ChevronRight,
  ExternalLink,
  Eye,
  EyeOff,
  Plus,
  RefreshCw,
  Search,
  Sparkles,
} from 'lucide-react'
import {
  MikanAccountSyncConfig,
  MikanAccountSyncItem,
  MikanAccountSyncPreview,
  MikanAccountSyncResult,
  apiRequest,
} from '@/lib/api'
import { formatRelativeTime } from '@/lib/format'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { cn } from '@/lib/utils'

type StatusFilter = 'all' | 'pending' | 'season' | 'ignored' | 'synced'

interface MikanAccountSyncPanelProps {
  active: boolean
  onFlash: (msg: string) => void
  onError: (err: unknown) => void
}

export function MikanAccountSyncPanel({ active, onFlash, onError }: MikanAccountSyncPanelProps) {
  const qc = useQueryClient()
  const [tokenInput, setTokenInput] = useState('')
  const [enabledDraft, setEnabledDraft] = useState(false)
  const [autoSyncDraft, setAutoSyncDraft] = useState(false)
  const [intervalHoursDraft, setIntervalHoursDraft] = useState('24')
  const [showToken, setShowToken] = useState(false)
  const [searchKeyword, setSearchKeyword] = useState('')
  const [statusFilter, setStatusFilter] = useState<StatusFilter>('all')
  const [expandedYears, setExpandedYears] = useState<Record<string, boolean>>({})
  const [busyKey, setBusyKey] = useState('')

  const configQuery = useQuery({
    queryKey: ['mikan-account-sync-config'],
    queryFn: () => apiRequest<MikanAccountSyncConfig>('/api/mikan/account-sync/config'),
    enabled: active,
  })

  useEffect(() => {
    const cfg = configQuery.data
    if (!cfg) return
    setTokenInput(cfg.token || '')
    setEnabledDraft(Boolean(cfg.enabled))
    setAutoSyncDraft(Boolean(cfg.autoSync))
    setIntervalHoursDraft(String(cfg.intervalHours || 24))
  }, [configQuery.data])

  const hasSavedToken = Boolean(configQuery.data?.token)

  const previewQuery = useQuery({
    queryKey: ['mikan-account-sync-preview'],
    queryFn: () => apiRequest<MikanAccountSyncPreview>('/api/mikan/account-sync/preview'),
    enabled: active && hasSavedToken,
    staleTime: 60_000,
    retry: false,
  })

  const saveConfigMutation = useMutation({
    mutationFn: (payload: Partial<MikanAccountSyncConfig>) =>
      apiRequest<MikanAccountSyncConfig>('/api/mikan/account-sync/config', {
        method: 'PUT',
        body: JSON.stringify(payload),
      }),
    onSuccess: (saved) => {
      qc.setQueryData(['mikan-account-sync-config'], saved)
      setTokenInput(saved.token || '')
      setEnabledDraft(Boolean(saved.enabled))
      setAutoSyncDraft(Boolean(saved.autoSync))
      setIntervalHoursDraft(String(saved.intervalHours || 24))
      onFlash('已保存蜜柑账号同步设置')
      if (saved.token) {
        void qc.invalidateQueries({ queryKey: ['mikan-account-sync-preview'] })
      }
    },
    onError,
  })

  const syncMutation = useMutation({
    mutationFn: (body: { mode: string; keys?: string[] }) =>
      apiRequest<MikanAccountSyncResult>('/api/mikan/account-sync/sync', {
        method: 'POST',
        body: JSON.stringify(body),
      }),
    onSuccess: (res) => {
      qc.setQueryData(['mikan-account-sync-config'], res.config)
      void qc.invalidateQueries({ queryKey: ['mikan-subs'] })
      void qc.invalidateQueries({ queryKey: ['mikan-account-sync-preview'] })
      onFlash(res.message || '同步完成')
    },
    onError,
    onSettled: () => setBusyKey(''),
  })

  const ignoreMutation = useMutation({
    mutationFn: (body: { keys: string[]; ignored: boolean }) =>
      apiRequest<MikanAccountSyncConfig>('/api/mikan/account-sync/ignore', {
        method: 'POST',
        body: JSON.stringify(body),
      }),
    onSuccess: (saved, vars) => {
      qc.setQueryData(['mikan-account-sync-config'], saved)
      void qc.invalidateQueries({ queryKey: ['mikan-account-sync-preview'] })
      onFlash(vars.ignored ? '已忽略该订阅，刷新时不会自动添加' : '已取消忽略，放回预计加入列表')
    },
    onError,
    onSettled: () => setBusyKey(''),
  })

  const handleSaveConfig = () => {
    const trimmed = tokenInput.trim()
    const hours = Math.max(1, Math.min(168, Number(intervalHoursDraft) || 24))
    // When pasting a token for the first time while toggle was off, automatically turn enabled on.
    const nextEnabled = trimmed ? (configQuery.data?.token ? enabledDraft : true) : false
    saveConfigMutation.mutate({
      enabled: nextEnabled,
      token: trimmed,
      autoSync: autoSyncDraft,
      intervalHours: hours,
    })
  }

  const preview = previewQuery.data
  const items = preview?.items || []
  const seasonLabel = preview?.currentSeasonLabel ? `本季新番（${preview.currentSeasonLabel}）` : '本季新番'

  const filteredItems = useMemo(() => {
    const kw = searchKeyword.trim().toLowerCase()
    return items.filter((it) => {
      if (statusFilter === 'pending' && it.status !== 'pending') return false
      if (statusFilter === 'season' && !it.inCurrentSeason) return false
      if (statusFilter === 'ignored' && it.status !== 'ignored') return false
      if (statusFilter === 'synced' && it.status !== 'subscribed' && it.status !== 'completed') return false
      if (!kw) return true
      return (
        it.title.toLowerCase().includes(kw) ||
        it.subgroupName.toLowerCase().includes(kw) ||
        it.year.includes(kw)
      )
    })
  }, [items, searchKeyword, statusFilter])

  const pendingItems = useMemo(
    () => filteredItems.filter((it) => it.status === 'pending'),
    [filteredItems],
  )

  const currentSeasonItems = useMemo(
    () => filteredItems.filter((it) => it.inCurrentSeason),
    [filteredItems],
  )

  const yearGroups = useMemo(() => {
    const map = new Map<string, MikanAccountSyncItem[]>()
    for (const it of filteredItems) {
      if (it.inCurrentSeason) continue
      const y = it.year || '其他'
      const list = map.get(y) || []
      list.push(it)
      map.set(y, list)
    }
    const keys = Array.from(map.keys()).sort((a, b) => {
      if (a === '其他') return 1
      if (b === '其他') return -1
      return b.localeCompare(a)
    })
    return keys.map((year) => ({ year, items: map.get(year) || [] }))
  }, [filteredItems])

  const pendingInSeasonCount = useMemo(
    () => items.filter((it) => it.status === 'pending' && it.inCurrentSeason).length,
    [items],
  )

  const cfg = preview?.config || configQuery.data
  const needsFirstInit = Boolean(hasSavedToken && cfg && !cfg.initialized && preview)

  const renderItemRow = (it: MikanAccountSyncItem, highlightPending?: boolean) => {
    const isBusy = busyKey === it.key && (syncMutation.isPending || ignoreMutation.isPending)
    return (
      <div
        key={`${highlightPending ? 'p-' : ''}${it.key}`}
        className={cn(
          'flex items-center justify-between gap-2.5 rounded-xl border px-2.5 py-2 transition-colors',
          highlightPending
            ? 'border-[var(--color-accent)]/40 bg-[var(--color-accent)]/5'
            : 'border-[var(--color-border)] bg-[var(--color-surface)]/80',
        )}
      >
        <div className="flex min-w-0 items-center gap-2.5">
          {it.coverUrl ? (
            <img
              src={it.coverUrl}
              alt=""
              loading="lazy"
              className="h-11 w-8 shrink-0 rounded-md border border-[var(--color-border)] object-cover bg-[var(--color-elevated)]"
            />
          ) : (
            <div className="h-11 w-8 shrink-0 rounded-md border border-[var(--color-border)] bg-[var(--color-elevated)]" />
          )}
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-1.5">
              <a
                href={it.bangumiUrl}
                target="_blank"
                rel="noreferrer"
                className="truncate text-sm font-medium hover:text-[var(--color-accent)] hover:underline"
                title={it.title}
              >
                {it.title}
              </a>
              <ExternalLink className="h-3 w-3 shrink-0 text-[var(--color-muted)]" />
            </div>
            <div className="mt-0.5 flex flex-wrap items-center gap-1.5 text-xs text-[var(--color-muted)]">
              <span className="rounded bg-[var(--color-elevated)] px-1.5 py-0.5 text-[11px]">
                {it.subgroupName || '全部字幕组'}
              </span>
              {it.inCurrentSeason ? (
                <span className="rounded bg-emerald-500/15 px-1.5 py-0.5 text-[11px] font-medium text-emerald-500">
                  本季
                </span>
              ) : (
                <span className="text-[11px]">{it.year} 年</span>
              )}
              {it.status === 'pending' ? (
                <Badge variant="default" className="px-1.5 py-0 text-[10px]">
                  预计加入
                </Badge>
              ) : it.status === 'subscribed' ? (
                <Badge variant="success" className="px-1.5 py-0 text-[10px]">
                  已订阅
                </Badge>
              ) : it.status === 'completed' ? (
                <Badge variant="warning" className="px-1.5 py-0 text-[10px]">
                  已完结
                </Badge>
              ) : (
                <Badge variant="outline" className="px-1.5 py-0 text-[10px] text-[var(--color-muted)]">
                  已忽略
                </Badge>
              )}
            </div>
          </div>
        </div>

        <div className="flex shrink-0 items-center gap-1.5">
          {it.status === 'pending' ? (
            <>
              <Button
                type="button"
                size="sm"
                className="h-7 px-2.5 text-xs"
                disabled={isBusy || syncMutation.isPending}
                onClick={() => {
                  setBusyKey(it.key)
                  syncMutation.mutate({ mode: 'import_selected', keys: [it.key] })
                }}
              >
                <Plus className="h-3.5 w-3.5" />
                加入
              </Button>
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="h-7 px-2.5 text-xs text-[var(--color-muted)]"
                disabled={isBusy || ignoreMutation.isPending}
                onClick={() => {
                  setBusyKey(it.key)
                  ignoreMutation.mutate({ keys: [it.key], ignored: true })
                }}
              >
                忽略
              </Button>
            </>
          ) : it.status === 'ignored' ? (
            <>
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="h-7 px-2.5 text-xs"
                disabled={isBusy || syncMutation.isPending}
                onClick={() => {
                  setBusyKey(it.key)
                  syncMutation.mutate({ mode: 'import_selected', keys: [it.key] })
                }}
              >
                <Plus className="h-3.5 w-3.5" />
                加入
              </Button>
              <Button
                type="button"
                size="sm"
                variant="ghost"
                className="h-7 px-2 text-xs text-[var(--color-muted)]"
                disabled={isBusy || ignoreMutation.isPending}
                onClick={() => {
                  setBusyKey(it.key)
                  ignoreMutation.mutate({ keys: [it.key], ignored: false })
                }}
              >
                取消忽略
              </Button>
            </>
          ) : it.status === 'completed' ? (
            <Button
              type="button"
              size="sm"
              variant="outline"
              className="h-7 px-2.5 text-xs"
              disabled={isBusy || syncMutation.isPending}
              onClick={() => {
                setBusyKey(it.key)
                syncMutation.mutate({ mode: 'import_selected', keys: [it.key] })
              }}
            >
              重新加入
            </Button>
          ) : null}
        </div>
      </div>
    )
  }

  return (
    <div className="space-y-4">
      <p className="text-sm text-[var(--color-muted)]">
        填好蜜柑个人 RSS 订阅链接后，直接在蜜柑网页点订阅即可；回到本页点右上角刷新图标（或等定时同步），会自动把你新订阅的番剧同步进来，无需依赖油猴脚本。
      </p>

      {/* Config Card */}
      <div className="space-y-3 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/50 p-3.5">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex items-center gap-2.5">
            <Switch
              checked={enabledDraft}
              onCheckedChange={(v) => setEnabledDraft(v)}
              aria-label="启用蜜柑账号同步"
            />
            <div>
              <div className="text-sm font-medium">启用蜜柑账号同步</div>
              <div className="text-xs text-[var(--color-muted)]">开启后右上角快捷刷新图标可一键同步新订阅</div>
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-2.5">
            <Switch
              checked={autoSyncDraft}
              onCheckedChange={(v) => setAutoSyncDraft(v)}
              aria-label="定时自动同步"
            />
            <span className="text-xs font-medium">定时自动同步</span>
            <div className="flex items-center gap-1.5">
              <span className="text-xs text-[var(--color-muted)]">每</span>
              <Input
                type="number"
                min={1}
                max={168}
                value={intervalHoursDraft}
                onChange={(e) => setIntervalHoursDraft(e.target.value)}
                className="h-7 w-16 px-2 text-center text-xs"
              />
              <span className="text-xs text-[var(--color-muted)]">小时（默认 24 小时 = 1 天）</span>
            </div>
          </div>
        </div>

        <div className="space-y-1.5">
          <label className="block text-xs font-medium text-[var(--color-muted)]">
            Mikan 个人订阅链接 / Token（登录蜜柑网页后复制「我的订阅」RSS 链接直接粘贴即可，系统会自动提取 Token）
          </label>
          <div className="flex flex-wrap gap-2">
            <div className="relative min-w-[220px] flex-1">
              <Input
                type={showToken ? 'text' : 'password'}
                value={tokenInput}
                onChange={(e) => setTokenInput(e.target.value)}
                placeholder="https://mikanani.me/RSS/MyBangumi?token=..."
                className="pr-9 font-mono text-xs"
              />
              <button
                type="button"
                onClick={() => setShowToken((v) => !v)}
                className="absolute top-1/2 right-2.5 -translate-y-1/2 text-[var(--color-muted)] hover:text-[var(--color-text)] cursor-pointer"
                aria-label={showToken ? '隐藏 Token' : '显示 Token'}
              >
                {showToken ? <EyeOff className="h-4 w-4" /> : <Eye className="h-4 w-4" />}
              </button>
            </div>
            <Button
              type="button"
              size="sm"
              onClick={handleSaveConfig}
              disabled={saveConfigMutation.isPending}
            >
              {saveConfigMutation.isPending ? '保存中...' : '保存设置'}
            </Button>
            {hasSavedToken ? (
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={() => void previewQuery.refetch()}
                disabled={previewQuery.isFetching}
              >
                <RefreshCw className={cn('h-3.5 w-3.5', previewQuery.isFetching && 'animate-spin')} />
                拉取最新列表
              </Button>
            ) : null}
          </div>
        </div>

        {cfg?.lastSyncAt ? (
          <div className="text-xs text-[var(--color-muted)]">
            上次同步：{formatRelativeTime(cfg.lastSyncAt)}
            {cfg.lastSyncNote ? ` · ${cfg.lastSyncNote}` : ''}
          </div>
        ) : null}
      </div>

      {/* First-time Initialization Banner */}
      {needsFirstInit && preview ? (
        <div className="space-y-3 rounded-xl border border-amber-500/40 bg-amber-500/10 p-3.5">
          <div className="flex items-start gap-2">
            <Sparkles className="mt-0.5 h-4 w-4 shrink-0 text-amber-500" />
            <div className="space-y-1 text-xs">
              <div className="text-sm font-semibold text-[var(--color-text)]">
                首次使用：请选择怎么处理你蜜柑账号里已有的 {preview.total} 条订阅
              </div>
              <p className="text-[var(--color-muted)]">
                识别到其中有 <strong className="text-[var(--color-text)]">{pendingInSeasonCount}</strong>{' '}
                条属于{seasonLabel}且尚未添加。为了避免把几年前的历史旧番一口气全加进来，请先选一个起始方式（之后随时也能在下方列表里手动补加或忽略）：
              </p>
            </div>
          </div>
          <div className="flex flex-wrap gap-2">
            <Button
              type="button"
              size="sm"
              disabled={syncMutation.isPending}
              onClick={() => syncMutation.mutate({ mode: 'import_current_season' })}
            >
              先导入本季新番（{pendingInSeasonCount} 部），旧番全部忽略
            </Button>
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={syncMutation.isPending}
              onClick={() => syncMutation.mutate({ mode: 'skip_all' })}
            >
              跳过旧番，只同步以后新订的
            </Button>
          </div>
        </div>
      ) : null}

      {/* Visual Remote Subscription List */}
      {hasSavedToken ? (
        <div className="space-y-3">
          {previewQuery.isLoading ? (
            <div className="flex items-center justify-center gap-2 rounded-xl border border-[var(--color-border)] py-10 text-sm text-[var(--color-muted)]">
              <RefreshCw className="h-4 w-4 animate-spin" />
              正在拉取蜜柑账号订阅列表...
            </div>
          ) : previewQuery.isError ? (
            <div className="rounded-xl border border-rose-500/40 bg-rose-500/10 p-3 text-xs text-rose-400">
              拉取蜜柑订阅失败：{(previewQuery.error as Error)?.message || '请检查网络连接或 Token 是否正确'}
            </div>
          ) : preview ? (
            <>
              {/* Filter Bar */}
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="relative min-w-[180px] flex-1">
                  <Search className="pointer-events-none absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2 text-[var(--color-muted)]" />
                  <Input
                    value={searchKeyword}
                    onChange={(e) => setSearchKeyword(e.target.value)}
                    placeholder="搜索番剧名、字幕组或年份..."
                    className="h-8 pl-8 text-xs"
                  />
                </div>
                <div className="flex flex-wrap items-center gap-1.5">
                  {(
                    [
                      { key: 'all', label: `全部 (${preview.total})` },
                      { key: 'pending', label: `预计加入 (${preview.pendingCount})` },
                      { key: 'season', label: `本季 (${preview.currentSeasonCount})` },
                      { key: 'ignored', label: `已忽略 (${preview.ignoredCount})` },
                      { key: 'synced', label: `已订阅/完结 (${preview.subscribedCount + preview.completedCount})` },
                    ] as { key: StatusFilter; label: string }[]
                  ).map((pill) => (
                    <button
                      key={pill.key}
                      type="button"
                      onClick={() => setStatusFilter(pill.key)}
                      className={cn(
                        'rounded-lg border px-2.5 py-1 text-xs font-medium transition-colors cursor-pointer',
                        statusFilter === pill.key
                          ? 'border-[var(--color-accent)] bg-[var(--color-accent)]/15 text-[var(--color-accent)]'
                          : 'border-[var(--color-border)] bg-[var(--color-surface)] text-[var(--color-muted)] hover:text-[var(--color-text)]',
                      )}
                    >
                      {pill.label}
                    </button>
                  ))}
                </div>
              </div>

              {/* Scrollable Grouped List */}
              <div className="max-h-[46vh] space-y-4 overflow-y-auto pr-1">
                {/* 1. Expected to Add (Pending) */}
                {(statusFilter === 'all' || statusFilter === 'pending') && pendingItems.length > 0 ? (
                  <section className="space-y-2">
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <div className="flex items-center gap-2 text-xs font-semibold text-[var(--color-accent)]">
                        <span>预计加入（下次刷新将自动添加 {pendingItems.length} 部）</span>
                      </div>
                      <div className="flex items-center gap-1.5">
                        {cfg?.initialized ? (
                          <Button
                            type="button"
                            size="sm"
                            className="h-7 px-2.5 text-xs"
                            disabled={syncMutation.isPending}
                            onClick={() => syncMutation.mutate({ mode: 'incremental' })}
                          >
                            <RefreshCw className={cn('h-3.5 w-3.5', syncMutation.isPending && 'animate-spin')} />
                            立即全部加入
                          </Button>
                        ) : null}
                        <Button
                          type="button"
                          size="sm"
                          variant="outline"
                          className="h-7 px-2.5 text-xs text-[var(--color-muted)]"
                          disabled={ignoreMutation.isPending}
                          onClick={() =>
                            ignoreMutation.mutate({
                              keys: pendingItems.map((x) => x.key),
                              ignored: true,
                            })
                          }
                        >
                          全部忽略
                        </Button>
                      </div>
                    </div>
                    <div className="space-y-1.5">
                      {pendingItems.map((it) => renderItemRow(it, true))}
                    </div>
                  </section>
                ) : null}

                {/* 2. Current Season Section */}
                {statusFilter !== 'pending' && currentSeasonItems.length > 0 ? (
                  <section className="space-y-2">
                    <div className="flex items-center justify-between border-b border-[var(--color-border)] pb-1">
                      <span className="text-xs font-semibold text-emerald-500">
                        {seasonLabel} · {currentSeasonItems.length} 条
                      </span>
                    </div>
                    <div className="space-y-1.5">
                      {currentSeasonItems.map((it) => renderItemRow(it))}
                    </div>
                  </section>
                ) : null}

                {/* 3. Historical Year Groups */}
                {statusFilter !== 'pending' && statusFilter !== 'season'
                  ? yearGroups.map((grp) => {
                      const isOpen =
                        Boolean(searchKeyword.trim()) ||
                        statusFilter !== 'all' ||
                        (expandedYears[grp.year] ?? false)
                      return (
                        <section key={grp.year} className="space-y-1.5">
                          <button
                            type="button"
                            onClick={() =>
                              setExpandedYears((prev) => ({ ...prev, [grp.year]: !isOpen }))
                            }
                            className="flex w-full items-center justify-between rounded-lg border border-[var(--color-border)] bg-[var(--color-elevated)]/60 px-3 py-1.5 text-left text-xs font-semibold hover:border-[var(--color-accent)]/50 cursor-pointer"
                          >
                            <span className="inline-flex items-center gap-1.5">
                              {isOpen ? (
                                <ChevronDown className="h-3.5 w-3.5" />
                              ) : (
                                <ChevronRight className="h-3.5 w-3.5" />
                              )}
                              {grp.year === '其他' ? '其他年份' : `${grp.year} 年`}
                            </span>
                            <span className="font-normal text-[var(--color-muted)]">
                              {grp.items.length} 条
                            </span>
                          </button>
                          {isOpen ? (
                            <div className="space-y-1.5 pl-1">
                              {grp.items.map((it) => renderItemRow(it))}
                            </div>
                          ) : null}
                        </section>
                      )
                    })
                  : null}

                {filteredItems.length === 0 ? (
                  <div className="rounded-xl border border-dashed border-[var(--color-border)] py-8 text-center text-xs text-[var(--color-muted)]">
                    当前筛选条件下暂无订阅条目
                  </div>
                ) : null}
              </div>
            </>
          ) : null}
        </div>
      ) : (
        <div className="rounded-xl border border-dashed border-[var(--color-border)] px-4 py-8 text-center text-xs text-[var(--color-muted)]">
          粘贴你的蜜柑个人订阅链接并点击「保存设置」后，这里会按本季与年份展示你在蜜柑的全部订阅。
        </div>
      )}
    </div>
  )
}
