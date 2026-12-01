import * as React from 'react'
import { cva, type VariantProps } from 'class-variance-authority'
import { cn } from '@/lib/utils'

const alertVariants = cva('rounded border px-3 py-2 text-[13px]', {
  variants: {
    variant: {
      info: 'border-slate-200 bg-white text-slate-700',
      warning: 'border-amber-300 bg-amber-50 text-amber-900',
      error: 'border-red-300 bg-red-50 text-red-900',
    },
  },
  defaultVariants: { variant: 'info' },
})

export interface AlertProps extends React.HTMLAttributes<HTMLDivElement>, VariantProps<typeof alertVariants> {}

export function Alert({ className, variant, ...props }: AlertProps) {
  return <div role="alert" className={cn(alertVariants({ variant }), className)} {...props} />
}
