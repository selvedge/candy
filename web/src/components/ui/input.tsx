import * as React from 'react'
import { cn } from '@/lib/utils'

export const inputClass =
  'h-7 w-full min-w-0 rounded border border-slate-300 bg-white px-2 text-slate-900 placeholder:text-slate-400 focus-visible:border-slate-500 focus-visible:ring-2 focus-visible:ring-slate-300 focus-visible:outline-none disabled:cursor-not-allowed disabled:bg-slate-100 disabled:text-slate-500 aria-[invalid=true]:border-red-500 aria-[invalid=true]:ring-2 aria-[invalid=true]:ring-red-200'

export interface InputProps extends React.InputHTMLAttributes<HTMLInputElement> {
  invalid?: boolean
}

export const Input = React.forwardRef<HTMLInputElement, InputProps>(({ className, invalid, ...props }, ref) => (
  <input
    ref={ref}
    aria-invalid={invalid || undefined}
    autoComplete="off"
    spellCheck={false}
    className={cn(inputClass, className)}
    {...props}
  />
))
Input.displayName = 'Input'
