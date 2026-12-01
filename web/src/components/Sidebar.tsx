import * as React from 'react'
import { Plus } from 'lucide-react'
import { cn } from '@/lib/utils'
import { Button } from './ui/button'

/** Left column list used by the Equipment and Scenarios sections. */
export function Sidebar({ title, onAdd, addLabel, children }: { title: string; onAdd: () => void; addLabel: string; children: React.ReactNode }) {
  return (
    <aside className="sticky top-6 mt-12 flex max-h-[calc(100vh-10.5rem)] w-64 shrink-0 flex-col overflow-hidden rounded-lg border border-slate-200 bg-white shadow-sm">
      <div className="flex h-10 shrink-0 items-center justify-between border-b border-slate-200 px-3">
        <h1 className="font-semibold">{title}</h1>
        <Button size="xs" variant="default" onClick={onAdd}>
          <Plus />
          {addLabel}
        </Button>
      </div>
      <div className="min-h-0 flex-1 overflow-y-auto py-1">{children}</div>
    </aside>
  )
}

export function SidebarItem({
  active,
  onClick,
  title,
  subtitle,
  marks,
  actions,
}: {
  active: boolean
  onClick: () => void
  title: React.ReactNode
  subtitle?: React.ReactNode
  marks?: React.ReactNode
  actions?: React.ReactNode
}) {
  return (
    <div
      className={cn(
        'group flex items-center gap-1 border-l-2 pr-1.5 pl-2.5',
        active ? 'border-candy-500 bg-candy-50' : 'border-transparent hover:bg-slate-50',
      )}
    >
      <button className="min-w-0 flex-1 cursor-pointer py-1.5 text-left" onClick={onClick}>
        <div className="flex items-center gap-1.5">
          <span className="truncate font-medium">{title}</span>
          {marks}
        </div>
        {subtitle && <div className="truncate text-xs text-slate-500">{subtitle}</div>}
      </button>
      {actions && <div className="flex shrink-0 items-center opacity-0 group-focus-within:opacity-100 group-hover:opacity-100">{actions}</div>}
    </div>
  )
}

export function EmptyState({ children }: { children: React.ReactNode }) {
  return <div className="mt-12 flex min-h-64 items-center justify-center rounded-lg border border-dashed border-slate-300 p-8 text-center text-slate-500">{children}</div>
}
