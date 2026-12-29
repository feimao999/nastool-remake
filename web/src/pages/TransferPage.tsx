import { FormEvent, useEffect, useId, useRef, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  AlertCircle,
  CheckCircle2,
  Database,
  FolderCog,
  FolderInput,
  History,
  Play,
  Plus,
  RefreshCw,
  Search,
  Sparkles,
  Tag,
  Trash2,
  Wand2,
  X,
} from 'lucide-react'
import {
  BatchTransferReport,
  CustomWord,
  MediaCategoryType,
  RecognizeResult,
  SyncDir,
  TMDBCandidate,
  TransferHistoryRecord,
  TransferMode,
  UnmatchedRecord,
  apiRequest,
} from '@/lib/api'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { TMDBCacheTab } from '@/components/transfer/TMDBCacheTab'
import { cn } from '@/lib/utils'

type TransferTabId = 'recognize' | 'unmatched' | 'sync' | 'history' | 'words' | 'tmdbcache'

const MODE_LABELS: Record<TransferMode, string> = {
  link: '硬链接',
  softlink: '软链接',
  copy: '复制',
  move: '移动',
}

const MEDIA_TYPE_LABELS: Record<string, string> = {
  movie: '电影',
  tv: '电视剧',
  anime: '动漫',
}

const RECOGNIZE_METHOD_LABELS: Record<string, string> = {
  tmdb: 'TMDB 匹配',
  tmdb_cache: 'TMDB 缓存',
  cache: '缓存命中',
  ai: 'AI 识别',
  'ai+tmdb': 'AI + TMDB',
  regex: '规则解析',
  manual: '手动指定',
  unmatched: '未识别',
}

const TRANSFER_STATUS_LABELS: Record<string, string> = {
  success: '成功',
  failed: '失败',
  skipped: '跳过',
  unmatched: '未识别',
}

function formatRecognizeMethod(method: string): string {
  const key = (method || '').toLowerCase()
  return RECOGNIZE_METHOD_LABELS[key] || method || '未知'
}

function formatMediaType(mediaType: string): string {
  const key = (mediaType || '').toLowerCase()
  return MEDIA_TYPE_LABELS[key] || mediaType || '未知'
}

function formatTransferStatus(status: string): string {
  const key = (status || '').toLowerCase()
  return TRANSFER_STATUS_LABELS[key] || status || '未知'
}

function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  let n = bytes
  let idx = 0
  while (n >= 1024 && idx < units.length - 1) {
    n /= 1024
    idx++
  }
  return `${n.toFixed(idx === 0 ? 0 : 1)} ${units[idx]}`
}

export function TransferPage() {
  const [activeTab, setActiveTab] = useState<TransferTabId>('recognize')

  const unmatchedQuery = useQuery({
    queryKey: ['transfer-unmatched'],
    queryFn: () => apiRequest<{ items: UnmatchedRecord[] }>('/api/transfer/unmatched'),
  })

  const pendingCount = unmatchedQuery.data?.items.length ?? 0

  const tabs: { id: TransferTabId; label: string; icon: typeof Sparkles; badge?: number }[] = [
    { id: 'recognize', label: '识别与整理', icon: Wand2 },
    { id: 'unmatched', label: '未识别队列', icon: AlertCircle, badge: pendingCount },
    { id: 'sync', label: '目录监控同步', icon: FolderCog },
    { id: 'history', label: '整理历史', icon: History },
    { id: 'words', label: '自定义识别词', icon: Tag },
    { id: 'tmdbcache', label: 'TMDB 缓存', icon: Database },
  ]

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-xl font-semibold tracking-tight">媒体识别与文件整理</h1>
          <p className="mt-1 text-sm text-[var(--color-muted)]">
            本地规则解析、AI 辅助识别、硬链接/移动整理、NFO 海报刮削与目录自动同步
          </p>
        </div>
      </div>

      <div
        role="tablist"
        aria-label="整理工作台分页"
        className="grid grid-cols-2 gap-1.5 sm:flex sm:flex-wrap"
      >
        {tabs.map((tab) => {
          const Icon = tab.icon
          const selected = activeTab === tab.id
          return (
            <button
              key={tab.id}
              type="button"
              role="tab"
              aria-selected={selected}
              onClick={() => setActiveTab(tab.id)}
              className={cn(
                'inline-flex min-w-0 items-center justify-center gap-1.5 rounded-xl border px-3 py-2 text-xs font-medium transition-colors cursor-pointer sm:shrink-0 sm:justify-start sm:gap-2 sm:px-3.5 sm:text-sm',
                selected
                  ? 'border-[var(--color-accent)] bg-[var(--color-accent)]/12 text-[var(--color-accent)]'
                  : 'border-[var(--color-border)] bg-[var(--color-surface)] text-[var(--color-muted)] hover:text-[var(--color-text)]',
              )}
            >
              <Icon className="h-4 w-4 shrink-0" />
              <span className="truncate">{tab.label}</span>
              {tab.badge && tab.badge > 0 ? (
                <span className="rounded-full bg-[light-dark(#e11d48,#fb7185)] px-1.5 py-0.2 text-[11px] font-semibold text-white">
                  {tab.badge}
                </span>
              ) : null}
            </button>
          )
        })}
      </div>

      {activeTab === 'recognize' ? <RecognizeAndRunPanel /> : null}
      {activeTab === 'unmatched' ? <UnmatchedPanel /> : null}
      {activeTab === 'sync' ? <SyncDirsPanel /> : null}
      {activeTab === 'history' ? <HistoryPanel /> : null}
      {activeTab === 'words' ? <CustomWordsPanel /> : null}
      {activeTab === 'tmdbcache' ? <TMDBCacheTab /> : null}
    </div>
  )
}

function RecognizeAndRunPanel() {
  const queryClient = useQueryClient()
  const [testInput, setTestInput] = useState('[ANi] 葬送的芙莉莲 / Sousou no Frieren - 01 [1080P][Baha].mkv')
  const [recResult, setRecResult] = useState<RecognizeResult | null>(null)

  const [sourcePath, setSourcePath] = useState('')
  const [targetDir, setTargetDir] = useState('')
  const [mode, setMode] = useState<TransferMode>('link')
  const [tmdbOverride, setTmdbOverride] = useState('')
  const [mediaTypeOverride, setMediaTypeOverride] = useState<'' | MediaCategoryType>('')
  const [transferReport, setTransferReport] = useState<BatchTransferReport | null>(null)
  const [transferError, setTransferError] = useState('')

  const testMutation = useMutation({
    mutationFn: () =>
      apiRequest<RecognizeResult>('/api/recognize/test', {
        method: 'POST',
        body: JSON.stringify({ filename: testInput }),
      }),
    onSuccess: (data) => setRecResult(data),
  })

  const runMutation = useMutation({
    mutationFn: () => {
      const tmdbIdNum = Number.parseInt(tmdbOverride.trim(), 10)
      return apiRequest<BatchTransferReport>('/api/transfer/run', {
        method: 'POST',
        body: JSON.stringify({
          sourcePath,
          targetDir: targetDir.trim() || undefined,
          mode,
          tmdbId: Number.isFinite(tmdbIdNum) && tmdbIdNum > 0 ? tmdbIdNum : undefined,
          mediaType: mediaTypeOverride || undefined,
        }),
      })
    },
    onSuccess: (data) => {
      setTransferError('')
      setTransferReport(data)
      queryClient.invalidateQueries({ queryKey: ['transfer-history'] })
      queryClient.invalidateQueries({ queryKey: ['transfer-unmatched'] })
    },
    onError: (err: Error) => {
      setTransferReport(null)
      setTransferError(err.message)
    },
  })

  const handleRecognizeSubmit = (e: FormEvent) => {
    e.preventDefault()
    if (!testInput.trim()) return
    testMutation.mutate()
  }

  const handleTransferSubmit = (e: FormEvent) => {
    e.preventDefault()
    if (!sourcePath.trim()) return
    runMutation.mutate()
  }

  const samples = [
    '[ANi] 葬送的芙莉莲 / Sousou no Frieren - 01 [1080P][Baha].mkv',
    '庆余年 第二季 第十二集 [1080p].mp4',
    'Oppenheimer.2023.2160p.UHD.BluRay.REMUX.HEVC.mkv',
  ]

  return (
    <div className="grid gap-5 lg:grid-cols-2">
      <Card className="min-w-0">
        <CardHeader>
          <CardTitle className="flex items-center gap-2 text-base">
            <Sparkles className="h-4 w-4 shrink-0 text-[var(--color-accent)]" />
            文件名识别测试
          </CardTitle>
          <CardDescription>
            输入任意文件名、路径或种子标题进行全新识别（强制跳过并刷新 TMDB 缓存；开启 AI 时可在「实时日志 → AI 搜索」查看提示词与联网详情）
          </CardDescription>
        </CardHeader>
        <CardContent className="min-w-0 space-y-4">
          <form onSubmit={handleRecognizeSubmit} className="min-w-0 space-y-3">
            <div className="flex flex-col gap-1.5">
              <label htmlFor="rec-test-input" className="text-sm font-medium">
                文件名或种子标题
              </label>
              <Input
                id="rec-test-input"
                value={testInput}
                onChange={(e) => setTestInput(e.target.value)}
                placeholder="例如：庆余年 第二季 第十二集.mkv"
              />
            </div>

            <div className="flex min-w-0 flex-wrap gap-1.5">
              {samples.map((s) => (
                <button
                  key={s}
                  type="button"
                  onClick={() => setTestInput(s)}
                  className="max-w-full min-w-0 truncate rounded-lg border border-[var(--color-border)] bg-[var(--color-elevated)]/60 px-2.5 py-1 text-left text-xs text-[var(--color-muted)] hover:text-[var(--color-text)] cursor-pointer"
                >
                  {s}
                </button>
              ))}
            </div>

            <Button type="submit" disabled={testMutation.isPending}>
              <Search className="h-4 w-4" />
              {testMutation.isPending ? '识别中...' : '测试识别'}
            </Button>
          </form>

          {testMutation.isError ? (
            <p className="text-sm text-[light-dark(#be123c,#fda4af)]">
              {(testMutation.error as Error).message}
            </p>
          ) : null}

          {recResult ? (
            <div className="space-y-3 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/50 p-3.5 text-sm">
              <div className="flex flex-wrap items-center gap-2">
                <Badge variant={recResult.matched ? 'success' : 'warning'}>
                  {recResult.matched
                    ? `已匹配（${formatRecognizeMethod(recResult.method)}）`
                    : formatRecognizeMethod(recResult.method)}
                </Badge>
                <Badge variant="default">类型：{formatMediaType(recResult.mediaType)}</Badge>
                {recResult.category ? (
                  <Badge variant="outline">二级分类：{recResult.category}</Badge>
                ) : null}
              </div>

              <dl className="grid grid-cols-2 gap-x-4 gap-y-1.5 text-xs">
                <div>
                  <dt className="text-[var(--color-muted)]">本地解析名称</dt>
                  <dd className="font-medium">{recResult.parsed.title || '-'}</dd>
                </div>
                <div>
                  <dt className="text-[var(--color-muted)]">季 / 集 / 年份</dt>
                  <dd className="font-medium">
                    {recResult.parsed.season !== null ? `S${recResult.parsed.season}` : '-'} /{' '}
                    {recResult.parsed.episodes?.length ? `E${recResult.parsed.episodes.join(',')}` : '-'}{' '}
                    / {recResult.parsed.year || '-'}
                  </dd>
                </div>
                <div>
                  <dt className="text-[var(--color-muted)]">规格与编码</dt>
                  <dd className="font-medium">
                    {[recResult.parsed.resolution, recResult.parsed.source, recResult.parsed.videoCodec]
                      .filter(Boolean)
                      .join(' · ') || '-'}
                  </dd>
                </div>
                <div>
                  <dt className="text-[var(--color-muted)]">制作组 / 修订</dt>
                  <dd className="font-medium">
                    {[recResult.parsed.releaseGroup, recResult.parsed.revision]
                      .filter(Boolean)
                      .join(' ') || '-'}
                  </dd>
                </div>
              </dl>

              {recResult.tmdb ? (
                <div className="border-t border-[var(--color-border)] pt-2.5">
                  <p className="font-medium">
                    TMDB #{recResult.tmdb.id}：{recResult.tmdb.title}{' '}
                    {recResult.tmdb.year ? `(${recResult.tmdb.year})` : ''}
                  </p>
                  {recResult.tmdb.episodeTitle ? (
                    <p className="mt-0.5 text-xs text-[var(--color-muted)]">
                      分集标题：{recResult.tmdb.episodeTitle}
                    </p>
                  ) : null}
                  {recResult.tmdb.overview ? (
                    <p className="mt-1 line-clamp-3 text-xs text-[var(--color-muted)]">
                      {recResult.tmdb.overview}
                    </p>
                  ) : null}
                </div>
              ) : null}

              {recResult.warnings?.length ? (
                <p className="text-xs text-[light-dark(#b45309,#fcd34d)]">
                  提示：{recResult.warnings.join('；')}
                </p>
              ) : null}
            </div>
          ) : null}
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2 text-base">
            <FolderInput className="h-4 w-4 text-[var(--color-accent)]" />
            手动执行文件整理
          </CardTitle>
          <CardDescription>
            指定单个视频文件或下载合集目录，按配置格式重命名、刮削 NFO/海报并刷新媒体库
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          <form onSubmit={handleTransferSubmit} className="space-y-3">
            <div className="flex flex-col gap-1.5">
              <label htmlFor="xfer-source" className="text-sm font-medium">
                源文件或目录路径
              </label>
              <Input
                id="xfer-source"
                value={sourcePath}
                onChange={(e) => setSourcePath(e.target.value)}
                placeholder="/downloads/Frieren"
                required
              />
            </div>

            <div className="grid gap-3 sm:grid-cols-2">
              <div className="flex flex-col gap-1.5">
                <label htmlFor="xfer-target" className="text-sm font-medium">
                  覆盖目的目录（留空使用设置默认值）
                </label>
                <Input
                  id="xfer-target"
                  value={targetDir}
                  onChange={(e) => setTargetDir(e.target.value)}
                  placeholder="/media/anime"
                />
              </div>
              <div className="flex flex-col gap-1.5">
                <label htmlFor="xfer-mode" className="text-sm font-medium">
                  转移方式
                </label>
                <select
                  id="xfer-mode"
                  value={mode}
                  onChange={(e) => setMode(e.target.value as TransferMode)}
                  className="h-10 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)] px-3 text-sm"
                >
                  {(Object.keys(MODE_LABELS) as TransferMode[]).map((m) => (
                    <option key={m} value={m}>
                      {MODE_LABELS[m]}
                    </option>
                  ))}
                </select>
              </div>
            </div>

            <div className="grid gap-3 sm:grid-cols-2">
              <div className="flex flex-col gap-1.5">
                <label htmlFor="xfer-tmdbid" className="text-sm font-medium">
                  强制 TMDB ID（可选）
                </label>
                <Input
                  id="xfer-tmdbid"
                  value={tmdbOverride}
                  onChange={(e) => setTmdbOverride(e.target.value)}
                  placeholder="自动匹配则留空"
                />
              </div>
              <div className="flex flex-col gap-1.5">
                <label htmlFor="xfer-mtype" className="text-sm font-medium">
                  媒体类型（可选）
                </label>
                <select
                  id="xfer-mtype"
                  value={mediaTypeOverride}
                  onChange={(e) => setMediaTypeOverride(e.target.value as '' | MediaCategoryType)}
                  className="h-10 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)] px-3 text-sm"
                >
                  <option value="">自动判断</option>
                  <option value="movie">电影</option>
                  <option value="tv">电视剧</option>
                  <option value="anime">动漫</option>
                </select>
              </div>
            </div>

            <Button type="submit" disabled={runMutation.isPending}>
              <Play className="h-4 w-4" />
              {runMutation.isPending ? '正在整理...' : '立即开始整理'}
            </Button>
          </form>

          {transferError ? (
            <p className="text-sm text-[light-dark(#be123c,#fda4af)]">{transferError}</p>
          ) : null}

          {transferReport ? (
            <div className="space-y-2 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/50 p-3.5 text-xs">
              <div className="flex flex-wrap items-center gap-2 font-medium">
                <span>总计 {transferReport.totalFiles}</span>
                <Badge variant="success">成功 {transferReport.succeeded}</Badge>
                {transferReport.skipped > 0 ? <Badge>跳过 {transferReport.skipped}</Badge> : null}
                {transferReport.unmatched > 0 ? (
                  <Badge variant="warning">未识别 {transferReport.unmatched}</Badge>
                ) : null}
                {transferReport.failed > 0 ? (
                  <Badge variant="danger">失败 {transferReport.failed}</Badge>
                ) : null}
              </div>
              {transferReport.guideWritten ? (
                <p className="text-[light-dark(#047857,#6ee7b7)]">
                  已生成 AI 合集结构说明：{transferReport.guideWritten}
                </p>
              ) : null}
              <ul className="max-h-48 space-y-1 overflow-y-auto pt-1">
                {transferReport.items.map((it) => (
                  <li key={it.sourcePath} className="truncate text-[var(--color-muted)]">
                    [{formatTransferStatus(it.status)}] {it.destPath || it.sourcePath} — {it.message}
                  </li>
                ))}
              </ul>
            </div>
          ) : null}
        </CardContent>
      </Card>
    </div>
  )
}

function UnmatchedPanel() {
  const queryClient = useQueryClient()
  const [selectedItem, setSelectedItem] = useState<UnmatchedRecord | null>(null)
  const [searchQuery, setSearchQuery] = useState('')
  const [searchType, setSearchType] = useState<'' | MediaCategoryType>('')
  const [candidates, setCandidates] = useState<TMDBCandidate[]>([])
  const [chosenId, setChosenId] = useState<number>(0)
  const [chosenType, setChosenType] = useState<MediaCategoryType>('tv')
  const [seasonOverride, setSeasonOverride] = useState('')
  const [feedback, setFeedback] = useState('')
  const dialogRef = useRef<HTMLDialogElement>(null)
  const titleId = useId()

  const listQuery = useQuery({
    queryKey: ['transfer-unmatched'],
    queryFn: () => apiRequest<{ items: UnmatchedRecord[] }>('/api/transfer/unmatched'),
  })

  useEffect(() => {
    const dlg = dialogRef.current
    if (!dlg) return
    if (selectedItem && !dlg.open) {
      dlg.showModal()
    } else if (!selectedItem && dlg.open) {
      dlg.close()
    }
  }, [selectedItem])

  const openResolveDialog = (item: UnmatchedRecord) => {
    const baseName = item.sourcePath.split(/[/\\]/).pop() || item.sourcePath
    const cleanGuess = baseName.replace(/\.[a-z0-9]{2,4}$/i, '').replace(/[._]+/g, ' ')
    setSelectedItem(item)
    setSearchQuery(cleanGuess)
    setCandidates([])
    setChosenId(0)
    setSeasonOverride('')
    setFeedback('')
  }

  const closeDialog = () => {
    if (dialogRef.current?.open) {
      dialogRef.current.close()
    }
    setSelectedItem(null)
  }

  const searchMutation = useMutation({
    mutationFn: () => {
      const qs = new URLSearchParams({ query: searchQuery.trim() })
      if (searchType) qs.set('type', searchType)
      return apiRequest<{ items: TMDBCandidate[] }>(`/api/recognize/search?${qs.toString()}`)
    },
    onSuccess: (res) => {
      setCandidates(res.items || [])
      if (res.items?.length) {
        setChosenId(res.items[0].id)
        setChosenType(res.items[0].type)
      }
      setFeedback('')
    },
    onError: (err: Error) => setFeedback(err.message),
  })

  const resolveMutation = useMutation({
    mutationFn: () => {
      if (!selectedItem) throw new Error('未选择条目')
      const seasonNum = seasonOverride.trim() !== '' ? Number.parseInt(seasonOverride.trim(), 10) : undefined
      return apiRequest<BatchTransferReport>(`/api/transfer/unmatched/${selectedItem.id}/resolve`, {
        method: 'POST',
        body: JSON.stringify({
          tmdbId: chosenId,
          mediaType: chosenType,
          seasonOverride: Number.isFinite(seasonNum) ? seasonNum : undefined,
        }),
      })
    },
    onSuccess: () => {
      closeDialog()
      queryClient.invalidateQueries({ queryKey: ['transfer-unmatched'] })
      queryClient.invalidateQueries({ queryKey: ['transfer-history'] })
    },
    onError: (err: Error) => setFeedback(err.message),
  })

  const ignoreMutation = useMutation({
    mutationFn: (id: number) =>
      apiRequest(`/api/transfer/unmatched/${id}/ignore`, { method: 'POST' }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ['transfer-unmatched'] }),
  })

  const items = listQuery.data?.items || []

  return (
    <Card>
      <CardHeader>
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <CardTitle className="text-base">未识别队列</CardTitle>
            <CardDescription>
              自动识别失败或置信度不足的文件会保留在此，可手动检索 TMDB 并立即补全整理
            </CardDescription>
          </div>
          <Button variant="outline" size="sm" onClick={() => listQuery.refetch()}>
            <RefreshCw className="h-4 w-4" />
            刷新
          </Button>
        </div>
      </CardHeader>
      <CardContent>
        {items.length === 0 ? (
          <p className="py-6 text-center text-sm text-[var(--color-muted)]">
            当前没有待处理的未识别文件
          </p>
        ) : (
          <div className="space-y-3">
            {items.map((item) => (
              <div
                key={item.id}
                className="flex flex-col gap-3 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/50 p-3.5 sm:flex-row sm:items-center sm:justify-between"
              >
                <div className="min-w-0 space-y-1">
                  <p className="truncate text-sm font-medium" title={item.sourcePath}>
                    {item.sourcePath}
                  </p>
                  <p className="text-xs text-[var(--color-muted)]">
                    大小 {formatBytes(item.sizeBytes)} · 模式 {item.mode} · 原因：{item.reason || '未匹配'}
                  </p>
                </div>
                <div className="flex shrink-0 gap-2">
                  <Button size="sm" onClick={() => openResolveDialog(item)}>
                    <Search className="h-3.5 w-3.5" />
                    手动识别
                  </Button>
                  <Button
                    size="sm"
                    variant="outline"
                    onClick={() => ignoreMutation.mutate(item.id)}
                    disabled={ignoreMutation.isPending}
                  >
                    忽略
                  </Button>
                </div>
              </div>
            ))}
          </div>
        )}

        <dialog
          ref={dialogRef}
          aria-labelledby={titleId}
          closedby="any"
          onClose={() => setSelectedItem(null)}
          className="app-dialog"
        >
          <div className="flex items-center justify-between border-b border-[var(--color-border)] px-5 py-4">
            <h1 id={titleId} className="text-base font-semibold">
              手动匹配 TMDB 并重新整理
            </h1>
            <button
              type="button"
              aria-label="关闭弹窗"
              onClick={closeDialog}
              className="rounded-lg p-1 text-[var(--color-muted)] hover:text-[var(--color-text)] cursor-pointer"
            >
              <X className="h-4 w-4" />
            </button>
          </div>
          <div className="space-y-4 overflow-y-auto p-5">
            {selectedItem ? (
              <p className="break-all rounded-lg bg-[var(--color-surface)] px-3 py-2 text-xs text-[var(--color-muted)]">
                源文件：{selectedItem.sourcePath}
              </p>
            ) : null}

            <form
              onSubmit={(e) => {
                e.preventDefault()
                if (searchQuery.trim()) searchMutation.mutate()
              }}
              className="flex flex-wrap gap-2"
            >
              <Input
                autoFocus
                value={searchQuery}
                onChange={(e) => setSearchQuery(e.target.value)}
                placeholder="输入片名搜索 TMDB..."
                className="flex-1 min-w-44"
              />
              <select
                value={searchType}
                onChange={(e) => setSearchType(e.target.value as '' | MediaCategoryType)}
                className="h-10 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)] px-2.5 text-sm"
              >
                <option value="">全部</option>
                <option value="movie">电影</option>
                <option value="tv">剧集/动漫</option>
              </select>
              <Button type="submit" disabled={searchMutation.isPending}>
                {searchMutation.isPending ? '搜索中...' : '搜 TMDB'}
              </Button>
            </form>

            {candidates.length > 0 ? (
              <div className="max-h-56 space-y-2 overflow-y-auto">
                {candidates.map((c) => {
                  const active = chosenId === c.id && chosenType === c.type
                  return (
                    <button
                      key={`${c.type}-${c.id}`}
                      type="button"
                      onClick={() => {
                        setChosenId(c.id)
                        setChosenType(c.type)
                      }}
                      className={cn(
                        'w-full rounded-xl border p-3 text-left text-xs transition-colors cursor-pointer',
                        active
                          ? 'border-[var(--color-accent)] bg-[var(--color-accent)]/10'
                          : 'border-[var(--color-border)] hover:bg-[var(--color-surface)]',
                      )}
                    >
                      <div className="flex items-center justify-between gap-2 font-medium text-sm">
                        <span>
                          {c.title} {c.year ? `(${c.year})` : ''}
                        </span>
                        <Badge>{c.type === 'movie' ? '电影' : '剧集'} #{c.id}</Badge>
                      </div>
                      {c.overview ? (
                        <p className="mt-1 line-clamp-2 text-[var(--color-muted)]">{c.overview}</p>
                      ) : null}
                    </button>
                  )
                })}
              </div>
            ) : null}

            <div className="grid gap-3 sm:grid-cols-3">
              <div className="flex flex-col gap-1">
                <label className="text-xs text-[var(--color-muted)]">TMDB ID</label>
                <Input
                  value={chosenId || ''}
                  onChange={(e) => setChosenId(Number.parseInt(e.target.value, 10) || 0)}
                  placeholder="可直接输入 ID"
                />
              </div>
              <div className="flex flex-col gap-1">
                <label className="text-xs text-[var(--color-muted)]">类型</label>
                <select
                  value={chosenType}
                  onChange={(e) => setChosenType(e.target.value as MediaCategoryType)}
                  className="h-10 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)] px-2.5 text-sm"
                >
                  <option value="movie">电影</option>
                  <option value="tv">电视剧</option>
                  <option value="anime">动漫</option>
                </select>
              </div>
              <div className="flex flex-col gap-1">
                <label className="text-xs text-[var(--color-muted)]">指定季号（可选）</label>
                <Input
                  value={seasonOverride}
                  onChange={(e) => setSeasonOverride(e.target.value)}
                  placeholder="例如 1 或 0"
                />
              </div>
            </div>

            {feedback ? (
              <p className="text-xs text-[light-dark(#be123c,#fda4af)]">{feedback}</p>
            ) : null}

            <div className="flex justify-end gap-2 pt-2">
              <Button type="button" variant="outline" onClick={closeDialog}>
                取消
              </Button>
              <Button
                type="button"
                disabled={chosenId <= 0 || resolveMutation.isPending}
                onClick={() => resolveMutation.mutate()}
              >
                <CheckCircle2 className="h-4 w-4" />
                {resolveMutation.isPending ? '整理中...' : '确认并整理'}
              </Button>
            </div>
          </div>
        </dialog>
      </CardContent>
    </Card>
  )
}

function SyncDirsPanel() {
  const queryClient = useQueryClient()
  const [dialogOpen, setDialogOpen] = useState(false)
  const [editing, setEditing] = useState<SyncDir | null>(null)
  const [sourceDir, setSourceDir] = useState('')
  const [targetDir, setTargetDir] = useState('')
  const [unknownDir, setUnknownDir] = useState('')
  const [mode, setMode] = useState<TransferMode>('link')
  const [renameEnabled, setRenameEnabled] = useState(true)
  const [compatibility, setCompatibility] = useState(false)
  const [enabled, setEnabled] = useState(true)
  const [note, setNote] = useState('')
  const [runMsg, setRunMsg] = useState('')
  const dialogRef = useRef<HTMLDialogElement>(null)
  const titleId = useId()

  const syncQuery = useQuery({
    queryKey: ['sync-dirs'],
    queryFn: () => apiRequest<{ items: SyncDir[] }>('/api/sync/dirs'),
  })

  useEffect(() => {
    const dlg = dialogRef.current
    if (!dlg) return
    if (dialogOpen && !dlg.open) dlg.showModal()
    if (!dialogOpen && dlg.open) dlg.close()
  }, [dialogOpen])

  const openNew = () => {
    setEditing(null)
    setSourceDir('')
    setTargetDir('')
    setUnknownDir('')
    setMode('link')
    setRenameEnabled(true)
    setCompatibility(false)
    setEnabled(true)
    setNote('')
    setDialogOpen(true)
  }

  const openEdit = (d: SyncDir) => {
    setEditing(d)
    setSourceDir(d.sourceDir)
    setTargetDir(d.targetDir)
    setUnknownDir(d.unknownDir)
    setMode(d.mode)
    setRenameEnabled(d.renameEnabled)
    setCompatibility(d.compatibility)
    setEnabled(d.enabled)
    setNote(d.note)
    setDialogOpen(true)
  }

  const saveMutation = useMutation({
    mutationFn: () => {
      const payload = {
        sourceDir,
        targetDir,
        unknownDir,
        mode,
        renameEnabled,
        compatibility,
        enabled,
        note,
      }
      if (editing) {
        return apiRequest(`/api/sync/dirs/${editing.id}`, {
          method: 'PUT',
          body: JSON.stringify(payload),
        })
      }
      return apiRequest('/api/sync/dirs', {
        method: 'POST',
        body: JSON.stringify(payload),
      })
    },
    onSuccess: () => {
      setDialogOpen(false)
      queryClient.invalidateQueries({ queryKey: ['sync-dirs'] })
    },
  })

  const deleteMutation = useMutation({
    mutationFn: (id: number) => apiRequest(`/api/sync/dirs/${id}`, { method: 'DELETE' }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ['sync-dirs'] }),
  })

  const runMutation = useMutation({
    mutationFn: (id: number) =>
      apiRequest<BatchTransferReport>(`/api/sync/dirs/${id}/run`, { method: 'POST' }),
    onSuccess: (rep) => {
      setRunMsg(`同步扫描完成：共 ${rep.totalFiles} 项，成功 ${rep.succeeded}，跳过 ${rep.skipped}，未识别 ${rep.unmatched}`)
      queryClient.invalidateQueries({ queryKey: ['transfer-history'] })
      queryClient.invalidateQueries({ queryKey: ['transfer-unmatched'] })
    },
    onError: (err: Error) => setRunMsg(`同步失败：${err.message}`),
  })

  const dirs = syncQuery.data?.items || []

  return (
    <Card>
      <CardHeader>
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <CardTitle className="text-base">目录监控与同步</CardTitle>
            <CardDescription>
              本地硬盘默认实时监控文件变化；挂载网络盘（SMB/NFS）时请开启兼容模式（定时扫描）
            </CardDescription>
          </div>
          <div className="flex gap-2">
            <Button
              variant="outline"
              size="sm"
              disabled={dirs.length === 0 || runMutation.isPending}
              onClick={() => runMutation.mutate(0)}
            >
              <Play className="h-4 w-4" />
              全部立即扫描
            </Button>
            <Button size="sm" onClick={openNew}>
              <Plus className="h-4 w-4" />
              新增监控目录
            </Button>
          </div>
        </div>
      </CardHeader>
      <CardContent className="space-y-4">
        {runMsg ? (
          <p className="rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/60 px-3.5 py-2 text-xs">
            {runMsg}
          </p>
        ) : null}

        {dirs.length === 0 ? (
          <p className="py-6 text-center text-sm text-[var(--color-muted)]">
            尚未配置监控目录，点击右上角「新增监控目录」即可开始自动入库
          </p>
        ) : (
          <div className="space-y-3">
            {dirs.map((d) => (
              <div
                key={d.id}
                className="flex flex-col gap-3 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/50 p-4 sm:flex-row sm:items-center sm:justify-between"
              >
                <div className="min-w-0 space-y-1.5">
                  <div className="flex flex-wrap items-center gap-2">
                    <Badge variant={d.enabled ? 'success' : 'default'}>
                      {d.enabled ? '监听中' : '已停用'}
                    </Badge>
                    <Badge variant="outline">{MODE_LABELS[d.mode]}</Badge>
                    <Badge>{d.renameEnabled ? '识别重命名' : '仅直连同步'}</Badge>
                    {d.compatibility ? <Badge variant="warning">兼容模式（定时扫描）</Badge> : null}
                  </div>
                  <p className="text-sm font-medium break-all">
                    {d.sourceDir} → {d.targetDir || '（使用默认媒体库目录）'}
                  </p>
                  {d.note ? (
                    <p className="text-xs text-[var(--color-muted)]">{d.note}</p>
                  ) : null}
                </div>
                <div className="flex shrink-0 gap-2">
                  <Button
                    size="sm"
                    variant="outline"
                    disabled={runMutation.isPending}
                    onClick={() => runMutation.mutate(d.id)}
                  >
                    <Play className="h-3.5 w-3.5" />
                    扫描
                  </Button>
                  <Button size="sm" variant="outline" onClick={() => openEdit(d)}>
                    编辑
                  </Button>
                  <Button
                    size="sm"
                    variant="outline"
                    onClick={() => deleteMutation.mutate(d.id)}
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                  </Button>
                </div>
              </div>
            ))}
          </div>
        )}

        <dialog
          ref={dialogRef}
          aria-labelledby={titleId}
          closedby="any"
          onClose={() => setDialogOpen(false)}
          className="app-dialog"
        >
          <div className="flex items-center justify-between border-b border-[var(--color-border)] px-5 py-4">
            <h1 id={titleId} className="text-base font-semibold">
              {editing ? '编辑监控目录' : '新增监控目录'}
            </h1>
            <button
              type="button"
              aria-label="关闭弹窗"
              onClick={() => setDialogOpen(false)}
              className="rounded-lg p-1 text-[var(--color-muted)] hover:text-[var(--color-text)] cursor-pointer"
            >
              <X className="h-4 w-4" />
            </button>
          </div>
          <form
            onSubmit={(e) => {
              e.preventDefault()
              saveMutation.mutate()
            }}
            className="space-y-4 p-5"
          >
            <div className="flex flex-col gap-1.5">
              <label className="text-sm font-medium">源监控目录</label>
              <Input
                autoFocus
                value={sourceDir}
                onChange={(e) => setSourceDir(e.target.value)}
                placeholder="/downloads"
                required
              />
            </div>
            <div className="grid gap-3 sm:grid-cols-2">
              <div className="flex flex-col gap-1.5">
                <label className="text-sm font-medium">目的目录（可选）</label>
                <Input
                  value={targetDir}
                  onChange={(e) => setTargetDir(e.target.value)}
                  placeholder="留空按分类自动分配"
                />
              </div>
              <div className="flex flex-col gap-1.5">
                <label className="text-sm font-medium">未识别目录（可选）</label>
                <Input
                  value={unknownDir}
                  onChange={(e) => setUnknownDir(e.target.value)}
                  placeholder="/media/unknown"
                />
              </div>
            </div>
            <div className="grid gap-3 sm:grid-cols-2">
              <div className="flex flex-col gap-1.5">
                <label className="text-sm font-medium">转移方式</label>
                <select
                  value={mode}
                  onChange={(e) => setMode(e.target.value as TransferMode)}
                  className="h-10 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)] px-3 text-sm"
                >
                  {(Object.keys(MODE_LABELS) as TransferMode[]).map((m) => (
                    <option key={m} value={m}>
                      {MODE_LABELS[m]}
                    </option>
                  ))}
                </select>
              </div>
              <div className="flex flex-col gap-1.5">
                <label className="text-sm font-medium">备注</label>
                <Input
                  value={note}
                  onChange={(e) => setNote(e.target.value)}
                  placeholder="例如：qBittorrent 番剧下载盘"
                />
              </div>
            </div>
            <div className="space-y-2.5">
              <div className="flex items-center justify-between rounded-xl border border-[var(--color-border)] px-3 py-2">
                <span className="text-sm">启用 TMDB 识别与重命名</span>
                <Switch checked={renameEnabled} onCheckedChange={setRenameEnabled} label="启用识别与重命名" />
              </div>
              <div className="flex items-center justify-between rounded-xl border border-[var(--color-border)] px-3 py-2">
                <span className="text-sm">兼容模式（SMB/NFS 网络盘定时扫描）</span>
                <Switch checked={compatibility} onCheckedChange={setCompatibility} label="开启兼容模式" />
              </div>
              <div className="flex items-center justify-between rounded-xl border border-[var(--color-border)] px-3 py-2">
                <span className="text-sm">启用此监控规则</span>
                <Switch checked={enabled} onCheckedChange={setEnabled} label="启用监控" />
              </div>
            </div>
            <div className="flex justify-end gap-2 pt-2">
              <Button type="button" variant="outline" onClick={() => setDialogOpen(false)}>
                取消
              </Button>
              <Button type="submit" disabled={saveMutation.isPending}>
                {saveMutation.isPending ? '保存中...' : '保存目录'}
              </Button>
            </div>
          </form>
        </dialog>
      </CardContent>
    </Card>
  )
}

function HistoryPanel() {
  const queryClient = useQueryClient()
  const [search, setSearch] = useState('')
  const [page, setPage] = useState(1)
  const pageSize = 50
  const captionId = useId()

  const historyQuery = useQuery({
    queryKey: ['transfer-history', search, page, pageSize],
    queryFn: () =>
      apiRequest<{ items: TransferHistoryRecord[]; total: number; page: number; pageSize: number }>(
        `/api/transfer/history?q=${encodeURIComponent(search)}&page=${page}&pageSize=${pageSize}`,
      ),
  })

  const deleteMutation = useMutation({
    mutationFn: (id: number) => apiRequest(`/api/transfer/history/${id}`, { method: 'DELETE' }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ['transfer-history'] }),
  })

  const clearMutation = useMutation({
    mutationFn: () => apiRequest('/api/transfer/history', { method: 'DELETE' }),
    onSuccess: () => {
      setPage(1)
      queryClient.invalidateQueries({ queryKey: ['transfer-history'] })
    },
  })

  const rows = historyQuery.data?.items || []
  const total = historyQuery.data?.total ?? 0
  const totalPages = Math.max(1, Math.ceil(total / pageSize))

  return (
    <Card>
      <CardHeader>
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <CardTitle id={captionId} className="text-base">
              整理历史记录（共 {total} 条）
            </CardTitle>
            <CardDescription>记录每次硬链接、复制或移动的源文件与媒体库落盘路径（保留上限可在「系统设置 → 整理与分类」调整）</CardDescription>
          </div>
          <div className="flex flex-wrap gap-2">
            <Input
              value={search}
              onChange={(e) => {
                setSearch(e.target.value)
                setPage(1)
              }}
              placeholder="搜索片名或路径..."
              className="w-48"
            />
            <Button
              variant="outline"
              size="sm"
              disabled={total === 0 || clearMutation.isPending}
              onClick={() => clearMutation.mutate()}
            >
              清空历史
            </Button>
          </div>
        </div>
      </CardHeader>
      <CardContent>
        {rows.length === 0 ? (
          <p className="py-6 text-center text-sm text-[var(--color-muted)]">暂无整理记录</p>
        ) : (
          <div
            tabIndex={0}
            role="region"
            aria-labelledby={captionId}
            className="table-wrapper"
          >
            <table className="responsive-table">
              <thead>
                <tr>
                  <th>媒体名称</th>
                  <th>分类 / 模式</th>
                  <th>源路径 → 目标路径</th>
                  <th>状态</th>
                  <th>时间</th>
                  <th>操作</th>
                </tr>
              </thead>
              <tbody>
                {rows.map((r) => (
                  <tr key={r.id}>
                    <td data-label="媒体名称">
                      <div className="font-medium">
                        {r.title || '-'} {r.year ? `(${r.year})` : ''}
                      </div>
                      {r.episode ? (
                        <div className="text-xs text-[var(--color-muted)]">
                          S{String(r.season ?? 1).padStart(2, '0')}E{r.episode}
                        </div>
                      ) : null}
                    </td>
                    <td data-label="分类 / 模式">
                      <div className="flex flex-wrap gap-1">
                        {r.category ? <Badge variant="outline">{r.category}</Badge> : null}
                        <Badge>{MODE_LABELS[r.mode as TransferMode] || r.mode}</Badge>
                      </div>
                    </td>
                    <td data-label="路径" className="max-w-xs">
                      <div className="truncate text-xs text-[var(--color-muted)]" title={r.sourcePath}>
                        源：{r.sourcePath}
                      </div>
                      {r.destPath ? (
                        <div className="truncate text-xs" title={r.destPath}>
                          目：{r.destPath}
                        </div>
                      ) : null}
                    </td>
                    <td data-label="状态">
                      <Badge
                        variant={
                          r.status === 'success'
                            ? 'success'
                            : r.status === 'failed'
                              ? 'danger'
                              : 'default'
                        }
                      >
                        {formatTransferStatus(r.status)}
                      </Badge>
                    </td>
                    <td data-label="时间" className="whitespace-nowrap text-xs text-[var(--color-muted)]">
                      {new Date(r.createdAt).toLocaleString('zh-CN')}
                    </td>
                    <td data-label="操作">
                      <Button
                        size="sm"
                        variant="ghost"
                        aria-label="删除历史记录"
                        onClick={() => deleteMutation.mutate(r.id)}
                      >
                        <Trash2 className="h-3.5 w-3.5" />
                      </Button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
        {total > pageSize ? (
          <div className="mt-4 flex flex-wrap items-center justify-between gap-2 text-xs text-[var(--color-muted)]">
            <span>
              第 {page} / {totalPages} 页 · 每页 {pageSize} 条 · 共 {total} 条
            </span>
            <div className="flex items-center gap-2">
              <Button
                size="sm"
                variant="outline"
                disabled={page <= 1}
                onClick={() => setPage((p) => Math.max(1, p - 1))}
              >
                上一页
              </Button>
              <Button
                size="sm"
                variant="outline"
                disabled={page >= totalPages}
                onClick={() => setPage((p) => Math.min(totalPages, p + 1))}
              >
                下一页
              </Button>
            </div>
          </div>
        ) : null}
      </CardContent>
    </Card>
  )
}

function CustomWordsPanel() {
  const queryClient = useQueryClient()
  const [wordType, setWordType] = useState<1 | 2 | 3 | 4>(2)
  const [pattern, setPattern] = useState('')
  const [replacement, setReplacement] = useState('')
  const [frontRe, setFrontRe] = useState('')
  const [backRe, setBackRe] = useState('')
  const [offsetExpr, setOffsetExpr] = useState('')
  const [isRegex, setIsRegex] = useState(false)
  const [note, setNote] = useState('')
  const captionId = useId()

  const wordsQuery = useQuery({
    queryKey: ['recognize-words'],
    queryFn: () => apiRequest<{ items: CustomWord[] }>('/api/recognize/words'),
  })

  const createMutation = useMutation({
    mutationFn: () =>
      apiRequest('/api/recognize/words', {
        method: 'POST',
        body: JSON.stringify({
          wordType,
          pattern,
          replacement,
          frontRe,
          backRe,
          offsetExpr,
          isRegex,
          enabled: true,
          note,
        }),
      }),
    onSuccess: () => {
      setPattern('')
      setReplacement('')
      setFrontRe('')
      setBackRe('')
      setOffsetExpr('')
      setNote('')
      queryClient.invalidateQueries({ queryKey: ['recognize-words'] })
    },
  })

  const toggleMutation = useMutation({
    mutationFn: ({ id, enabled }: { id: number; enabled: boolean }) =>
      apiRequest(`/api/recognize/words/${id}/toggle`, {
        method: 'POST',
        body: JSON.stringify({ enabled }),
      }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ['recognize-words'] }),
  })

  const deleteMutation = useMutation({
    mutationFn: (id: number) => apiRequest(`/api/recognize/words/${id}`, { method: 'DELETE' }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ['recognize-words'] }),
  })

  const typeLabel: Record<number, string> = {
    1: '屏蔽词',
    2: '替换词',
    3: '替换+集偏移',
    4: '仅集数偏移',
  }

  const words = wordsQuery.data?.items || []

  return (
    <div className="space-y-5">
      <Card>
        <CardHeader>
          <CardTitle className="text-base">新增自定义识别词</CardTitle>
          <CardDescription>
            用于修正非标番剧译名或跨季度集数偏移（例如 <code>EP-12</code> 将第 13 集归入 S02E01）
          </CardDescription>
        </CardHeader>
        <CardContent>
          <form
            onSubmit={(e) => {
              e.preventDefault()
              createMutation.mutate()
            }}
            className="grid gap-3 sm:grid-cols-3"
          >
            <div className="flex flex-col gap-1">
              <label className="text-xs font-medium">规则类型</label>
              <select
                value={wordType}
                onChange={(e) => setWordType(Number(e.target.value) as 1 | 2 | 3 | 4)}
                className="h-10 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)] px-3 text-sm"
              >
                <option value={1}>1 - 屏蔽（删除匹配文字）</option>
                <option value={2}>2 - 替换（纠正标题或标签）</option>
                <option value={3}>3 - 替换 + 集数偏移</option>
                <option value={4}>4 - 仅集数偏移</option>
              </select>
            </div>
            {wordType !== 4 ? (
              <div className="flex flex-col gap-1">
                <label className="text-xs font-medium">匹配词 / 正则</label>
                <Input
                  value={pattern}
                  onChange={(e) => setPattern(e.target.value)}
                  placeholder="原关键词或正则"
                />
              </div>
            ) : null}
            {wordType === 2 || wordType === 3 ? (
              <div className="flex flex-col gap-1">
                <label className="text-xs font-medium">替换为</label>
                <Input
                  value={replacement}
                  onChange={(e) => setReplacement(e.target.value)}
                  placeholder="目标名称"
                />
              </div>
            ) : null}
            {wordType === 3 || wordType === 4 ? (
              <>
                <div className="flex flex-col gap-1">
                  <label className="text-xs font-medium">前定位符 (Front)</label>
                  <Input
                    value={frontRe}
                    onChange={(e) => setFrontRe(e.target.value)}
                    placeholder="例如 -\s* 或 第"
                  />
                </div>
                <div className="flex flex-col gap-1">
                  <label className="text-xs font-medium">后定位符 (Back)</label>
                  <Input
                    value={backRe}
                    onChange={(e) => setBackRe(e.target.value)}
                    placeholder="例如 \s*\[ 或 集"
                  />
                </div>
                <div className="flex flex-col gap-1">
                  <label className="text-xs font-medium">集数偏移公式</label>
                  <Input
                    value={offsetExpr}
                    onChange={(e) => setOffsetExpr(e.target.value)}
                    placeholder="例如 EP-12 或 EP+1"
                  />
                </div>
              </>
            ) : null}
            <div className="flex flex-col gap-1">
              <label className="text-xs font-medium">备注</label>
              <Input value={note} onChange={(e) => setNote(e.target.value)} placeholder="可选说明" />
            </div>
            <div className="flex items-end gap-3 sm:col-span-2">
              <label className="flex items-center gap-2 text-sm cursor-pointer pb-2">
                <input
                  type="checkbox"
                  checked={isRegex}
                  onChange={(e) => setIsRegex(e.target.checked)}
                />
                正则模式
              </label>
              <Button type="submit" disabled={createMutation.isPending}>
                <Plus className="h-4 w-4" />
                添加规则
              </Button>
            </div>
          </form>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle id={captionId} className="text-base">
            已配置识别词 ({words.length})
          </CardTitle>
        </CardHeader>
        <CardContent>
          {words.length === 0 ? (
            <p className="py-4 text-center text-sm text-[var(--color-muted)]">暂无自定义识别词</p>
          ) : (
            <div tabIndex={0} role="region" aria-labelledby={captionId} className="table-wrapper">
              <table className="responsive-table">
                <thead>
                  <tr>
                    <th>类型</th>
                    <th>匹配 / 替换</th>
                    <th>集偏移表达式</th>
                    <th>启用</th>
                    <th>操作</th>
                  </tr>
                </thead>
                <tbody>
                  {words.map((w) => (
                    <tr key={w.id}>
                      <td data-label="类型">
                        <Badge>{typeLabel[w.wordType] || w.wordType}</Badge>
                        {w.isRegex ? <Badge className="ml-1">Regex</Badge> : null}
                      </td>
                      <td data-label="匹配 / 替换" className="text-xs">
                        {w.pattern || '-'} {w.replacement ? `→ ${w.replacement}` : ''}
                        {w.note ? <div className="text-[var(--color-muted)]">{w.note}</div> : null}
                      </td>
                      <td data-label="偏移" className="text-xs font-mono">
                        {w.offsetExpr ? `${w.frontRe}..${w.backRe} (${w.offsetExpr})` : '-'}
                      </td>
                      <td data-label="启用">
                        <Switch
                          checked={w.enabled}
                          onCheckedChange={(val) => toggleMutation.mutate({ id: w.id, enabled: val })}
                          label="启用识别词"
                        />
                      </td>
                      <td data-label="操作">
                        <Button
                          size="sm"
                          variant="ghost"
                          onClick={() => deleteMutation.mutate(w.id)}
                        >
                          <Trash2 className="h-3.5 w-3.5" />
                        </Button>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </CardContent>
      </Card>
    </div>
  )
}
