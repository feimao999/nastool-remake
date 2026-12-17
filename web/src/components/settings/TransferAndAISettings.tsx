import { FormEvent, useEffect, useRef, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Bot, FolderCog, RefreshCw, RotateCcw, Save, Sparkles } from 'lucide-react'
import {
  AIConfigView,
  CategoryConfig,
  MediaRefreshMode,
  OverwriteMode,
  SECRET_UNCHANGED,
  TransferMode,
  TransferSettings,
  apiRequest,
} from '@/lib/api'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { SecretInput } from '@/components/ui/secret-input'
import { Switch } from '@/components/ui/switch'
import { cn } from '@/lib/utils'

const PROVIDER_DEFAULTS: Record<
  AIConfigView['provider'],
  { url: string; model: string; label: string }
> = {
  openai: { url: 'https://api.openai.com', model: 'gpt-4o-mini', label: 'OpenAI / 兼容接口' },
  claude: { url: 'https://api.anthropic.com', model: 'claude-sonnet-4-5', label: 'Anthropic Claude' },
  gemini: { url: 'https://generativelanguage.googleapis.com', model: 'gemini-2.5-flash', label: 'Google Gemini' },
  local: { url: 'http://127.0.0.1:11434/v1', model: 'qwen2.5:7b', label: '本地 Ollama / vLLM' },
}

export function TransferSettingsPanel() {
  const queryClient = useQueryClient()
  const settingsQuery = useQuery({
    queryKey: ['settings-transfer'],
    queryFn: () => apiRequest<TransferSettings>('/api/settings/transfer'),
  })
  const categoriesQuery = useQuery({
    queryKey: ['settings-categories'],
    queryFn: () => apiRequest<CategoryConfig>('/api/settings/categories'),
  })

  const [form, setForm] = useState<TransferSettings | null>(null)
  const [tmdbKey, setTmdbKey] = useState('')
  const [catJson, setCatJson] = useState('')
  const [catEnabled, setCatEnabled] = useState(true)
  const [feedback, setFeedback] = useState<{ ok: boolean; msg: string } | null>(null)
  const [tmdbTestFeedback, setTmdbTestFeedback] = useState<{ ok: boolean; msg: string } | null>(null)

  const testTMDBMutation = useMutation({
    mutationFn: () =>
      apiRequest<{ ok: boolean; message: string }>('/api/settings/tmdb/test', {
        method: 'POST',
        body: JSON.stringify({ tmdbKey }),
      }),
    onSuccess: (res) => setTmdbTestFeedback({ ok: true, msg: res.message }),
    onError: (err: Error) => setTmdbTestFeedback({ ok: false, msg: err.message }),
  })

  useEffect(() => {
    if (settingsQuery.data) {
      setForm(settingsQuery.data)
      setTmdbKey(settingsQuery.data.hasTmdbKey ? SECRET_UNCHANGED : '')
    }
  }, [settingsQuery.data])

  useEffect(() => {
    if (categoriesQuery.data) {
      setCatEnabled(categoriesQuery.data.enabled)
      setCatJson(
        JSON.stringify(
          {
            movie: categoriesQuery.data.movie,
            tv: categoriesQuery.data.tv,
            anime: categoriesQuery.data.anime,
          },
          null,
          2,
        ),
      )
    }
  }, [categoriesQuery.data])

  const saveMutation = useMutation({
    mutationFn: async () => {
      if (!form) return
      await apiRequest('/api/settings/transfer', {
        method: 'PUT',
        body: JSON.stringify({
          ...form,
          tmdbKey,
          refreshMediaServer: form.mediaRefreshMode === 'immediate',
        }),
      })
      if (catJson.trim()) {
        const parsed = JSON.parse(catJson) as Pick<CategoryConfig, 'movie' | 'tv' | 'anime'>
        await apiRequest('/api/settings/categories', {
          method: 'PUT',
          body: JSON.stringify({ enabled: catEnabled, ...parsed }),
        })
      }
    },
    onSuccess: () => {
      setFeedback({ ok: true, msg: 'TMDB 配置、媒体库路径、缓存策略与刷新规则已保存' })
      queryClient.invalidateQueries({ queryKey: ['settings-transfer'] })
      queryClient.invalidateQueries({ queryKey: ['settings-categories'] })
      queryClient.invalidateQueries({ queryKey: ['tmdb-cache'] })
      queryClient.invalidateQueries({ queryKey: ['scheduler-tasks'] })
    },
    onError: (err: Error) => setFeedback({ ok: false, msg: err.message }),
  })

  const resetCatsMutation = useMutation({
    mutationFn: () =>
      apiRequest<{ config: CategoryConfig }>('/api/settings/categories/reset', {
        method: 'POST',
      }),
    onSuccess: (res) => {
      setFeedback({ ok: true, msg: '已恢复默认二级分类策略' })
      setCatEnabled(res.config.enabled)
      setCatJson(
        JSON.stringify(
          { movie: res.config.movie, tv: res.config.tv, anime: res.config.anime },
          null,
          2,
        ),
      )
      queryClient.invalidateQueries({ queryKey: ['settings-categories'] })
    },
  })

  if (!form) {
    return (
      <Card>
        <CardContent className="py-8 text-center text-sm text-[var(--color-muted)]">
          正在加载整理配置...
        </CardContent>
      </Card>
    )
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2 text-base">
          <FolderCog className="h-4 w-4 text-[var(--color-accent)]" />
          媒体库目录、重命名格式与刮削
        </CardTitle>
        <CardDescription>
          配置文件整理落盘目录、默认转移方式（硬链接零额外占用）、NFO/海报刮削与二级分类目录
        </CardDescription>
      </CardHeader>
      <CardContent>
        <form
          onSubmit={(e: FormEvent) => {
            e.preventDefault()
            setFeedback(null)
            saveMutation.mutate()
          }}
          className="space-y-5"
        >
          {/* TMDB API Key & Persistent Cache Policy */}
          <div className="space-y-3 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/40 p-4">
            <div className="flex flex-col gap-1.5">
              <label htmlFor="xfer-tmdb-key" className="text-sm font-medium">
                TMDB API Key
              </label>
              <div className="flex flex-col gap-2 sm:flex-row sm:items-center">
                <div className="flex-1">
                  <SecretInput
                    id="xfer-tmdb-key"
                    value={tmdbKey}
                    onChange={(v) => {
                      setTmdbKey(v)
                      setTmdbTestFeedback(null)
                    }}
                    hasSaved={Boolean(form.hasTmdbKey)}
                    revealTarget="tmdb"
                    placeholder="用于媒体识别、剧集匹配与海报信息刮削"
                  />
                </div>
                <Button
                  type="button"
                  variant="outline"
                  onClick={() => {
                    setTmdbTestFeedback(null)
                    testTMDBMutation.mutate()
                  }}
                  disabled={testTMDBMutation.isPending || (!tmdbKey.trim() && !form.hasTmdbKey)}
                  className="shrink-0"
                >
                  <Sparkles className="h-4 w-4" />
                  {testTMDBMutation.isPending ? '测试中...' : '测试有效性'}
                </Button>
              </div>
              {tmdbTestFeedback ? (
                <p
                  className={cn(
                    'text-xs',
                    tmdbTestFeedback.ok
                      ? 'text-[light-dark(#047857,#6ee7b7)]'
                      : 'text-[light-dark(#be123c,#fda4af)]',
                  )}
                >
                  {tmdbTestFeedback.msg}
                </p>
              ) : null}
              {form.hasTmdbKey && tmdbKey !== SECRET_UNCHANGED && tmdbKey === '' ? (
                <div className="flex items-center justify-between text-xs text-[var(--color-muted)]">
                  <span>留空保存将清空当前已保存的 TMDB API Key</span>
                  <button
                    type="button"
                    onClick={() => setTmdbKey(SECRET_UNCHANGED)}
                    className="text-[var(--color-accent)] hover:underline cursor-pointer"
                  >
                    恢复保持原值
                  </button>
                </div>
              ) : null}
            </div>

            <div className="grid gap-3 sm:grid-cols-2">
              <div className="flex items-center justify-between rounded-xl border border-[var(--color-border)] bg-[var(--color-surface)] px-3.5 py-2.5">
                <div>
                  <p className="text-sm font-medium">TMDB 缓存自动过期</p>
                  <p className="text-xs text-[var(--color-muted)]">
                    每次命中缓存自动顺延有效期，超时未访问自动清理
                  </p>
                </div>
                <Switch
                  checked={form.tmdbCacheExpireEnabled}
                  onCheckedChange={(v) => setForm({ ...form, tmdbCacheExpireEnabled: v })}
                  label="TMDB 缓存自动过期"
                />
              </div>
              <div className="flex flex-col justify-center gap-1 rounded-xl border border-[var(--color-border)] bg-[var(--color-surface)] px-3.5 py-2.5">
                <label htmlFor="xfer-cache-days" className="text-xs font-medium text-[var(--color-muted)]">
                  缓存过期天数（默认 10 天，范围 1~365）
                </label>
                <Input
                  id="xfer-cache-days"
                  type="number"
                  min={1}
                  max={365}
                  disabled={!form.tmdbCacheExpireEnabled}
                  value={form.tmdbCacheExpireDays || 10}
                  onChange={(e) =>
                    setForm({
                      ...form,
                      tmdbCacheExpireDays: Math.max(1, Math.min(365, Number.parseInt(e.target.value, 10) || 10)),
                    })
                  }
                />
              </div>
            </div>
          </div>

          <div className="grid gap-4 sm:grid-cols-2">
            <div className="flex flex-col gap-1.5">
              <label className="text-sm font-medium">电影媒体库目录</label>
              <Input
                value={form.movieTargetDir}
                onChange={(e) => setForm({ ...form, movieTargetDir: e.target.value })}
                placeholder="/media/movies"
              />
            </div>
            <div className="flex flex-col gap-1.5">
              <label className="text-sm font-medium">电视剧媒体库目录</label>
              <Input
                value={form.tvTargetDir}
                onChange={(e) => setForm({ ...form, tvTargetDir: e.target.value })}
                placeholder="/media/tv"
              />
            </div>
            <div className="flex flex-col gap-1.5">
              <label className="text-sm font-medium">动漫独立目录（留空归入电视剧）</label>
              <Input
                value={form.animeTargetDir}
                onChange={(e) => setForm({ ...form, animeTargetDir: e.target.value })}
                placeholder="/media/anime"
              />
            </div>
            <div className="flex flex-col gap-1.5">
              <label className="text-sm font-medium">未识别媒体存放目录（可选）</label>
              <Input
                value={form.unknownDir}
                onChange={(e) => setForm({ ...form, unknownDir: e.target.value })}
                placeholder="/media/unknown"
              />
            </div>
          </div>

          <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
            <div className="flex flex-col gap-1.5">
              <label className="text-sm font-medium">默认转移方式</label>
              <select
                value={form.defaultMode}
                onChange={(e) => setForm({ ...form, defaultMode: e.target.value as TransferMode })}
                className="h-10 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)] px-3 text-sm"
              >
                <option value="link">硬链接 (推荐，不占双倍空间)</option>
                <option value="softlink">软链接 (Symlink)</option>
                <option value="copy">复制 (Copy)</option>
                <option value="move">移动 (Move)</option>
              </select>
            </div>
            <div className="flex flex-col gap-1.5">
              <label className="text-sm font-medium">目标已存在处理</label>
              <select
                value={form.overwriteMode}
                onChange={(e) => setForm({ ...form, overwriteMode: e.target.value as OverwriteMode })}
                className="h-10 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)] px-3 text-sm"
              >
                <option value="size">仅当新文件更大时覆盖（洗版）</option>
                <option value="never">跳过已存在文件</option>
                <option value="always">始终覆盖替换</option>
              </select>
            </div>
            <div className="flex flex-col gap-1.5">
              <label className="text-sm font-medium">最小文件阈值 (MB)</label>
              <Input
                type="number"
                min={0}
                value={form.minFileSizeMb}
                onChange={(e) =>
                  setForm({ ...form, minFileSizeMb: Number.parseInt(e.target.value, 10) || 0 })
                }
              />
            </div>
            <div className="flex flex-col gap-1.5">
              <label htmlFor="xfer-history-max" className="text-sm font-medium">
                整理历史保留上限（条）
              </label>
              <Input
                id="xfer-history-max"
                type="number"
                min={0}
                max={100000}
                value={form.historyMaxRecords ?? 2000}
                onChange={(e) =>
                  setForm({
                    ...form,
                    historyMaxRecords: Math.max(0, Number.parseInt(e.target.value, 10) || 0),
                  })
                }
                placeholder="默认 2000，0 不限制"
              />
              <span className="text-[11px] text-[var(--color-muted)]">填 0 为不限制，超出自动清理最早记录</span>
            </div>
          </div>

          <div className="grid gap-4">
            <div className="flex flex-col gap-1.5">
              <label className="text-sm font-medium">电影重命名格式</label>
              <Input
                value={form.movieFormat}
                onChange={(e) => setForm({ ...form, movieFormat: e.target.value })}
              />
            </div>
            <div className="flex flex-col gap-1.5">
              <label className="text-sm font-medium">剧集/动漫重命名格式</label>
              <Input
                value={form.tvFormat}
                onChange={(e) => setForm({ ...form, tvFormat: e.target.value })}
              />
              <p className="text-xs text-[var(--color-muted)]">
                可用变量：{'{title} {en_title} {year} {season} {episode} {season_episode} {episode_title} {videoFormat} {videoCodec} {audioCodec} {releaseGroup} {part} {tmdbid}'}
              </p>
            </div>
          </div>

          <div className="grid gap-2.5 sm:grid-cols-2">
            <div className="flex items-center justify-between rounded-xl border border-[var(--color-border)] px-3.5 py-2.5">
              <span className="text-sm">开启二级分类目录（华语/动画/国漫等）</span>
              <Switch
                checked={form.secondaryCategory}
                onCheckedChange={(v) => setForm({ ...form, secondaryCategory: v })}
                label="开启二级分类"
              />
            </div>
            <div className="flex items-center justify-between rounded-xl border border-[var(--color-border)] px-3.5 py-2.5">
              <span className="text-sm">生成 Kodi/Emby 兼容 NFO 文件</span>
              <Switch
                checked={form.scrapeNfo}
                onCheckedChange={(v) => setForm({ ...form, scrapeNfo: v })}
                label="生成 NFO"
              />
            </div>
            <div className="flex items-center justify-between rounded-xl border border-[var(--color-border)] px-3.5 py-2.5">
              <span className="text-sm">下载海报与背景图片</span>
              <Switch
                checked={form.scrapeImages}
                onCheckedChange={(v) => setForm({ ...form, scrapeImages: v })}
                label="下载海报"
              />
            </div>
            <div className="space-y-3 rounded-xl border border-[var(--color-border)] px-3.5 py-3 sm:col-span-2">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div>
                  <p className="text-sm font-medium">整理成功后通知 Emby / Jellyfin 刷新媒体库</p>
                  <p className="text-xs text-[var(--color-muted)]">
                    可选择每次整理立即刷新，或仅在当天有过整理入库时按固定时间集中刷新一次
                  </p>
                </div>
                <select
                  aria-label="媒体库刷新策略"
                  value={form.mediaRefreshMode || (form.refreshMediaServer ? 'immediate' : 'off')}
                  onChange={(e) => {
                    const nextMode = e.target.value as MediaRefreshMode
                    setForm({
                      ...form,
                      mediaRefreshMode: nextMode,
                      refreshMediaServer: nextMode === 'immediate',
                    })
                  }}
                  className="h-9 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)] px-3 text-sm"
                >
                  <option value="immediate">每次整理成功后立即刷新</option>
                  <option value="scheduled">当日有整理入库时定时刷新</option>
                  <option value="off">关闭自动刷新</option>
                </select>
              </div>
              {form.mediaRefreshMode === 'scheduled' ? (
                <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg bg-[var(--color-elevated)]/60 px-3 py-2 text-xs">
                  <div className="flex items-center gap-2">
                    <label htmlFor="xfer-refresh-time" className="font-medium">
                      每日集中刷新时间：
                    </label>
                    <input
                      id="xfer-refresh-time"
                      type="time"
                      value={form.mediaRefreshTime || '20:00'}
                      onChange={(e) => setForm({ ...form, mediaRefreshTime: e.target.value || '20:00' })}
                      className="h-8 rounded-lg border border-[var(--color-border)] bg-[var(--color-surface)] px-2 font-mono text-xs"
                    />
                  </div>
                  <span className="text-[var(--color-muted)]">
                    {form.pendingRefresh?.dirty
                      ? `当前有 ${form.pendingRefresh.pendingCount} 个新整理文件等待于 ${form.mediaRefreshTime || '20:00'} 刷新`
                      : '今日暂无新整理入库，到点将自动跳过不打扰媒体服务器'}
                  </span>
                </div>
              ) : null}
            </div>
          </div>

          <details className="rounded-xl border border-[var(--color-border)] p-3.5">
            <summary className="cursor-pointer text-sm font-medium">
              二级分类策略规则（JSON 高级编辑）
            </summary>
            <div className="mt-3 space-y-3">
              <div className="flex items-center justify-between">
                <span className="text-xs text-[var(--color-muted)]">
                  按顺序匹配第一条规则，支持 genre_ids / original_language / origin_country / status
                </span>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  onClick={() => resetCatsMutation.mutate()}
                >
                  <RotateCcw className="h-3.5 w-3.5" />
                  恢复默认策略
                </Button>
              </div>
              <textarea
                value={catJson}
                onChange={(e) => setCatJson(e.target.value)}
                rows={10}
                className="w-full rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)] p-3 font-mono text-xs"
              />
            </div>
          </details>

          {feedback ? (
            <p
              className={cn(
                'text-sm',
                feedback.ok
                  ? 'text-[light-dark(#047857,#6ee7b7)]'
                  : 'text-[light-dark(#be123c,#fda4af)]',
              )}
            >
              {feedback.msg}
            </p>
          ) : null}

          <Button type="submit" disabled={saveMutation.isPending}>
            <Save className="h-4 w-4" />
            {saveMutation.isPending ? '保存中...' : '保存整理设置'}
          </Button>
        </form>
      </CardContent>
    </Card>
  )
}

export function AISettingsPanel() {
  const queryClient = useQueryClient()
  const aiQuery = useQuery({
    queryKey: ['settings-ai'],
    queryFn: () => apiRequest<AIConfigView>('/api/settings/ai'),
  })
  const transferQuery = useQuery({
    queryKey: ['settings-transfer'],
    queryFn: () => apiRequest<TransferSettings>('/api/settings/transfer'),
  })

  const [enabled, setEnabled] = useState(false)
  const [priority, setPriority] = useState(false)
  const [provider, setProvider] = useState<AIConfigView['provider']>('openai')
  const [baseUrl, setBaseUrl] = useState('')
  const [apiKey, setApiKey] = useState('')
  const [model, setModel] = useState('')
  const [webSearch, setWebSearch] = useState(false)
  const [tavilyEnabled, setTavilyEnabled] = useState(false)
  const [tavilyApiKey, setTavilyApiKey] = useState('')
  const [smartEpisodeOffset, setSmartEpisodeOffset] = useState(false)
  const [smartCollectionPlan, setSmartCollectionPlan] = useState(false)
  const [compactLog, setCompactLog] = useState(false)
  const [collectionGuideTxt, setCollectionGuideTxt] = useState(true)
  const [availableModels, setAvailableModels] = useState<string[]>([])
  const [manualModelInput, setManualModelInput] = useState(false)
  const [modelHint, setModelHint] = useState('')
  const [feedback, setFeedback] = useState<{ ok: boolean; msg: string } | null>(null)
  const hydratedRef = useRef(false)

  useEffect(() => {
    const c = aiQuery.data
    if (!c) return
    setEnabled(c.enabled)
    setPriority(Boolean(c.priority))
    setProvider(c.provider)
    setBaseUrl(c.baseUrl)
    setModel(c.model)
    setWebSearch(c.webSearch)
    setTavilyEnabled(c.tavilyEnabled)
    setSmartEpisodeOffset(Boolean(c.smartEpisodeOffset))
    setSmartCollectionPlan(Boolean(c.smartCollectionPlan))
    setCompactLog(Boolean(c.compactLog))
    setApiKey(c.hasApiKey ? SECRET_UNCHANGED : '')
    setTavilyApiKey(c.hasTavilyKey ? SECRET_UNCHANGED : '')
    hydratedRef.current = true
  }, [aiQuery.data])

  useEffect(() => {
    if (transferQuery.data) {
      setCollectionGuideTxt(transferQuery.data.collectionGuideTxt)
    }
  }, [transferQuery.data])

  const handleProviderChange = (next: AIConfigView['provider']) => {
    setProvider(next)
    setBaseUrl(PROVIDER_DEFAULTS[next].url)
    setModel(PROVIDER_DEFAULTS[next].model)
    setAvailableModels([])
    setModelHint('')
  }

  const buildPayload = () => ({
    enabled,
    priority,
    provider,
    baseUrl,
    apiKey,
    model,
    webSearch,
    tavilyEnabled,
    tavilyApiKey,
    smartEpisodeOffset,
    smartCollectionPlan,
    compactLog,
  })

  const fetchModelsMutation = useMutation({
    mutationFn: (silent: boolean) =>
      apiRequest<{ models: string[] }>('/api/settings/ai/models', {
        method: 'POST',
        body: JSON.stringify(buildPayload()),
      }).then((res) => ({ models: res.models ?? [], silent })),
    onSuccess: ({ models, silent }) => {
      setAvailableModels(models)
      if (models.length > 0) {
        setModelHint(`已拉取 ${models.length} 个可用模型`)
        if (!model.trim() || !models.includes(model.trim())) {
          setModel((prev) => (prev.trim() && manualModelInput ? prev : models[0]))
        }
      } else if (!silent) {
        setModelHint('接口未返回可用模型，可切换手动输入')
      }
    },
    onError: (err: Error, silent: boolean) => {
      if (!silent) {
        setModelHint(`拉取模型失败：${err.message}`)
      }
    },
  })

  // Auto-fetch available models when provider / URL / key changes and credentials exist.
  useEffect(() => {
    if (!hydratedRef.current) return
    const hasKey = apiKey.trim() !== ''
    if (provider !== 'local' && !hasKey) {
      return
    }
    const timer = window.setTimeout(() => {
      fetchModelsMutation.mutate(true)
    }, 450)
    return () => window.clearTimeout(timer)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [provider, baseUrl, apiKey])

  const saveMutation = useMutation({
    mutationFn: async () => {
      await apiRequest('/api/settings/ai', {
        method: 'PUT',
        body: JSON.stringify(buildPayload()),
      })
      if (transferQuery.data) {
        await apiRequest('/api/settings/transfer', {
          method: 'PUT',
          body: JSON.stringify({
            ...transferQuery.data,
            collectionGuideTxt,
          }),
        })
      }
    },
    onSuccess: () => {
      setFeedback({ ok: true, msg: 'AI 识别配置与合集说明设置已保存' })
      queryClient.invalidateQueries({ queryKey: ['settings-ai'] })
      queryClient.invalidateQueries({ queryKey: ['settings-transfer'] })
    },
    onError: (err: Error) => setFeedback({ ok: false, msg: err.message }),
  })

  const testMutation = useMutation({
    mutationFn: () =>
      apiRequest<{ message: string }>('/api/settings/ai/test', {
        method: 'POST',
        body: JSON.stringify(buildPayload()),
      }),
    onSuccess: (res) => setFeedback({ ok: true, msg: res.message }),
    onError: (err: Error) => setFeedback({ ok: false, msg: err.message }),
  })

  const modelOptions = availableModels.length > 0 && model && !availableModels.includes(model)
    ? [model, ...availableModels]
    : availableModels

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2 text-base">
          <Bot className="h-4 w-4 text-[var(--color-accent)]" />
          AI 智能识别与合集说明
        </CardTitle>
        <CardDescription>
          支持 OpenAI、Claude、Gemini 及本地 Ollama；可按需选择兜底识别或开启「优先使用 AI 识别」
        </CardDescription>
      </CardHeader>
      <CardContent>
        <form
          onSubmit={(e: FormEvent) => {
            e.preventDefault()
            setFeedback(null)
            saveMutation.mutate()
          }}
          className="space-y-4"
        >
          <div className="grid gap-3 sm:grid-cols-2">
            <div className="flex items-center justify-between rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/50 px-3.5 py-2.5">
              <div>
                <p className="text-sm font-medium">启用 AI 辅助识别</p>
                <p className="text-xs text-[var(--color-muted)]">
                  处理冷门剧场版、多季度番剧副标题及合集文件夹结构摘要
                </p>
              </div>
              <Switch checked={enabled} onCheckedChange={setEnabled} label="启用 AI 识别" />
            </div>
            <div className="flex items-center justify-between rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/50 px-3.5 py-2.5">
              <div>
                <p className="text-sm font-medium">优先使用 AI 识别</p>
                <p className="text-xs text-[var(--color-muted)]">
                  开启后优先由 AI 识别片名，未命中再回退常规规则与 TMDB；关闭时仅作兜底
                </p>
              </div>
              <Switch
                checked={priority}
                onCheckedChange={setPriority}
                disabled={!enabled}
                label="优先使用 AI 识别"
              />
            </div>
          </div>

          <div className="grid gap-4 sm:grid-cols-2">
            <div className="flex flex-col gap-1.5">
              <label className="text-sm font-medium">服务商 (Provider)</label>
              <select
                value={provider}
                onChange={(e) => handleProviderChange(e.target.value as AIConfigView['provider'])}
                className="h-10 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)] px-3 text-sm"
              >
                {(Object.keys(PROVIDER_DEFAULTS) as AIConfigView['provider'][]).map((p) => (
                  <option key={p} value={p}>
                    {PROVIDER_DEFAULTS[p].label}
                  </option>
                ))}
              </select>
            </div>
            <div className="flex flex-col gap-1.5">
              <div className="flex items-center justify-between gap-2">
                <label className="text-sm font-medium">模型名称 (Model)</label>
                <div className="flex items-center gap-2 text-xs">
                  {availableModels.length > 0 ? (
                    <button
                      type="button"
                      onClick={() => setManualModelInput((v) => !v)}
                      className="text-[var(--color-accent)] hover:underline cursor-pointer"
                    >
                      {manualModelInput ? '切回列表选择' : '手动输入'}
                    </button>
                  ) : null}
                  <button
                    type="button"
                    onClick={() => fetchModelsMutation.mutate(false)}
                    disabled={fetchModelsMutation.isPending}
                    className="inline-flex items-center gap-1 text-[var(--color-accent)] hover:underline cursor-pointer disabled:opacity-50"
                  >
                    <RefreshCw
                      className={cn('h-3 w-3', fetchModelsMutation.isPending && 'animate-spin')}
                    />
                    获取模型
                  </button>
                </div>
              </div>
              {!manualModelInput && modelOptions.length > 0 ? (
                <select
                  value={model}
                  onChange={(e) => setModel(e.target.value)}
                  className="h-10 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)] px-3 text-sm"
                >
                  {modelOptions.map((m) => (
                    <option key={m} value={m}>
                      {m}
                    </option>
                  ))}
                </select>
              ) : (
                <Input
                  value={model}
                  onChange={(e) => setModel(e.target.value)}
                  placeholder={PROVIDER_DEFAULTS[provider].model}
                />
              )}
              {modelHint ? <p className="text-xs text-[var(--color-muted)]">{modelHint}</p> : null}
            </div>
            <div className="flex flex-col gap-1.5">
              <label className="text-sm font-medium">API Base URL</label>
              <Input value={baseUrl} onChange={(e) => setBaseUrl(e.target.value)} />
            </div>
            <div className="flex flex-col gap-1.5">
              <label className="text-sm font-medium">
                API Key {provider === 'local' ? '（本地模型可留空）' : ''}
              </label>
              <SecretInput
                value={apiKey}
                onChange={setApiKey}
                hasSaved={Boolean(aiQuery.data?.hasApiKey)}
                revealTarget="ai"
                placeholder="输入 API Key"
              />
            </div>
          </div>

          <div className="space-y-2.5">
            <div className="flex items-center justify-between rounded-xl border border-[var(--color-border)] px-3.5 py-2.5">
              <div>
                <p className="text-sm font-medium">合集自动生成 AI《文件夹内容说明.txt》</p>
                <p className="text-xs text-[var(--color-muted)]">
                  整理包含正片、特典与附属文件的合集目录时，自动在媒体库目录生成结构说明文件
                </p>
              </div>
              <Switch
                checked={collectionGuideTxt}
                onCheckedChange={setCollectionGuideTxt}
                label="生成合集说明"
              />
            </div>
            <div className="flex items-center justify-between rounded-xl border border-[var(--color-border)] px-3.5 py-2.5">
              <div>
                <p className="text-sm font-medium">启用智能季集偏移换算</p>
                <p className="text-xs text-[var(--color-muted)]">
                  遇到字幕组总集数连号、Part 2 分割放送或 TMDB 合并单季时，自动结合 TMDB 季集表、75 天断档期与 AI 换算并缓存 90 天（Mikan 可单番禁用）
                </p>
              </div>
              <Switch
                checked={smartEpisodeOffset}
                onCheckedChange={setSmartEpisodeOffset}
                label="启用智能季集偏移换算"
              />
            </div>
            <div className="flex items-center justify-between rounded-xl border border-[var(--color-border)] px-3.5 py-2.5">
              <div>
                <p className="text-sm font-medium">复杂合集智能规划与 Specials (Season 0) 自动匹配</p>
                <p className="text-xs text-[var(--color-muted)]">
                  整理多季异名合集或含 OVA / OAD / 剧场版目录时，按需结合 Tavily 查证并一次调用 AI 统筹分季与偏移；OVA 与剧场版优先匹配 TMDB Season 0 重命名为 S00Exx（关闭后原文件名直接放入 Specials/）
                </p>
              </div>
              <Switch
                checked={smartCollectionPlan}
                onCheckedChange={setSmartCollectionPlan}
                label="复杂合集智能规划与 Specials 自动匹配"
              />
            </div>
            <div className="flex items-center justify-between rounded-xl border border-[var(--color-border)] px-3.5 py-2.5">
              <div>
                <p className="text-sm font-medium">启用模型原生联网搜索（600s 失败自动冷却）</p>
                <p className="text-xs text-[var(--color-muted)]">
                  OpenAI / Claude / Gemini 自动联网核对最新电影与番剧正式译名
                </p>
              </div>
              <Switch checked={webSearch} onCheckedChange={setWebSearch} label="模型原生联网" />
            </div>
            <div className="flex items-center justify-between rounded-xl border border-[var(--color-border)] px-3.5 py-2.5">
              <div>
                <p className="text-sm font-medium">启用 Tavily 搜索兜底</p>
                <p className="text-xs text-[var(--color-muted)]">
                  当模型原生联网不可用或本地模型识别时自动补充网页检索上下文
                </p>
              </div>
              <Switch checked={tavilyEnabled} onCheckedChange={setTavilyEnabled} label="Tavily 回退" />
            </div>
            <div className="flex items-center justify-between rounded-xl border border-[var(--color-border)] px-3.5 py-2.5">
              <div>
                <p className="text-sm font-medium">缩减 AI 日志</p>
                <p className="text-xs text-[var(--color-muted)]">
                  开启后不再向实时日志输出完整提示词、AI 原始返回及 Tavily 搜索明细，仅保留成功调用 AI 与识别结果提示
                </p>
              </div>
              <Switch checked={compactLog} onCheckedChange={setCompactLog} label="缩减 AI 日志" />
            </div>
          </div>

          {tavilyEnabled ? (
            <div className="flex flex-col gap-1.5">
              <label className="text-sm font-medium">Tavily API Key</label>
              <SecretInput
                value={tavilyApiKey}
                onChange={setTavilyApiKey}
                hasSaved={Boolean(aiQuery.data?.hasTavilyKey)}
                revealTarget="tavily"
                placeholder="tvly-..."
              />
            </div>
          ) : null}

          {feedback ? (
            <p
              className={cn(
                'text-sm',
                feedback.ok
                  ? 'text-[light-dark(#047857,#6ee7b7)]'
                  : 'text-[light-dark(#be123c,#fda4af)]',
              )}
            >
              {feedback.msg}
            </p>
          ) : null}

          <div className="flex flex-wrap gap-2">
            <Button
              type="button"
              variant="outline"
              onClick={() => {
                setFeedback(null)
                testMutation.mutate()
              }}
              disabled={testMutation.isPending}
            >
              <Sparkles className="h-4 w-4" />
              {testMutation.isPending ? '测试中...' : '测试 AI 连通'}
            </Button>
            <Button type="submit" disabled={saveMutation.isPending}>
              <Save className="h-4 w-4" />
              {saveMutation.isPending ? '保存中...' : '保存 AI 配置'}
            </Button>
          </div>
        </form>
      </CardContent>
    </Card>
  )
}
