import { useState } from 'react'
import { Link, useNavigate, useParams, type NavigateFunction } from 'react-router-dom'
import { Copy, Lock, Play, Plus, RotateCcw, Save, Trash2, TriangleAlert, Undo2 } from 'lucide-react'
import { DocBanners } from '@/components/DocBanners'
import { NewItemDialog } from '@/components/NewItemDialog'
import { EmptyState, Sidebar, SidebarItem } from '@/components/Sidebar'
import { Alert } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Field, Panel, PanelHeader, PanelTitle } from '@/components/ui/field'
import { NumInput } from '@/components/ui/hex-input'
import { Input } from '@/components/ui/input'
import { Select } from '@/components/ui/select'
import { Tip } from '@/components/ui/tooltip'
import { api, refusal, type Refusal } from '@/lib/api'
import { fmtId, hexByte, resolveId } from '@/lib/hex'
import type {
  EquipmentDoc,
  Interface,
  Issue,
  Message,
  Scenario,
  ScenarioDoc,
  ScenarioEquipment,
  ScenarioInterface,
  ScenarioMessage,
  ScenarioMode,
} from '@/lib/types'
import { cn } from '@/lib/utils'
import { useApp } from '@/store/app'
import { confirm } from '@/store/confirm'
import { discardDraft, useDraft, useDrafts } from '@/store/drafts'
import { toast, toastError } from '@/store/toast'

const draftKey = (id: string) => `scenario:${id}`
const path = (id?: string) => (id ? `/scenarios/${encodeURIComponent(id)}` : '/scenarios')

/** Styling for a control whose value differs from the equipment default. */
const DIFF = 'border-amber-500 bg-amber-50 font-semibold text-amber-950'

async function duplicateScenario(doc: ScenarioDoc, navigate: NavigateFunction) {
  try {
    const copy = await api.duplicateScenario(doc.id)
    useApp.getState().putScenarioDoc(copy)
    navigate(path(copy.id))
  } catch (err) {
    toastError(err)
  }
}

async function deleteScenario(doc: ScenarioDoc, navigate: NavigateFunction, isOpen: boolean) {
  const name = doc.scenario?.name || doc.id
  const ok = await confirm({
    title: `Delete scenario ${name}?`,
    body: 'Its file is removed. The equipment it uses stays in the library. This cannot be undone.',
    confirmLabel: 'Delete',
    destructive: true,
  })
  if (!ok) return
  try {
    await api.deleteScenario(doc.id)
    discardDraft(draftKey(doc.id))
    useApp.setState((s) => ({ scenarios: s.scenarios.filter((d) => d.id !== doc.id) }))
    if (isOpen) navigate(path())
  } catch (err) {
    toastError(err)
  }
}

export function ScenariosPage() {
  const { id } = useParams()
  const navigate = useNavigate()
  const docs = useApp((s) => s.scenarios)
  const running = useApp((s) => (s.run.active ? s.run.scenario_id : undefined))
  const loaded = useApp((s) => s.defsLoaded)
  const defsError = useApp((s) => s.defsError)
  const drafts = useDrafts((s) => s.entries)
  const [adding, setAdding] = useState(false)

  const sorted = [...docs].sort((a, b) => (a.scenario?.name || a.id).localeCompare(b.scenario?.name || b.id))
  const doc = docs.find((d) => d.id === id)

  return (
    <div className="h-full overflow-y-auto">
      <div className="mx-auto flex w-full max-w-7xl items-start gap-6 px-6 py-6">
      <Sidebar title="Scenarios" addLabel="Add" onAdd={() => setAdding(true)}>
        {loaded && sorted.length === 0 && <div className="px-3 py-2 text-slate-500">There are no scenarios yet.</div>}
        {sorted.map((d) => {
          const problems = (d.errors?.length ?? 0) + (d.missing_interfaces?.length ?? 0)
          const n = d.scenario?.equipment.length ?? 0
          return (
            <SidebarItem
              key={d.id}
              active={d.id === id}
              onClick={() => navigate(path(d.id))}
              title={d.scenario?.name || d.id}
              subtitle={d.scenario ? `${n} equipment · ${d.scenario.interfaces.length} interface${d.scenario.interfaces.length === 1 ? '' : 's'}` : 'File cannot be read'}
              marks={
                <>
                  {d.error && <Badge variant="red">broken</Badge>}
                  {running === d.id && <Badge variant="green">running</Badge>}
                  {!d.error && problems > 0 && (
                    <Tip text="This scenario has problems that prevent a start">
                      <TriangleAlert className="size-3.5 shrink-0 text-amber-600" />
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
                  {d.scenario && (
                    <Tip text="Duplicate">
                      <Button variant="ghost" size="icon-xs" aria-label={`Duplicate ${d.id}`} onClick={() => void duplicateScenario(d, navigate)}>
                        <Copy />
                      </Button>
                    </Tip>
                  )}
                  <Tip text="Delete">
                    <Button variant="ghost" size="icon-xs" aria-label={`Delete ${d.id}`} onClick={() => void deleteScenario(d, navigate, d.id === id)}>
                      <Trash2 />
                    </Button>
                  </Tip>
                </>
              }
            />
          )
        })}
      </Sidebar>

      <div className="min-w-0 flex-1">
        {defsError && !loaded ? (
          <div>
            <Alert variant="error">The scenarios could not be loaded: {defsError}</Alert>
          </div>
        ) : !id ? (
          <EmptyState>{loaded ? 'Select a scenario on the left, or add one.' : 'Loading scenarios.'}</EmptyState>
        ) : !doc ? (
          <EmptyState>{loaded ? `There is no scenario with id ${id}.` : 'Loading scenarios.'}</EmptyState>
        ) : !doc.scenario ? (
          <div className="flex flex-col gap-4">
            <h1 className="flex h-8 items-center text-lg font-semibold">{doc.id}</h1>
            <Alert variant="error">
              <div className="font-semibold">This scenario file cannot be read</div>
              <div className="mt-1 font-mono text-xs whitespace-pre-wrap">{doc.error || 'No detail was reported.'}</div>
              <div className="mt-2">Correct the file by hand in the data directory and reload, or delete it.</div>
            </Alert>
            <div>
              <Button onClick={() => void deleteScenario(doc, navigate, true)}>
                <Trash2 />
                Delete file
              </Button>
            </div>
          </div>
        ) : (
          <ScenarioDetail key={doc.id} doc={doc} scenario={doc.scenario} />
        )}
      </div>

      <NewItemDialog
        kind="scenario"
        open={adding}
        onOpenChange={setAdding}
        onCreate={async (newId, name) => {
          const created = await api.createScenario({ id: newId, name, interfaces: [], equipment: [] })
          useApp.getState().putScenarioDoc(created)
          navigate(path(created.id))
        }}
      />
      </div>
    </div>
  )
}

function ScenarioDetail({ doc, scenario }: { doc: ScenarioDoc; scenario: Scenario }) {
  const navigate = useNavigate()
  const draft = useDraft<Scenario>(draftKey(doc.id), doc.version, scenario)
  const sc = draft.value
  const library = useApp((s) => s.equipment)
  const pinned = useApp((s) => s.interfaces)
  const runActive = useApp((s) => s.run.active)
  // Live run state, not the fetched flag, so the lock clears the moment a run stops.
  const locked = useApp((s) => s.run.active && s.run.scenario_id === doc.id)
  const [error, setError] = useState<Refusal | null>(null)
  const [startError, setStartError] = useState<Refusal | null>(null)
  const [busy, setBusy] = useState(false)
  const [pick, setPick] = useState('')

  const issues: Issue[] = [...(doc.errors ?? [])]
  if (error?.status === 422) issues.push({ field: error.field, message: error.text })
  const issuesAt = (prefix: string) => issues.filter((i) => i.field === prefix || i.field?.startsWith(`${prefix}.`) || i.field?.startsWith(`${prefix}[`))

  const reportedMissing = new Set(draft.dirty ? [] : (doc.missing_interfaces ?? []))
  const absent = (name: string) => reportedMissing.has(name) || !pinned.some((p) => p.name === name && p.present)
  const ifaceNames = sc.interfaces.map((i) => i.name)

  const setInterfaces = (interfaces: ScenarioInterface[], equipment = sc.equipment) => draft.set({ ...sc, interfaces, equipment })
  const setEquipment = (equipment: ScenarioEquipment[]) => draft.set({ ...sc, equipment })
  const patchEq = (i: number, p: Partial<ScenarioEquipment>) => setEquipment(sc.equipment.map((e, j) => (j === i ? { ...e, ...p } : e)))

  const unusedPinned = pinned.filter((p) => !ifaceNames.includes(p.name))
  const addInterface = () => {
    const p = unusedPinned.find((x) => x.present) ?? unusedPinned[0]
    if (!p) return
    const next: ScenarioInterface = { name: p.name, bitrate: p.bitrate || 500_000 }
    setInterfaces([...sc.interfaces, next])
  }
  const patchInterface = (i: number, p: Partial<ScenarioInterface>) => {
    const old = sc.interfaces[i]
    const next = { ...old, ...p }
    // Equipment bound to a renamed interface follows it.
    const equipment = p.name !== undefined && p.name !== old.name ? sc.equipment.map((e) => (e.interface === old.name ? { ...e, interface: next.name } : e)) : sc.equipment
    setInterfaces(sc.interfaces.map((x, j) => (j === i ? next : x)), equipment)
  }

  const inScenario = new Set(sc.equipment.map((e) => e.equipment_id))
  const addable = library.filter((d) => d.equipment && !inScenario.has(d.id)).sort((a, b) => a.equipment!.name.localeCompare(b.equipment!.name))
  const picked = addable.some((d) => d.id === pick) ? pick : (addable[0]?.id ?? '')
  const addEquipment = () => {
    if (!picked) return
    setEquipment([...sc.equipment, { equipment_id: picked, interface: sc.interfaces[0]?.name ?? '' }])
    setPick('')
  }

  const save = async () => {
    setBusy(true)
    setError(null)
    setStartError(null)
    try {
      const saved = await api.saveScenario(doc.id, draft.version, sc)
      useApp.getState().putScenarioDoc(saved)
      draft.discard()
      toast(`${sc.name || doc.id} saved`, 'success')
    } catch (err) {
      setError(refusal(err))
    } finally {
      setBusy(false)
    }
  }

  const reload = async () => {
    try {
      const fresh = await api.getScenario(doc.id)
      useApp.getState().putScenarioDoc(fresh)
      draft.discard()
      setError(null)
    } catch (err) {
      toastError(err)
    }
  }

  const start = async () => {
    setBusy(true)
    setStartError(null)
    try {
      const run = await api.startRun(doc.id)
      useApp.getState().setRun(run)
      navigate('/run')
    } catch (err) {
      setStartError(refusal(err))
    } finally {
      setBusy(false)
    }
  }

  const general = issues.filter((i) => !i.field || !/^(equipment|interfaces)\[\d+\]/.test(i.field))
  const startHint = locked ? 'This scenario is running.' : runActive ? 'Another scenario is running. Stop it first.' : draft.dirty ? 'Save your changes before starting.' : null

  return (
    <div className="flex flex-col gap-4">
      <div className="flex min-h-8 flex-wrap items-center gap-2">
        <h1 className="text-lg font-semibold">{sc.name || doc.id}</h1>
        <span className="font-mono text-xs text-slate-500">{doc.id}</span>
        {locked && (
          <Badge variant="green">
            <Lock className="size-3" />
            Running
          </Badge>
        )}
        {draft.dirty && <Badge variant="amber">Unsaved changes</Badge>}
        <div className="ml-auto flex items-center gap-1.5">
          {startHint && <span className="text-xs text-slate-500">{startHint}</span>}
          {locked ? (
            <Button variant="success" onClick={() => navigate('/run')}>
              <Play />
              Open run
            </Button>
          ) : (
            <Button variant="success" disabled={busy || draft.dirty || runActive} onClick={() => void start()}>
              <Play />
              Start
            </Button>
          )}
          <span className="mx-1 h-5 w-px bg-slate-300" />
          <Button onClick={() => void duplicateScenario(doc, navigate)}>
            <Copy />
            Duplicate
          </Button>
          <Button onClick={() => void deleteScenario(doc, navigate, true)}>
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
            {busy && draft.dirty ? 'Saving' : 'Save'}
          </Button>
        </div>
      </div>

      {startError && (
        <Alert variant="error">
          <div className="font-semibold">The scenario did not start</div>
          <div>
            {startError.field && <span className="mr-1 rounded bg-red-100 px-1 font-mono text-xs">{startError.field}</span>}
            {startError.text}
          </div>
        </Alert>
      )}

      <DocBanners kind="scenario" locked={locked} stale={draft.stale} error={error} onReload={() => void reload()} />

      {(doc.errors?.length ?? 0) > 0 && (
        <Alert variant="error">
          <div className="font-semibold">
            This scenario cannot start{draft.dirty ? ' as last saved' : ''}
          </div>
          <ul className="mt-0.5 list-disc pl-5">
            {doc.errors!.map((i, k) => (
              <li key={k}>
                {i.field && <span className="mr-1 rounded bg-red-100 px-1 font-mono text-xs">{i.field}</span>}
                {i.message}
              </li>
            ))}
          </ul>
        </Alert>
      )}
      {(doc.missing_interfaces?.length ?? 0) > 0 && (
        <Alert variant="warning">
          <span className="font-semibold">Interfaces not present: </span>
          <span className="font-mono">{doc.missing_interfaces!.join(', ')}</span>. The scenario cannot start until every equipment is bound to a present
          interface. Plug the adapter in, or rebind below.
        </Alert>
      )}
      {(doc.warnings?.length ?? 0) > 0 && (
        <Alert variant="warning">
          <div className="font-semibold">Warnings</div>
          <ul className="mt-0.5 list-disc pl-5">
            {doc.warnings!.map((w, k) => (
              <li key={k}>{w}</li>
            ))}
          </ul>
        </Alert>
      )}

      <fieldset disabled={locked} className="flex flex-col gap-3">
        <Panel>
          <div className="grid grid-cols-[repeat(auto-fill,minmax(10rem,1fr))] gap-3 p-3">
            <Field label="Name" className="col-span-2" error={general.find((i) => i.field === 'name')?.message}>
              <Input value={sc.name} onChange={(e) => draft.set({ ...sc, name: e.target.value })} />
            </Field>
          </div>
        </Panel>

        <Panel>
          <PanelHeader>
            <PanelTitle>Interfaces</PanelTitle>
            <span className="text-xs text-slate-500">Applied to each interface when the run starts.</span>
            <div className="ml-auto flex items-center gap-2">
              {unusedPinned.length === 0 && (
                <span className="text-xs text-slate-500">{pinned.length === 0 ? 'No interface is pinned on this host.' : 'Every pinned interface is already used.'}</span>
              )}
              <Button size="xs" disabled={unusedPinned.length === 0} onClick={addInterface}>
                <Plus />
                Add interface
              </Button>
            </div>
          </PanelHeader>
          {sc.interfaces.length === 0 ? (
            <div className="px-3 py-3 text-slate-500">This scenario uses no interface yet. Add one before binding equipment.</div>
          ) : (
            <table className="dt">
              <thead>
                <tr>
                  <th>Pinned name</th>
                  <th>Bitrate, kbit/s</th>
                  <th>Bound equipment</th>
                  <th className="w-10" />
                </tr>
              </thead>
              <tbody>
                {sc.interfaces.map((itf, i) => (
                  <InterfaceRow
                    key={i}
                    itf={itf}
                    pinned={pinned}
                    taken={ifaceNames.filter((_, j) => j !== i)}
                    absent={absent(itf.name)}
                    bound={sc.equipment.filter((e) => e.interface === itf.name).length}
                    issues={issuesAt(`interfaces[${i}]`)}
                    onChange={(p) => patchInterface(i, p)}
                    onRemove={() => setInterfaces(sc.interfaces.filter((_, j) => j !== i))}
                  />
                ))}
              </tbody>
            </table>
          )}
        </Panel>

        <Panel>
          <PanelHeader>
            <PanelTitle>Equipment in this scenario</PanelTitle>
            <span className="flex items-center gap-1.5 text-xs text-slate-500">
              <span className={cn('inline-block h-3.5 w-6 rounded border', DIFF)} />
              differs from the equipment default
            </span>
            <div className="ml-auto flex items-center gap-1.5">
              {addable.length === 0 ? (
                <span className="text-xs text-slate-500">{library.length === 0 ? 'The equipment library is empty.' : 'Every library equipment is already in this scenario.'}</span>
              ) : (
                <Select className="h-6 w-56" aria-label="Equipment to add" value={picked} onChange={(e) => setPick(e.target.value)}>
                  {addable.map((d) => (
                    <option key={d.id} value={d.id}>
                      {d.equipment!.name}
                    </option>
                  ))}
                </Select>
              )}
              <Button size="xs" disabled={!picked} onClick={addEquipment}>
                <Plus />
                Add equipment
              </Button>
            </div>
          </PanelHeader>
          {sc.equipment.length === 0 && <div className="px-3 py-3 text-slate-500">No equipment has been added to this scenario.</div>}
        </Panel>

        {sc.equipment.map((entry, i) => (
          <EquipmentBlock
            key={entry.equipment_id}
            entry={entry}
            libDoc={library.find((d) => d.id === entry.equipment_id)}
            ifaceNames={ifaceNames}
            absent={!!entry.interface && ifaceNames.includes(entry.interface) && absent(entry.interface)}
            issues={issuesAt(`equipment[${i}]`)}
            onInterface={(name) => patchEq(i, { interface: name })}
            onMessages={(messages) => {
              const next = { ...entry }
              if (messages) next.messages = messages
              else delete next.messages
              setEquipment(sc.equipment.map((e, j) => (j === i ? next : e)))
            }}
            onRemove={() => setEquipment(sc.equipment.filter((_, j) => j !== i))}
          />
        ))}
      </fieldset>
    </div>
  )
}

function InterfaceRow({
  itf,
  pinned,
  taken,
  absent,
  bound,
  issues,
  onChange,
  onRemove,
}: {
  itf: ScenarioInterface
  pinned: Interface[]
  taken: string[]
  absent: boolean
  bound: number
  issues: Issue[]
  onChange: (p: Partial<ScenarioInterface>) => void
  onRemove: () => void
}) {
  const known = pinned.some((p) => p.name === itf.name)
  return (
    <>
      <tr className={cn(absent && 'bg-amber-50')}>
        <td>
          <div className="flex items-center gap-2">
            <Select className="w-48 font-mono" aria-label="Pinned interface name" invalid={absent} value={itf.name} onChange={(e) => onChange({ name: e.target.value })}>
              {!known && <option value={itf.name}>{itf.name} (not pinned)</option>}
              {pinned
                .filter((p) => !taken.includes(p.name))
                .map((p) => (
                  <option key={p.name} value={p.name}>
                    {p.name}
                    {p.present ? '' : ' (absent)'}
                  </option>
                ))}
            </Select>
            {absent && (
              <Badge variant="amber">
                <TriangleAlert className="size-3" />
                not present
              </Badge>
            )}
          </div>
        </td>
        <td>
          <NumInput className="w-24" aria-label="Bitrate in kbit/s" scale={1000} value={itf.bitrate || null} invalid={!itf.bitrate} onValueChange={(v) => onChange({ bitrate: v ?? 0 })} nullable />
        </td>
        <td className="text-slate-600">{bound}</td>
        <td>
          <Tip text={bound ? 'Remove. Equipment bound to it will need another interface.' : 'Remove from scenario'}>
            <Button variant="ghost" size="icon-xs" aria-label={`Remove interface ${itf.name}`} onClick={onRemove}>
              <Trash2 />
            </Button>
          </Tip>
        </td>
      </tr>
      {issues.length > 0 && (
        <tr className="bg-red-50">
          <td colSpan={6} className="text-red-800">
            {issues.map((i) => i.message).join('; ')}
          </td>
        </tr>
      )}
    </>
  )
}

/** Drops settings equal to the equipment default so only real differences are stored. */
function tidy(sm: ScenarioMessage, msg: Message): ScenarioMessage | null {
  const out: ScenarioMessage = {}
  if (sm.mode && sm.mode !== msg.default_mode) out.mode = sm.mode
  if (sm.interval_ms !== undefined && sm.interval_ms !== msg.default_interval_ms) out.interval_ms = sm.interval_ms
  const overrides: Record<string, number> = {}
  for (const [k, v] of Object.entries(sm.overrides ?? {})) {
    const b = msg.payload[Number(k)]
    if (!b || b.value !== v) overrides[k] = v
  }
  if (Object.keys(overrides).length) out.overrides = overrides
  return Object.keys(out).length ? out : null
}

function EquipmentBlock({
  entry,
  libDoc,
  ifaceNames,
  absent,
  issues,
  onInterface,
  onMessages,
  onRemove,
}: {
  entry: ScenarioEquipment
  libDoc: EquipmentDoc | undefined
  ifaceNames: string[]
  absent: boolean
  issues: Issue[]
  onInterface: (name: string) => void
  onMessages: (messages: Record<string, ScenarioMessage> | null) => void
  onRemove: () => void
}) {
  const eq = libDoc?.equipment
  const unbound = !ifaceNames.includes(entry.interface)
  const settings = entry.messages ?? {}
  const known = new Set(eq?.messages.map((m) => m.id))
  const orphans = eq ? Object.keys(settings).filter((k) => !known.has(k)) : []

  const setMessage = (msg: Message, sm: ScenarioMessage | null) => {
    const next = { ...settings }
    const clean = sm && tidy(sm, msg)
    if (clean) next[msg.id] = clean
    else delete next[msg.id]
    onMessages(Object.keys(next).length ? next : null)
  }
  const dropOrphan = (k: string) => {
    const next = { ...settings }
    delete next[k]
    onMessages(Object.keys(next).length ? next : null)
  }

  return (
    <Panel className={cn((issues.length > 0 || !eq) && 'border-red-300', (unbound || absent) && 'border-amber-400')}>
      <PanelHeader>
        <PanelTitle>{eq?.name || entry.equipment_id}</PanelTitle>
        <Link to={`/equipment/${encodeURIComponent(entry.equipment_id)}`} className="font-mono text-xs text-slate-500 hover:underline">
          {entry.equipment_id}
        </Link>
        <div className="ml-auto flex items-center gap-2">
          {absent && (
            <Badge variant="amber">
              <TriangleAlert className="size-3" />
              interface not present
            </Badge>
          )}
          {unbound && (
            <Badge variant="amber">
              <TriangleAlert className="size-3" />
              {entry.interface ? 'interface not in this scenario' : 'no interface chosen'}
            </Badge>
          )}
          <span className="text-[11px] font-semibold tracking-wide text-slate-500 uppercase">Interface</span>
          <Select className="h-6 w-44 font-mono" aria-label={`Interface for ${eq?.name || entry.equipment_id}`} invalid={unbound || absent} value={entry.interface} onChange={(e) => onInterface(e.target.value)}>
            {unbound && <option value={entry.interface}>{entry.interface || 'Choose'}</option>}
            {ifaceNames.map((n) => (
              <option key={n} value={n}>
                {n}
              </option>
            ))}
          </Select>
          <Button size="xs" onClick={onRemove}>
            <Trash2 />
            Remove
          </Button>
        </div>
      </PanelHeader>

      {issues.length > 0 && (
        <div className="border-b border-red-200 bg-red-50 px-3 py-1.5 text-red-800">
          {issues.map((i, k) => (
            <div key={k}>
              {i.field && <span className="mr-1 rounded bg-red-100 px-1 font-mono text-xs">{i.field}</span>}
              {i.message}
            </div>
          ))}
        </div>
      )}

      {!eq ? (
        <div className="px-3 py-2 text-red-800">
          {libDoc?.error ? `The equipment file is invalid: ${libDoc.error}` : 'This equipment is not in the library.'} Remove it from the scenario or restore its file.
        </div>
      ) : eq.messages.length === 0 ? (
        <div className="px-3 py-2 text-slate-500">This equipment defines no messages.</div>
      ) : (
        <div className="overflow-x-auto">
          {/* Fixed column widths, so every equipment's table lines up with the others. */}
          <table className="dt min-w-[52rem] table-fixed">
            <colgroup>
              <col className="w-44" />
              <col className="w-28" />
              <col className="w-20" />
              <col className="w-40" />
              <col className="w-28" />
              <col />
              <col className="w-10" />
            </colgroup>
            <thead>
              <tr>
                <th>Message</th>
                <th>Resolved ID</th>
                <th>Frame</th>
                <th>Mode</th>
                <th>Interval, ms</th>
                <th>Option byte starting values</th>
                <th />
              </tr>
            </thead>
            <tbody>
              {eq.messages.map((m) => (
                <MessageRow
                  key={m.id}
                  msg={m}
                  resolved={libDoc?.resolved_ids?.[m.id] ?? resolveId(eq, m)}
                  sm={settings[m.id] ?? {}}
                  onChange={(sm) => setMessage(m, sm)}
                />
              ))}
              {orphans.map((k) => (
                <tr key={k} className="bg-red-50">
                  <td className="font-mono">{k}</td>
                  <td colSpan={5} className="text-red-800">
                    The equipment no longer defines this message, but the scenario still has settings for it.
                  </td>
                  <td>
                    <Tip text="Remove these settings">
                      <Button variant="ghost" size="icon-xs" aria-label={`Remove settings for ${k}`} onClick={() => dropOrphan(k)}>
                        <Trash2 />
                      </Button>
                    </Tip>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </Panel>
  )
}

const MODE_LABEL: Record<ScenarioMode, string> = { cyclic: 'Cyclic', on_demand: 'On demand', disabled: 'Disabled' }

function MessageRow({ msg, resolved, sm, onChange }: { msg: Message; resolved: number; sm: ScenarioMessage; onChange: (sm: ScenarioMessage | null) => void }) {
  const mode: ScenarioMode = sm.mode ?? msg.default_mode
  const modeDiff = mode !== msg.default_mode
  const interval = sm.interval_ms ?? msg.default_interval_ms
  const intervalDiff = sm.interval_ms !== undefined && sm.interval_ms !== msg.default_interval_ms
  const intervalBad = mode === 'cyclic' && (!interval || interval < 10)
  const overrides = sm.overrides ?? {}
  const optionBytes = msg.payload.map((b, i) => ({ b, i })).filter(({ b }) => (b.options?.length ?? 0) > 0)
  const anyDiff = modeDiff || intervalDiff || Object.keys(overrides).length > 0

  return (
    <tr className={cn(mode === 'disabled' && 'text-slate-400')}>
      <td className="truncate" title={msg.name || msg.id}>
        <span className="font-medium">{msg.name || msg.id}</span>
      </td>
      <td className="font-mono">{fmtId(resolved, msg.extended)}</td>
      <td className="whitespace-nowrap">
        {msg.extended ? 'Ext' : 'Std'} · {msg.length} B
      </td>
      <td>
        <Tip text={`Equipment default: ${MODE_LABEL[msg.default_mode]}`}>
          <Select
            className={cn('w-36', modeDiff && DIFF)}
            aria-label={`Mode of ${msg.name}`}
            value={mode}
            onChange={(e) => onChange({ ...sm, mode: e.target.value as ScenarioMode })}
          >
            <option value="cyclic">Cyclic</option>
            <option value="on_demand">On demand</option>
            <option value="disabled">Disabled</option>
          </Select>
        </Tip>
      </td>
      <td>
        {mode === 'cyclic' ? (
          <Tip text={msg.default_interval_ms ? `Equipment default: ${msg.default_interval_ms} ms. Minimum 10.` : 'The equipment sets no default interval. Minimum 10.'}>
            <NumInput
              className={cn('w-24', intervalDiff && DIFF)}
              aria-label={`Interval of ${msg.name} in ms`}
              nullable
              value={interval}
              invalid={intervalBad}
              onValueChange={(v) => {
                const next = { ...sm }
                if (v === null) delete next.interval_ms
                else next.interval_ms = v
                onChange(next)
              }}
            />
          </Tip>
        ) : (
          <span className="text-slate-400">-</span>
        )}
      </td>
      <td>
        {optionBytes.length === 0 ? (
          <span className="text-slate-400">No option bytes</span>
        ) : (
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
            {optionBytes.map(({ b, i }) => {
              const value = overrides[String(i)] ?? b.value
              const diff = value !== b.value
              const listed = b.options!.some((o) => o.value === value)
              const def = b.options!.find((o) => o.value === b.value)
              return (
                <label key={i} className="flex items-center gap-1.5">
                  <span className="text-xs whitespace-nowrap text-slate-500">{b.label || `Byte ${i}`}</span>
                  <Tip text={`Byte ${i}. Equipment default: ${def ? `${def.name} (${hexByte(b.value)})` : hexByte(b.value)}`}>
                    <Select
                      className={cn('w-40', diff && DIFF)}
                      invalid={!listed}
                      value={value}
                      onChange={(e) => onChange({ ...sm, overrides: { ...overrides, [String(i)]: Number(e.target.value) } })}
                    >
                      {!listed && <option value={value}>{hexByte(value)} (not a named value)</option>}
                      {b.options!.map((o, k) => (
                        <option key={k} value={o.value}>
                          {o.name} ({hexByte(o.value)})
                        </option>
                      ))}
                    </Select>
                  </Tip>
                </label>
              )
            })}
          </div>
        )}
      </td>
      <td>
        {anyDiff && (
          <Tip text="Back to the equipment defaults">
            <Button variant="ghost" size="icon-xs" aria-label={`Reset ${msg.name} to equipment defaults`} onClick={() => onChange(null)}>
              <RotateCcw />
            </Button>
          </Tip>
        )}
      </td>
    </tr>
  )
}
