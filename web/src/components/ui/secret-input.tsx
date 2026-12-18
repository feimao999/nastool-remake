import { useEffect, useRef, useState } from 'react'
import { Check, Copy, Eye, EyeOff, Loader2 } from 'lucide-react'
import { SECRET_UNCHANGED, SecretRevealTarget, revealSecret } from '@/lib/api'
import { cn } from '@/lib/utils'

const MASK_SENTINEL = '••••••••••••'

function legacyCopy(text: string): boolean {
  const previousFocus = document.activeElement as HTMLElement | null
  const field = document.createElement('textarea')
  field.value = text
  field.setAttribute('readonly', '')
  field.style.cssText = 'position:fixed;inset-block-start:0;opacity:0'
  document.body.append(field)
  field.select()
  try {
    return document.execCommand('copy')
  } finally {
    field.remove()
    previousFocus?.focus({ preventScroll: true })
  }
}

async function copyText(text: string): Promise<boolean> {
  if (!text) return false
  try {
    await navigator.clipboard.writeText(text)
    return true
  } catch {
    return legacyCopy(text)
  }
}

export interface SecretInputProps {
  id?: string
  value: string
  onChange: (next: string) => void
  hasSaved?: boolean
  revealTarget?: SecretRevealTarget
  revealId?: string
  placeholder?: string
  autoComplete?: string
  showCopy?: boolean
  className?: string
  disabled?: boolean
  readOnly?: boolean
}

export function SecretInput({
  id,
  value,
  onChange,
  hasSaved = false,
  revealTarget,
  revealId,
  placeholder,
  autoComplete = 'off',
  showCopy = true,
  className,
  disabled = false,
  readOnly = false,
}: SecretInputProps) {
  const [visible, setVisible] = useState(false)
  const [loading, setLoading] = useState(false)
  const [copyState, setCopyState] = useState<'idle' | 'copied' | 'failed'>('idle')
  const [statusMsg, setStatusMsg] = useState('')
  const timerRef = useRef<number | null>(null)

  const isMaskedSentinel = value === SECRET_UNCHANGED && hasSaved

  useEffect(() => {
    setVisible(false)
    setCopyState('idle')
    setStatusMsg('')
  }, [revealTarget, revealId])

  useEffect(() => {
    return () => {
      if (timerRef.current !== null) window.clearTimeout(timerRef.current)
    }
  }, [])

  const fetchRealIfNeeded = async (): Promise<string> => {
    if (!isMaskedSentinel) return value === SECRET_UNCHANGED ? '' : value
    if (!revealTarget) return ''
    setLoading(true)
    try {
      const plain = await revealSecret(revealTarget, revealId)
      onChange(plain)
      return plain
    } finally {
      setLoading(false)
    }
  }

  const handleToggleVisible = async () => {
    if (visible) {
      setVisible(false)
      return
    }
    if (isMaskedSentinel && revealTarget) {
      try {
        await fetchRealIfNeeded()
        setVisible(true)
      } catch {
        setStatusMsg('读取密钥失败')
      }
      return
    }
    setVisible(true)
  }

  const handleCopy = async () => {
    if (timerRef.current !== null) window.clearTimeout(timerRef.current)
    let text = value === SECRET_UNCHANGED ? '' : value
    if (isMaskedSentinel && revealTarget) {
      try {
        text = await fetchRealIfNeeded()
      } catch {
        setCopyState('failed')
        setStatusMsg('读取失败')
        return
      }
    }
    const ok = await copyText(text)
    setCopyState(ok ? 'copied' : 'failed')
    setStatusMsg(ok ? '已复制' : '复制失败')
    timerRef.current = window.setTimeout(() => {
      setCopyState('idle')
      setStatusMsg('')
    }, 2000)
  }

  const displayValue = isMaskedSentinel ? MASK_SENTINEL : value === SECRET_UNCHANGED ? '' : value
  const canCopy = showCopy && (isMaskedSentinel ? Boolean(revealTarget) : displayValue.length > 0)

  return (
    <div className={cn('relative flex items-center', className)}>
      <input
        id={id}
        type={visible ? 'text' : 'password'}
        value={displayValue}
        disabled={disabled}
        readOnly={readOnly}
        autoComplete={autoComplete}
        spellCheck={false}
        placeholder={placeholder}
        onChange={(e) => {
          if (readOnly) return
          const next = e.target.value
          if (isMaskedSentinel) {
            if (next.startsWith(MASK_SENTINEL)) {
              onChange(next.slice(MASK_SENTINEL.length))
            } else if (next.length < MASK_SENTINEL.length) {
              onChange('')
            } else {
              onChange(next)
            }
            return
          }
          onChange(next)
        }}
        className={cn(
          'flex h-10 w-full rounded-xl border border-[var(--color-border)] bg-[var(--color-elevated)]/80 px-3 py-2 text-sm text-[var(--color-text)] placeholder:text-[var(--color-muted)] transition-colors focus-visible:outline-2 focus-visible:outline-[var(--color-accent)] disabled:cursor-not-allowed disabled:opacity-50',
          showCopy ? 'pr-20' : 'pr-10',
        )}
      />
      <div className="absolute right-1.5 flex items-center gap-0.5">
        <button
          type="button"
          onClick={() => void handleToggleVisible()}
          disabled={disabled || loading}
          aria-label={visible ? '隐藏内容' : '显示内容'}
          title={visible ? '隐藏内容' : isMaskedSentinel ? '点击验证并显示原值' : '显示内容'}
          className="inline-flex h-7 min-w-7 items-center justify-center rounded-lg text-[var(--color-muted)] transition-colors hover:bg-[var(--color-surface)] hover:text-[var(--color-text)] cursor-pointer disabled:opacity-40"
        >
          {loading ? (
            <Loader2 className="h-3.5 w-3.5 animate-spin" aria-hidden="true" />
          ) : visible ? (
            <EyeOff className="h-3.5 w-3.5" aria-hidden="true" />
          ) : (
            <Eye className="h-3.5 w-3.5" aria-hidden="true" />
          )}
        </button>
        {showCopy ? (
          <button
            type="button"
            onClick={() => void handleCopy()}
            disabled={disabled || loading || !canCopy}
            aria-label="复制密钥"
            title={copyState === 'copied' ? '已复制到剪贴板' : '复制'}
            className="inline-flex h-7 min-w-7 items-center justify-center rounded-lg text-[var(--color-muted)] transition-colors hover:bg-[var(--color-surface)] hover:text-[var(--color-text)] cursor-pointer disabled:opacity-35"
          >
            {copyState === 'copied' ? (
              <Check className="h-3.5 w-3.5 text-emerald-500" aria-hidden="true" />
            ) : (
              <Copy className="h-3.5 w-3.5" aria-hidden="true" />
            )}
          </button>
        ) : null}
      </div>
      <span role="status" className="sr-only">
        {statusMsg}
      </span>
    </div>
  )
}
