import { Lock, RefreshCw } from 'lucide-react'
import type { Refusal } from '@/lib/api'
import { Alert } from './ui/alert'
import { Button } from './ui/button'

/** Lock, stale-version and save-refusal notices shared by the equipment and scenario editors. */
export function DocBanners({
  kind,
  locked,
  stale,
  error,
  onReload,
}: {
  kind: 'equipment' | 'scenario'
  locked: boolean
  stale: boolean
  error: Refusal | null
  onReload: () => void
}) {
  const conflict = !locked && (stale || error?.status === 409)
  return (
    <>
      {locked && (
        <Alert variant="info" className="flex items-center gap-2">
          <Lock className="size-4 shrink-0 text-sky-700" />
          {kind === 'equipment'
            ? 'This equipment is part of the running scenario. It cannot be edited until the run stops.'
            : 'This scenario is running. It cannot be edited until the run stops.'}
        </Alert>
      )}
      {conflict && (
        <Alert variant="warning" className="flex flex-wrap items-center gap-3">
          <div className="min-w-0 flex-1">
            <div className="font-semibold">The file changed since you opened it</div>
            <div>
              {error?.status === 409 ? `${error.text}. ` : ''}
              Another operator saved this {kind}, or its file was edited on disk, so your save is refused. Reload to get the current
              version; the unsaved changes shown here will be lost.
            </div>
          </div>
          <Button onClick={onReload}>
            <RefreshCw />
            Reload
          </Button>
        </Alert>
      )}
      {error && !(conflict && error.status === 409) && (
        <Alert variant="error">
          <span className="font-semibold">Save refused. </span>
          {error.field && <span className="mr-1 rounded bg-red-100 px-1 font-mono text-xs">{error.field}</span>}
          {error.text}
        </Alert>
      )}
    </>
  )
}
