import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { Calendar as CalendarIcon, ChevronLeft, ChevronRight, RefreshCw } from 'lucide-react'
import { SubscribeCalendarEvent, SubscribeCalendarResponse, apiRequest } from '@/lib/api'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { cn } from '@/lib/utils'

interface SubscribeCalendarViewProps {
  onSelectTVSub?: (subId: number) => void
}

const WEEKDAY_HEADERS = ['周一', '周二', '周三', '周四', '周五', '周六', '周日']

function formatYMD(d: Date): string {
  const y = d.getFullYear()
  const m = String(d.getMonth() + 1).padStart(2, '0')
  const day = String(d.getDate()).padStart(2, '0')
  return `${y}-${m}-${day}`
}

export function SubscribeCalendarView({ onSelectTVSub }: SubscribeCalendarViewProps) {
  const [cursor, setCursor] = useState(() => {
    const now = new Date()
    return new Date(now.getFullYear(), now.getMonth(), 1)
  })
  const [sourceFilter, setSourceFilter] = useState<'all' | 'tv' | 'mikan'>('all')

  const calendarQuery = useQuery({
    queryKey: ['subscribe-calendar'],
    queryFn: () => apiRequest<SubscribeCalendarResponse>('/api/subscribe/calendar'),
    staleTime: 60_000,
  })

  const year = cursor.getFullYear()
  const month = cursor.getMonth()
  const monthPrefix = `${year}-${String(month + 1).padStart(2, '0')}`
  const todayStr = formatYMD(new Date())

  const filteredEvents = useMemo(() => {
    const raw = calendarQuery.data?.events ?? []
    return raw.filter((ev) => {
      if (ev.mediaType === 'movie') return false
      if (sourceFilter === 'all') return true
      if (sourceFilter === 'mikan') return ev.source === 'mikan' || ev.source === 'both'
      return ev.source === 'tv' || ev.source === 'both'
    })
  }, [calendarQuery.data?.events, sourceFilter])

  const eventsByDate = useMemo(() => {
    const map = new Map<string, SubscribeCalendarEvent[]>()
    for (const ev of filteredEvents) {
      if (!ev.date) continue
      const list = map.get(ev.date) ?? []
      list.push(ev)
      map.set(ev.date, list)
    }
    return map
  }, [filteredEvents])

  const monthEvents = useMemo(
    () => filteredEvents.filter((ev) => ev.date.startsWith(monthPrefix)),
    [filteredEvents, monthPrefix],
  )

  // Build Monday-first 6-week (or 5-week) calendar grid cells
  const gridCells = useMemo(() => {
    const firstDay = new Date(year, month, 1)
    const firstDow = (firstDay.getDay() + 6) % 7 // 0=Mon..6=Sun
    const daysInMonth = new Date(year, month + 1, 0).getDate()
    const totalCells = Math.ceil((firstDow + daysInMonth) / 7) * 7
    const cells: { date: Date; ymd: string; inMonth: boolean }[] = []
    for (let i = 0; i < totalCells; i++) {
      const d = new Date(year, month, 1 - firstDow + i)
      cells.push({
        date: d,
        ymd: formatYMD(d),
        inMonth: d.getMonth() === month,
      })
    }
    return cells
  }, [year, month])

  const formatSeasonEpisodeLabel = (ev: SubscribeCalendarEvent) => {
    const sea = ev.season || 1
    if (ev.episodeNumber && ev.episodeNumber > 0) {
      return `第${sea}季 第${ev.episodeNumber}集`
    }
    return `第${sea}季`
  }

  const sourceBadgeLabel = (ev: SubscribeCalendarEvent) => {
    if (ev.mediaType === 'movie') return '电影'
    if (ev.source === 'both') return '剧集+Mikan'
    if (ev.source === 'mikan') return 'Mikan'
    return '剧集'
  }

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3 rounded-2xl border border-[var(--color-border)] bg-[var(--color-surface)] p-3.5">
        <div className="flex items-center gap-2">
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => setCursor(new Date(year, month - 1, 1))}
            aria-label="上一月"
          >
            <ChevronLeft className="h-4 w-4" />
          </Button>
          <span className="min-w-28 text-center text-sm font-semibold">
            {year} 年 {month + 1} 月
          </span>
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => setCursor(new Date(year, month + 1, 1))}
            aria-label="下一月"
          >
            <ChevronRight className="h-4 w-4" />
          </Button>
          <Button
            type="button"
            size="sm"
            variant="ghost"
            onClick={() => {
              const now = new Date()
              setCursor(new Date(now.getFullYear(), now.getMonth(), 1))
            }}
          >
            今天
          </Button>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {(
            [
              { id: 'all', label: '全部剧集' },
              { id: 'tv', label: '电视剧' },
              { id: 'mikan', label: 'Mikan' },
            ] as const
          ).map((f) => (
            <Button
              key={f.id}
              type="button"
              size="sm"
              variant={sourceFilter === f.id ? 'default' : 'outline'}
              onClick={() => setSourceFilter(f.id)}
            >
              {f.label}
            </Button>
          ))}
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => void calendarQuery.refetch()}
            disabled={calendarQuery.isFetching}
          >
            <RefreshCw className={cn('h-3.5 w-3.5', calendarQuery.isFetching && 'animate-spin')} />
            刷新
          </Button>
        </div>
      </div>

      {calendarQuery.data?.warning ? (
        <div className="rounded-xl border border-amber-500/30 bg-amber-500/10 px-4 py-2.5 text-xs text-amber-500">
          {calendarQuery.data.warning}
        </div>
      ) : null}

      {calendarQuery.isPending ? (
        <Card>
          <CardContent className="py-12 text-center text-sm text-[var(--color-muted)]">
            正在聚合电视剧与 Mikan 的 TMDB 首播日历...
          </CardContent>
        </Card>
      ) : (
        <>
          {/* Desktop Month Grid */}
          <div className="hidden overflow-hidden rounded-2xl border border-[var(--color-border)] bg-[var(--color-surface)] md:block">
            <div className="grid grid-cols-7 border-b border-[var(--color-border)] bg-[var(--color-elevated)]/70">
              {WEEKDAY_HEADERS.map((d) => (
                <div key={d} className="px-2 py-2 text-center text-xs font-semibold text-[var(--color-muted)]">
                  {d}
                </div>
              ))}
            </div>
            <div className="grid grid-cols-7">
              {gridCells.map((cell) => {
                const dayEvents = eventsByDate.get(cell.ymd) ?? []
                const isToday = cell.ymd === todayStr
                return (
                    <div
                      key={cell.ymd}
                      className={cn(
                        'min-h-32 border-r border-b border-[var(--color-border)] p-1.5 last:border-r-0',
                        !cell.inMonth && 'bg-[var(--color-elevated)]/30 opacity-50',
                        isToday && 'bg-[var(--color-accent)]/8',
                      )}
                    >
                      <div className="mb-1.5 flex items-center justify-between px-1">
                        <span
                          className={cn(
                            'inline-flex h-5 min-w-5 items-center justify-center rounded-full px-1 text-xs font-medium',
                            isToday ? 'bg-[var(--color-accent)] text-white' : 'text-[var(--color-muted)]',
                          )}
                        >
                          {cell.date.getDate()}
                        </span>
                        {dayEvents.length > 0 ? (
                          <span className="text-[10px] text-[var(--color-muted)]">{dayEvents.length}项</span>
                        ) : null}
                      </div>
                      <div className="space-y-1.5">
                        {dayEvents.map((ev) => {
                          const epLabel = formatSeasonEpisodeLabel(ev)
                          const cardCls = cn(
                            'group relative flex w-full items-start gap-2 overflow-hidden rounded-xl border p-1.5 pl-2 text-left transition-colors',
                            ev.inLibrary
                              ? 'border-emerald-500/35 bg-emerald-500/10 hover:border-emerald-500/70'
                              : ev.downloaded
                                ? 'border-sky-500/35 bg-sky-500/10 hover:border-sky-500/70'
                                : 'border-[var(--color-border)] bg-[var(--color-elevated)]/75 hover:border-[var(--color-accent)]',
                          )
                          const stripeCls = ev.inLibrary
                            ? 'bg-emerald-500'
                            : ev.downloaded
                              ? 'bg-sky-500'
                              : 'bg-[var(--color-accent)]'
                          const cardInner = (
                            <>
                              <span
                                aria-hidden="true"
                                className={cn('absolute inset-y-0 left-0 w-1', stripeCls)}
                              />
                              {ev.posterUrl ? (
                                <img
                                  src={ev.posterUrl}
                                  alt={ev.subName}
                                  loading="lazy"
                                  className="h-12 w-8 shrink-0 rounded-md bg-[var(--color-surface)] object-cover"
                                />
                              ) : null}
                              <div className="min-w-0 flex-1 space-y-0.5">
                                <p className="break-words text-[11px] font-semibold leading-snug text-[var(--color-text)]">
                                  {ev.subName || ev.title}
                                </p>
                                <div className="flex flex-wrap items-center gap-1 text-[10px] leading-tight text-[var(--color-muted)]">
                                  <span className="font-medium text-[var(--color-text)]/80">{epLabel}</span>
                                  {ev.inLibrary ? (
                                    <span className="rounded bg-emerald-500/20 px-1 py-0.5 font-medium text-emerald-700 dark:text-emerald-300">
                                      已入库
                                    </span>
                                  ) : ev.downloaded ? (
                                    <span className="rounded bg-sky-500/20 px-1 py-0.5 font-medium text-sky-700 dark:text-sky-300">
                                      已推送
                                    </span>
                                  ) : null}
                                </div>
                              </div>
                            </>
                          )
                          const tooltip = `${ev.subName || ev.title} · ${epLabel}${ev.episodeTitle ? ` · ${ev.episodeTitle}` : ''}`
                          if (ev.subId && onSelectTVSub && ev.mediaType === 'tv') {
                            return (
                              <button
                                key={ev.id}
                                type="button"
                                onClick={() => onSelectTVSub(ev.subId!)}
                                title={tooltip}
                                className={cn(cardCls, 'cursor-pointer')}
                              >
                                {cardInner}
                              </button>
                            )
                          }
                          if (ev.mikanSubId) {
                            return (
                              <Link key={ev.id} to="/mikan" title={tooltip} className={cardCls}>
                                {cardInner}
                              </Link>
                            )
                          }
                          return (
                            <div key={ev.id} title={tooltip} className={cardCls}>
                              {cardInner}
                            </div>
                          )
                        })}
                      </div>
                    </div>
                )
              })}
            </div>
          </div>

          {/* Mobile & Agenda List for Selected Month */}
          <Card className="md:hidden">
            <CardContent className="divide-y divide-[var(--color-border)] p-0">
              {monthEvents.length === 0 ? (
                <div className="flex flex-col items-center gap-2 py-10 text-sm text-[var(--color-muted)]">
                  <CalendarIcon className="h-6 w-6 opacity-60" />
                  <span>{year} 年 {month + 1} 月暂无匹配的订阅播出日程</span>
                </div>
              ) : (
                monthEvents.map((ev) => (
                  <div key={ev.id} className="flex items-center gap-3 p-3.5">
                    {ev.posterUrl ? (
                      <img
                        src={ev.posterUrl}
                        alt={ev.subName}
                        className="h-14 w-10 shrink-0 rounded-md object-cover"
                        loading="lazy"
                      />
                    ) : null}
                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-center gap-1.5 text-xs text-[var(--color-muted)]">
                        <span className="whitespace-nowrap">{ev.date}</span>
                        <Badge variant="outline">{sourceBadgeLabel(ev)}</Badge>
                        {ev.inLibrary ? (
                          <Badge variant="success">已入库</Badge>
                        ) : ev.downloaded ? (
                          <Badge variant="default">已推送</Badge>
                        ) : null}
                      </div>
                      <p className="mt-0.5 break-words text-sm font-semibold">{ev.subName || ev.title}</p>
                      <p className="text-xs text-[var(--color-muted)]">
                        {formatSeasonEpisodeLabel(ev)}
                        {ev.episodeTitle ? ` · ${ev.episodeTitle}` : ''}
                      </p>
                    </div>
                    {ev.subId && ev.mediaType === 'tv' && onSelectTVSub ? (
                      <Button size="sm" variant="outline" onClick={() => onSelectTVSub(ev.subId!)}>
                        详情
                      </Button>
                    ) : ev.mikanSubId ? (
                      <Link
                        to="/mikan"
                        className="shrink-0 whitespace-nowrap rounded-lg border border-[var(--color-border)] px-2.5 py-1 text-xs"
                      >
                        Mikan
                      </Link>
                    ) : null}
                  </div>
                ))
              )}
            </CardContent>
          </Card>

          {monthEvents.length === 0 ? (
            <p className="hidden text-center text-xs text-[var(--color-muted)] md:block">
              本月暂无电视剧 / Mikan 分集首播记录（可通过上方月份切换或绑定 TMDB ID 查看）
            </p>
          ) : null}
        </>
      )}
    </div>
  )
}
