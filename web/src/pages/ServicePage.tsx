import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { ArchiveRestore, Bell, ExternalLink, Server } from 'lucide-react'
import { BackupInfo, GITHUB_REPO_URL, HealthResponse, SystemSettingsResponse, apiRequest } from '@/lib/api'
import { formatBytes } from '@/lib/format'
import { Card, CardContent } from '@/components/ui/card'
import { SchedulerPanel } from '@/components/settings/SystemOpsSettings'

export function ServicePage() {
  const healthQuery = useQuery({
    queryKey: ['system-health'],
    queryFn: () => apiRequest<HealthResponse>('/api/health'),
  })
  const sysQuery = useQuery({
    queryKey: ['settings-system'],
    queryFn: () => apiRequest<SystemSettingsResponse>('/api/settings/system'),
  })
  const backupQuery = useQuery({
    queryKey: ['backup-info'],
    queryFn: () => apiRequest<BackupInfo>('/api/backup/info'),
  })

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-2xl font-bold tracking-tight">服务</h1>
          <p className="text-sm text-[var(--color-muted)]">
            定时后台服务管理、计划任务立即触发与当前运行环境概览
          </p>
        </div>
        <div className="flex flex-wrap gap-2">
          <Link
            to="/settings?tab=backup"
            className="inline-flex h-9 items-center gap-1.5 rounded-xl border border-[var(--color-border)] bg-[var(--color-surface)] px-3 text-xs font-medium hover:border-[var(--color-accent)]"
          >
            <ArchiveRestore className="h-3.5 w-3.5" />
            备份与恢复
          </Link>
          <Link
            to="/settings?tab=notify"
            className="inline-flex h-9 items-center gap-1.5 rounded-xl border border-[var(--color-border)] bg-[var(--color-surface)] px-3 text-xs font-medium hover:border-[var(--color-accent)]"
          >
            <Bell className="h-3.5 w-3.5" />
            消息通知
          </Link>
        </div>
      </div>

      <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
        <Card>
          <CardContent className="p-4">
            <p className="text-xs text-[var(--color-muted)]">服务版本</p>
            <a
              href={GITHUB_REPO_URL}
              target="_blank"
              rel="noopener noreferrer"
              title="前往 GitHub 项目主页"
              className="mt-1 inline-flex items-center gap-1.5 font-mono text-sm font-semibold transition-colors hover:text-[var(--color-accent)]"
            >
              <Server className="h-3.5 w-3.5 text-[var(--color-accent)]" />
              {healthQuery.data?.version || '-'}
              <ExternalLink className="h-3 w-3 text-[var(--color-muted)]" />
            </a>
          </CardContent>
        </Card>
        <Card>
          <CardContent className="p-4">
            <p className="text-xs text-[var(--color-muted)]">当前监听端口</p>
            <p className="mt-1 font-mono text-sm font-semibold">{sysQuery.data?.port || '-'}</p>
          </CardContent>
        </Card>
        <Card>
          <CardContent className="p-4">
            <p className="text-xs text-[var(--color-muted)]">持续运行时长</p>
            <p className="mt-1 font-mono text-sm font-semibold">
              {healthQuery.data ? `${Math.floor(healthQuery.data.uptimeSeconds / 60)} 分钟` : '-'}
            </p>
          </CardContent>
        </Card>
        <Card>
          <CardContent className="p-4">
            <p className="text-xs text-[var(--color-muted)]">SQLite 数据库大小</p>
            <p className="mt-1 font-mono text-sm font-semibold">
              {formatBytes(backupQuery.data?.dbSizeBytes || 0)}
            </p>
          </CardContent>
        </Card>
      </div>

      <SchedulerPanel />
    </div>
  )
}
