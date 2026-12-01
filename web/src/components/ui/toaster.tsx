import { CircleAlert, CircleCheck, Info, X } from 'lucide-react'
import { useToasts } from '@/store/toast'
import { cn } from '@/lib/utils'

export function Toaster() {
  const toasts = useToasts((s) => s.toasts)
  const dismiss = useToasts((s) => s.dismiss)
  return (
    <div className="pointer-events-none fixed right-4 bottom-4 z-[70] flex w-[min(26rem,calc(100vw-2rem))] flex-col gap-2" aria-live="polite">
      {toasts.map((t) => (
        <div
          key={t.id}
          role="status"
          className={cn(
            'animate-fade-in pointer-events-auto flex items-start gap-2 rounded-md border bg-white px-3 py-2 shadow-lg',
            t.kind === 'error' ? 'border-red-300' : t.kind === 'success' ? 'border-emerald-300' : 'border-slate-300',
          )}
        >
          {t.kind === 'error' ? (
            <CircleAlert className="mt-0.5 size-4 shrink-0 text-red-600" />
          ) : t.kind === 'success' ? (
            <CircleCheck className="mt-0.5 size-4 shrink-0 text-emerald-600" />
          ) : (
            <Info className="mt-0.5 size-4 shrink-0 text-slate-500" />
          )}
          <div className="min-w-0 flex-1 break-words">{t.text}</div>
          <button className="cursor-pointer rounded p-0.5 text-slate-400 hover:text-slate-800" onClick={() => dismiss(t.id)} aria-label="Dismiss">
            <X className="size-3.5" />
          </button>
        </div>
      ))}
    </div>
  )
}
