import { useId, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Calendar as CalendarIcon, Tv, X } from 'lucide-react'
import {
  MikanSubscription,
  SubscribeCalendarResponse,
  SubscribeMissingReport,
  apiRequest,
} from '@/lib/api'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { SubscribeCalendarView } from '@/components/subscribe/SubscribeCalendarView'
import { cn } from '@/lib/utils'

const WEEKDAYS: { id: number; label: string }[] = [
  { id: 1, label: '星期一' },
  { id: 2, label: '星期二' },
  { id: 3, label: '星期三' },
  { id: 4, label: '星期四' },
  { id: 5, label: '星期五' },
  { id: 6, label: '星期六' },
  { id: 0, label: '星期日' },
  { id: -1, label: '未知 / 待定' },
]

export function CalendarPage() {
  const [tab, setTab] = useState<'monthly' | 'weekly'>('monthly')
  const missDlgRef = useRef<HTMLDialogElement>(null)
  const missTitleId = useId()
  const [selectedSubId, setSelectedSubId] = useState<number | null>(null)
  const [selectedSubName, setSelectedSubName] = useState('')

  const calQuery = useQuery({
    queryKey: ['subscribe-calendar'],
    queryFn: () => apiRequest<SubscribeCalendarResponse>('/api/subscribe/calendar'),
    staleTime: 60_000,
  })

  const mikanSubsQuery = useQuery({
    queryKey: ['mikan-subs'],
    queryFn: () => apiRequest<{ items: MikanSubscription[] }>('/api/mikan/subs'),
    enabled: tab === 'weekly',
  })

  const missingQuery = useQuery({
    queryKey: ['subscribe-missing', selectedSubId],
    queryFn: () => apiRequest<SubscribeMissingReport>(`/api/subscribe/items/${selectedSubId}/missing`),
    enabled: selectedSubId !== null,
  })

  const mikanSubs = mikanSubsQuery.data?.items ?? []

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-2xl font-bold tracking-tight">订阅日历</h1>
          <p className="text-sm text-[var(--color-muted)]">
            聚合所有电影上映日期、电视剧分集首播及 Mikan 番剧追更日程（参照 TMDB 与媒体库状态标注）
          </p>
        </div>
      </div>

      <div className="tablist-scroll" role="tablist" aria-label="订阅日历视图">
        <button
          type="button"
          role="tab"
          aria-selected={tab === 'monthly'}
          onClick={() => setTab('monthly')}
          className="inline-flex items-center gap-1.5"
        >
          <CalendarIcon className="h-4 w-4" />
          订阅月历（电影 / 剧集 / Mikan）
        </button>
        <button
          type="button"
          role="tab"
          aria-selected={tab === 'weekly'}
          onClick={() => setTab('weekly')}
          className="inline-flex items-center gap-1.5"
        >
          <Tv className="h-4 w-4" />
          Mikan 每周排期
        </button>
      </div>

      <div role="tabpanel" hidden={tab !== 'monthly'}>
        <SubscribeCalendarView
          onSelectTVSub={(subId) => {
            const match = (calQuery.data?.events ?? []).find((e) => e.subId === subId)
            setSelectedSubId(subId)
            setSelectedSubName(match?.subName || `订阅 #${subId}`)
            missDlgRef.current?.showModal()
          }}
        />
      </div>

      <div role="tabpanel" hidden={tab !== 'weekly'}>
        <div className="grid grid-cols-1 gap-4 md:grid-cols-2 lg:grid-cols-4">
          {WEEKDAYS.map((day) => {
            const list = mikanSubs.filter((s) => (s.airWeekday ?? -1) === day.id)
            return (
              <Card key={day.id}>
                <CardHeader className="pb-2">
                  <CardTitle className="flex items-center justify-between text-sm">
                    <span>{day.label}</span>
                    <Badge variant="outline">{list.length}</Badge>
                  </CardTitle>
                </CardHeader>
                <CardContent className="space-y-2">
                  {list.length === 0 ? (
                    <p className="text-xs text-[var(--color-muted)]">无更新番剧</p>
                  ) : (
                    list.map((s) => (
                      <div
                        key={s.id}
                        className="flex items-center gap-2.5 rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/60 p-2"
                      >
                        {s.posterUrl ? (
                          <img
                            src={s.posterUrl}
                            alt={s.name}
                            className="h-12 w-9 shrink-0 rounded-md object-cover"
                          />
                        ) : null}
                        <div className="min-w-0 flex-1">
                          <p className="truncate text-xs font-semibold">{s.name}</p>
                          <p className="text-[11px] text-[var(--color-muted)]">
                            {s.subgroupName || '未知字幕组'} · {s.downloadedEpisodes?.length ?? 0}/
                            {s.totalEpisodes || '?'} 集
                          </p>
                        </div>
                      </div>
                    ))
                  )}
                </CardContent>
              </Card>
            )
          })}
        </div>
      </div>

      {/* Missing Episodes Modal for clicked TV subscription */}
      <dialog
        ref={missDlgRef}
        aria-labelledby={missTitleId}
        closedby="any"
        className="app-dialog w-[min(95vw,48rem)]"
      >
        <div className="space-y-4 p-5">
          <div className="flex items-center justify-between border-b border-[var(--color-border)] pb-3">
            <h2 id={missTitleId} className="text-lg font-semibold">
              {selectedSubName} · 分集缺集情况
            </h2>
            <Button type="button" variant="ghost" size="sm" onClick={() => missDlgRef.current?.close()}>
              <X className="h-4 w-4" />
            </Button>
          </div>

          {missingQuery.isPending ? (
            <p className="py-8 text-center text-sm text-[var(--color-muted)]">
              正在比对 TMDB 与媒体库集数...
            </p>
          ) : missingQuery.data ? (
            <div className="space-y-3">
              {missingQuery.data.warning ? (
                <p className="rounded-xl border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-xs text-amber-500">
                  {missingQuery.data.warning}
                </p>
              ) : null}
              <div className="flex flex-wrap gap-4 text-xs text-[var(--color-muted)]">
                <span>TMDB 已播：{missingQuery.data.airedEpisodes}/{missingQuery.data.totalEpisodes}</span>
                <span>媒体库已有：{missingQuery.data.mediaOnline ? missingQuery.data.libraryCount : '离线'}</span>
                <span className="font-semibold text-rose-500">
                  仍缺失：{missingQuery.data.missingEpisodes.length} 集
                </span>
              </div>
              <div className="grid max-h-72 grid-cols-5 gap-2 overflow-y-auto sm:grid-cols-8">
                {missingQuery.data.episodes.map((ep) => (
                  <div
                    key={ep.episodeNumber}
                    title={`${ep.name} ${ep.airDate || ''}`}
                    className={cn(
                      'rounded-xl border px-2 py-2 text-center text-xs font-semibold',
                      ep.inLibrary
                        ? 'border-emerald-500/40 bg-emerald-500/15 text-emerald-500'
                        : ep.downloaded
                          ? 'border-sky-500/40 bg-sky-500/15 text-sky-500'
                          : ep.missing
                            ? 'border-rose-500/50 bg-rose-500/15 text-rose-500'
                            : 'border-[var(--color-border)] bg-[var(--color-elevated)] text-[var(--color-muted)]',
                    )}
                  >
                    <div>E{String(ep.episodeNumber).padStart(2, '0')}</div>
                    <div className="text-[10px] font-normal">
                      {ep.inLibrary ? '已入库' : ep.downloaded ? '已推送' : ep.aired ? '缺失' : '未播'}
                    </div>
                  </div>
                ))}
              </div>
            </div>
          ) : null}
        </div>
      </dialog>
    </div>
  )
}
