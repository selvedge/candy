import { useState } from 'react'
import { Link, useNavigate, useParams, type NavigateFunction } from 'react-router-dom'
import { Copy, Lock, Plus, Save, Trash2, TriangleAlert, Undo2, X } from 'lucide-react'
import { DocBanners } from '@/components/DocBanners'
import { MessageEditor } from '@/components/MessageEditor'
import { NewItemDialog } from '@/components/NewItemDialog'
import { EmptyState, Sidebar, SidebarItem } from '@/components/Sidebar'
import { Alert } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Field, Panel, PanelHeader, PanelTitle } from '@/components/ui/field'
import { HexInput, NumInput } from '@/components/ui/hex-input'
import { Input } from '@/components/ui/input'
import { Tip } from '@/components/ui/tooltip'
import { ApiError, api, refusal, type Refusal } from '@/lib/api'
import { fmtHex, fmtId, idFits, resolveId } from '@/lib/hex'
import type { Equipment, EquipmentDoc, Message } from '@/lib/types'
import { clone, cn, uniqueSlug } from '@/lib/utils'
import { useApp } from '@/store/app'
import { confirm } from '@/store/confirm'
import { discardDraft, useDraft, useDrafts } from '@/store/drafts'
import { toast, toastError } from '@/store/toast'

const draftKey = (id: string) => `equipment:${id}`
const path = (id?: string) => (id ? `/equipment/${encodeURIComponent(id)}` : '/equipment')

function nodeText(eq: Equipment): string {
  const node = eq.node_id === null || eq.node_id === undefined ? 'No node ID' : `Node ID ${fmtHex(eq.node_id, 2)}`
  return eq.protocol ? `${eq.protocol} · ${node}` : node
}

/** Suggestions only; the protocol is free text. */
const PROTOCOL_SUGGESTIONS = ['CANopen', 'J1939', 'CAN Custom']

/** True when a message that takes the node ID has bits set where the node ID goes. */
function nodeBitsSet(eq: Equipment, msg: Message): boolean {
  if (!msg.uses_node_id || eq.node_id === null || eq.node_id === undefined) return false
  const shift = eq.node_id_shift ?? 0
  const width = eq.node_id_width || 8
  return Math.floor((msg.base_id || 0) / 2 ** shift) % 2 ** width !== 0
}

async function duplicateEquipment(doc: EquipmentDoc, navigate: NavigateFunction) {
  try {
    const copy = await api.duplicateEquipment(doc.id)
    useApp.getState().putEquipmentDoc(copy)
    navigate(path(copy.id))
  } catch (err) {
    toastError(err)
  }
}

async function deleteEquipment(doc: EquipmentDoc, navigate: NavigateFunction, isOpen: boolean) {
  const name = doc.equipment?.name || doc.id
  const ok = await confirm({
    title: `Delete equipment ${name}?`,
    body: 'Its file is removed from the library. This cannot be undone.',
    confirmLabel: 'Delete',
    destructive: true,
  })
  if (!ok) return
  try {
    await api.deleteEquipment(doc.id)
    discardDraft(draftKey(doc.id))
    useApp.setState((s) => ({ equipment: s.equipment.filter((d) => d.id !== doc.id) }))
    if (isOpen) navigate(path())
  } catch (err) {
    if (err instanceof ApiError && err.status === 409) {
      const names = err.scenarios ?? []
      await confirm({
        notice: true,
        title: `${name} cannot be deleted`,
        body: names.length
          ? `${err.message}\n\nIt is used by:\n${names.map((n) => `  •  ${n}`).join('\n')}\n\nRemove it from ${names.length === 1 ? 'that scenario' : 'those scenarios'} first.`
          : err.message,
      })
    } else {
      toastError(err)
    }
  }
}

export function EquipmentPage() {
  const { id } = useParams()
  const navigate = useNavigate()
  const docs = useApp((s) => s.equipment)
  // Live run state, not the fetched flag, so the lock clears the moment a run stops.
  const run = useApp((s) => s.run)
  const inRun = (eqId: string) => run.active && (run.equipment ?? []).some((e) => e.id === eqId)
  const loaded = useApp((s) => s.defsLoaded)
  const defsError = useApp((s) => s.defsError)
  const drafts = useDrafts((s) => s.entries)
  const [adding, setAdding] = useState(false)

  const sorted = [...docs].sort((a, b) => (a.equipment?.name || a.id).localeCompare(b.equipment?.name || b.id))
  const doc = docs.find((d) => d.id === id)

  return (
    <div className="h-full overflow-y-auto">
      <div className="mx-auto flex w-full max-w-7xl items-start gap-6 px-6 py-6">
      <Sidebar title="Equipment" addLabel="Add" onAdd={() => setAdding(true)}>
        {loaded && sorted.length === 0 && <div className="px-3 py-2 text-slate-500">The library is empty.</div>}
        {sorted.map((d) => (
          <SidebarItem
            key={d.id}
            active={d.id === id}
            onClick={() => navigate(path(d.id))}
            title={d.equipment?.name || d.id}
            subtitle={
              d.equipment
                ? `${nodeText(d.equipment)} · ${d.equipment.messages.length} message${d.equipment.messages.length === 1 ? '' : 's'}`
                : 'File cannot be read'
            }
            marks={
              <>
                {d.error && <Badge variant="red">broken</Badge>}
                {inRun(d.id) && (
                  <Tip text="Part of the running scenario">
                    <Lock className="size-3 shrink-0 text-sky-700" />
                  </Tip>
                )}
                {draftKey(d.id) in drafts && (
                  <Tip text="Unsaved changes">
                    <span className="size-2 shrink-0 rounded-full bg-amber-500" />
                  </Tip>
                )}
              </>
            }
            actions={
              <>
                {d.equipment && (
                  <Tip text="Duplicate">
                    <Button variant="ghost" size="icon-xs" aria-label={`Duplicate ${d.id}`} onClick={() => void duplicateEquipment(d, navigate)}>
                      <Copy />
                    </Button>
                  </Tip>
                )}
                <Tip text="Delete">
                  <Button variant="ghost" size="icon-xs" aria-label={`Delete ${d.id}`} onClick={() => void deleteEquipment(d, navigate, d.id === id)}>
                    <Trash2 />
                  </Button>
                </Tip>
              </>
            }
          />
        ))}
      </Sidebar>

      <div className="min-w-0 flex-1">
        {defsError && !loaded ? (
          <div>
            <Alert variant="error">The library could not be loaded: {defsError}</Alert>
          </div>
        ) : !id ? (
          <EmptyState>{loaded ? 'Select an equipment on the left, or add one.' : 'Loading the library.'}</EmptyState>
        ) : !doc ? (
          <EmptyState>{loaded ? `There is no equipment with id ${id}.` : 'Loading the library.'}</EmptyState>
        ) : !doc.equipment ? (
          <div className="flex flex-col gap-4">
            <h1 className="flex h-8 items-center text-lg font-semibold">{doc.id}</h1>
            <Alert variant="error">
              <div className="font-semibold">This equipment file is invalid and cannot be opened</div>
              <div className="mt-1 font-mono text-xs whitespace-pre-wrap">{doc.error || 'No detail was reported.'}</div>
              <div className="mt-2">Correct the file by hand in the data directory and reload, or delete it.</div>
            </Alert>
            <div>
              <Button onClick={() => void deleteEquipment(doc, navigate, true)}>
                <Trash2 />
                Delete file
              </Button>
            </div>
          </div>
        ) : (
          <EquipmentDetail key={doc.id} doc={doc} equipment={doc.equipment} />
        )}
      </div>

      <NewItemDialog
        kind="equipment"
        open={adding}
        onOpenChange={setAdding}
        onCreate={async (newId, name) => {
          const created = await api.createEquipment({ id: newId, name, node_id: null, messages: [] })
          useApp.getState().putEquipmentDoc(created)
          navigate(path(created.id))
        }}
      />
      </div>
    </div>
  )
}

function EquipmentDetail({ doc, equipment }: { doc: EquipmentDoc; equipment: Equipment }) {
  const navigate = useNavigate()
  const draft = useDraft<Equipment>(draftKey(doc.id), doc.version, equipment)
  const eq = draft.value
  const locked = useApp((s) => s.run.active && (s.run.equipment ?? []).some((e) => e.id === doc.id))
  const [sel, setSel] = useState<number | null>(null)
  const [error, setError] = useState<Refusal | null>(null)
  const [busy, setBusy] = useState(false)

  const selected = sel !== null && sel < eq.messages.length ? sel : null
  const patch = (p: Partial<Equipment>) => draft.set({ ...eq, ...p })
  const setMessages = (messages: Message[]) => draft.set({ ...eq, messages })
  const errOn = (f: string) => (error?.field === f ? error.text : null)

  const save = async () => {
    setBusy(true)
    setError(null)
    try {
      const saved = await api.saveEquipment(doc.id, draft.version, { ...eq, node_id: eq.node_id ?? null })
      useApp.getState().putEquipmentDoc(saved)
      draft.discard()
      toast(`${eq.name || doc.id} saved`, 'success')
    } catch (err) {
      const r = refusal(err)
      setError(r)
      const m = r.field?.match(/^messages\[(\d+)\]/)
      if (m) setSel(Number(m[1]))
    } finally {
      setBusy(false)
    }
  }

  const reload = async () => {
    try {
      const fresh = await api.getEquipment(doc.id)
      useApp.getState().putEquipmentDoc(fresh)
      draft.discard()
      setError(null)
    } catch (err) {
      toastError(err)
    }
  }

  const addMessage = () => {
    const id = uniqueSlug('message', eq.messages.map((m) => m.id))
    const msg: Message = {
      id,
      name: 'New message',
      base_id: 0,
      extended: false,
      uses_node_id: false,
      length: 8,
      default_mode: 'cyclic',
      default_interval_ms: 100,
      payload: Array.from({ length: 8 }, () => ({ value: 0 })),
    }
    setMessages([...eq.messages, msg])
    setSel(eq.messages.length)
  }

  const duplicateMessage = (i: number) => {
    const src = eq.messages[i]
    const copy = clone(src)
    copy.id = uniqueSlug(`${src.id}-copy`, eq.messages.map((m) => m.id))
    copy.name = `${src.name} copy`
    const next = [...eq.messages]
    next.splice(i + 1, 0, copy)
    setMessages(next)
    setSel(i + 1)
  }

  const deleteMessage = (i: number) => {
    setMessages(eq.messages.filter((_, j) => j !== i))
    setSel(selected === null || selected === i ? null : selected > i ? selected - 1 : selected)
  }

  return (
    <div className="flex flex-col gap-4">
      <div className="flex min-h-8 flex-wrap items-center gap-2">
        <h1 className="text-lg font-semibold">{eq.name || doc.id}</h1>
        <span className="font-mono text-xs text-slate-500">{doc.id}</span>
        {draft.dirty && <Badge variant="amber">Unsaved changes</Badge>}
        <div className="ml-auto flex items-center gap-1.5">
          <Button onClick={() => void duplicateEquipment(doc, navigate)}>
            <Copy />
            Duplicate
          </Button>
          <Button onClick={() => void deleteEquipment(doc, navigate, true)}>
            <Trash2 />
            Delete
          </Button>
          <Button
            disabled={!draft.dirty || busy}
            onClick={() => {
              draft.discard()
              setError(null)
            }}
          >
            <Undo2 />
            Discard
          </Button>
          <Button variant="default" disabled={!draft.dirty || busy || locked} onClick={() => void save()}>
            <Save />
            {busy ? 'Saving' : 'Save'}
          </Button>
        </div>
      </div>

      <DocBanners kind="equipment" locked={locked} stale={draft.stale} error={error} onReload={() => void reload()} />

      <Panel>
        <fieldset disabled={locked} className="grid grid-cols-[repeat(auto-fill,minmax(10rem,1fr))] gap-x-3 gap-y-2.5 p-3">
          <Field label="Name" error={errOn('name')} className="col-span-2">
            <Input value={eq.name} invalid={!!errOn('name')} onChange={(e) => patch({ name: e.target.value })} />
          </Field>
          <Field label="Protocol" error={errOn('protocol')} hint="Free text, e.g. CANopen or CAN Custom.">
            <Input
              list="candy-protocols"
              value={eq.protocol ?? ''}
              placeholder="CAN Custom"
              onChange={(e) => patch({ protocol: e.target.value || undefined })}
            />
            <datalist id="candy-protocols">
              {PROTOCOL_SUGGESTIONS.map((p) => (
                <option key={p} value={p} />
              ))}
            </datalist>
          </Field>
          <Field label="Node ID, hex" error={errOn('node_id')} hint="Leave empty when the protocol has none.">
            <HexInput
              nullable
              max={0x1fffffff}
              value={eq.node_id}
              invalid={!!errOn('node_id')}
              onValueChange={(v) => patch({ node_id: v })}
            />
          </Field>
          <Field label="Node ID shift, bits" error={errOn('node_id_shift')} hint="Position of its lowest bit in the identifier.">
            <NumInput value={eq.node_id_shift ?? 0} invalid={!!errOn('node_id_shift')} onValueChange={(v) => v !== null && patch({ node_id_shift: v })} />
          </Field>
          <Field label="Node ID width, bits" error={errOn('node_id_width')} hint="Identifier bits the node ID occupies.">
            <NumInput value={eq.node_id_width || 8} invalid={!!errOn('node_id_width')} onValueChange={(v) => v !== null && patch({ node_id_width: v })} />
          </Field>
        </fieldset>
        {(doc.used_by?.length ?? 0) > 0 && (
          <div className="flex flex-wrap items-center gap-1.5 border-t border-slate-100 px-3 py-1.5 text-xs text-slate-500">
            Used by
            {doc.used_by!.map((s) => (
              <Link key={s} to={`/scenarios/${encodeURIComponent(s)}`} className="rounded bg-slate-100 px-1.5 py-px font-mono text-slate-700 hover:bg-slate-200">
                {s}
              </Link>
            ))}
          </div>
        )}
      </Panel>

      <Panel>
        <PanelHeader>
          <PanelTitle>Messages</PanelTitle>
          <span className="text-xs text-slate-500">Select a row to edit the message.</span>
          <Button className="ml-auto" size="xs" disabled={locked} onClick={addMessage}>
            <Plus />
            Add message
          </Button>
        </PanelHeader>
        {eq.messages.length === 0 ? (
          <div className="px-3 py-3 text-slate-500">This equipment has no messages yet.</div>
        ) : (
          <div className="overflow-x-auto">
            <table className="dt">
              <thead>
                <tr>
                  <th>Name</th>
                  <th>Resolved ID</th>
                  <th>Identifier</th>
                  <th className="text-right">Length</th>
                  <th>Default mode</th>
                  <th className="text-right">Interval</th>
                  <th className="w-16" />
                </tr>
              </thead>
              <tbody>
                {eq.messages.map((m, i) => {
                  const resolved = resolveId(eq, m)
                  const fits = idFits(resolved, m.extended)
                  const overlap = nodeBitsSet(eq, m)
                  const rowError = error?.field?.startsWith(`messages[${i}]`)
                  return (
                    <tr
                      key={i}
                      className={cn('cursor-pointer', selected === i ? 'bg-candy-50' : 'hover:bg-slate-50', rowError && 'bg-red-50')}
                      onClick={() => setSel(i)}
                    >
                      <td>
                        <span className="font-medium">{m.name || m.id}</span>
                        <span className="ml-2 font-mono text-xs text-slate-400">{m.id}</span>
                      </td>
                      <td className="font-mono">
                        <span className={cn('font-semibold', !fits && 'text-red-700')}>{fmtId(resolved, m.extended)}</span>
                        {m.uses_node_id && <span className="ml-1.5 text-xs text-slate-400">base {fmtId(m.base_id, m.extended)}</span>}
                        {!fits && (
                          <Tip text={`Does not fit in ${m.extended ? 29 : 11} bits`}>
                            <TriangleAlert className="ml-1 inline size-3.5 text-red-600" />
                          </Tip>
                        )}
                        {overlap && (
                          <Tip text="The base ID has bits set where the node ID is inserted. Those bits must be zero.">
                            <TriangleAlert className="ml-1 inline size-3.5 text-amber-600" />
                          </Tip>
                        )}
                      </td>
                      <td>{m.extended ? 'Extended' : 'Standard'}</td>
                      <td className="text-right font-mono">{m.length}</td>
                      <td>{m.default_mode === 'cyclic' ? 'Cyclic' : 'On demand'}</td>
                      <td className="text-right font-mono">{m.default_interval_ms ? `${m.default_interval_ms} ms` : '-'}</td>
                      <td onClick={(e) => e.stopPropagation()}>
                        <div className="flex justify-end">
                          <Tip text="Duplicate message">
                            <Button variant="ghost" size="icon-xs" disabled={locked} aria-label={`Duplicate message ${m.id}`} onClick={() => duplicateMessage(i)}>
                              <Copy />
                            </Button>
                          </Tip>
                          <Tip text="Delete message">
                            <Button variant="ghost" size="icon-xs" disabled={locked} aria-label={`Delete message ${m.id}`} onClick={() => deleteMessage(i)}>
                              <Trash2 />
                            </Button>
                          </Tip>
                        </div>
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
        )}
      </Panel>

      {selected !== null && (
        <Panel>
          <PanelHeader>
            <PanelTitle>Message: {eq.messages[selected].name || eq.messages[selected].id}</PanelTitle>
            <Button className="ml-auto" variant="ghost" size="icon-xs" aria-label="Close message editor" onClick={() => setSel(null)}>
              <X />
            </Button>
          </PanelHeader>
          <fieldset disabled={locked}>
            <MessageEditor
              eq={eq}
              index={selected}
              msg={eq.messages[selected]}
              error={error}
              onChange={(next) => setMessages(eq.messages.map((m, j) => (j === selected ? next : m)))}
            />
          </fieldset>
        </Panel>
      )}
    </div>
  )
}
