import { FormEvent, useEffect, useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  AlertTriangle,
  ArchiveRestore,
  Bell,
  Bot,
  Check,
  CheckCircle2,
  Copy,
  Download,
  FolderCog,
  KeyRound,
  Link2,
  Monitor,
  Moon,
  Palette,
  RefreshCw,
  Save,
  Server,
  Shield,
  Sliders,
  Sun,
  Tv,
  Unlink,
} from 'lucide-react'
import {
  AdminMeResponse,
  ApiError,
  AuthentikSettingsResponse,
  DownloaderSettingsResponse,
  HealthResponse,
  MediaServerType,
  MediaSettingsResponse,
  SECRET_UNCHANGED,
  SystemSettingsResponse,
  apiRequest,
} from '@/lib/api'
import { applyScheme, ColorSchemeMode, readStoredScheme, THEME_STORAGE_KEY } from '@/lib/theme'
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
import { AISettingsPanel, TransferSettingsPanel } from '@/components/settings/TransferAndAISettings'
import {
  BackupPanel,
  NotificationsPanel,
} from '@/components/settings/SystemOpsSettings'
import { cn } from '@/lib/utils'

type SettingsTabId =
  | 'basic'
  | 'media'
  | 'downloader'
  | 'transfer'
  | 'ai'
  | 'notify'
  | 'backup'
  | 'security'
  | 'authentik'
  | 'appearance'

const SETTINGS_TABS: { id: SettingsTabId; label: string; icon: typeof Sliders }[] = [
  { id: 'basic', label: '基础设置', icon: Sliders },
  { id: 'media', label: '媒体服务器', icon: Tv },
  { id: 'downloader', label: '下载器', icon: Download },
  { id: 'transfer', label: '整理与分类', icon: FolderCog },
  { id: 'ai', label: 'AI 识别', icon: Bot },
  { id: 'notify', label: '消息通知', icon: Bell },
  { id: 'backup', label: '备份恢复', icon: ArchiveRestore },
  { id: 'security', label: '账号与安全', icon: Shield },
  { id: 'authentik', label: 'Authentik 登录', icon: KeyRound },
  { id: 'appearance', label: '外观与系统', icon: Palette },
]

function normalizeTab(raw: string | null): SettingsTabId {
  if (
    raw === 'media' ||
    raw === 'downloader' ||
    raw === 'transfer' ||
    raw === 'ai' ||
    raw === 'notify' ||
    raw === 'backup' ||
    raw === 'security' ||
    raw === 'authentik' ||
    raw === 'appearance'
  ) {
    return raw
  }
  return 'basic'
}

export function SettingsPage() {
  const [searchParams, setSearchParams] = useSearchParams()
  const activeTab = normalizeTab(searchParams.get('tab'))
  const authError = searchParams.get('auth_error') || ''
  const authNotice = searchParams.get('auth_notice') || ''

  const selectTab = (tab: SettingsTabId) => {
    const next = new URLSearchParams(searchParams)
    next.set('tab', tab)
    next.delete('auth_error')
    next.delete('auth_notice')
    setSearchParams(next, { replace: true })
  }

  return (
    <div className="flex flex-col gap-6">
      <div>
        <h1 className="text-2xl font-bold tracking-tight">系统设置</h1>
        <p className="text-sm text-[var(--color-muted)]">
          单人管理员模式 · 管理基础参数、登录安全、Authentik OIDC 绑定与界面主题
        </p>
      </div>

      {authError ? (
        <div
          role="alert"
          className="flex items-start gap-2.5 rounded-xl border border-rose-500/30 bg-rose-500/10 p-3.5 text-sm text-[light-dark(#be123c,#fda4af)]"
        >
          <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" />
          <span>{authError}</span>
        </div>
      ) : null}

      {authNotice ? (
        <div className="flex items-start gap-2.5 rounded-xl border border-emerald-500/30 bg-emerald-500/10 p-3.5 text-sm text-[light-dark(#047857,#6ee7b7)]">
          <CheckCircle2 className="mt-0.5 h-4 w-4 shrink-0" />
          <span>{authNotice}</span>
        </div>
      ) : null}

      <div
        role="tablist"
        aria-label="系统设置分类"
        className="flex flex-wrap gap-2 rounded-2xl border border-[var(--color-border)] bg-[var(--color-surface)]/70 p-2"
      >
        {SETTINGS_TABS.map((tab) => {
          const Icon = tab.icon
          const selected = activeTab === tab.id
          return (
            <button
              key={tab.id}
              type="button"
              role="tab"
              id={`tab-${tab.id}`}
              aria-selected={selected}
              onClick={() => selectTab(tab.id)}
              className={cn(
                'flex items-center gap-2 rounded-xl border px-3.5 py-2 text-sm font-medium transition-colors cursor-pointer whitespace-nowrap',
                selected
                  ? 'border-[var(--color-accent)] bg-[var(--color-accent)] text-white shadow-sm'
                  : 'border-transparent bg-[var(--color-elevated)]/60 text-[var(--color-muted)] hover:border-[var(--color-border)] hover:text-[var(--color-text)]',
              )}
            >
              <Icon className="h-4 w-4" />
              <span>{tab.label}</span>
            </button>
          )
        })}
      </div>

      <div role="tabpanel" aria-labelledby={`tab-${activeTab}`} className="focus:outline-none">
        {activeTab === 'basic' ? <BasicSettingsPanel /> : null}
        {activeTab === 'media' ? <MediaSettingsPanel /> : null}
        {activeTab === 'downloader' ? <DownloaderSettingsPanel /> : null}
        {activeTab === 'transfer' ? <TransferSettingsPanel /> : null}
        {activeTab === 'ai' ? <AISettingsPanel /> : null}
        {activeTab === 'notify' ? <NotificationsPanel /> : null}
        {activeTab === 'backup' ? <BackupPanel /> : null}
        {activeTab === 'security' ? <SecuritySettingsPanel /> : null}
        {activeTab === 'authentik' ? <AuthentikSettingsPanel /> : null}
        {activeTab === 'appearance' ? <AppearanceSettingsPanel /> : null}
      </div>
    </div>
  )
}

function BasicSettingsPanel() {
  const queryClient = useQueryClient()
  const systemQuery = useQuery({
    queryKey: ['settings-system'],
    queryFn: () => apiRequest<SystemSettingsResponse>('/api/settings/system'),
  })

  const [siteTitle, setSiteTitle] = useState('Nastool Remake')
  const [tmdbKey, setTmdbKey] = useState('')
  const [httpProxy, setHttpProxy] = useState('')
  const [logLevel, setLogLevel] = useState('info')
  const [webPort, setWebPort] = useState('3000')
  const [feedback, setFeedback] = useState<{ ok: boolean; msg: string } | null>(null)

  useEffect(() => {
    if (systemQuery.data) {
      setSiteTitle(systemQuery.data.siteTitle)
      setTmdbKey(systemQuery.data.hasTmdbKey ? SECRET_UNCHANGED : '')
      setHttpProxy(systemQuery.data.httpProxy)
      setLogLevel(systemQuery.data.logLevel || 'info')
      setWebPort(String(systemQuery.data.webPort || systemQuery.data.port || '3000'))
    }
  }, [systemQuery.data])

  const saveMutation = useMutation({
    mutationFn: () =>
      apiRequest<{ ok: boolean; message: string }>('/api/settings/system', {
        method: 'PUT',
        body: JSON.stringify({
          siteTitle,
          tmdbKey,
          httpProxy,
          logLevel,
          webPort: Number.parseInt(webPort, 10) || 3000,
        }),
      }),
    onSuccess: async (res) => {
      setFeedback({ ok: true, msg: res.message || '基础设置已保存' })
      await queryClient.invalidateQueries({ queryKey: ['settings-system'] })
    },
    onError: (err) => {
      setFeedback({ ok: false, msg: err instanceof ApiError ? err.message : '保存失败' })
    },
  })

  const onSubmit = (e: FormEvent) => {
    e.preventDefault()
    setFeedback(null)
    saveMutation.mutate()
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>基础设置</CardTitle>
        <CardDescription>配置站点名称、TMDB API Key、外网代理与日志级别</CardDescription>
      </CardHeader>
      <CardContent>
        <form onSubmit={onSubmit} className="flex max-w-2xl flex-col gap-4">
          <div className="flex flex-col gap-1.5">
            <label htmlFor="sys-title" className="text-sm font-medium">
              站点名称
            </label>
            <Input
              id="sys-title"
              value={siteTitle}
              onChange={(e) => setSiteTitle(e.target.value)}
              placeholder="Nastool Remake"
            />
          </div>

          <div className="flex flex-col gap-1.5">
            <label htmlFor="sys-tmdb" className="text-sm font-medium">
              TMDB API Key（可选）
            </label>
            <Input
              id="sys-tmdb"
              type="password"
              value={tmdbKey === SECRET_UNCHANGED ? '' : tmdbKey}
              onChange={(e) => setTmdbKey(e.target.value)}
              placeholder={
                systemQuery.data?.hasTmdbKey
                  ? '已保存（留空保持不变，输入新值则覆盖）'
                  : '后续 Phase 3/4 媒体刮削与探索使用'
              }
            />
            {systemQuery.data?.hasTmdbKey && tmdbKey !== SECRET_UNCHANGED && tmdbKey === '' ? (
              <div className="flex items-center justify-between text-xs text-[var(--color-muted)]">
                <span>留空保存将清空当前已保存的 TMDB Key</span>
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

          <div className="flex flex-col gap-1.5">
            <label htmlFor="sys-proxy" className="text-sm font-medium">
              HTTP / SOCKS5 代理地址（可选）
            </label>
            <Input
              id="sys-proxy"
              value={httpProxy}
              onChange={(e) => setHttpProxy(e.target.value)}
              placeholder="例如 http://127.0.0.1:7890"
              spellCheck={false}
            />
          </div>

          <div className="grid gap-4 sm:grid-cols-2">
            <div className="flex flex-col gap-1.5">
              <label htmlFor="sys-port" className="text-sm font-medium">
                WEB 服务端口
              </label>
              <Input
                id="sys-port"
                type="number"
                min={1}
                max={65535}
                value={webPort}
                onChange={(e) => setWebPort(e.target.value)}
                placeholder="3000"
              />
              <p className="text-xs text-[var(--color-muted)]">
                当前运行端口：{systemQuery.data?.port || '3000'}（修改后重启服务或容器生效）
              </p>
            </div>
            <div className="flex flex-col gap-1.5">
              <label htmlFor="sys-loglevel" className="text-sm font-medium">
                日志级别
              </label>
              <select
                id="sys-loglevel"
                value={logLevel}
                onChange={(e) => setLogLevel(e.target.value)}
                className="flex h-10 w-full rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/80 px-3 text-sm text-[var(--color-text)] focus-visible:outline-2 focus-visible:outline-[var(--color-accent)]"
              >
                <option value="info">Info（标准）</option>
                <option value="debug">Debug（排错详细日志）</option>
                <option value="warn">Warn（仅告警与错误）</option>
              </select>
            </div>
          </div>

          {systemQuery.data ? (
            <div className="grid gap-2 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/50 p-3 text-xs text-[var(--color-muted)] sm:grid-cols-3">
              <div>
                数据目录：<span className="font-mono">{systemQuery.data.dataDir}</span>
              </div>
              <div>
                服务端口：<span className="font-mono">{systemQuery.data.port}</span>
              </div>
              <div>
                本地登录：
                <span className="font-mono">
                  {systemQuery.data.disableLocal ? '已环境变量禁用' : '已开启'}
                </span>
              </div>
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

          <div>
            <Button type="submit" disabled={saveMutation.isPending}>
              <Save className="h-4 w-4" />
              {saveMutation.isPending ? '保存中...' : '保存基础设置'}
            </Button>
          </div>
        </form>
      </CardContent>
    </Card>
  )
}

function SecuritySettingsPanel() {
  const queryClient = useQueryClient()
  const meQuery = useQuery({
    queryKey: ['auth-me'],
    queryFn: () => apiRequest<AdminMeResponse>('/api/auth/me'),
  })

  const [currentPassword, setCurrentPassword] = useState('')
  const [newUsername, setNewUsername] = useState('')
  const [newPassword, setNewPassword] = useState('')
  const [credFeedback, setCredFeedback] = useState<{ ok: boolean; msg: string } | null>(null)
  const [copiedKey, setCopiedKey] = useState(false)

  useEffect(() => {
    if (meQuery.data) {
      setNewUsername(meQuery.data.username)
    }
  }, [meQuery.data])

  const updateCredsMutation = useMutation({
    mutationFn: () =>
      apiRequest<{ ok: boolean; message: string }>('/api/auth/password', {
        method: 'POST',
        body: JSON.stringify({
          currentPassword,
          newUsername,
          newPassword,
        }),
      }),
    onSuccess: async (res) => {
      setCurrentPassword('')
      setNewPassword('')
      setCredFeedback({ ok: true, msg: res.message || '账号密码已更新' })
      await queryClient.invalidateQueries({ queryKey: ['auth-me'] })
      await queryClient.invalidateQueries({ queryKey: ['auth-status'] })
    },
    onError: (err) => {
      setCredFeedback({ ok: false, msg: err instanceof ApiError ? err.message : '修改失败' })
    },
  })

  const regenKeyMutation = useMutation({
    mutationFn: () =>
      apiRequest<{ apiKey: string; message: string }>('/api/auth/apikey/regenerate', {
        method: 'POST',
      }),
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: ['auth-me'] })
    },
  })

  const handleCopyKey = async () => {
    if (!meQuery.data?.apiKey) return
    await navigator.clipboard.writeText(meQuery.data.apiKey)
    setCopiedKey(true)
    setTimeout(() => setCopiedKey(false), 1800)
  }

  return (
    <div className="grid gap-4 lg:grid-cols-2">
      <Card>
        <CardHeader>
          <CardTitle>修改管理员账号与密码</CardTitle>
          <CardDescription>单管理员系统，修改时需验证当前密码</CardDescription>
        </CardHeader>
        <CardContent>
          <form
            onSubmit={(e) => {
              e.preventDefault()
              setCredFeedback(null)
              updateCredsMutation.mutate()
            }}
            className="flex flex-col gap-4"
          >
            <div className="flex flex-col gap-1.5">
              <label htmlFor="sec-username" className="text-sm font-medium">
                管理员用户名
              </label>
              <Input
                id="sec-username"
                autoComplete="username"
                spellCheck={false}
                value={newUsername}
                onChange={(e) => setNewUsername(e.target.value)}
                required
              />
            </div>

            <div className="flex flex-col gap-1.5">
              <label htmlFor="sec-current-pass" className="text-sm font-medium">
                当前密码
              </label>
              <Input
                id="sec-current-pass"
                type="password"
                autoComplete="current-password"
                value={currentPassword}
                onChange={(e) => setCurrentPassword(e.target.value)}
                required
              />
            </div>

            <div className="flex flex-col gap-1.5">
              <label htmlFor="sec-new-pass" className="text-sm font-medium">
                新密码（不改密码请留空）
              </label>
              <Input
                id="sec-new-pass"
                type="password"
                autoComplete="new-password"
                value={newPassword}
                onChange={(e) => setNewPassword(e.target.value)}
                placeholder="至少 6 位"
              />
            </div>

            {credFeedback ? (
              <p
                className={cn(
                  'text-sm',
                  credFeedback.ok
                    ? 'text-[light-dark(#047857,#6ee7b7)]'
                    : 'text-[light-dark(#be123c,#fda4af)]',
                )}
              >
                {credFeedback.msg}
              </p>
            ) : null}

            <div>
              <Button type="submit" disabled={updateCredsMutation.isPending}>
                <Save className="h-4 w-4" />
                {updateCredsMutation.isPending ? '更新中...' : '保存账密修改'}
              </Button>
            </div>
          </form>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>API Key（油猴脚本与 Webhook 鉴权）</CardTitle>
          <CardDescription>
            后续 Mikan 油猴脚本推送和第三方 Webhook 将使用此密钥校验身份
          </CardDescription>
        </CardHeader>
        <CardContent className="flex flex-col gap-4">
          <div className="flex items-center gap-2">
            <Input
              readOnly
              value={meQuery.data?.apiKey || '读取中...'}
              className="font-mono text-xs"
              aria-label="API Key"
            />
            <Button variant="outline" size="icon" onClick={handleCopyKey} title="复制 API Key">
              {copiedKey ? <Check className="h-4 w-4 text-emerald-500" /> : <Copy className="h-4 w-4" />}
            </Button>
          </div>
          <div className="flex items-center justify-between gap-3">
            <p className="text-xs text-[var(--color-muted)]">
              重新生成后，已配置的油猴脚本需同步替换新密钥。
            </p>
            <Button
              variant="outline"
              size="sm"
              onClick={() => regenKeyMutation.mutate()}
              disabled={regenKeyMutation.isPending}
            >
              <RefreshCw
                className={`h-3.5 w-3.5 ${regenKeyMutation.isPending ? 'animate-spin' : ''}`}
              />
              重新生成
            </Button>
          </div>
        </CardContent>
      </Card>
    </div>
  )
}

function AuthentikSettingsPanel() {
  const queryClient = useQueryClient()
  const akQuery = useQuery({
    queryKey: ['settings-authentik'],
    queryFn: () => apiRequest<AuthentikSettingsResponse>('/api/settings/authentik'),
  })

  const [enable, setEnable] = useState(false)
  const [issuer, setIssuer] = useState('')
  const [clientId, setClientId] = useState('')
  const [clientSecret, setClientSecret] = useState('')
  const [buttonText, setButtonText] = useState('使用 Authentik 登录')
  const [insecureSkipVerify, setInsecureSkipVerify] = useState(false)
  const [copiedCallback, setCopiedCallback] = useState(false)
  const [feedback, setFeedback] = useState<{ ok: boolean; msg: string } | null>(null)

  useEffect(() => {
    if (akQuery.data?.config) {
      const c = akQuery.data.config
      setEnable(c.enable)
      setIssuer(c.issuer)
      setClientId(c.clientId)
      setClientSecret(c.hasClientSecret ? SECRET_UNCHANGED : '')
      setButtonText(c.buttonText || '使用 Authentik 登录')
      setInsecureSkipVerify(c.insecureSkipVerify)
    }
  }, [akQuery.data])

  const payload = () => ({
    enable,
    issuer,
    clientId,
    clientSecret,
    buttonText,
    insecureSkipVerify,
  })

  const saveMutation = useMutation({
    mutationFn: () =>
      apiRequest<{ ok: boolean; message: string }>('/api/settings/authentik', {
        method: 'PUT',
        body: JSON.stringify(payload()),
      }),
    onSuccess: async (res) => {
      setFeedback({ ok: true, msg: res.message || 'Authentik 配置已保存' })
      await queryClient.invalidateQueries({ queryKey: ['settings-authentik'] })
      await queryClient.invalidateQueries({ queryKey: ['auth-status'] })
    },
    onError: (err) => {
      setFeedback({ ok: false, msg: err instanceof ApiError ? err.message : '保存失败' })
    },
  })

  const testMutation = useMutation({
    mutationFn: () =>
      apiRequest<{ ok: boolean; message: string }>('/api/settings/authentik/test', {
        method: 'POST',
        body: JSON.stringify(payload()),
      }),
    onSuccess: (res) => {
      setFeedback({ ok: true, msg: res.message })
    },
    onError: (err) => {
      setFeedback({ ok: false, msg: err instanceof ApiError ? err.message : '测试失败' })
    },
  })

  const unbindMutation = useMutation({
    mutationFn: () =>
      apiRequest<{ ok: boolean; message: string }>('/api/settings/authentik/unbind', {
        method: 'POST',
      }),
    onSuccess: async (res) => {
      setFeedback({ ok: true, msg: res.message })
      await queryClient.invalidateQueries({ queryKey: ['settings-authentik'] })
    },
    onError: (err) => {
      setFeedback({ ok: false, msg: err instanceof ApiError ? err.message : '解绑失败' })
    },
  })

  const copyCallback = async () => {
    if (!akQuery.data?.callbackUrl) return
    await navigator.clipboard.writeText(akQuery.data.callbackUrl)
    setCopiedCallback(true)
    setTimeout(() => setCopiedCallback(false), 1800)
  }

  const binding = akQuery.data?.binding

  return (
    <div className="grid gap-4 lg:grid-cols-5">
      <Card className="lg:col-span-3">
        <CardHeader>
          <CardTitle>Authentik OIDC 配置</CardTitle>
          <CardDescription>
            请在 Authentik 创建 OAuth2/OIDC Provider，并将下方回调地址填到 Redirect URIs 中
          </CardDescription>
        </CardHeader>
        <CardContent>
          <form
            onSubmit={(e) => {
              e.preventDefault()
              setFeedback(null)
              saveMutation.mutate()
            }}
            className="flex flex-col gap-4"
          >
            <div className="flex flex-col gap-1.5">
              <span className="text-sm font-medium">回调地址（Callback / Redirect URI）</span>
              <div className="flex items-center gap-2">
                <Input
                  readOnly
                  value={akQuery.data?.callbackUrl || ''}
                  className="font-mono text-xs"
                  aria-label="Authentik 回调地址"
                />
                <Button type="button" variant="outline" size="icon" onClick={copyCallback}>
                  {copiedCallback ? (
                    <Check className="h-4 w-4 text-emerald-500" />
                  ) : (
                    <Copy className="h-4 w-4" />
                  )}
                </Button>
              </div>
            </div>

            <div className="flex items-center justify-between rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/50 px-3.5 py-2.5">
              <div>
                <p className="text-sm font-medium">启用 Authentik 登录</p>
                <p className="text-xs text-[var(--color-muted)]">开启后登录页会显示 Authentik 按钮</p>
              </div>
              <Switch checked={enable} onCheckedChange={setEnable} label="启用 Authentik 登录" />
            </div>

            <div className="flex flex-col gap-1.5">
              <label htmlFor="ak-issuer" className="text-sm font-medium">
                Issuer / Discovery 地址
              </label>
              <Input
                id="ak-issuer"
                value={issuer}
                onChange={(e) => setIssuer(e.target.value)}
                placeholder="例如 https://auth.example.com/application/o/nastool/"
                spellCheck={false}
              />
            </div>

            <div className="grid gap-4 sm:grid-cols-2">
              <div className="flex flex-col gap-1.5">
                <label htmlFor="ak-client-id" className="text-sm font-medium">
                  Client ID
                </label>
                <Input
                  id="ak-client-id"
                  value={clientId}
                  onChange={(e) => setClientId(e.target.value)}
                  spellCheck={false}
                />
              </div>

              <div className="flex flex-col gap-1.5">
                <label htmlFor="ak-client-secret" className="text-sm font-medium">
                  Client Secret（可选）
                </label>
                <Input
                  id="ak-client-secret"
                  type="password"
                  value={clientSecret === SECRET_UNCHANGED ? '' : clientSecret}
                  onChange={(e) => setClientSecret(e.target.value)}
                  placeholder={
                    akQuery.data?.config.hasClientSecret ? '已保存（留空不修改）' : 'Public 客户端可留空'
                  }
                />
              </div>
            </div>

            <div className="flex flex-col gap-1.5">
              <label htmlFor="ak-btn-text" className="text-sm font-medium">
                登录按钮文案
              </label>
              <Input
                id="ak-btn-text"
                value={buttonText}
                onChange={(e) => setButtonText(e.target.value)}
                placeholder="使用 Authentik 登录"
              />
            </div>

            <div className="flex items-center justify-between rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/50 px-3.5 py-2.5">
              <div>
                <p className="text-sm font-medium">跳过 HTTPS 自签名证书校验</p>
                <p className="text-xs text-[var(--color-muted)]">仅内网使用自签名证书时开启</p>
              </div>
              <Switch
                checked={insecureSkipVerify}
                onCheckedChange={setInsecureSkipVerify}
                label="跳过 HTTPS 证书校验"
              />
            </div>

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
                {testMutation.isPending ? '测试中...' : '测试连通性'}
              </Button>
              <Button type="submit" disabled={saveMutation.isPending}>
                <Save className="h-4 w-4" />
                {saveMutation.isPending ? '保存中...' : '保存配置'}
              </Button>
            </div>
          </form>
        </CardContent>
      </Card>

      <div className="flex flex-col gap-4 lg:col-span-2">
        <Card>
          <CardHeader>
            <CardTitle className="flex items-center justify-between gap-2">
              <span>当前账号绑定状态</span>
              <Badge variant={binding ? 'success' : 'warning'}>
                {binding ? '已绑定' : '未绑定'}
              </Badge>
            </CardTitle>
            <CardDescription>
              仅本人绑定的 Authentik 唯一标识（sub）可登录，他人即使在 Authentik 中存在也无法进入。
            </CardDescription>
          </CardHeader>
          <CardContent className="flex flex-col gap-4">
            {binding ? (
              <div className="flex flex-col gap-2 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/60 p-3.5 text-sm">
                <div className="flex justify-between gap-2">
                  <span className="text-[var(--color-muted)]">用户名</span>
                  <span className="font-medium">{binding.username}</span>
                </div>
                {binding.email ? (
                  <div className="flex justify-between gap-2">
                    <span className="text-[var(--color-muted)]">邮箱</span>
                    <span className="font-mono text-xs">{binding.email}</span>
                  </div>
                ) : null}
                <div className="flex justify-between gap-2">
                  <span className="text-[var(--color-muted)]">唯一标识 (sub)</span>
                  <span className="max-w-[180px] truncate font-mono text-xs" title={binding.sub}>
                    {binding.sub}
                  </span>
                </div>
                <div className="flex justify-between gap-2">
                  <span className="text-[var(--color-muted)]">绑定时间</span>
                  <span className="font-mono text-xs">{binding.boundAt}</span>
                </div>
              </div>
            ) : (
              <p className="text-sm text-[var(--color-muted)]">
                先在左侧填好 Issuer 和 Client ID 并点击「保存配置」，然后点击下方按钮完成本人账号授权绑定。
              </p>
            )}

            <div className="flex flex-wrap gap-2">
              <a
                href="/api/auth/authentik/bind"
                className="inline-flex h-9 items-center justify-center gap-2 rounded-xl bg-[var(--color-accent)] px-4 text-sm font-medium text-white shadow-sm hover:opacity-90"
              >
                <Link2 className="h-4 w-4" />
                {binding ? '重新绑定 Authentik' : '绑定我的 Authentik 账号'}
              </a>
              {binding ? (
                <Button
                  variant="outline"
                  onClick={() => unbindMutation.mutate()}
                  disabled={unbindMutation.isPending}
                >
                  <Unlink className="h-4 w-4" />
                  解绑
                </Button>
              ) : null}
            </div>
          </CardContent>
        </Card>

        <Card>
          <CardHeader className="pb-2">
            <CardTitle className="flex items-center justify-between text-sm">
              <span>仅 Authentik 登录开关</span>
              <Badge variant={akQuery.data?.disableLocalLogin ? 'success' : 'outline'}>
                {akQuery.data?.disableLocalLogin ? '已强制开启' : '未开启'}
              </Badge>
            </CardTitle>
          </CardHeader>
          <CardContent className="text-xs leading-relaxed text-[var(--color-muted)]">
            为避免在页面误关闭本地登录后把自己锁在门外，此开关由{' '}
            <code className="font-mono">docker-compose.yml</code> 中的环境变量{' '}
            <code className="font-mono">DISABLE_LOCAL_LOGIN=true</code> 控制。建议先在这里绑定并测试 Authentik 登录成功后，再去容器配置里打开。
          </CardContent>
        </Card>
      </div>
    </div>
  )
}

function AppearanceSettingsPanel() {
  const [scheme, setScheme] = useState<ColorSchemeMode>(readStoredScheme)

  useEffect(() => {
    const onStorage = (e: StorageEvent) => {
      if (e.key === THEME_STORAGE_KEY) {
        const next = readStoredScheme()
        setScheme(next)
        applyScheme(next)
      }
    }
    window.addEventListener('storage', onStorage)
    return () => window.removeEventListener('storage', onStorage)
  }, [])

  const updateScheme = (next: ColorSchemeMode) => {
    setScheme(next)
    applyScheme(next)
  }

  const healthQuery = useQuery({
    queryKey: ['health'],
    queryFn: () => apiRequest<HealthResponse>('/api/health'),
  })

  return (
    <div className="grid gap-4 md:grid-cols-2">
      <Card>
        <CardHeader>
          <CardTitle>主题外观</CardTitle>
          <CardDescription>默认跟随浏览器/系统偏好，也可手动固定为深色或浅色</CardDescription>
        </CardHeader>
        <CardContent className="flex flex-wrap gap-2">
          <Button
            variant={scheme === 'system' ? 'default' : 'outline'}
            onClick={() => updateScheme('system')}
          >
            <Monitor className="h-4 w-4" />
            跟随系统
          </Button>
          <Button
            variant={scheme === 'light' ? 'default' : 'outline'}
            onClick={() => updateScheme('light')}
          >
            <Sun className="h-4 w-4" />
            浅色模式
          </Button>
          <Button
            variant={scheme === 'dark' ? 'default' : 'outline'}
            onClick={() => updateScheme('dark')}
          >
            <Moon className="h-4 w-4" />
            深色模式
          </Button>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <Server className="h-4 w-4 text-[var(--color-accent)]" />
            运行信息
          </CardTitle>
        </CardHeader>
        <CardContent className="flex flex-col gap-2 text-sm">
          <div className="flex justify-between">
            <span className="text-[var(--color-muted)]">程序版本</span>
            <span className="font-mono">{healthQuery.data?.version || '-'}</span>
          </div>
          <div className="flex justify-between">
            <span className="text-[var(--color-muted)]">Go 运行时</span>
            <span className="font-mono">{healthQuery.data?.goVersion || '-'}</span>
          </div>
          <div className="flex justify-between">
            <span className="text-[var(--color-muted)]">数据库引擎</span>
            <span className="font-mono">SQLite (WAL, Pure Go)</span>
          </div>
        </CardContent>
      </Card>
    </div>
  )
}

function MediaSettingsPanel() {
  const queryClient = useQueryClient()
  const mediaQuery = useQuery({
    queryKey: ['settings-media'],
    queryFn: () => apiRequest<MediaSettingsResponse>('/api/settings/media'),
  })

  const [type, setType] = useState<MediaServerType>('emby')
  const [enable, setEnable] = useState(false)
  const [host, setHost] = useState('')
  const [playHost, setPlayHost] = useState('')
  const [apiKey, setApiKey] = useState('')
  const [username, setUsername] = useState('')
  const [insecureSkipVerify, setInsecureSkipVerify] = useState(false)
  const [copiedWebhook, setCopiedWebhook] = useState(false)
  const [feedback, setFeedback] = useState<{ ok: boolean; msg: string } | null>(null)

  useEffect(() => {
    if (mediaQuery.data?.config) {
      const c = mediaQuery.data.config
      setType(c.type)
      setEnable(c.enable)
      setHost(c.host)
      setPlayHost(c.playHost)
      setApiKey(c.hasApiKey ? SECRET_UNCHANGED : '')
      setUsername(c.username)
      setInsecureSkipVerify(c.insecureSkipVerify)
    }
  }, [mediaQuery.data])

  const payload = () => ({
    type,
    enable,
    host,
    playHost,
    apiKey,
    username,
    insecureSkipVerify,
  })

  const saveMutation = useMutation({
    mutationFn: () =>
      apiRequest<{ ok: boolean; message: string }>('/api/settings/media', {
        method: 'PUT',
        body: JSON.stringify(payload()),
      }),
    onSuccess: async (res) => {
      setFeedback({ ok: true, msg: res.message || '媒体服务器配置已保存' })
      await queryClient.invalidateQueries({ queryKey: ['settings-media'] })
      await queryClient.invalidateQueries({ queryKey: ['media-dashboard'] })
    },
    onError: (err) => {
      setFeedback({ ok: false, msg: err instanceof ApiError ? err.message : '保存失败' })
    },
  })

  const testMutation = useMutation({
    mutationFn: () =>
      apiRequest<{ ok: boolean; message: string }>('/api/settings/media/test', {
        method: 'POST',
        body: JSON.stringify(payload()),
      }),
    onSuccess: (res) => {
      setFeedback({ ok: true, msg: res.message })
    },
    onError: (err) => {
      setFeedback({ ok: false, msg: err instanceof ApiError ? err.message : '连接测试失败' })
    },
  })

  const copyWebhook = async () => {
    if (!mediaQuery.data?.webhookUrl) return
    await navigator.clipboard.writeText(mediaQuery.data.webhookUrl)
    setCopiedWebhook(true)
    setTimeout(() => setCopiedWebhook(false), 1800)
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>Emby / Jellyfin 媒体服务器</CardTitle>
        <CardDescription>
          连接后首页将展示媒体库、正在观看与最新入库，海报通过内置内存缓存中转不写入磁盘
        </CardDescription>
      </CardHeader>
      <CardContent>
        <form
          onSubmit={(e) => {
            e.preventDefault()
            setFeedback(null)
            saveMutation.mutate()
          }}
          className="flex max-w-2xl flex-col gap-4"
        >
          <div className="flex items-center justify-between rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/50 px-3.5 py-2.5">
            <div>
              <p className="text-sm font-medium">启用媒体服务器联动</p>
              <p className="text-xs text-[var(--color-muted)]">关闭后首页不请求媒体库且不报错</p>
            </div>
            <Switch checked={enable} onCheckedChange={setEnable} label="启用媒体服务器联动" />
          </div>

          <div className="grid gap-4 sm:grid-cols-2">
            <div className="flex flex-col gap-1.5">
              <label htmlFor="media-type" className="text-sm font-medium">
                服务器类型
              </label>
              <select
                id="media-type"
                value={type}
                onChange={(e) => setType(e.target.value as MediaServerType)}
                className="flex h-10 w-full rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/80 px-3 text-sm text-[var(--color-text)] focus-visible:outline-2 focus-visible:outline-[var(--color-accent)]"
              >
                <option value="emby">Emby</option>
                <option value="jellyfin">Jellyfin</option>
              </select>
            </div>

            <div className="flex flex-col gap-1.5">
              <label htmlFor="media-user" className="text-sm font-medium">
                指定用户名（可选）
              </label>
              <Input
                id="media-user"
                value={username}
                onChange={(e) => setUsername(e.target.value)}
                placeholder="留空则自动选取管理员账号"
                spellCheck={false}
              />
            </div>
          </div>

          <div className="flex flex-col gap-1.5">
            <label htmlFor="media-host" className="text-sm font-medium">
              服务器地址
            </label>
            <Input
              id="media-host"
              value={host}
              onChange={(e) => setHost(e.target.value)}
              placeholder="例如 http://192.168.0.10:8096"
              spellCheck={false}
            />
          </div>

          <div className="flex flex-col gap-1.5">
            <label htmlFor="media-play-host" className="text-sm font-medium">
              外部播放跳转地址（可选）
            </label>
            <Input
              id="media-play-host"
              value={playHost}
              onChange={(e) => setPlayHost(e.target.value)}
              placeholder="外网反代域名（留空则与上方内网地址相同）"
              spellCheck={false}
            />
          </div>

          <div className="flex flex-col gap-1.5">
            <label htmlFor="media-apikey" className="text-sm font-medium">
              API Key
            </label>
            <Input
              id="media-apikey"
              type="password"
              value={apiKey === SECRET_UNCHANGED ? '' : apiKey}
              onChange={(e) => setApiKey(e.target.value)}
              placeholder={
                mediaQuery.data?.config.hasApiKey
                  ? '已保存（留空不修改，输入新值则覆盖）'
                  : '在 Emby / Jellyfin 控制台「API 密钥」生成'
              }
            />
          </div>

          <div className="flex items-center justify-between rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/50 px-3.5 py-2.5">
            <div>
              <p className="text-sm font-medium">跳过 HTTPS 自签名证书校验</p>
              <p className="text-xs text-[var(--color-muted)]">仅内网使用自签名 HTTPS 时开启</p>
            </div>
            <Switch
              checked={insecureSkipVerify}
              onCheckedChange={setInsecureSkipVerify}
              label="跳过媒体服务器证书校验"
            />
          </div>

          <div className="flex flex-col gap-1.5">
            <span className="text-sm font-medium">Webhook 接收地址（将 &lt;你的API_Key&gt; 替换为安全页密钥）</span>
            <div className="flex items-center gap-2">
              <Input readOnly value={mediaQuery.data?.webhookUrl || ''} className="font-mono text-xs" />
              <Button type="button" variant="outline" size="icon" onClick={copyWebhook}>
                {copiedWebhook ? <Check className="h-4 w-4 text-emerald-500" /> : <Copy className="h-4 w-4" />}
              </Button>
            </div>
          </div>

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
              {testMutation.isPending ? '测试中...' : '测试连通'}
            </Button>
            <Button type="submit" disabled={saveMutation.isPending}>
              <Save className="h-4 w-4" />
              {saveMutation.isPending ? '保存中...' : '保存配置'}
            </Button>
          </div>
        </form>
      </CardContent>
    </Card>
  )
}

function DownloaderSettingsPanel() {
  const queryClient = useQueryClient()
  const dlQuery = useQuery({
    queryKey: ['settings-downloader'],
    queryFn: () => apiRequest<DownloaderSettingsResponse>('/api/settings/downloader'),
  })

  const [enable, setEnable] = useState(false)
  const [host, setHost] = useState('')
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [insecureSkipVerify, setInsecureSkipVerify] = useState(false)
  const [defaultSavePath, setDefaultSavePath] = useState('')
  const [defaultCategory, setDefaultCategory] = useState('')
  const [defaultTags, setDefaultTags] = useState('')
  const [paused, setPaused] = useState(false)
  const [feedback, setFeedback] = useState<{ ok: boolean; msg: string } | null>(null)

  useEffect(() => {
    if (dlQuery.data?.config) {
      const c = dlQuery.data.config
      setEnable(c.enable)
      setHost(c.host)
      setUsername(c.username)
      setPassword(c.hasPassword ? SECRET_UNCHANGED : '')
      setInsecureSkipVerify(c.insecureSkipVerify)
      setDefaultSavePath(c.defaultSavePath)
      setDefaultCategory(c.defaultCategory)
      setDefaultTags(c.defaultTags)
      setPaused(c.paused)
    }
  }, [dlQuery.data])

  const payload = () => ({
    type: 'qbittorrent' as const,
    enable,
    host,
    username,
    password,
    insecureSkipVerify,
    defaultSavePath,
    defaultCategory,
    defaultTags,
    paused,
  })

  const saveMutation = useMutation({
    mutationFn: () =>
      apiRequest<{ ok: boolean; message: string }>('/api/settings/downloader', {
        method: 'PUT',
        body: JSON.stringify(payload()),
      }),
    onSuccess: async (res) => {
      setFeedback({ ok: true, msg: res.message || '下载器配置已保存' })
      await queryClient.invalidateQueries({ queryKey: ['settings-downloader'] })
      await queryClient.invalidateQueries({ queryKey: ['downloader-overview'] })
    },
    onError: (err) => {
      setFeedback({ ok: false, msg: err instanceof ApiError ? err.message : '保存失败' })
    },
  })

  const testMutation = useMutation({
    mutationFn: () =>
      apiRequest<{ ok: boolean; message: string }>('/api/settings/downloader/test', {
        method: 'POST',
        body: JSON.stringify(payload()),
      }),
    onSuccess: async (res) => {
      setFeedback({ ok: true, msg: res.message })
      await queryClient.invalidateQueries({ queryKey: ['downloader-overview'] })
    },
    onError: (err) => {
      setFeedback({ ok: false, msg: err instanceof ApiError ? err.message : '连接测试失败' })
    },
  })

  return (
    <Card>
      <CardHeader>
        <CardTitle>qBittorrent 下载器配置</CardTitle>
        <CardDescription>
          支持 qBittorrent v4 与 v5；断线自动进入 15 分钟冷却，测试连通成功后立即解除冷却
        </CardDescription>
      </CardHeader>
      <CardContent>
        <form
          onSubmit={(e) => {
            e.preventDefault()
            setFeedback(null)
            saveMutation.mutate()
          }}
          className="flex max-w-2xl flex-col gap-4"
        >
          <div className="flex items-center justify-between rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/50 px-3.5 py-2.5">
            <div>
              <p className="text-sm font-medium">启用 qBittorrent 下载器</p>
              <p className="text-xs text-[var(--color-muted)]">开启后首页展示实时速率并接收追番推送</p>
            </div>
            <Switch checked={enable} onCheckedChange={setEnable} label="启用 qBittorrent 下载器" />
          </div>

          <div className="flex flex-col gap-1.5">
            <label htmlFor="qb-host" className="text-sm font-medium">
              WebUI 地址
            </label>
            <Input
              id="qb-host"
              value={host}
              onChange={(e) => setHost(e.target.value)}
              placeholder="例如 http://192.168.0.10:8080"
              spellCheck={false}
            />
          </div>

          <div className="grid gap-4 sm:grid-cols-2">
            <div className="flex flex-col gap-1.5">
              <label htmlFor="qb-user" className="text-sm font-medium">
                用户名
              </label>
              <Input
                id="qb-user"
                value={username}
                onChange={(e) => setUsername(e.target.value)}
                spellCheck={false}
              />
            </div>

            <div className="flex flex-col gap-1.5">
              <label htmlFor="qb-pass" className="text-sm font-medium">
                密码
              </label>
              <Input
                id="qb-pass"
                type="password"
                value={password === SECRET_UNCHANGED ? '' : password}
                onChange={(e) => setPassword(e.target.value)}
                placeholder={dlQuery.data?.config.hasPassword ? '已保存（留空不修改）' : '请输入 WebUI 密码'}
              />
            </div>
          </div>

          <div className="grid gap-4 sm:grid-cols-3">
            <div className="flex flex-col gap-1.5">
              <label htmlFor="qb-savepath" className="text-sm font-medium">
                默认保存目录（可选）
              </label>
              <Input
                id="qb-savepath"
                value={defaultSavePath}
                onChange={(e) => setDefaultSavePath(e.target.value)}
                placeholder="/downloads"
              />
            </div>
            <div className="flex flex-col gap-1.5">
              <label htmlFor="qb-category" className="text-sm font-medium">
                默认分类（可选）
              </label>
              <Input
                id="qb-category"
                value={defaultCategory}
                onChange={(e) => setDefaultCategory(e.target.value)}
                placeholder="anime"
              />
            </div>
            <div className="flex flex-col gap-1.5">
              <label htmlFor="qb-tags" className="text-sm font-medium">
                默认标签（可选）
              </label>
              <Input
                id="qb-tags"
                value={defaultTags}
                onChange={(e) => setDefaultTags(e.target.value)}
                placeholder="nastool"
              />
            </div>
          </div>

          <div className="flex items-center justify-between rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/50 px-3.5 py-2.5">
            <div>
              <p className="text-sm font-medium">推送种子时默认暂停</p>
              <p className="text-xs text-[var(--color-muted)]">开启后新增任务需手动点击开始</p>
            </div>
            <Switch checked={paused} onCheckedChange={setPaused} label="推送种子时默认暂停" />
          </div>

          <div className="flex items-center justify-between rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/50 px-3.5 py-2.5">
            <div>
              <p className="text-sm font-medium">跳过 HTTPS 自签名证书校验</p>
              <p className="text-xs text-[var(--color-muted)]">仅内网 HTTPS 且使用自签名证书时开启</p>
            </div>
            <Switch
              checked={insecureSkipVerify}
              onCheckedChange={setInsecureSkipVerify}
              label="跳过下载器证书校验"
            />
          </div>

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
              {testMutation.isPending ? '测试中...' : '测试连通（立即清除冷却）'}
            </Button>
            <Button type="submit" disabled={saveMutation.isPending}>
              <Save className="h-4 w-4" />
              {saveMutation.isPending ? '保存中...' : '保存配置'}
            </Button>
          </div>
        </form>
      </CardContent>
    </Card>
  )
}
