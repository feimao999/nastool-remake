import { useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import {
  Activity,
  CheckCircle2,
  Film,
  HardDrive,
  Monitor,
  Moon,
  RefreshCw,
  Server,
  ShieldCheck,
  Sparkles,
  Sun,
} from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'

interface HealthResponse {
  status: string
  service: string
  version: string
  goVersion: string
  uptimeSeconds: number
  timestamp: string
}

type ColorSchemeMode = 'system' | 'light' | 'dark'

const THEME_STORAGE_KEY = 'color-scheme'

function readStoredScheme(): ColorSchemeMode {
  try {
    const val = localStorage.getItem(THEME_STORAGE_KEY)
    if (val === 'light' || val === 'dark') {
      return val
    }
  } catch {
    // ignore storage errors
  }
  return 'system'
}

function applyScheme(mode: ColorSchemeMode) {
  const meta = document.querySelector<HTMLMetaElement>('meta[name="color-scheme"]')
  const content = mode === 'system' ? 'light dark' : mode
  if (meta) {
    meta.content = content
  }
  try {
    if (mode === 'system') {
      localStorage.removeItem(THEME_STORAGE_KEY)
    } else {
      localStorage.setItem(THEME_STORAGE_KEY, mode)
    }
  } catch {
    // ignore storage errors
  }
}

async function fetchHealth(): Promise<HealthResponse> {
  const res = await fetch('/api/health', { cache: 'no-store' })
  if (!res.ok) {
    throw new Error(`HTTP ${res.status}`)
  }
  return res.json() as Promise<HealthResponse>
}

const PHASES = [
  { id: 'Phase 0', title: '工程骨架与单文件内嵌部署', status: '已完成' },
  { id: 'Phase 1', title: 'SQLite WAL + Authentik OIDC + 外壳布局', status: '待开始' },
  { id: 'Phase 2', title: 'Emby / Jellyfin + qBittorrent + 首页看板', status: '待开始' },
  { id: 'Phase 3', title: '媒体识别（规则 + AI）+ 文件整理', status: '待开始' },
  { id: 'Phase 4', title: 'Mikan 追番 + 缺集检测 + 订阅探索', status: '待开始' },
  { id: 'Phase 5', title: '通知去重 + 一键备份恢复 + SSE 实时日志', status: '待开始' },
]

export default function App() {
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
    queryFn: fetchHealth,
  })

  return (
    <div className="min-h-dvh bg-[radial-gradient(ellipse_at_top,_rgba(99,102,241,0.16),_transparent_55%)] px-4 py-8 sm:px-8">
      <main className="mx-auto flex max-w-5xl flex-col gap-6">
        <header className="flex flex-wrap items-center justify-between gap-4">
          <div className="flex items-center gap-3">
            <div className="flex h-11 w-11 items-center justify-center rounded-2xl bg-[var(--color-accent)] text-white shadow-md">
              <Film className="h-5 w-5" />
            </div>
            <div>
              <div className="flex items-center gap-2">
                <h1 className="text-xl font-bold tracking-tight">Nastool Remake</h1>
                <Badge variant="outline">Phase 0</Badge>
              </div>
              <p className="text-sm text-[var(--color-muted)]">
                Go 单二进制 + React 内嵌重构版 · 极简低占用个人影音自动化平台
              </p>
            </div>
          </div>

          <div
            className="inline-flex items-center gap-1 rounded-xl border border-[var(--color-border)] bg-[var(--color-surface)] p-1"
            role="group"
            aria-label="主题外观切换"
          >
            <Button
              size="sm"
              variant={scheme === 'system' ? 'default' : 'ghost'}
              onClick={() => updateScheme('system')}
            >
              <Monitor className="h-3.5 w-3.5" />
              跟随系统
            </Button>
            <Button
              size="sm"
              variant={scheme === 'light' ? 'default' : 'ghost'}
              onClick={() => updateScheme('light')}
            >
              <Sun className="h-3.5 w-3.5" />
              浅色
            </Button>
            <Button
              size="sm"
              variant={scheme === 'dark' ? 'default' : 'ghost'}
              onClick={() => updateScheme('dark')}
            >
              <Moon className="h-3.5 w-3.5" />
              深色
            </Button>
          </div>
        </header>

        <section className="grid gap-4 md:grid-cols-3">
          <Card className="md:col-span-2">
            <CardHeader className="flex-row items-start justify-between gap-3">
              <div>
                <CardTitle className="flex items-center gap-2">
                  <Activity className="h-4 w-4 text-[var(--color-accent)]" />
                  后端健康状态（/api/health）
                </CardTitle>
                <CardDescription>
                  当前前端静态资源已由 Go <code className="text-xs">embed.FS</code> 直接提供服务
                </CardDescription>
              </div>
              <Button
                size="sm"
                variant="outline"
                onClick={() => healthQuery.refetch()}
                disabled={healthQuery.isFetching}
              >
                <RefreshCw
                  className={`h-3.5 w-3.5 ${healthQuery.isFetching ? 'animate-spin' : ''}`}
                />
                刷新检测
              </Button>
            </CardHeader>
            <CardContent>
              {healthQuery.isPending ? (
                <div className="rounded-xl border border-[var(--color-border)] p-4 text-sm text-[var(--color-muted)]">
                  正在检测 Go 后端连接状态...
                </div>
              ) : healthQuery.isError ? (
                <div className="flex items-center justify-between rounded-xl border border-rose-500/30 bg-rose-500/10 p-4 text-sm text-rose-500">
                  <span>后端连接失败：{healthQuery.error.message}</span>
                  <Badge variant="danger">离线</Badge>
                </div>
              ) : (
                <div className="grid gap-3 sm:grid-cols-2">
                  <div className="flex items-center justify-between rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/60 p-3.5">
                    <span className="text-sm text-[var(--color-muted)]">运行状态</span>
                    <Badge variant="success">
                      <CheckCircle2 className="h-3.5 w-3.5" />
                      {healthQuery.data.status === 'ok' ? '后端连接正常' : healthQuery.data.status}
                    </Badge>
                  </div>
                  <div className="flex items-center justify-between rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/60 p-3.5">
                    <span className="text-sm text-[var(--color-muted)]">Go 运行时</span>
                    <span className="font-mono text-sm font-medium">
                      {healthQuery.data.goVersion}
                    </span>
                  </div>
                  <div className="flex items-center justify-between rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/60 p-3.5">
                    <span className="text-sm text-[var(--color-muted)]">服务版本</span>
                    <span className="font-mono text-sm font-medium">
                      {healthQuery.data.version}
                    </span>
                  </div>
                  <div className="flex items-center justify-between rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/60 p-3.5">
                    <span className="text-sm text-[var(--color-muted)]">运行时长</span>
                    <span className="font-mono text-sm font-medium">
                      {healthQuery.data.uptimeSeconds}s
                    </span>
                  </div>
                </div>
              )}
            </CardContent>
          </Card>

          <Card>
            <CardHeader>
              <CardTitle className="flex items-center gap-2">
                <Sparkles className="h-4 w-4 text-[var(--color-accent)]" />
                重构核心亮点
              </CardTitle>
              <CardDescription>保留好用的功能，删繁就简</CardDescription>
            </CardHeader>
            <CardContent className="flex flex-col gap-3 text-sm text-[var(--color-muted)]">
              <div className="flex items-start gap-2.5">
                <Server className="mt-0.5 h-4 w-4 shrink-0 text-[var(--color-accent)]" />
                <span>纯 Go 单二进制 + SQLite WAL，免 CGO 易部署</span>
              </div>
              <div className="flex items-start gap-2.5">
                <ShieldCheck className="mt-0.5 h-4 w-4 shrink-0 text-[var(--color-accent)]" />
                <span>单管理员 + Authentik OIDC 绑定与环境变量锁死本地登录</span>
              </div>
              <div className="flex items-start gap-2.5">
                <HardDrive className="mt-0.5 h-4 w-4 shrink-0 text-[var(--color-accent)]" />
                <span>Emby / Jellyfin + qBittorrent + Mikan 缺集检测</span>
              </div>
            </CardContent>
          </Card>
        </section>

        <Card>
          <CardHeader>
            <CardTitle>开发路线图（Milestone 0 ~ 5）</CardTitle>
            <CardDescription>每个阶段验收跑通后平滑进入下一阶段</CardDescription>
          </CardHeader>
          <CardContent className="grid gap-2.5 sm:grid-cols-2 lg:grid-cols-3">
            {PHASES.map((phase, idx) => (
              <div
                key={phase.id}
                className="flex flex-col justify-between gap-2 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/50 p-3.5"
              >
                <div className="flex items-center justify-between gap-2">
                  <span className="font-mono text-xs font-semibold text-[var(--color-accent)]">
                    {phase.id}
                  </span>
                  <Badge variant={idx === 0 ? 'success' : 'outline'}>{phase.status}</Badge>
                </div>
                <p className="text-sm font-medium text-[var(--color-text)]">{phase.title}</p>
              </div>
            ))}
          </CardContent>
        </Card>
      </main>
    </div>
  )
}
