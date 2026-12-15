import { FormEvent, useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Globe, Save, Sparkles } from 'lucide-react'
import { IndexerSettings, IndexerSiteConfig, apiRequest } from '@/lib/api'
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
import { cn } from '@/lib/utils'

const CATEGORY_LABEL: Record<IndexerSiteConfig['category'], string> = {
  anime: '动漫',
  tv: '剧集',
  general: '综合',
}

export function IndexerSettingsPanel() {
  const queryClient = useQueryClient()
  const settingsQuery = useQuery({
    queryKey: ['settings-indexers'],
    queryFn: () => apiRequest<IndexerSettings>('/api/settings/indexers'),
  })

  const [useProxy, setUseProxy] = useState(true)
  const [sites, setSites] = useState<IndexerSiteConfig[]>([])
  const [feedback, setFeedback] = useState<{ ok: boolean; msg: string } | null>(null)
  const [testingSiteId, setTestingSiteId] = useState<string | null>(null)
  const [siteResults, setSiteResults] = useState<Record<string, { ok: boolean; msg: string }>>({})

  useEffect(() => {
    if (settingsQuery.data) {
      setUseProxy(Boolean(settingsQuery.data.useProxy))
      setSites(settingsQuery.data.sites ?? [])
    }
  }, [settingsQuery.data])

  const saveMutation = useMutation({
    mutationFn: () =>
      apiRequest<{ ok: boolean; message: string; settings: IndexerSettings }>('/api/settings/indexers', {
        method: 'PUT',
        body: JSON.stringify({ useProxy, sites }),
      }),
    onSuccess: (res) => {
      setFeedback({ ok: true, msg: res.message || '内建索引器配置已保存' })
      if (res.settings) {
        setUseProxy(res.settings.useProxy)
        setSites(res.settings.sites)
      }
      queryClient.invalidateQueries({ queryKey: ['settings-indexers'] })
    },
    onError: (err: Error) => setFeedback({ ok: false, msg: err.message }),
  })

  const testSiteMutation = useMutation({
    mutationFn: (site: IndexerSiteConfig) => {
      setTestingSiteId(site.id)
      return apiRequest<{ ok: boolean; message: string }>('/api/settings/indexers/test', {
        method: 'POST',
        body: JSON.stringify({
          siteId: site.id,
          customDomain: site.customDomain,
          useProxy,
        }),
      })
    },
    onSuccess: (res, site) => {
      setSiteResults((prev) => ({ ...prev, [site.id]: { ok: true, msg: res.message } }))
      setTestingSiteId(null)
    },
    onError: (err: Error, site) => {
      setSiteResults((prev) => ({ ...prev, [site.id]: { ok: false, msg: err.message } }))
      setTestingSiteId(null)
    },
  })

  const updateSite = (id: string, patch: Partial<IndexerSiteConfig>) => {
    setSites((prev) => prev.map((s) => (s.id === id ? { ...s, ...patch } : s)))
  }

  const enabledCount = sites.filter((s) => s.enabled).length

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2 text-base">
          <Globe className="h-4 w-4 text-[var(--color-accent)]" />
          内建索引器（公开站点）
          <Badge variant="outline" className="ml-auto font-normal">
            已勾选 {enabledCount} / {sites.length} 个站点
          </Badge>
        </CardTitle>
        <CardDescription>
          仅保留公开免账号资源站（不含 PT）。勾选后，在「影视订阅」添加电影或剧集并巡检时，会自动通过已选站点搜索匹配并推送下载；自定义 RSS 任务仍按自身规则独立运行。
        </CardDescription>
      </CardHeader>
      <CardContent>
        <form
          onSubmit={(e: FormEvent) => {
            e.preventDefault()
            setFeedback(null)
            saveMutation.mutate()
          }}
          className="space-y-4"
        >
          <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/50 px-3.5 py-2.5">
            <div>
              <p className="text-sm font-medium">内建索引器请求使用系统代理</p>
              <p className="text-xs text-[var(--color-muted)]">
                访问海外公开站点时复用「基础设置」中的 HTTP 代理地址
              </p>
            </div>
            <Switch checked={useProxy} onCheckedChange={setUseProxy} label="内建索引器走系统代理" />
          </div>

          <div className="flex flex-wrap items-center gap-2">
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() => setSites((prev) => prev.map((s) => ({ ...s, enabled: true })))}
            >
              全部勾选
            </Button>
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() => setSites((prev) => prev.map((s) => ({ ...s, enabled: false })))}
            >
              全部取消
            </Button>
          </div>

          <div className="grid gap-3 md:grid-cols-2">
            {sites.map((site) => {
              const testRes = siteResults[site.id]
              return (
                <div
                  key={site.id}
                  className={cn(
                    'flex flex-col gap-2.5 rounded-xl border p-3.5 transition-colors',
                    site.enabled
                      ? 'border-[var(--color-accent)]/40 bg-[var(--color-elevated)]/45'
                      : 'border-[var(--color-border)] bg-[var(--color-surface)]/50 opacity-80',
                  )}
                >
                  <div className="flex items-start justify-between gap-2">
                    <div className="min-w-0">
                      <div className="flex flex-wrap items-center gap-1.5">
                        <span className="text-sm font-semibold">{site.name}</span>
                        <Badge variant="outline">{CATEGORY_LABEL[site.category]}</Badge>
                      </div>
                      <p className="mt-0.5 text-xs text-[var(--color-muted)]">{site.description}</p>
                    </div>
                    <Switch
                      checked={site.enabled}
                      onCheckedChange={(v) => updateSite(site.id, { enabled: v })}
                      label={`启用 ${site.name}`}
                    />
                  </div>

                  <div className="flex items-center gap-2">
                    <Input
                      value={site.customDomain}
                      onChange={(e) => updateSite(site.id, { customDomain: e.target.value })}
                      placeholder={`默认：${site.defaultDomain}（镜像域名可留空）`}
                      className="h-8 text-xs"
                    />
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      onClick={() => testSiteMutation.mutate(site)}
                      disabled={testingSiteId === site.id}
                      className="shrink-0"
                    >
                      <Sparkles className="h-3.5 w-3.5" />
                      {testingSiteId === site.id ? '测试中...' : '测试'}
                    </Button>
                  </div>

                  {testRes ? (
                    <p
                      className={cn(
                        'text-xs',
                        testRes.ok
                          ? 'text-[light-dark(#047857,#6ee7b7)]'
                          : 'text-[light-dark(#be123c,#fda4af)]',
                      )}
                    >
                      {testRes.msg}
                    </p>
                  ) : null}
                </div>
              )
            })}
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

          <div className="flex justify-end">
            <Button type="submit" disabled={saveMutation.isPending}>
              <Save className="h-4 w-4" />
              {saveMutation.isPending ? '保存中...' : '保存索引器设置'}
            </Button>
          </div>
        </form>
      </CardContent>
    </Card>
  )
}
