import * as React from 'react'
import { cva, type VariantProps } from 'class-variance-authority'
import { cn } from '@/lib/utils'

const badgeVariants = cva(
  'inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap rounded-full border px-2.5 py-0.5 text-xs font-medium',
  {
    variants: {
      variant: {
        default: 'border-transparent bg-[var(--color-accent)] text-white',
        success:
          'border-emerald-500/30 bg-emerald-500/15 text-[light-dark(#047857,#6ee7b7)]',
        warning:
          'border-amber-500/30 bg-amber-500/15 text-[light-dark(#b45309,#fcd34d)]',
        danger:
          'border-rose-500/30 bg-rose-500/15 text-[light-dark(#be123c,#fda4af)]',
        outline:
          'border-[var(--color-border)] bg-transparent text-[var(--color-muted)]',
      },
    },
    defaultVariants: {
      variant: 'default',
    },
  },
)

export interface BadgeProps
  extends React.HTMLAttributes<HTMLSpanElement>,
    VariantProps<typeof badgeVariants> {}

export function Badge({ className, variant, ...props }: BadgeProps) {
  return <span className={cn(badgeVariants({ variant }), className)} {...props} />
}
