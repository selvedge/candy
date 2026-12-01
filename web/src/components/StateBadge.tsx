import type { InterfaceState } from '@/lib/types'
import { cn } from '@/lib/utils'
import { Badge } from './ui/badge'

const LABEL: Record<InterfaceState, string> = {
  up: 'Up',
  down: 'Down',
  'error-warning': 'Error warning',
  'error-passive': 'Error passive',
  'bus-off': 'Bus-off',
  absent: 'Absent',
}

const VARIANT: Record<InterfaceState, 'green' | 'neutral' | 'amber' | 'red' | 'outline'> = {
  up: 'green',
  down: 'neutral',
  'error-warning': 'amber',
  'error-passive': 'amber',
  'bus-off': 'red',
  absent: 'outline',
}

const DOT: Record<InterfaceState, string> = {
  up: 'bg-emerald-500',
  down: 'bg-slate-400',
  'error-warning': 'bg-amber-500',
  'error-passive': 'bg-amber-500',
  'bus-off': 'bg-red-600',
  absent: 'bg-slate-300',
}

export function StateBadge({ state }: { state: InterfaceState }) {
  return <Badge variant={VARIANT[state] ?? 'neutral'}>{LABEL[state] ?? state}</Badge>
}

export function StateDot({ state, className }: { state: InterfaceState; className?: string }) {
  return <span className={cn('inline-block size-2 rounded-full', DOT[state] ?? 'bg-slate-400', className)} />
}
