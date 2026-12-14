import { Navigate, Route, Routes } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { AppShell } from '@/components/layout/AppShell'
import { AuthStatusResponse, SystemSettingsResponse, apiRequest } from '@/lib/api'
import { CalendarPage } from '@/pages/CalendarPage'
import { DashboardPage } from '@/pages/DashboardPage'
import { DownloadsPage } from '@/pages/DownloadsPage'
import { LoginPage } from '@/pages/LoginPage'
import { MikanPage } from '@/pages/MikanPage'
import { ServicePage } from '@/pages/ServicePage'
import { SettingsPage } from '@/pages/SettingsPage'
import { SubscribePage } from '@/pages/SubscribePage'
import { TransferPage } from '@/pages/TransferPage'

export default function App() {
  const authQuery = useQuery({
    queryKey: ['auth-status'],
    queryFn: () => apiRequest<AuthStatusResponse>('/api/auth/status'),
  })

  const systemQuery = useQuery({
    queryKey: ['settings-system'],
    queryFn: () => apiRequest<SystemSettingsResponse>('/api/settings/system'),
    enabled: Boolean(authQuery.data?.authenticated),
  })

  if (authQuery.isPending) {
    return (
      <div className="flex min-h-dvh items-center justify-center text-sm text-[var(--color-muted)]">
        正在加载 Nastool Remake...
      </div>
    )
  }

  if (authQuery.isError || !authQuery.data) {
    return (
      <div className="flex min-h-dvh flex-col items-center justify-center gap-3 p-4 text-center">
        <p className="text-sm text-[light-dark(#be123c,#fda4af)]">
          无法连接到后端服务：{authQuery.error?.message || '未知错误'}
        </p>
        <button
          type="button"
          onClick={() => authQuery.refetch()}
          className="rounded-xl bg-[var(--color-accent)] px-4 py-2 text-sm font-medium text-white cursor-pointer"
        >
          重试连接
        </button>
      </div>
    )
  }

  const status = authQuery.data

  if (status.needsSetup || !status.authenticated) {
    return (
      <Routes>
        <Route path="/login" element={<LoginPage authStatus={status} />} />
        <Route path="*" element={<Navigate to="/login" replace />} />
      </Routes>
    )
  }

  const siteTitle = systemQuery.data?.siteTitle || 'Nastool Remake'

  return (
    <AppShell authStatus={status} siteTitle={siteTitle}>
      <Routes>
        <Route path="/" element={<DashboardPage authStatus={status} />} />
        <Route path="/downloads" element={<DownloadsPage />} />
        <Route path="/subscribe" element={<SubscribePage />} />
        <Route path="/discover" element={<Navigate to="/subscribe" replace />} />
        <Route path="/calendar" element={<CalendarPage />} />
        <Route path="/mikan" element={<MikanPage />} />
        <Route path="/transfer" element={<TransferPage />} />
        <Route path="/service" element={<ServicePage />} />
        <Route path="/settings" element={<SettingsPage />} />
        <Route path="/login" element={<Navigate to="/" replace />} />
        <Route path="*" element={<Navigate to="/" replace />} />
      </Routes>
    </AppShell>
  )
}
