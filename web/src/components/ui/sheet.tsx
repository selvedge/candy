import * as React from 'react'
import * as DialogPrimitive from '@radix-ui/react-dialog'
import { X } from 'lucide-react'
import { cn } from '@/lib/utils'
import { DialogOverlay } from './dialog'

export const Sheet = DialogPrimitive.Root
export const SheetTrigger = DialogPrimitive.Trigger
export const SheetTitle = DialogPrimitive.Title

/** Slide-over panel anchored to the right edge. */
export const SheetContent = React.forwardRef<
  React.ComponentRef<typeof DialogPrimitive.Content>,
  React.ComponentPropsWithoutRef<typeof DialogPrimitive.Content> & { title: string }
>(({ className, children, title, ...props }, ref) => (
  <DialogPrimitive.Portal>
    <DialogOverlay />
    <DialogPrimitive.Content
      ref={ref}
      aria-describedby={undefined}
      className={cn(
        'animate-slide-in fixed inset-y-0 right-0 z-50 flex w-[min(54rem,100vw)] flex-col border-l border-slate-200 bg-slate-100 shadow-2xl focus:outline-none',
        className,
      )}
      {...props}
    >
      <div className="flex h-11 shrink-0 items-center justify-between border-b border-slate-200 bg-white px-4">
        <DialogPrimitive.Title className="text-[15px] font-semibold">{title}</DialogPrimitive.Title>
        <DialogPrimitive.Close className="cursor-pointer rounded p-1 text-slate-500 hover:bg-slate-100 hover:text-slate-900" aria-label="Close">
          <X className="size-4" />
        </DialogPrimitive.Close>
      </div>
      <div className="min-h-0 flex-1 overflow-y-auto p-4">{children}</div>
    </DialogPrimitive.Content>
  </DialogPrimitive.Portal>
))
SheetContent.displayName = 'SheetContent'
