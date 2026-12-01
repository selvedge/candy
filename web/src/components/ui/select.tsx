import * as React from 'react'
import { cn } from '@/lib/utils'
import { inputClass } from './input'

export interface SelectProps extends React.SelectHTMLAttributes<HTMLSelectElement> {
  invalid?: boolean
}

/** Native select with the tool's input styling: fast, keyboard friendly, fine in dense tables. */
export const Select = React.forwardRef<HTMLSelectElement, SelectProps>(({ className, invalid, ...props }, ref) => (
  <select ref={ref} aria-invalid={invalid || undefined} className={cn(inputClass, 'cursor-pointer pr-6 pl-1.5', className)} {...props} />
))
Select.displayName = 'Select'
