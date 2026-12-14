import { Navigate, Route, Routes } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { AppShell } from '@/components/layout/AppShell'
import { AuthStatusResponse, SystemSettingsResponse, apiRequest } from '@/lib/api'
import { DashboardPage } from '@/pages/DashboardPage'
import { DownloadsPage } from '@/pages/DownloadsPage'
import { LoginPage } from '@/pages/LoginPage'
import { PlaceholderPage } from '@/pages/PlaceholderPage'
import { SettingsPage } from '@/pages/SettingsPage'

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
        <Route
          path="/discover"
          element={
            <PlaceholderPage
              title="探索与订阅"
              phase="Phase 4"
              description="这里将提供类似 Overseerr 的 TMDB / 豆瓣海报墙浏览与电影/剧集/通用 RSS 订阅。"
              highlights={[
                '直接展示当前媒体库是否已入库与已收录集数',
                '支持电影订阅、电视剧订阅与通用自定义 RSS 订阅',
                '保留扩展接口，未来可平滑接入更多索引器',
              ]}
            />
          }
        />
        <Route
          path="/mikan"
          element={
            <PlaceholderPage
              title="Mikan 动漫追番"
              phase="Phase 4"
              description="保留并增强你在老项目最常用的 Mikan 追番体验，支持油猴脚本与缺集检测。"
              highlights={[
                '兼容油猴脚本一键推送（使用设置页中的 API Key）',
                'RSS 规则过滤、TMDB 绑定、季集偏移与追番日历',
                '新增缺失集数检测：对比 TMDB 总集数 vs 已下载 vs 媒体库实有集数',
              ]}
            />
          }
        />
        <Route
          path="/transfer"
          element={
            <PlaceholderPage
              title="媒体识别与文件整理"
              phase="Phase 3"
              description="移植老项目识别规则并结合多服务商 AI 引擎，实现低内存高并发自动整理。"
              highlights={[
                '规则解析 + 中文数字集数转换 + OpenAI/Claude/Gemini/Ollama AI 识别与联网回退',
                '硬链接 / 软链接 / 复制 / 移动 + 二级分类 + NFO 与海报刮削',
                '附带未识别手动处理列表与基于 fsnotify 的目录同步（备用）',
              ]}
            />
          }
        />
        <Route path="/settings" element={<SettingsPage />} />
        <Route path="/login" element={<Navigate to="/" replace />} />
        <Route path="*" element={<Navigate to="/" replace />} />
      </Routes>
    </AppShell>
  )
}
