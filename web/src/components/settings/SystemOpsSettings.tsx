import { FormEvent, useId, useRef, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  ArchiveRestore,
  Bell,
  Clock3,
  Download,
  Play,
  Plus,
  Send,
  Trash2,
  Upload,
  X,
} from 'lucide-react'
import {
  BackupInfo,
  NotifyChannel,
  NotifyLogItem,
  SECRET_UNCHANGED,
  SchedulerTask,
  apiRequest,
} from '@/lib/api'
import { formatBytes, formatExactTime, formatRelativeTime } from '@/lib/format'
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

const EVENT_LABELS: { id: string; label: string }[] = [
  { id: 'download', label: '推送下载' },
  { id: 'transfer', label: '整理入库' },
  { id: 'subscribe', label: '订阅 / 完结' },
  { id: 'offline', label: '下载器离线 (15m防刷屏)' },
]

export function NotificationsPanel() {
  const qc = useQueryClient()
  const dlgRef = useRef<HTMLDialogElement>(null)
  const titleId = useId()
  const [feedback, setFeedback] = useState<{ ok: boolean; msg: string } | null>(null)
  const [draftFeedback, setDraftFeedback] = useState<{ ok: boolean; msg: string } | null>(null)
  const [form, setForm] = useState<Partial<NotifyChannel> & { config: Record<string, string> }>({
    id: '',
    name: '',
    type: 'ntfy',
    enabled: true,
    events: ['download', 'transfer', 'subscribe', 'offline'],
    config: { server: 'https://ntfy.sh', topic: '', token: '', priority: '4', tags: 'rotating_light' },
    hasToken: false,
  })

  const channelsQuery = useQuery({
    queryKey: ['notify-channels'],
    queryFn: () => apiRequest<{ items: NotifyChannel[] }>('/api/notify/channels'),
  })

  const logsQuery = useQuery({
    queryKey: ['notify-logs'],
    queryFn: () => apiRequest<{ items: NotifyLogItem[] }>('/api/notify/logs'),
  })

  const openCreate = () => {
    setDraftFeedback(null)
    setForm({
      id: '',
      name: '',
      type: 'ntfy',
      enabled: true,
      events: ['download', 'transfer', 'subscribe', 'offline'],
      config: { server: 'https://ntfy.sh', topic: '', token: '', priority: '3', tags: '', simplified: 'false' },
      hasToken: false,
    })
    dlgRef.current?.showModal()
  }

  const openEdit = (ch: NotifyChannel) => {
    setDraftFeedback(null)
    setForm({
      ...ch,
      config: {
        ...ch.config,
        tags: ch.config.tags === 'rotating_light' ? '' : ch.config.tags || '',
        token: ch.hasToken ? SECRET_UNCHANGED : ch.config.token || '',
      },
    })
    dlgRef.current?.showModal()
  }

  const switchType = (nextType: NotifyChannel['type']) => {
    const defaults: Record<NotifyChannel['type'], Record<string, string>> = {
      ntfy: { server: 'https://ntfy.sh', topic: '', token: '', priority: '3', tags: '', simplified: 'false' },
      telegram: {
        botDomain: 'https://api.telegram.org',
        token: '',
        chatId: '',
        threadId: '',
        useProxy: 'true',
        simplified: 'false',
      },
      webhook: { url: '', method: 'POST', queryParams: '', jsonBody: '', token: '' },
    }
    setForm((prev) => ({
      ...prev,
      type: nextType,
      config: defaults[nextType],
      hasToken: false,
    }))
  }

  const toggleEvent = (ev: string) => {
    const cur = form.events ?? []
    const next = cur.includes(ev) ? cur.filter((x) => x !== ev) : [...cur, ev]
    setForm({ ...form, events: next })
  }

  const saveMutation = useMutation({
    mutationFn: () => {
      const payload = {
        name: form.name || '',
        type: form.type || 'ntfy',
        enabled: Boolean(form.enabled),
        events: form.events ?? [],
        config: form.config,
      }
      if (form.id) {
        return apiRequest(`/api/notify/channels/${form.id}`, {
          method: 'PUT',
          body: JSON.stringify(payload),
        })
      }
      return apiRequest('/api/notify/channels', {
        method: 'POST',
        body: JSON.stringify(payload),
      })
    },
    onSuccess: () => {
      dlgRef.current?.close()
      setFeedback({ ok: true, msg: '通知渠道已保存' })
      void qc.invalidateQueries({ queryKey: ['notify-channels'] })
    },
    onError: (err: Error) => setDraftFeedback({ ok: false, msg: err.message }),
  })

  const testDraftMutation = useMutation({
    mutationFn: () =>
      apiRequest<{ message: string }>('/api/notify/test', {
        method: 'POST',
        body: JSON.stringify({
          id: form.id || '',
          name: form.name || '',
          type: form.type || 'ntfy',
          enabled: true,
          events: form.events ?? [],
          config: form.config,
        }),
      }),
    onSuccess: (res) => setDraftFeedback({ ok: true, msg: res.message }),
    onError: (err: Error) => setDraftFeedback({ ok: false, msg: err.message }),
  })

  const testSavedMutation = useMutation({
    mutationFn: (id: string) =>
      apiRequest<{ message: string }>(`/api/notify/channels/${id}/test`, { method: 'POST' }),
    onSuccess: (res) => {
      setFeedback({ ok: true, msg: res.message })
      void qc.invalidateQueries({ queryKey: ['notify-logs'] })
    },
    onError: (err: Error) => setFeedback({ ok: false, msg: err.message }),
  })

  const deleteMutation = useMutation({
    mutationFn: (id: string) => apiRequest(`/api/notify/channels/${id}`, { method: 'DELETE' }),
    onSuccess: () => {
      setFeedback({ ok: true, msg: '已删除通知渠道' })
      void qc.invalidateQueries({ queryKey: ['notify-channels'] })
    },
    onError: (err: Error) => setFeedback({ ok: false, msg: err.message }),
  })

  const channels = channelsQuery.data?.items ?? []
  const logs = logsQuery.data?.items ?? []

  return (
    <div className="space-y-6">
      <Card>
        <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-3">
          <div>
            <CardTitle className="flex items-center gap-2 text-base">
              <Bell className="h-4 w-4 text-[var(--color-accent)]" />
              消息通知渠道（ntfy / Telegram / Webhook）
            </CardTitle>
            <CardDescription>
              支持推送下载、整理入库、订阅完结通知，以及带 15 分钟防刷屏去重的下载器离线告警
            </CardDescription>
          </div>
          <Button size="sm" onClick={openCreate}>
            <Plus className="h-4 w-4" />
            添加通知渠道
          </Button>
        </CardHeader>
        <CardContent className="space-y-4">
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

          {channels.length === 0 ? (
            <div className="rounded-xl border border-dashed border-[var(--color-border)] py-10 text-center text-sm text-[var(--color-muted)]">
              暂未配置消息通知渠道，点击右上角「添加通知渠道」开始配置。
            </div>
          ) : (
            <div className="grid gap-3 md:grid-cols-2">
              {channels.map((ch) => (
                <div
                  key={ch.id}
                  className="flex min-w-0 flex-col justify-between gap-3 rounded-2xl border border-[var(--color-border)] bg-[var(--color-elevated)]/60 p-4"
                >
                  <div className="min-w-0">
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <div className="flex min-w-0 flex-wrap items-center gap-1.5">
                        <span className="truncate font-semibold">{ch.name}</span>
                        <Badge variant="outline">{ch.type}</Badge>
                        {ch.type !== 'webhook' ? (
                          <Badge variant="outline">
                            {ch.config?.simplified === 'true' ? '精简纯文字' : '海报图文'}
                          </Badge>
                        ) : null}
                      </div>
                      <Badge variant={ch.enabled ? 'success' : 'warning'} className="shrink-0 whitespace-nowrap">
                        {ch.enabled ? '已启用' : '已暂停'}
                      </Badge>
                    </div>
                    <div className="mt-2 flex flex-wrap gap-1">
                      {ch.events.map((ev) => (
                        <Badge key={ev} variant="outline">
                          {EVENT_LABELS.find((x) => x.id === ev)?.label || ev}
                        </Badge>
                      ))}
                    </div>
                  </div>
                  <div className="flex flex-wrap gap-2 border-t border-[var(--color-border)] pt-2.5">
                    <Button
                      size="sm"
                      variant="outline"
                      onClick={() => testSavedMutation.mutate(ch.id)}
                      disabled={testSavedMutation.isPending}
                    >
                      <Send className="h-3.5 w-3.5" />
                      {ch.type === 'webhook'
                        ? '发送测试'
                        : ch.config?.simplified === 'true'
                          ? '发送精简测试'
                          : '发送海报测试'}
                    </Button>
                    <Button size="sm" variant="outline" onClick={() => openEdit(ch)}>
                      编辑
                    </Button>
                    <Button
                      size="sm"
                      variant="ghost"
                      onClick={() => deleteMutation.mutate(ch.id)}
                      aria-label={`删除 ${ch.name}`}
                    >
                      <Trash2 className="h-3.5 w-3.5 text-rose-500" />
                    </Button>
                  </div>
                </div>
              ))}
            </div>
          )}
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle className="text-base">最近通知发送记录</CardTitle>
        </CardHeader>
        <CardContent>
          <div className="table-wrapper">
            <table className="responsive-table">
              <thead>
                <tr>
                  <th className="w-[1%] whitespace-nowrap">时间</th>
                  <th className="w-[1%] whitespace-nowrap">渠道</th>
                  <th className="w-[1%] whitespace-nowrap">事件</th>
                  <th className="w-full">标题</th>
                  <th className="w-[1%] whitespace-nowrap text-right">状态</th>
                </tr>
              </thead>
              <tbody>
                {logs.length === 0 ? (
                  <tr>
                    <td colSpan={5} className="py-8 text-center text-sm text-[var(--color-muted)]">
                      暂无发送记录
                    </td>
                  </tr>
                ) : (
                  logs.map((l) => {
                    const eventLabel =
                      l.eventType === 'test'
                        ? '测试通知'
                        : EVENT_LABELS.find((x) => x.id === l.eventType)?.label || l.eventType
                    const tooltipText = l.message ? `${l.title}\n${l.message}` : l.title
                    return (
                      <tr key={l.id}>
                        <td data-label="时间" className="whitespace-nowrap text-xs text-[var(--color-muted)]">
                          {formatRelativeTime(l.createdAt)}
                        </td>
                        <td data-label="渠道" className="whitespace-nowrap text-xs">
                          {l.channelName} <span className="text-[var(--color-muted)]">({l.channelType})</span>
                        </td>
                        <td data-label="事件" className="whitespace-nowrap">
                          <Badge variant="outline">{eventLabel}</Badge>
                        </td>
                        <td data-label="标题" className="md:max-w-0" title={tooltipText}>
                          <div className="break-words font-medium md:truncate">{l.title}</div>
                          {l.error ? (
                            <div className="break-words text-xs text-rose-500 md:truncate" title={l.error}>
                              {l.error}
                            </div>
                          ) : null}
                        </td>
                        <td data-label="状态" className="whitespace-nowrap text-right">
                          <Badge variant={l.status === 'sent' ? 'success' : 'danger'}>
                            {l.status === 'sent' ? '成功' : '失败'}
                          </Badge>
                        </td>
                      </tr>
                    )
                  })
                )}
              </tbody>
            </table>
          </div>
        </CardContent>
      </Card>

      <dialog ref={dlgRef} aria-labelledby={titleId} closedby="any" className="app-dialog w-[min(94vw,40rem)]">
        <form
          onSubmit={(e: FormEvent) => {
            e.preventDefault()
            setDraftFeedback(null)
            saveMutation.mutate()
          }}
          className="space-y-4 p-5"
        >
          <div className="sticky top-0 z-10 -mx-5 -mt-5 flex items-center justify-between border-b border-[var(--color-border)] bg-[var(--color-elevated)] px-5 pt-5 pb-3">
            <h2 id={titleId} className="text-lg font-semibold">
              {form.id ? '编辑通知渠道' : '添加通知渠道'}
            </h2>
            <Button type="button" variant="ghost" size="sm" onClick={() => dlgRef.current?.close()}>
              <X className="h-4 w-4" />
            </Button>
          </div>

          <div className="grid gap-3 sm:grid-cols-2">
            <div>
              <label className="mb-1 block text-xs font-medium text-[var(--color-muted)]">渠道类型</label>
              <select
                value={form.type}
                onChange={(e) => switchType(e.target.value as NotifyChannel['type'])}
                className="h-10 w-full rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)] px-3 text-sm"
              >
                <option value="ntfy">ntfy</option>
                <option value="telegram">Telegram Bot</option>
                <option value="webhook">自定义 Webhook</option>
              </select>
            </div>
            <div>
              <label className="mb-1 block text-xs font-medium text-[var(--color-muted)]">渠道名称</label>
              <Input
                value={form.name || ''}
                onChange={(e) => setForm({ ...form, name: e.target.value })}
                placeholder="例如：我的手机通知"
              />
            </div>
          </div>

          {form.type === 'ntfy' ? (
            <div className="grid gap-3 sm:grid-cols-2">
              <div>
                <label className="mb-1 block text-xs font-medium text-[var(--color-muted)]">服务器地址</label>
                <Input
                  value={form.config.server || ''}
                  onChange={(e) =>
                    setForm({ ...form, config: { ...form.config, server: e.target.value } })
                  }
                  placeholder="https://ntfy.sh"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs font-medium text-[var(--color-muted)]">Topic 主题</label>
                <Input
                  value={form.config.topic || ''}
                  onChange={(e) =>
                    setForm({ ...form, config: { ...form.config, topic: e.target.value } })
                  }
                  placeholder="my-nastool-topic"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs font-medium text-[var(--color-muted)]">
                  Access Token（可选）
                </label>
                <SecretInput
                  value={form.config.token || ''}
                  onChange={(next) =>
                    setForm({ ...form, config: { ...form.config, token: next } })
                  }
                  hasSaved={Boolean(form.hasToken)}
                  revealTarget={form.id ? 'notify' : undefined}
                  revealId={form.id}
                  placeholder="tk_..."
                />
              </div>
              <div>
                <label className="mb-1 block text-xs font-medium text-[var(--color-muted)]">
                  优先级 (1-5) / 自定义 Tags（留空按事件配图标）
                </label>
                <div className="grid grid-cols-2 gap-2">
                  <Input
                    value={form.config.priority ?? ''}
                    onChange={(e) =>
                      setForm({ ...form, config: { ...form.config, priority: e.target.value } })
                    }
                    placeholder="3"
                  />
                  <Input
                    value={form.config.tags ?? ''}
                    onChange={(e) =>
                      setForm({ ...form, config: { ...form.config, tags: e.target.value } })
                    }
                    placeholder="留空自动配图标"
                  />
                </div>
              </div>
            </div>
          ) : null}

          {form.type === 'telegram' ? (
            <div className="grid gap-3 sm:grid-cols-2">
              <div>
                <label className="mb-1 block text-xs font-medium text-[var(--color-muted)]">Bot Token</label>
                <SecretInput
                  value={form.config.token || ''}
                  onChange={(next) =>
                    setForm({ ...form, config: { ...form.config, token: next } })
                  }
                  hasSaved={Boolean(form.hasToken)}
                  revealTarget={form.id ? 'notify' : undefined}
                  revealId={form.id}
                  placeholder="123456:ABC..."
                />
              </div>
              <div>
                <label className="mb-1 block text-xs font-medium text-[var(--color-muted)]">Chat ID</label>
                <Input
                  value={form.config.chatId || ''}
                  onChange={(e) =>
                    setForm({ ...form, config: { ...form.config, chatId: e.target.value } })
                  }
                  placeholder="用户或群组 ID"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs font-medium text-[var(--color-muted)]">
                  API 反代域名（默认官方）
                </label>
                <Input
                  value={form.config.botDomain || ''}
                  onChange={(e) =>
                    setForm({ ...form, config: { ...form.config, botDomain: e.target.value } })
                  }
                  placeholder="https://api.telegram.org"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs font-medium text-[var(--color-muted)]">
                  Topic Thread ID（群组话题可选）
                </label>
                <Input
                  value={form.config.threadId || ''}
                  onChange={(e) =>
                    setForm({ ...form, config: { ...form.config, threadId: e.target.value } })
                  }
                />
              </div>
            </div>
          ) : null}

          {form.type === 'webhook' ? (
            <div className="space-y-3">
              <div className="grid gap-3 sm:grid-cols-3">
                <div className="sm:col-span-2">
                  <label className="mb-1 block text-xs font-medium text-[var(--color-muted)]">Webhook URL</label>
                  <Input
                    value={form.config.url || ''}
                    onChange={(e) =>
                      setForm({ ...form, config: { ...form.config, url: e.target.value } })
                    }
                    placeholder="https://example.com/hook"
                  />
                </div>
                <div>
                  <label className="mb-1 block text-xs font-medium text-[var(--color-muted)]">请求方法</label>
                  <select
                    value={form.config.method || 'POST'}
                    onChange={(e) =>
                      setForm({ ...form, config: { ...form.config, method: e.target.value } })
                    }
                    className="h-10 w-full rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)] px-3 text-sm"
                  >
                    <option value="POST">POST (JSON)</option>
                    <option value="GET">GET (Query)</option>
                  </select>
                </div>
              </div>
              <div className="grid gap-3 sm:grid-cols-2">
                <div>
                  <label className="mb-1 block text-xs font-medium text-[var(--color-muted)]">
                    Authorization 请求头（可选）
                  </label>
                  <SecretInput
                    value={form.config.token || ''}
                    onChange={(next) =>
                      setForm({ ...form, config: { ...form.config, token: next } })
                    }
                    hasSaved={Boolean(form.hasToken)}
                    revealTarget={form.id ? 'notify' : undefined}
                    revealId={form.id}
                    placeholder="Bearer ..."
                  />
                </div>
                <div>
                  <label className="mb-1 block text-xs font-medium text-[var(--color-muted)]">
                    附加 JSON Body 字段（可选 JSON）
                  </label>
                  <Input
                    value={form.config.jsonBody || ''}
                    onChange={(e) =>
                      setForm({ ...form, config: { ...form.config, jsonBody: e.target.value } })
                    }
                    placeholder='{"source":"nastool"}'
                  />
                </div>
              </div>
            </div>
          ) : null}

          <div>
            <span className="mb-1.5 block text-xs font-medium text-[var(--color-muted)]">接收哪些通知事件</span>
            <div className="flex flex-wrap gap-2">
              {EVENT_LABELS.map((ev) => {
                const active = form.events?.includes(ev.id)
                return (
                  <button
                    key={ev.id}
                    type="button"
                    onClick={() => toggleEvent(ev.id)}
                    className={cn(
                      'rounded-lg border px-2.5 py-1 text-xs cursor-pointer',
                      active
                        ? 'border-[var(--color-accent)] bg-[var(--color-accent)] text-white'
                        : 'border-[var(--color-border)] bg-[var(--color-elevated)]',
                    )}
                  >
                    {ev.label}
                  </button>
                )
              })}
            </div>
          </div>

          {form.type !== 'webhook' ? (
            <div className="flex items-center justify-between gap-3 rounded-xl border border-[var(--color-border)] px-3.5 py-2.5">
              <div>
                <span className="block text-sm font-medium">精简通知（不带海报图片）</span>
                <span className="block text-xs text-[var(--color-muted)]">
                  开启后仅发送单行纯文字摘要，不附带 TMDB 剧照/海报卡片
                </span>
              </div>
              <Switch
                checked={form.config.simplified === 'true'}
                onCheckedChange={(v) =>
                  setForm({
                    ...form,
                    config: { ...form.config, simplified: v ? 'true' : 'false' },
                  })
                }
                label="精简通知"
              />
            </div>
          ) : null}

          <div className="flex items-center justify-between rounded-xl border border-[var(--color-border)] px-3.5 py-2">
            <span className="text-sm">启用此通知渠道</span>
            <Switch
              checked={Boolean(form.enabled)}
              onCheckedChange={(v) => setForm({ ...form, enabled: v })}
              label="启用渠道"
            />
          </div>

          {draftFeedback ? (
            <p
              className={cn(
                'text-xs',
                draftFeedback.ok
                  ? 'text-[light-dark(#047857,#6ee7b7)]'
                  : 'text-[light-dark(#be123c,#fda4af)]',
              )}
            >
              {draftFeedback.msg}
            </p>
          ) : null}

          <div className="flex flex-wrap justify-end gap-2 border-t border-[var(--color-border)] pt-3">
            <Button
              type="button"
              variant="outline"
              onClick={() => {
                setDraftFeedback(null)
                testDraftMutation.mutate()
              }}
              disabled={testDraftMutation.isPending}
            >
              <Send className="h-3.5 w-3.5" />
              {testDraftMutation.isPending
                ? '发送中...'
                : form.type === 'webhook'
                  ? '测试连通'
                  : form.config.simplified === 'true'
                    ? '测试精简通知'
                    : '测试海报通知'}
            </Button>
            <Button type="button" variant="ghost" onClick={() => dlgRef.current?.close()}>
              取消
            </Button>
            <Button type="submit" disabled={saveMutation.isPending}>
              {saveMutation.isPending ? '保存中...' : '保存渠道'}
            </Button>
          </div>
        </form>
      </dialog>
    </div>
  )
}

export function BackupPanel() {
  const qc = useQueryClient()
  const [includeHistory, setIncludeHistory] = useState(false)
  const [selectedFile, setSelectedFile] = useState<File | null>(null)
  const [feedback, setFeedback] = useState<{ ok: boolean; msg: string } | null>(null)

  const infoQuery = useQuery({
    queryKey: ['backup-info'],
    queryFn: () => apiRequest<BackupInfo>('/api/backup/info'),
  })

  const restoreMutation = useMutation({
    mutationFn: async (file: File) => {
      const fd = new FormData()
      fd.append('file', file)
      const res = await fetch('/api/backup/restore', {
        method: 'POST',
        body: fd,
        credentials: 'same-origin',
      })
      const data = (await res.json()) as { message?: string }
      if (!res.ok) {
        throw new Error(data.message || '备份恢复失败')
      }
      return data
    },
    onSuccess: (res) => {
      setSelectedFile(null)
      setFeedback({ ok: true, msg: res.message || '恢复成功' })
      void qc.invalidateQueries()
    },
    onError: (err: Error) => setFeedback({ ok: false, msg: err.message }),
  })

  const deleteSnapshotMutation = useMutation({
    mutationFn: (name: string) =>
      apiRequest(`/api/backup/snapshots/${encodeURIComponent(name)}`, { method: 'DELETE' }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ['backup-info'] }),
  })

  const snapshots = infoQuery.data?.snapshots ?? []

  return (
    <div className="space-y-6">
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2 text-base">
            <ArchiveRestore className="h-4 w-4 text-[var(--color-accent)]" />
            配置与数据备份与恢复
          </CardTitle>
          <CardDescription>
            在线导出整套系统配置与订阅数据（当前数据大小：{formatBytes(infoQuery.data?.dbSizeBytes || 0)}），迁移新设备可直接上传还原
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-5">
          {feedback ? (
            <div
              className={cn(
                'rounded-xl border px-4 py-2.5 text-sm',
                feedback.ok
                  ? 'border-emerald-500/30 bg-emerald-500/10 text-[light-dark(#047857,#6ee7b7)]'
                  : 'border-rose-500/30 bg-rose-500/10 text-[light-dark(#be123c,#fda4af)]',
              )}
            >
              {feedback.msg}
            </div>
          ) : null}

          <div className="rounded-2xl border border-[var(--color-border)] bg-[var(--color-elevated)]/50 p-4 space-y-3">
            <h3 className="text-sm font-semibold">1. 导出 .zip 备份包到浏览器</h3>
            <div className="flex flex-wrap items-center justify-between gap-3">
              <div className="flex items-center gap-3">
                <Switch
                  checked={includeHistory}
                  onCheckedChange={setIncludeHistory}
                  label="包含历史记录"
                />
                <div>
                  <p className="text-sm font-medium">同时备份历史记录表</p>
                  <p className="text-xs text-[var(--color-muted)]">
                    关闭时仅导出系统设置、下载器/AI 配置、Mikan 与影视订阅规则（体积最小）；开启则连同整理历史与 RSS 历史完整打包
                  </p>
                </div>
              </div>
              <a
                href={`/api/backup/download?includeHistory=${includeHistory ? '1' : '0'}`}
                className="inline-flex h-10 items-center gap-2 rounded-xl bg-[var(--color-accent)] px-4 text-sm font-medium text-white hover:opacity-90"
              >
                <Download className="h-4 w-4" />
                生成并下载备份
              </a>
            </div>
          </div>

          <div className="rounded-2xl border border-[var(--color-border)] bg-[var(--color-elevated)]/50 p-4 space-y-3">
            <h3 className="text-sm font-semibold">2. 从 .zip 备份恢复</h3>
            <p className="text-xs text-[var(--color-muted)]">
              上传前自动校验 Zip 路径安全性（防路径穿越）与数据库完整性；执行还原前会在服务器自动保留一份「恢复前快照」防误操作。
            </p>
            <div className="flex flex-wrap items-center gap-3">
              <input
                type="file"
                accept=".zip,application/zip"
                onChange={(e) => setSelectedFile(e.target.files?.[0] ?? null)}
                className="block max-w-sm text-sm file:mr-3 file:rounded-xl file:border file:border-[var(--color-border)] file:bg-[var(--color-surface)] file:px-3 file:py-1.5 file:text-xs file:font-medium"
              />
              <Button
                type="button"
                disabled={!selectedFile || restoreMutation.isPending}
                onClick={() => {
                  if (!selectedFile) return
                  setFeedback(null)
                  restoreMutation.mutate(selectedFile)
                }}
              >
                <Upload className="h-4 w-4" />
                {restoreMutation.isPending ? '校验并恢复中...' : '校验并立即恢复'}
              </Button>
            </div>
          </div>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle className="text-base">服务器恢复前快照（最多自动保留最近 5 份）</CardTitle>
          <CardDescription>目录：{infoQuery.data?.backupDir || '-'}</CardDescription>
        </CardHeader>
        <CardContent>
          {snapshots.length === 0 ? (
            <p className="py-6 text-center text-sm text-[var(--color-muted)]">暂无服务器留存的恢复前快照</p>
          ) : (
            <div className="space-y-2">
              {snapshots.map((snap) => (
                <div
                  key={snap.name}
                  className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-[var(--color-border)] px-3.5 py-2.5 text-sm"
                >
                  <div className="min-w-0">
                    <p className="truncate font-mono text-xs font-medium">{snap.name}</p>
                    <p className="text-xs text-[var(--color-muted)]">
                      {formatBytes(snap.sizeBytes)} · {formatRelativeTime(snap.createdAt)}
                    </p>
                  </div>
                  <div className="flex items-center gap-2">
                    <a
                      href={`/api/backup/snapshots/${encodeURIComponent(snap.name)}`}
                      className="inline-flex h-8 items-center gap-1 rounded-lg border border-[var(--color-border)] px-2.5 text-xs hover:border-[var(--color-accent)]"
                    >
                      <Download className="h-3.5 w-3.5" />
                      下载
                    </a>
                    <Button
                      size="sm"
                      variant="ghost"
                      onClick={() => deleteSnapshotMutation.mutate(snap.name)}
                    >
                      <Trash2 className="h-3.5 w-3.5 text-rose-500" />
                    </Button>
                  </div>
                </div>
              ))}
            </div>
          )}
        </CardContent>
      </Card>
    </div>
  )
}

export function SchedulerPanel() {
  const qc = useQueryClient()
  const [feedback, setFeedback] = useState<{ ok: boolean; msg: string } | null>(null)

  const tasksQuery = useQuery({
    queryKey: ['scheduler-tasks'],
    queryFn: () => apiRequest<{ tasks: SchedulerTask[] }>('/api/scheduler/tasks'),
    refetchInterval: 15_000,
  })

  const runMutation = useMutation({
    mutationFn: (id: string) =>
      apiRequest<{ message: string }>(`/api/scheduler/tasks/${id}/run`, { method: 'POST' }),
    onSuccess: (res) => {
      setFeedback({ ok: true, msg: res.message })
      void qc.invalidateQueries({ queryKey: ['scheduler-tasks'] })
    },
    onError: (err: Error) => setFeedback({ ok: false, msg: err.message }),
  })

  const tasks = tasksQuery.data?.tasks ?? []

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2 text-base">
          <Clock3 className="h-4 w-4 text-[var(--color-accent)]" />
          后台定时任务与手动触发
        </CardTitle>
        <CardDescription>
          查看核心后台调度循环的上次与下次唤醒时间，也可随时点击立即执行一次
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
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

        <div className="space-y-3">
          {tasks.map((task) => (
            <div
              key={task.id}
              className="flex flex-wrap items-center justify-between gap-3 rounded-2xl border border-[var(--color-border)] bg-[var(--color-elevated)]/50 p-4"
            >
              <div className="min-w-0 flex-1 space-y-1">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="font-semibold text-sm">{task.name}</span>
                  <Badge variant="outline">{task.interval}</Badge>
                </div>
                <p className="text-xs text-[var(--color-muted)]">{task.description}</p>
                <div className="flex flex-wrap gap-4 pt-1 text-xs text-[var(--color-muted)]">
                  <span>上次执行：{task.lastRunAt ? formatExactTime(task.lastRunAt) : '尚未触发'}</span>
                  <span>下次检查：{task.nextRunAt ? formatExactTime(task.nextRunAt) : '-'}</span>
                </div>
              </div>
              <Button
                size="sm"
                variant="outline"
                disabled={runMutation.isPending}
                onClick={() => {
                  setFeedback(null)
                  runMutation.mutate(task.id)
                }}
              >
                <Play className="h-3.5 w-3.5" />
                立即运行
              </Button>
            </div>
          ))}
        </div>
      </CardContent>
    </Card>
  )
}
