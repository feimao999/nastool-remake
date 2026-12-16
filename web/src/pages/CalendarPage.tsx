import { useId, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { X } from 'lucide-react'
import {
  SubscribeCalendarResponse,
  SubscribeMissingReport,
  apiRequest,
} from '@/lib/api'
import { Button } from '@/components/ui/button'
import { SubscribeCalendarView } from '@/components/subscribe/SubscribeCalendarView'
import { cn } from '@/lib/utils'

export function CalendarPage() {
  const missDlgRef = useRef<HTMLDialogElement>(null)
  const missTitleId = useId()
  const [selectedSubId, setSelectedSubId] = useState<number | null>(null)
  const [selectedSubName, setSelectedSubName] = useState('')

  const calQuery = useQuery({
    queryKey: ['subscribe-calendar'],
    queryFn: () => apiRequest<SubscribeCalendarResponse>('/api/subscribe/calendar'),
    staleTime: 60_000,
  })

  const missingQuery = useQuery({
    queryKey: ['subscribe-missing', selectedSubId],
    queryFn: () => apiRequest<SubscribeMissingReport>(`/api/subscribe/items/${selectedSubId}/missing`),
    enabled: selectedSubId !== null,
  })

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-2xl font-bold tracking-tight">订阅日历</h1>
          <p className="text-sm text-[var(--color-muted)]">
            聚合所有电视剧分集首播及未隐藏的 Mikan 番剧追更日程（参照 TMDB 与媒体库状态标注）
          </p>
        </div>
      </div>

      <SubscribeCalendarView
        onSelectTVSub={(subId) => {
          const match = (calQuery.data?.events ?? []).find((e) => e.subId === subId)
          setSelectedSubId(subId)
          setSelectedSubName(match?.subName || `订阅 #${subId}`)
          missDlgRef.current?.showModal()
        }}
      />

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
