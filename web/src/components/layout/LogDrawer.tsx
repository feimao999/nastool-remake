import { useEffect, useId, useRef, useState } from 'react'
import { Download, Pause, Play, Terminal, Trash2, X } from 'lucide-react'
import { LogEntry, apiRequest } from '@/lib/api'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'

export function LogDrawer() {
  const dlgRef = useRef<HTMLDialogElement>(null)
  const listRef = useRef<HTMLDivElement>(null)
  const titleId = useId()
  const [open, setOpen] = useState(false)
  const [paused, setPaused] = useState(false)
  const [levelFilter, setLevelFilter] = useState<'ALL' | 'INFO' | 'WARN' | 'ERROR'>('ALL')
  const [sourceFilter, setSourceFilter] = useState('all')
  const [entries, setEntries] = useState<LogEntry[]>([])

  useEffect(() => {
    if (!open) return
    const params = new URLSearchParams()
    if (levelFilter !== 'ALL') params.set('level', levelFilter)
    if (sourceFilter !== 'all') params.set('source', sourceFilter)

    setEntries([])
    const es = new EventSource(`/api/logs/stream?${params.toString()}`)
    es.addEventListener('log', (ev) => {
      if (paused) return
      try {
        const parsed = JSON.parse((ev as MessageEvent<string>).data) as LogEntry
        setEntries((prev) => {
          if (prev.some((x) => x.id === parsed.id)) return prev
          const next = [...prev, parsed]
          return next.length > 1000 ? next.slice(next.length - 1000) : next
        })
      } catch {
        // Ignore malformed SSE payload
      }
    })
    return () => {
      es.close()
    }
  }, [open, levelFilter, sourceFilter, paused])

  useEffect(() => {
    if (!open || paused || !listRef.current) return
    listRef.current.scrollTop = listRef.current.scrollHeight
  }, [entries, open, paused])

  const openPanel = () => {
    setOpen(true)
    dlgRef.current?.showModal()
  }

  useEffect(() => {
    const onExternalOpen = () => {
      setOpen(true)
      dlgRef.current?.showModal()
    }
    window.addEventListener('nastool:open-logs', onExternalOpen)
    return () => window.removeEventListener('nastool:open-logs', onExternalOpen)
  }, [])

  const closePanel = () => {
    dlgRef.current?.close()
    setOpen(false)
  }

  const exportLogs = () => {
    const params = new URLSearchParams()
    if (levelFilter !== 'ALL') params.set('level', levelFilter)
    if (sourceFilter !== 'all') params.set('source', sourceFilter)
    const a = document.createElement('a')
    a.href = `/api/logs/export?${params.toString()}`
    a.download = ''
    document.body.appendChild(a)
    a.click()
    a.remove()
  }

  return (
    <>
      <button
        type="button"
        onClick={openPanel}
        aria-label="打开实时日志控制台"
        className="fixed right-6 bottom-6 z-40 hidden items-center gap-2 rounded-full border border-[var(--color-border)] bg-[var(--color-elevated)]/95 px-3.5 py-2 text-xs font-medium shadow-lg backdrop-blur-md transition-transform hover:scale-105 hover:border-[var(--color-accent)] cursor-pointer md:inline-flex"
      >
        <Terminal className="h-4 w-4 text-[var(--color-accent)]" />
        <span>实时日志</span>
      </button>

      <dialog
        ref={dlgRef}
        aria-labelledby={titleId}
        closedby="any"
        onClose={() => setOpen(false)}
        className="app-dialog w-[min(96vw,56rem)]"
      >
        <div className="flex flex-col p-4 sm:p-5">
          <div className="sticky top-0 z-10 -mx-4 -mt-4 flex flex-wrap items-center justify-between gap-2 border-b border-[var(--color-border)] bg-[var(--color-elevated)] px-4 pt-4 pb-3 sm:-mx-5 sm:-mt-5 sm:px-5 sm:pt-5">
            <div className="flex items-center gap-2">
              <Terminal className="h-4 w-4 text-[var(--color-accent)]" />
              <h2 id={titleId} className="text-base font-semibold">
                实时日志控制台
              </h2>
            </div>
            <div className="flex flex-wrap items-center gap-1.5">
              <select
                value={levelFilter}
                onChange={(e) => setLevelFilter(e.target.value as 'ALL' | 'INFO' | 'WARN' | 'ERROR')}
                aria-label="按日志级别筛选"
                className="h-8 rounded-lg border border-[var(--color-border)] bg-[var(--color-surface)] px-2 text-xs"
              >
                <option value="ALL">全部级别</option>
                <option value="INFO">INFO</option>
                <option value="WARN">WARN</option>
                <option value="ERROR">ERROR</option>
              </select>
              <select
                value={sourceFilter}
                onChange={(e) => setSourceFilter(e.target.value)}
                aria-label="按模块筛选"
                className="h-8 rounded-lg border border-[var(--color-border)] bg-[var(--color-surface)] px-2 text-xs"
              >
                <option value="all">全部模块</option>
                <option value="ai">AI 搜索</option>
                <option value="mikan">Mikan</option>
                <option value="subscribe">订阅 / RSS</option>
                <option value="transfer">整理 / 同步</option>
                <option value="downloader">下载器</option>
                <option value="notify">消息通知</option>
                <option value="backup">备份恢复</option>
              </select>
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={exportLogs}
                title="导出当前筛选范围的日志为文本文件"
              >
                <Download className="h-3.5 w-3.5" />
                导出日志
              </Button>
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={() => setPaused((p) => !p)}
              >
                {paused ? <Play className="h-3.5 w-3.5" /> : <Pause className="h-3.5 w-3.5" />}
                {paused ? '继续' : '暂停'}
              </Button>
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={async () => {
                  await apiRequest('/api/logs', { method: 'DELETE' })
                  setEntries([])
                }}
              >
                <Trash2 className="h-3.5 w-3.5" />
                清空
              </Button>
              <Button type="button" size="sm" variant="ghost" onClick={closePanel} aria-label="关闭日志">
                <X className="h-4 w-4" />
              </Button>
            </div>
          </div>

          <div
            ref={listRef}
            className="mt-3 h-[56dvh] overflow-y-auto rounded-xl border border-[var(--color-border)] bg-slate-950 p-3 font-mono text-xs leading-relaxed text-slate-200"
          >
            {entries.length === 0 ? (
              <p className="py-12 text-center text-slate-400">等待日志输出...</p>
            ) : (
              entries.map((e) => (
                <div
                  key={e.id}
                  className="flex flex-col gap-0.5 border-b border-white/5 py-1.5 last:border-b-0 sm:flex-row sm:gap-2 sm:py-1"
                >
                  <div className="flex items-center gap-2 text-[11px] sm:contents sm:text-xs">
                    <span className="shrink-0 text-slate-500">{e.time}</span>
                    <span
                      className={cn(
                        'shrink-0 font-semibold sm:w-12',
                        e.level === 'ERROR'
                          ? 'text-rose-400'
                          : e.level === 'WARN'
                            ? 'text-amber-400'
                            : 'text-emerald-400',
                      )}
                    >
                      {e.level}
                    </span>
                    <span
                      className={cn(
                        'shrink-0 truncate sm:w-20',
                        e.source === 'ai' ? 'text-cyan-300 font-semibold' : 'text-indigo-300',
                      )}
                    >
                      [{e.source}]
                    </span>
                  </div>
                  <span className="min-w-0 break-words whitespace-pre-wrap">{e.message}</span>
                </div>
              ))
            )}
          </div>
        </div>
      </dialog>
    </>
  )
}
