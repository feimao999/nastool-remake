import { useEffect, useLayoutEffect, useRef } from 'react'
import { AlertCircle, CheckCircle2, X } from 'lucide-react'
import { cn } from '@/lib/utils'

export interface FloatingToastItem {
  id: number
  type: 'success' | 'error'
  message: string
}

interface FloatingToastStackProps {
  items: FloatingToastItem[]
  onDismiss: (id: number) => void
  durationMs?: number
}

function FloatingToastCard({
  item,
  onDismiss,
  durationMs,
}: {
  item: FloatingToastItem
  onDismiss: (id: number) => void
  durationMs: number
}) {
  useEffect(() => {
    const timer = window.setTimeout(() => onDismiss(item.id), durationMs)
    return () => window.clearTimeout(timer)
  }, [item.id, durationMs, onDismiss])

  const isSuccess = item.type === 'success'
  return (
    <div
      role={isSuccess ? 'status' : 'alert'}
      className={cn(
        'pointer-events-auto flex w-full max-w-sm items-start gap-2.5 rounded-2xl border px-4 py-3 text-sm shadow-lg backdrop-blur-md transition-all md:w-[min(92vw,24rem)]',
        isSuccess
          ? 'border-emerald-500/35 bg-[light-dark(rgba(236,253,245,0.96),rgba(6,78,59,0.92))] text-[light-dark(#065f46,#d1fae5)]'
          : 'border-rose-500/35 bg-[light-dark(rgba(255,241,242,0.96),rgba(136,19,55,0.92))] text-[light-dark(#9f1239,#ffe4e6)]',
      )}
    >
      {isSuccess ? (
        <CheckCircle2 className="mt-0.5 h-4 w-4 shrink-0" />
      ) : (
        <AlertCircle className="mt-0.5 h-4 w-4 shrink-0" />
      )}
      <span className="min-w-0 flex-1 leading-snug break-words">{item.message}</span>
      <button
        type="button"
        onClick={() => onDismiss(item.id)}
        aria-label="关闭提示"
        className="shrink-0 cursor-pointer rounded-lg p-0.5 opacity-70 transition-opacity hover:opacity-100"
      >
        <X className="h-3.5 w-3.5" />
      </button>
    </div>
  )
}

export function FloatingToastStack({
  items,
  onDismiss,
  durationMs = 3800,
}: FloatingToastStackProps) {
  const containerRef = useRef<HTMLDivElement>(null)
  const latestId = items.length > 0 ? items[items.length - 1].id : 0

  // Promote toast container to browser top-layer whenever a new toast arrives,
  // ensuring toasts always float cleanly above native <dialog> modals.
  useLayoutEffect(() => {
    const el = containerRef.current as
      | (HTMLDivElement & { showPopover?: () => void; hidePopover?: () => void })
      | null
    if (!el || typeof el.showPopover !== 'function') return

    if (items.length > 0) {
      try {
        if (el.matches(':popover-open')) {
          el.hidePopover?.()
        }
        el.showPopover()
      } catch {
        // Fallback cleanly to fixed z-index positioning if popover API throws
      }
    } else {
      try {
        if (el.matches(':popover-open')) {
          el.hidePopover?.()
        }
      } catch {
        // Ignore
      }
    }
  }, [items.length, latestId])

  if (items.length === 0) return null
  return (
    <div
      ref={containerRef}
      popover="manual"
      aria-live="polite"
      className="toast-popover pointer-events-none fixed top-[4.25rem] right-3 left-3 z-[100] m-0 flex flex-col items-end gap-2 border-0 bg-transparent p-0 md:top-6 md:right-6 md:left-auto"
    >
      {items.map((item) => (
        <FloatingToastCard
          key={item.id}
          item={item}
          onDismiss={onDismiss}
          durationMs={durationMs}
        />
      ))}
    </div>
  )
}
