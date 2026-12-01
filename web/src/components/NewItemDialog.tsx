import { useState } from 'react'
import { ApiError } from '@/lib/api'
import { slugify } from '@/lib/utils'
import { Button } from './ui/button'
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from './ui/dialog'
import { Field } from './ui/field'
import { Input } from './ui/input'

/** Asks for a display name and a slug, then calls onCreate. Stays open and shows the error when the server refuses. */
export function NewItemDialog({
  kind,
  open,
  onOpenChange,
  onCreate,
}: {
  kind: string
  open: boolean
  onOpenChange: (open: boolean) => void
  onCreate: (id: string, name: string) => Promise<void>
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      {open && <Body kind={kind} onCreate={onCreate} onClose={() => onOpenChange(false)} />}
    </Dialog>
  )
}

function Body({ kind, onCreate, onClose }: { kind: string; onCreate: (id: string, name: string) => Promise<void>; onClose: () => void }) {
  const [name, setName] = useState('')
  const [slug, setSlug] = useState<string | null>(null)
  const [error, setError] = useState<{ field?: string; text: string } | null>(null)
  const [busy, setBusy] = useState(false)
  const id = slug ?? slugify(name)
  const idOk = /^[a-z0-9_-]+$/.test(id)

  const submit = async () => {
    setBusy(true)
    setError(null)
    try {
      await onCreate(id, name.trim())
      onClose()
    } catch (err) {
      setError({ field: err instanceof ApiError ? err.field : undefined, text: err instanceof Error ? err.message : String(err) })
    } finally {
      setBusy(false)
    }
  }

  return (
    <DialogContent>
      <DialogHeader>
        <DialogTitle>New {kind}</DialogTitle>
      </DialogHeader>
      <form
        className="flex flex-col gap-3"
        onSubmit={(e) => {
          e.preventDefault()
          if (name.trim() && idOk && !busy) void submit()
        }}
      >
        <Field label="Name">
          <Input autoFocus value={name} onChange={(e) => setName(e.target.value)} invalid={error?.field === 'name'} />
        </Field>
        <Field
          label="Id"
          hint="Stable key and file name: lowercase letters, digits, hyphen, underscore. It cannot be changed later."
          error={id && !idOk ? 'Only lowercase letters, digits, hyphen and underscore.' : null}
        >
          <Input className="font-mono" value={id} onChange={(e) => setSlug(e.target.value)} invalid={(!!id && !idOk) || error?.field === 'id'} />
        </Field>
        {error && <div className="rounded border border-red-300 bg-red-50 px-2 py-1.5 text-red-800">{error.field ? `${error.field}: ` : ''}{error.text}</div>}
        <DialogFooter>
          <Button onClick={onClose}>Cancel</Button>
          <Button type="submit" variant="default" disabled={!name.trim() || !idOk || busy}>
            Create
          </Button>
        </DialogFooter>
      </form>
    </DialogContent>
  )
}
