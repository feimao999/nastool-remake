import { FormEvent, useEffect, useRef, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  CheckCircle2,
  FolderPlus,
  Pencil,
  Plus,
  Save,
  Star,
  Trash2,
  Wifi,
  X,
} from 'lucide-react'
import {
  ApiError,
  DownloadDirRule,
  DownloaderConfigView,
  MultiDownloadersResponse,
  SECRET_UNCHANGED,
  TransferMode,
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
import { SecretInput } from '@/components/ui/secret-input'
import { Switch } from '@/components/ui/switch'
import { cn } from '@/lib/utils'

interface ClientDraft {
  id: string
  name: string
  type: 'qbittorrent'
  enable: boolean
  host: string
  username: string
  password: string
  hasPassword: boolean
  insecureSkipVerify: boolean
  defaultSavePath: string
  defaultCategory: string
  defaultTags: string
  paused: boolean
  monitor: boolean
  transferMode: TransferMode
  onlyNastool: boolean
  isolationTag: string
  matchPath: boolean
  downloadDirs: DownloadDirRule[]
}

const TRANSFER_MODE_LABELS: Record<TransferMode, string> = {
  link: '硬链接',
  softlink: '软链接',
  copy: '复制',
  move: '移动（删种+源文件）',
}

function emptyDraft(count: number): ClientDraft {
  return {
    id: '',
    name: count === 0 ? '默认 qBittorrent' : `qBittorrent #${count + 1}`,
    type: 'qbittorrent',
    enable: true,
    host: '',
    username: '',
    password: '',
    hasPassword: false,
    insecureSkipVerify: false,
    defaultSavePath: '',
    defaultCategory: '',
    defaultTags: 'nastool_R',
    paused: false,
    monitor: false,
    transferMode: 'link',
    onlyNastool: false,
    isolationTag: '',
    matchPath: false,
    downloadDirs: [],
  }
}

function fromView(v: DownloaderConfigView): ClientDraft {
  return {
    id: v.id,
    name: v.name,
    type: v.type || 'qbittorrent',
    enable: v.enable,
    host: v.host,
    username: v.username,
    password: v.hasPassword ? SECRET_UNCHANGED : '',
    hasPassword: v.hasPassword,
    insecureSkipVerify: v.insecureSkipVerify,
    defaultSavePath: v.defaultSavePath,
    defaultCategory: v.defaultCategory,
    defaultTags: v.defaultTags,
    paused: v.paused,
    monitor: v.monitor,
    transferMode: v.transferMode || 'link',
    onlyNastool: v.onlyNastool,
    isolationTag: v.isolationTag || '',
    matchPath: v.matchPath,
    downloadDirs: v.downloadDirs || [],
  }
}

export function DownloaderSettingsPanel() {
  const queryClient = useQueryClient()
  const dialogRef = useRef<HTMLDialogElement>(null)

  const multiQuery = useQuery({
    queryKey: ['settings-downloaders'],
    queryFn: () => apiRequest<MultiDownloadersResponse>('/api/settings/downloaders'),
  })

  const [monitorSec, setMonitorSec] = useState(300)
  const [speedSec, setSpeedSec] = useState(10)
  const [torrentSec, setTorrentSec] = useState(120)
  const [offlineNotify, setOfflineNotify] = useState(true)
  const [globalFeedback, setGlobalFeedback] = useState<{ ok: boolean; msg: string } | null>(null)

  const [draft, setDraft] = useState<ClientDraft>(emptyDraft(0))
  const [modalFeedback, setModalFeedback] = useState<{ ok: boolean; msg: string } | null>(null)

  useEffect(() => {
    if (multiQuery.data) {
      setMonitorSec(multiQuery.data.monitorIntervalSeconds ?? 300)
      setSpeedSec(multiQuery.data.speedPollSeconds ?? 10)
      setTorrentSec(multiQuery.data.torrentPollSeconds ?? 120)
      setOfflineNotify(multiQuery.data.offlineNotify ?? true)
    }
  }, [multiQuery.data])

  const invalidateAll = async () => {
    await queryClient.invalidateQueries({ queryKey: ['settings-downloaders'] })
    await queryClient.invalidateQueries({ queryKey: ['settings-downloader'] })
    await queryClient.invalidateQueries({ queryKey: ['downloader-overview'] })
    await queryClient.invalidateQueries({ queryKey: ['downloader-stats'] })
    await queryClient.invalidateQueries({ queryKey: ['scheduler-tasks'] })
  }

  const saveGlobalMutation = useMutation({
    mutationFn: () =>
      apiRequest<{ ok: boolean; message: string }>('/api/settings/downloaders', {
        method: 'PUT',
        body: JSON.stringify({
          defaultId: multiQuery.data?.defaultId || '',
          monitorIntervalSeconds: Math.max(10, Number(monitorSec) || 300),
          speedPollSeconds: Math.max(0, Number(speedSec) || 0),
          torrentPollSeconds: Math.max(0, Number(torrentSec) || 0),
          offlineNotify,
        }),
      }),
    onSuccess: async (res) => {
      setGlobalFeedback({ ok: true, msg: res.message || '全局设置已保存' })
      await invalidateAll()
    },
    onError: (err) => {
      setGlobalFeedback({ ok: false, msg: err instanceof ApiError ? err.message : '保存失败' })
    },
  })

  const saveClientMutation = useMutation({
    mutationFn: (d: ClientDraft) =>
      apiRequest<{ ok: boolean; message: string }>('/api/settings/downloaders/clients', {
        method: 'POST',
        body: JSON.stringify(d),
      }),
    onSuccess: async (res) => {
      setGlobalFeedback({ ok: true, msg: res.message })
      dialogRef.current?.close()
      await invalidateAll()
    },
    onError: (err) => {
      setModalFeedback({ ok: false, msg: err instanceof ApiError ? err.message : '保存失败' })
    },
  })

  const testClientMutation = useMutation({
    mutationFn: (d: ClientDraft) =>
      apiRequest<{ ok: boolean; message: string }>('/api/settings/downloaders/test', {
        method: 'POST',
        body: JSON.stringify(d),
      }),
    onSuccess: async (res) => {
      setModalFeedback({ ok: true, msg: res.message })
      setGlobalFeedback({ ok: true, msg: res.message })
      await invalidateAll()
    },
    onError: (err) => {
      const msg = err instanceof ApiError ? err.message : '连接测试失败'
      setModalFeedback({ ok: false, msg })
      setGlobalFeedback({ ok: false, msg })
    },
  })

  const deleteClientMutation = useMutation({
    mutationFn: (id: string) =>
      apiRequest<{ ok: boolean; message: string }>(`/api/settings/downloaders/clients/${encodeURIComponent(id)}`, {
        method: 'DELETE',
      }),
    onSuccess: async (res) => {
      setGlobalFeedback({ ok: true, msg: res.message })
      await invalidateAll()
    },
    onError: (err) => {
      setGlobalFeedback({ ok: false, msg: err instanceof ApiError ? err.message : '删除失败' })
    },
  })

  const setDefaultMutation = useMutation({
    mutationFn: (id: string) =>
      apiRequest<{ ok: boolean; message: string }>(
        `/api/settings/downloaders/clients/${encodeURIComponent(id)}/default`,
        { method: 'POST' },
      ),
    onSuccess: async (res) => {
      setGlobalFeedback({ ok: true, msg: res.message })
      await invalidateAll()
    },
    onError: (err) => {
      setGlobalFeedback({ ok: false, msg: err instanceof ApiError ? err.message : '设置默认失败' })
    },
  })

  const openCreateModal = () => {
    setModalFeedback(null)
    setDraft(emptyDraft(multiQuery.data?.clients.length ?? 0))
    dialogRef.current?.showModal()
  }

  const openEditModal = (c: DownloaderConfigView) => {
    setModalFeedback(null)
    setDraft(fromView(c))
    dialogRef.current?.showModal()
  }

  const addDirRule = () => {
    setDraft((prev) => ({
      ...prev,
      downloadDirs: [
        ...prev.downloadDirs,
        { mediaType: '', category: '', savePath: '', containerPath: '' },
      ],
    }))
  }

  const updateDirRule = (idx: number, patch: Partial<DownloadDirRule>) => {
    setDraft((prev) => ({
      ...prev,
      downloadDirs: prev.downloadDirs.map((r, i) => (i === idx ? { ...r, ...patch } : r)),
    }))
  }

  const removeDirRule = (idx: number) => {
    setDraft((prev) => ({
      ...prev,
      downloadDirs: prev.downloadDirs.filter((_, i) => i !== idx),
    }))
  }

  const clients = multiQuery.data?.clients || []
  const defaultId = multiQuery.data?.defaultId || ''

  return (
    <div className="space-y-6">
      {/* Global Monitor & Polling Intervals */}
      <Card>
        <CardHeader>
          <CardTitle>下载器监控与自动刷新频率</CardTitle>
          <CardDescription>
            将「实时速率」和「下载任务列表」拆开拉取以降低 qBittorrent 负担；设成 0 可关闭对应自动刷新（仍可手动刷新）。
          </CardDescription>
        </CardHeader>
        <CardContent>
          <form
            onSubmit={(e) => {
              e.preventDefault()
              setGlobalFeedback(null)
              saveGlobalMutation.mutate()
            }}
            className="space-y-4"
          >
            <div className="grid gap-4 sm:grid-cols-3">
              <div className="flex flex-col gap-1.5">
                <label htmlFor="dl-mon-sec" className="text-sm font-medium">
                  监控下载器巡检周期（秒）
                </label>
                <Input
                  id="dl-mon-sec"
                  type="number"
                  min={10}
                  value={monitorSec}
                  onChange={(e) => setMonitorSec(Number(e.target.value))}
                />
                <p className="text-xs text-[var(--color-muted)]">默认 300 秒（5 分钟）</p>
              </div>
              <div className="flex flex-col gap-1.5">
                <label htmlFor="dl-speed-sec" className="text-sm font-medium">
                  实时速率刷新间隔（秒）
                </label>
                <Input
                  id="dl-speed-sec"
                  type="number"
                  min={0}
                  value={speedSec}
                  onChange={(e) => setSpeedSec(Number(e.target.value))}
                />
                <p className="text-xs text-[var(--color-muted)]">仅拉总速率，默认 10 秒；填 0 关闭</p>
              </div>
              <div className="flex flex-col gap-1.5">
                <label htmlFor="dl-torrent-sec" className="text-sm font-medium">
                  下载任务列表刷新间隔（秒）
                </label>
                <Input
                  id="dl-torrent-sec"
                  type="number"
                  min={0}
                  value={torrentSec}
                  onChange={(e) => setTorrentSec(Number(e.target.value))}
                />
                <p className="text-xs text-[var(--color-muted)]">默认 120 秒（2 分钟）；填 0 关闭</p>
              </div>
            </div>

            <div className="flex items-center justify-between gap-4 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/40 px-4 py-3">
              <div className="space-y-0.5">
                <p className="text-sm font-medium">下载器离线告警通知</p>
                <p className="text-xs text-[var(--color-muted)]">
                  连接失败进入 15 分钟重连冷却时，通过已配置的消息渠道推送离线告警；关闭后仅在界面和日志中提示。
                </p>
              </div>
              <Switch
                checked={offlineNotify}
                onCheckedChange={setOfflineNotify}
                label="下载器离线告警通知"
              />
            </div>

            {globalFeedback ? (
              <p
                className={cn(
                  'text-sm',
                  globalFeedback.ok
                    ? 'text-[light-dark(#047857,#6ee7b7)]'
                    : 'text-[light-dark(#be123c,#fda4af)]',
                )}
              >
                {globalFeedback.msg}
              </p>
            ) : null}

            <Button type="submit" size="sm" disabled={saveGlobalMutation.isPending}>
              <Save className="h-4 w-4" />
              {saveGlobalMutation.isPending ? '保存中...' : '保存全局设置'}
            </Button>
          </form>
        </CardContent>
      </Card>

      {/* Multi-Downloader Cards */}
      <Card>
        <CardHeader className="flex-row flex-wrap items-center justify-between gap-3">
          <div className="min-w-0">
            <CardTitle>下载器列表（qBittorrent v4 / v5）</CardTitle>
            <CardDescription>
              支持多下载器管理、自动监控转移、标签隔离与目录隔离
            </CardDescription>
          </div>
          <Button size="sm" onClick={openCreateModal}>
            <Plus className="h-4 w-4" />
            添加下载器
          </Button>
        </CardHeader>
        <CardContent>
          {clients.length === 0 ? (
            <div className="rounded-xl border border-dashed border-[var(--color-border)] p-8 text-center text-sm text-[var(--color-muted)]">
              尚未添加任何下载器，点击右上角「添加下载器」配置 qBittorrent（默认标签将设为 nastool_R）。
            </div>
          ) : (
            <div className="grid gap-4 md:grid-cols-2">
              {clients.map((c) => {
                const isDef = c.id === defaultId
                const isoTag = c.isolationTag || c.defaultTags || 'nastool_R'
                return (
                  <div
                    key={c.id}
                    className={cn(
                      'flex flex-col justify-between gap-3 rounded-2xl border p-4 transition-colors',
                      isDef
                        ? 'border-[var(--color-accent)] bg-[var(--color-accent)]/5'
                        : 'border-[var(--color-border)] bg-[var(--color-elevated)]/40',
                    )}
                  >
                    <div className="space-y-2">
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <div className="flex items-center gap-2">
                          <span className="font-semibold">{c.name}</span>
                          {isDef ? <Badge variant="default">默认</Badge> : null}
                          <Badge variant={c.enable ? 'success' : 'outline'}>
                            {c.enable ? '已启用' : '已停用'}
                          </Badge>
                        </div>
                        <span className="text-xs uppercase text-[var(--color-muted)]">{c.type}</span>
                      </div>

                      <p className="truncate font-mono text-xs text-[var(--color-muted)]">
                        {c.host || '未设置地址'} · 默认标签: {c.defaultTags || '无'}
                      </p>

                      <div className="flex flex-wrap gap-1.5">
                        {c.monitor ? (
                          <Badge variant="outline">
                            监控转移: {TRANSFER_MODE_LABELS[c.transferMode] || c.transferMode}
                          </Badge>
                        ) : (
                          <Badge variant="outline">未开启监控</Badge>
                        )}
                        {c.onlyNastool ? <Badge variant="outline">标签隔离 ({isoTag})</Badge> : null}
                        {c.matchPath ? (
                          <Badge variant="outline">目录隔离 ({c.downloadDirs.length} 条)</Badge>
                        ) : null}
                      </div>
                    </div>

                    <div className="flex flex-wrap items-center justify-end gap-1.5 border-t border-[var(--color-border)] pt-2.5">
                      {!isDef ? (
                        <Button
                          size="sm"
                          variant="ghost"
                          onClick={() => setDefaultMutation.mutate(c.id)}
                          disabled={setDefaultMutation.isPending}
                        >
                          <Star className="h-3.5 w-3.5" />
                          设为默认
                        </Button>
                      ) : null}
                      <Button
                        size="sm"
                        variant="outline"
                        onClick={() => testClientMutation.mutate(fromView(c))}
                        disabled={testClientMutation.isPending}
                      >
                        <Wifi className="h-3.5 w-3.5" />
                        测试
                      </Button>
                      <Button size="sm" variant="outline" onClick={() => openEditModal(c)}>
                        <Pencil className="h-3.5 w-3.5" />
                        编辑
                      </Button>
                      <Button
                        size="sm"
                        variant="ghost"
                        onClick={() => deleteClientMutation.mutate(c.id)}
                        disabled={deleteClientMutation.isPending}
                        className="text-rose-500"
                      >
                        <Trash2 className="h-3.5 w-3.5" />
                      </Button>
                    </div>
                  </div>
                )
              })}
            </div>
          )}
        </CardContent>
      </Card>

      {/* Add / Edit Downloader Modal */}
      <dialog
        ref={dialogRef}
        aria-labelledby="dl-modal-title"
        className="app-dialog w-[min(95vw,46rem)] rounded-2xl border border-[var(--color-border)] bg-[var(--color-surface)] p-0 text-[var(--color-text)] shadow-xl"
      >
        <form
          onSubmit={(e: FormEvent) => {
            e.preventDefault()
            setModalFeedback(null)
            saveClientMutation.mutate(draft)
          }}
          className="flex flex-col"
        >
          <div className="sticky top-0 z-10 flex items-center justify-between gap-2 border-b border-[var(--color-border)] bg-[var(--color-surface)] px-5 py-4">
            <h2 id="dl-modal-title" className="min-w-0 truncate text-base font-semibold">
              {draft.id ? `编辑下载器：${draft.name}` : '新增 qBittorrent 下载器'}
            </h2>
            <button
              type="button"
              onClick={() => dialogRef.current?.close()}
              aria-label="关闭窗口"
              className="shrink-0 rounded-lg p-1 text-[var(--color-muted)] hover:bg-[var(--color-elevated)]"
            >
              <X className="h-4 w-4" />
            </button>
          </div>

          <div className="space-y-4 p-5">
            <div className="grid gap-3 sm:grid-cols-3">
              <div className="sm:col-span-2">
                <label htmlFor="dl-name" className="mb-1 block text-xs font-medium">
                  名称别名
                </label>
                <Input
                  id="dl-name"
                  required
                  value={draft.name}
                  onChange={(e) => setDraft({ ...draft, name: e.target.value })}
                  placeholder="例如：主力 qBittorrent"
                />
              </div>
              <div className="flex items-end pb-1">
                <div className="flex w-full items-center justify-between rounded-xl border border-[var(--color-border)] px-3 py-2">
                  <span className="text-xs font-medium">启用该下载器</span>
                  <Switch
                    checked={draft.enable}
                    onCheckedChange={(v) => setDraft({ ...draft, enable: v })}
                    label="启用"
                  />
                </div>
              </div>
            </div>

            <div className="grid gap-3 sm:grid-cols-3">
              <div className="sm:col-span-3">
                <label htmlFor="dl-host" className="mb-1 block text-xs font-medium">
                  WebUI 地址
                </label>
                <Input
                  id="dl-host"
                  required
                  value={draft.host}
                  onChange={(e) => setDraft({ ...draft, host: e.target.value })}
                  placeholder="例如 http://192.168.0.10:8080"
                  spellCheck={false}
                />
              </div>
              <div>
                <label htmlFor="dl-user" className="mb-1 block text-xs font-medium">
                  用户名
                </label>
                <Input
                  id="dl-user"
                  value={draft.username}
                  onChange={(e) => setDraft({ ...draft, username: e.target.value })}
                  spellCheck={false}
                />
              </div>
              <div>
                <label htmlFor="dl-pass" className="mb-1 block text-xs font-medium">
                  密码
                </label>
                <SecretInput
                  id="dl-pass"
                  value={draft.password}
                  onChange={(next) => setDraft({ ...draft, password: next })}
                  hasSaved={draft.hasPassword}
                  revealTarget={draft.id ? 'downloader' : undefined}
                  revealId={draft.id}
                  placeholder="输入 WebUI 密码"
                />
              </div>
              <div className="flex items-end pb-1">
                <div className="flex w-full items-center justify-between rounded-xl border border-[var(--color-border)] px-3 py-2">
                  <span className="text-xs">跳过 HTTPS 校验</span>
                  <Switch
                    checked={draft.insecureSkipVerify}
                    onCheckedChange={(v) => setDraft({ ...draft, insecureSkipVerify: v })}
                    label="跳过 HTTPS 校验"
                  />
                </div>
              </div>
            </div>

            <div className="grid gap-3 sm:grid-cols-3">
              <div>
                <label htmlFor="dl-savepath" className="mb-1 block text-xs font-medium">
                  默认保存目录（可选）
                </label>
                <Input
                  id="dl-savepath"
                  value={draft.defaultSavePath}
                  onChange={(e) => setDraft({ ...draft, defaultSavePath: e.target.value })}
                  placeholder="/downloads"
                />
              </div>
              <div>
                <label htmlFor="dl-category" className="mb-1 block text-xs font-medium">
                  默认分类（可选）
                </label>
                <Input
                  id="dl-category"
                  value={draft.defaultCategory}
                  onChange={(e) => setDraft({ ...draft, defaultCategory: e.target.value })}
                  placeholder="anime"
                />
              </div>
              <div>
                <label htmlFor="dl-tags" className="mb-1 block text-xs font-medium">
                  默认标签
                </label>
                <Input
                  id="dl-tags"
                  value={draft.defaultTags}
                  onChange={(e) => setDraft({ ...draft, defaultTags: e.target.value })}
                  placeholder="nastool_R"
                />
              </div>
            </div>

            {/* Monitoring, Transfer Mode, Tag & Directory Isolation */}
            <div className="space-y-3 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/30 p-3.5">
              <p className="text-xs font-semibold text-[var(--color-muted)]">
                自动监控转移与隔离设置
              </p>

              <div className="grid gap-3 sm:grid-cols-2">
                <div className="flex items-center justify-between rounded-xl border border-[var(--color-border)] bg-[var(--color-surface)] px-3 py-2">
                  <div>
                    <p className="text-xs font-medium">监控下载器</p>
                    <p className="text-[11px] text-[var(--color-muted)]">
                      下载完成后自动识别入库并打「已整理」标签
                    </p>
                  </div>
                  <Switch
                    checked={draft.monitor}
                    onCheckedChange={(v) => setDraft({ ...draft, monitor: v })}
                    label="监控下载器"
                  />
                </div>

                <div className="flex flex-col justify-center gap-1">
                  <label htmlFor="dl-rmt-mode" className="text-xs font-medium">
                    转移方式
                  </label>
                  <select
                    id="dl-rmt-mode"
                    value={draft.transferMode}
                    onChange={(e) =>
                      setDraft({ ...draft, transferMode: e.target.value as TransferMode })
                    }
                    className="h-9 rounded-xl border border-[var(--color-border)] bg-[var(--color-surface)] px-2.5 text-xs"
                  >
                    <option value="link">硬链接（推荐，保种且不占双倍空间）</option>
                    <option value="softlink">软链接</option>
                    <option value="copy">复制</option>
                    <option value="move">移动（整理成功后删除种子和源文件）</option>
                  </select>
                </div>
              </div>

              <div className="grid gap-3 sm:grid-cols-2">
                <div className="flex items-center justify-between rounded-xl border border-[var(--color-border)] bg-[var(--color-surface)] px-3 py-2">
                  <div>
                    <p className="text-xs font-medium">标签隔离</p>
                    <p className="text-[11px] text-[var(--color-muted)]">
                      仅向 qBittorrent 拉取并转移含指定标签的任务
                    </p>
                  </div>
                  <Switch
                    checked={draft.onlyNastool}
                    onCheckedChange={(v) => setDraft({ ...draft, onlyNastool: v })}
                    label="标签隔离"
                  />
                </div>

                <div>
                  <label htmlFor="dl-iso-tag" className="mb-1 block text-xs font-medium">
                    隔离标签（留空则用默认标签或 nastool_R）
                  </label>
                  <Input
                    id="dl-iso-tag"
                    value={draft.isolationTag}
                    onChange={(e) => setDraft({ ...draft, isolationTag: e.target.value })}
                    placeholder={draft.defaultTags || 'nastool_R'}
                    disabled={!draft.onlyNastool}
                  />
                </div>
              </div>

              <div className="grid gap-3 sm:grid-cols-2">
                <div className="flex items-center justify-between rounded-xl border border-[var(--color-border)] bg-[var(--color-surface)] px-3 py-2">
                  <div>
                    <p className="text-xs font-medium">目录隔离</p>
                    <p className="text-[11px] text-[var(--color-muted)]">
                      仅显示和转移保存路径位于下方目录表中的任务
                    </p>
                  </div>
                  <Switch
                    checked={draft.matchPath}
                    onCheckedChange={(v) => setDraft({ ...draft, matchPath: v })}
                    label="目录隔离"
                  />
                </div>

                <div className="flex items-center justify-between rounded-xl border border-[var(--color-border)] bg-[var(--color-surface)] px-3 py-2">
                  <div>
                    <p className="text-xs font-medium">推送时默认暂停</p>
                    <p className="text-[11px] text-[var(--color-muted)]">新增种子需手动点开始</p>
                  </div>
                  <Switch
                    checked={draft.paused}
                    onCheckedChange={(v) => setDraft({ ...draft, paused: v })}
                    label="推送时默认暂停"
                  />
                </div>
              </div>
            </div>

            {/* Download Directories Mapping */}
            <div className="space-y-2 rounded-xl border border-[var(--color-border)] p-3.5">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="min-w-0">
                  <p className="text-xs font-semibold">下载目录与容器路径映射</p>
                  <p className="text-[11px] text-[var(--color-muted)]">
                    用于目录隔离筛选，以及解决 qBittorrent 与 NASTool 容器挂载路径不一致的问题
                  </p>
                </div>
                <Button type="button" size="sm" variant="outline" onClick={addDirRule}>
                  <FolderPlus className="h-3.5 w-3.5" />
                  增加目录
                </Button>
              </div>

              {draft.downloadDirs.length > 0 ? (
                <div className="space-y-2 pt-1">
                  {draft.downloadDirs.map((rule, idx) => (
                    <div key={idx} className="grid gap-2 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/40 p-2.5 sm:grid-cols-12">
                      <select
                        aria-label="媒体类型"
                        value={rule.mediaType}
                        onChange={(e) =>
                          updateDirRule(idx, {
                            mediaType: e.target.value as DownloadDirRule['mediaType'],
                          })
                        }
                        className="h-8 rounded-lg border border-[var(--color-border)] bg-[var(--color-surface)] px-2 text-xs sm:col-span-2"
                      >
                        <option value="">全部</option>
                        <option value="movie">电影</option>
                        <option value="tv">电视剧</option>
                        <option value="anime">动漫</option>
                      </select>
                      <Input
                        value={rule.category}
                        onChange={(e) => updateDirRule(idx, { category: e.target.value })}
                        placeholder="分类(可选)"
                        className="h-8 text-xs sm:col-span-2"
                      />
                      <Input
                        value={rule.savePath}
                        onChange={(e) => updateDirRule(idx, { savePath: e.target.value })}
                        placeholder="qB保存目录 e.g. /downloads/anime"
                        className="h-8 text-xs sm:col-span-4"
                      />
                      <Input
                        value={rule.containerPath}
                        onChange={(e) => updateDirRule(idx, { containerPath: e.target.value })}
                        placeholder="NASTool访问目录(同上留空)"
                        className="h-8 text-xs sm:col-span-3"
                      />
                      <Button
                        type="button"
                        size="icon"
                        variant="ghost"
                        onClick={() => removeDirRule(idx)}
                        className="h-8 w-8 text-rose-500 sm:col-span-1"
                        title="删除目录"
                      >
                        <Trash2 className="h-3.5 w-3.5" />
                      </Button>
                    </div>
                  ))}
                </div>
              ) : null}
            </div>

            {modalFeedback ? (
              <p
                className={cn(
                  'flex items-center gap-1.5 text-sm',
                  modalFeedback.ok
                    ? 'text-[light-dark(#047857,#6ee7b7)]'
                    : 'text-[light-dark(#be123c,#fda4af)]',
                )}
              >
                {modalFeedback.ok ? <CheckCircle2 className="h-4 w-4 shrink-0" /> : null}
                {modalFeedback.msg}
              </p>
            ) : null}
          </div>

          <div className="flex flex-wrap items-center justify-between gap-2 border-t border-[var(--color-border)] px-5 py-3.5">
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => {
                setModalFeedback(null)
                testClientMutation.mutate(draft)
              }}
              disabled={testClientMutation.isPending}
            >
              <Wifi className="h-3.5 w-3.5" />
              {testClientMutation.isPending ? '测试中...' : '测试连接'}
            </Button>
            <div className="flex gap-2">
              <Button type="button" variant="outline" size="sm" onClick={() => dialogRef.current?.close()}>
                取消
              </Button>
              <Button type="submit" size="sm" disabled={saveClientMutation.isPending}>
                <Save className="h-3.5 w-3.5" />
                {saveClientMutation.isPending ? '保存中...' : '保存下载器'}
              </Button>
            </div>
          </div>
        </form>
      </dialog>
    </div>
  )
}
