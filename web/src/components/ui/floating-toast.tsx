import { useEffect } from 'react'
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
        'pointer-events-auto flex w-[min(92vw,24rem)] items-start gap-2.5 rounded-2xl border px-4 py-3 text-sm shadow-lg backdrop-blur-md transition-all',
        isSuccess
          ? 'border-emerald-500/35 bg-[light-dark(rgba(236,253,245,0.95),rgba(6,78,59,0.9))] text-[light-dark(#065f46,#d1fae5)]'
          : 'border-rose-500/35 bg-[light-dark(rgba(255,241,242,0.95),rgba(136,19,55,0.9))] text-[light-dark(#9f1239,#ffe4e6)]',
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
        className="shrink-0 rounded-lg p-0.5 opacity-70 transition-opacity hover:opacity-100 cursor-pointer"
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
  if (items.length === 0) return null
  return (
    <div
      aria-live="polite"
      className="pointer-events-none fixed top-16 right-4 z-50 flex flex-col gap-2 sm:right-6"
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
