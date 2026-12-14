import { FormEvent, useState } from 'react'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import {
  AlertTriangle,
  Eye,
  EyeOff,
  Film,
  KeyRound,
  Lock,
  ShieldAlert,
  UserPlus,
} from 'lucide-react'
import { ApiError, AuthStatusResponse, apiRequest } from '@/lib/api'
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

interface LoginPageProps {
  authStatus: AuthStatusResponse
}

export function LoginPage({ authStatus }: LoginPageProps) {
  const navigate = useNavigate()
  const [searchParams] = useSearchParams()
  const queryClient = useQueryClient()

  const [username, setUsername] = useState(authStatus.needsSetup ? 'admin' : '')
  const [password, setPassword] = useState('')
  const [showPassword, setShowPassword] = useState(false)
  const [formError, setFormError] = useState('')

  const authError = searchParams.get('auth_error') || ''
  const authNotice = searchParams.get('auth_notice') || ''

  const submitMutation = useMutation({
    mutationFn: async () => {
      const endpoint = authStatus.needsSetup ? '/api/auth/setup' : '/api/auth/login'
      return apiRequest(endpoint, {
        method: 'POST',
        body: JSON.stringify({ username: username.trim(), password }),
      })
    },
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: ['auth-status'] })
      navigate('/', { replace: true })
    },
    onError: (err) => {
      if (err instanceof ApiError) {
        setFormError(err.message)
      } else {
        setFormError('请求失败，请检查网络连接')
      }
    },
  })

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault()
    setFormError('')
    submitMutation.mutate()
  }

  const isSetup = authStatus.needsSetup
  const localDisabled = !isSetup && authStatus.disableLocalLogin

  return (
    <div className="flex min-h-dvh items-center justify-center bg-[radial-gradient(ellipse_at_top,_rgba(99,102,241,0.2),_transparent_60%)] px-4 py-10">
      <Card className="w-full max-w-md border-[var(--color-border)] shadow-xl">
        <CardHeader className="items-center text-center pb-4">
          <div className="mb-2 flex h-12 w-12 items-center justify-center rounded-2xl bg-[var(--color-accent)] text-white shadow-md">
            <Film className="h-6 w-6" />
          </div>
          <div className="flex items-center gap-2">
            <CardTitle className="text-xl">Nastool Remake</CardTitle>
            {isSetup ? <Badge variant="warning">首次初始化</Badge> : null}
          </div>
          <CardDescription>
            {isSetup
              ? '创建唯一的个人管理员账号（之后可在设置中绑定 Authentik）'
              : localDisabled
                ? '管理员已开启仅 Authentik 登录模式'
                : '登录你的个人影音自动化面板'}
          </CardDescription>
        </CardHeader>

        <CardContent className="flex flex-col gap-4">
          {authError ? (
            <div
              role="alert"
              className="flex items-start gap-2.5 rounded-xl border border-rose-500/30 bg-rose-500/10 p-3 text-sm text-[light-dark(#be123c,#fda4af)]"
            >
              <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" />
              <span>{authError}</span>
            </div>
          ) : null}

          {authNotice ? (
            <div className="rounded-xl border border-emerald-500/30 bg-emerald-500/10 p-3 text-sm text-[light-dark(#047857,#6ee7b7)]">
              {authNotice}
            </div>
          ) : null}

          {formError ? (
            <div
              role="alert"
              className="flex items-start gap-2.5 rounded-xl border border-rose-500/30 bg-rose-500/10 p-3 text-sm text-[light-dark(#be123c,#fda4af)]"
            >
              <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" />
              <span>{formError}</span>
            </div>
          ) : null}

          {!localDisabled ? (
            <form onSubmit={handleSubmit} className="flex flex-col gap-4">
              <div className="flex flex-col gap-1.5">
                <label htmlFor="auth-username" className="text-sm font-medium">
                  用户名
                </label>
                <Input
                  id="auth-username"
                  name="username"
                  type="text"
                  autoComplete="username"
                  spellCheck={false}
                  autoCapitalize="none"
                  enterKeyHint="next"
                  required
                  value={username}
                  onChange={(e) => setUsername(e.target.value)}
                  placeholder="请输入管理员用户名"
                />
              </div>

              <div className="flex flex-col gap-1.5">
                <label htmlFor="auth-password" className="text-sm font-medium">
                  {isSetup ? '设置密码（至少 6 位）' : '密码'}
                </label>
                <div className="relative">
                  <Input
                    id="auth-password"
                    name="password"
                    type={showPassword ? 'text' : 'password'}
                    autoComplete={isSetup ? 'new-password' : 'current-password'}
                    enterKeyHint="done"
                    required
                    minLength={isSetup ? 6 : 1}
                    value={password}
                    onChange={(e) => setPassword(e.target.value)}
                    placeholder={isSetup ? '请输入至少 6 位密码' : '请输入密码'}
                    className="pr-10"
                  />
                  <button
                    type="button"
                    onClick={() => setShowPassword((v) => !v)}
                    aria-label={showPassword ? '隐藏密码' : '显示密码'}
                    className="absolute inset-y-0 right-0 flex w-10 items-center justify-center text-[var(--color-muted)] hover:text-[var(--color-text)] cursor-pointer"
                  >
                    {showPassword ? <EyeOff className="h-4 w-4" /> : <Eye className="h-4 w-4" />}
                  </button>
                </div>
              </div>

              <Button type="submit" className="h-10 w-full" disabled={submitMutation.isPending}>
                {isSetup ? (
                  <>
                    <UserPlus className="h-4 w-4" />
                    {submitMutation.isPending ? '正在创建...' : '创建管理员并进入'}
                  </>
                ) : (
                  <>
                    <Lock className="h-4 w-4" />
                    {submitMutation.isPending ? '正在登录...' : '登录'}
                  </>
                )}
              </Button>
            </form>
          ) : null}

          {!isSetup && authStatus.authentikEnabled ? (
            <>
              {!localDisabled ? (
                <div className="relative flex items-center py-1">
                  <div className="flex-grow border-t border-[var(--color-border)]" />
                  <span className="mx-3 text-xs text-[var(--color-muted)]">或</span>
                  <div className="flex-grow border-t border-[var(--color-border)]" />
                </div>
              ) : null}
              <a
                href="/api/auth/authentik/login"
                className="inline-flex h-10 w-full items-center justify-center gap-2 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)] px-4 text-sm font-medium text-[var(--color-text)] shadow-sm transition-colors hover:border-[var(--color-accent)]"
              >
                <KeyRound className="h-4 w-4 text-[var(--color-accent)]" />
                {authStatus.authentikButtonText || '使用 Authentik 登录'}
              </a>
            </>
          ) : null}

          {localDisabled && !authStatus.authentikEnabled ? (
            <div
              role="alert"
              className="flex items-start gap-2.5 rounded-xl border border-amber-500/30 bg-amber-500/10 p-3.5 text-sm text-[light-dark(#b45309,#fcd34d)]"
            >
              <ShieldAlert className="mt-0.5 h-4 w-4 shrink-0" />
              <span>
                已设置 <code className="font-mono text-xs">DISABLE_LOCAL_LOGIN=true</code>{' '}
                禁用本地密码登录，但当前尚未启用并绑定 Authentik。请先在{' '}
                <code className="font-mono text-xs">docker-compose.yml</code> 改回{' '}
                <code className="font-mono text-xs">false</code> 登录后完成绑定。
              </span>
            </div>
          ) : null}
        </CardContent>
      </Card>
    </div>
  )
}
