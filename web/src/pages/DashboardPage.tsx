import { Link } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import {
  Activity,
  ArrowRight,
  CheckCircle2,
  Download,
  KeyRound,
  RefreshCw,
  Server,
  ShieldCheck,
  Tv,
} from 'lucide-react'
import { AuthStatusResponse, HealthResponse, apiRequest } from '@/lib/api'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'

interface DashboardPageProps {
  authStatus: AuthStatusResponse
}

const ROADMAP = [
  { id: 'Phase 0', title: 'Go + React 单二进制内嵌骨架', done: true },
  { id: 'Phase 1', title: 'SQLite WAL + Authentik 绑定登录 + 导航外壳', done: true },
  { id: 'Phase 2', title: 'Emby / Jellyfin + qBittorrent + 首页实时看板', done: false },
  { id: 'Phase 3', title: '媒体识别（规则 + AI）+ 文件整理 + 目录同步', done: false },
  { id: 'Phase 4', title: 'Mikan 追番 + 缺集检测 + 探索订阅', done: false },
  { id: 'Phase 5', title: '通知去重 + 一键热备份恢复 + SSE 实时日志', done: false },
]

export function DashboardPage({ authStatus }: DashboardPageProps) {
  const healthQuery = useQuery({
    queryKey: ['health'],
    queryFn: () => apiRequest<HealthResponse>('/api/health'),
  })

  return (
    <div className="flex flex-col gap-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-2xl font-bold tracking-tight">首页看板</h1>
          <p className="text-sm text-[var(--color-muted)]">
            Phase 1 基础底座与认证已就绪，下一阶段将接入 Emby / Jellyfin 与 qBittorrent 实时状态。
          </p>
        </div>
        <Button
          variant="outline"
          size="sm"
          onClick={() => healthQuery.refetch()}
          disabled={healthQuery.isFetching}
        >
          <RefreshCw className={`h-3.5 w-3.5 ${healthQuery.isFetching ? 'animate-spin' : ''}`} />
          刷新状态
        </Button>
      </div>

      <section className="grid gap-4 md:grid-cols-3">
        <Card>
          <CardHeader className="pb-2">
            <CardTitle className="flex items-center justify-between text-sm font-medium text-[var(--color-muted)]">
              <span className="flex items-center gap-2">
                <Activity className="h-4 w-4 text-[var(--color-accent)]" />
                服务状态
              </span>
              <Badge variant={healthQuery.isError ? 'danger' : 'success'}>
                {healthQuery.isError ? '离线' : '在线'}
              </Badge>
            </CardTitle>
          </CardHeader>
          <CardContent>
            {healthQuery.data ? (
              <div className="flex flex-col gap-1">
                <p className="font-mono text-lg font-bold">{healthQuery.data.goVersion}</p>
                <p className="text-xs text-[var(--color-muted)]">
                  版本 {healthQuery.data.version} · 已运行 {healthQuery.data.uptimeSeconds} 秒
                </p>
              </div>
            ) : (
              <p className="text-sm text-[var(--color-muted)]">正在检测...</p>
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader className="pb-2">
            <CardTitle className="flex items-center justify-between text-sm font-medium text-[var(--color-muted)]">
              <span className="flex items-center gap-2">
                <ShieldCheck className="h-4 w-4 text-[var(--color-accent)]" />
                安全模式
              </span>
              <Badge variant={authStatus.disableLocalLogin ? 'success' : 'outline'}>
                {authStatus.disableLocalLogin ? '仅 Authentik' : '双模式'}
              </Badge>
            </CardTitle>
          </CardHeader>
          <CardContent className="flex flex-col gap-2">
            <p className="text-sm font-medium">
              当前账号：<span className="font-mono">{authStatus.username || 'admin'}</span>
            </p>
            <Link
              to="/settings?tab=authentik"
              className="inline-flex items-center gap-1 text-xs font-medium text-[var(--color-accent)] hover:underline"
            >
              管理 Authentik 单人绑定
              <ArrowRight className="h-3 w-3" />
            </Link>
          </CardContent>
        </Card>

        <Card>
          <CardHeader className="pb-2">
            <CardTitle className="flex items-center justify-between text-sm font-medium text-[var(--color-muted)]">
              <span className="flex items-center gap-2">
                <KeyRound className="h-4 w-4 text-[var(--color-accent)]" />
                快速入口
              </span>
            </CardTitle>
          </CardHeader>
          <CardContent className="flex flex-wrap gap-2">
            <Link
              to="/settings?tab=basic"
              className="rounded-lg border border-[var(--color-border)] px-2.5 py-1.5 text-xs font-medium hover:bg-[var(--color-elevated)]"
            >
              基础设置
            </Link>
            <Link
              to="/settings?tab=security"
              className="rounded-lg border border-[var(--color-border)] px-2.5 py-1.5 text-xs font-medium hover:bg-[var(--color-elevated)]"
            >
              密码与 API Key
            </Link>
            <Link
              to="/settings?tab=appearance"
              className="rounded-lg border border-[var(--color-border)] px-2.5 py-1.5 text-xs font-medium hover:bg-[var(--color-elevated)]"
            >
              深浅主题
            </Link>
          </CardContent>
        </Card>
      </section>

      <section className="grid gap-4 md:grid-cols-2">
        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2">
              <Tv className="h-4 w-4 text-[var(--color-accent)]" />
              媒体库与正在观看（Phase 2 接入）
            </CardTitle>
            <CardDescription>
              将独立异步拉取 Emby / Jellyfin「我的媒体库」、「正在观看」与「最新入库」，海报通过内存 TTL 缓存中转。
            </CardDescription>
          </CardHeader>
          <CardContent className="text-sm text-[var(--color-muted)]">
            媒体服务器休眠或离线时，看板依然秒开并在顶部展示红绿状态灯。
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2">
              <Download className="h-4 w-4 text-[var(--color-accent)]" />
              qBittorrent 实时状态（Phase 2 接入）
            </CardTitle>
            <CardDescription>
              移植 15 分钟单调时钟冷却自动重连机制，测试连通成功立即解除冷却并支持一键重连。
            </CardDescription>
          </CardHeader>
          <CardContent className="text-sm text-[var(--color-muted)]">
            将在首页展示活跃下载任务、上下行实时速率与磁盘剩余空间。
          </CardContent>
        </Card>
      </section>

      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <Server className="h-4 w-4 text-[var(--color-accent)]" />
            重构里程碑进度
          </CardTitle>
        </CardHeader>
        <CardContent className="grid gap-2.5 sm:grid-cols-2 lg:grid-cols-3">
          {ROADMAP.map((step) => (
            <div
              key={step.id}
              className="flex flex-col justify-between gap-2 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/50 p-3.5"
            >
              <div className="flex items-center justify-between gap-2">
                <span className="font-mono text-xs font-semibold text-[var(--color-accent)]">
                  {step.id}
                </span>
                <Badge variant={step.done ? 'success' : 'outline'}>
                  {step.done ? (
                    <>
                      <CheckCircle2 className="h-3 w-3" />
                      已完成
                    </>
                  ) : (
                    '规划中'
                  )}
                </Badge>
              </div>
              <p className="text-sm font-medium">{step.title}</p>
            </div>
          ))}
        </CardContent>
      </Card>
    </div>
  )
}
