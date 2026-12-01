import * as React from 'react'
import { cn } from '@/lib/utils'

/** Label above a control, with an optional error line. */
export function Field({
  label,
  error,
  hint,
  className,
  children,
}: {
  label: React.ReactNode
  error?: string | null
  hint?: React.ReactNode
  className?: string
  children: React.ReactNode
}) {
  return (
    <div className={cn('flex min-w-0 flex-col gap-1', className)}>
      <span className="text-[11px] font-semibold tracking-wide text-slate-500 uppercase">{label}</span>
      {children}
      {error ? <span className="text-xs text-red-700">{error}</span> : hint ? <span className="text-xs text-slate-500">{hint}</span> : null}
    </div>
  )
}

export function Panel({ className, ...props }: React.HTMLAttributes<HTMLDivElement>) {
  return <section className={cn('overflow-hidden rounded-lg border border-slate-200 bg-white shadow-sm', className)} {...props} />
}

export function PanelHeader({ className, ...props }: React.HTMLAttributes<HTMLDivElement>) {
  return <div className={cn('flex min-h-9 flex-wrap items-center gap-2 border-b border-slate-200 px-3 py-1', className)} {...props} />
}

export function PanelTitle({ className, ...props }: React.HTMLAttributes<HTMLHeadingElement>) {
  return <h2 className={cn('text-[13px] font-semibold', className)} {...props} />
}
