import * as React from 'react'
import { cn } from '@/lib/utils'

export interface CheckboxProps extends Omit<React.InputHTMLAttributes<HTMLInputElement>, 'type' | 'onChange'> {
  label?: React.ReactNode
  onCheckedChange?: (checked: boolean) => void
}

export function Checkbox({ label, className, onCheckedChange, disabled, ...props }: CheckboxProps) {
  return (
    <label className={cn('inline-flex items-center gap-1.5 select-none', disabled ? 'text-slate-400' : 'cursor-pointer', className)}>
      <input
        type="checkbox"
        disabled={disabled}
        className="size-3.5 cursor-pointer accent-slate-800 disabled:cursor-not-allowed"
        onChange={(e) => onCheckedChange?.(e.target.checked)}
        {...props}
      />
      {label}
    </label>
  )
}
