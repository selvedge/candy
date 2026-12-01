import { useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { Eraser, List, Pause, Play, RotateCcw, Save, Send, Square, Table2, Trash2, TriangleAlert } from 'lucide-react'
import { WiresharkIcon } from '@/components/Logo'
import { StateBadge, StateDot } from '@/components/StateBadge'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Panel, PanelHeader, PanelTitle } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Select } from '@/components/ui/select'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Tip } from '@/components/ui/tooltip'
import { api, errorText, refusal, type Refusal } from '@/lib/api'
import { copyText } from '@/lib/clipboard'
import {
  EXT_MAX,
  STD_MAX,
  fmtAge,
  fmtBitrate,
  fmtBytes,
  fmtCycle,
  fmtId,
  fmtTime,
  hexByte,
  normData,
  parseHex,
  parseHexBytes,
  parseIdFilter,
  type IdTest,
} from '@/lib/hex'
import type { BusRow, Interface, RawFrame, RunEquipment, RunMessage, RunOptionByte, TraceEntry } from '@/lib/types'
import { cn } from '@/lib/utils'
import { runAction, useApp } from '@/store/app'
import { TRACE_LIMIT, clearTrace, getBus, setTracePaused, useBusTick } from '@/store/bus'
import { confirm } from '@/store/confirm'
import { toast, toastError } from '@/store/toast'

export function RunPage() {
  return (
    <div className="h-full overflow-y-auto">
      <div className="mx-auto flex w-full max-w-7xl flex-col gap-4 px-6 py-6">
        <Controls />
        <TransmitPanel />
        <RawSendPanel />
        <BusView />
      </div>
    </div>
  )
}

/* ------------------------------------------------------------------ controls */

function Controls() {
  const run = useApp((s) => s.run)
  const scenarios = useApp((s) => s.scenarios)
  const navigate = useNavigate()
  const [pick, setPick] = useState('')
  const [startError, setStartError] = useState<Refusal | null>(null)
  const [busy, setBusy] = useState(false)

  const startable = scenarios.filter((d) => d.scenario).sort((a, b) => a.scenario!.name.localeCompare(b.scenario!.name))
  const picked = startable.some((d) => d.id === pick) ? pick : (startable[0]?.id ?? '')
  const pickedDoc = startable.find((d) => d.id === picked)
  const blockers = (pickedDoc?.errors?.length ?? 0) + (pickedDoc?.missing_interfaces?.length ?? 0)

  const start = async () => {
    if (!picked) return
    setBusy(true)
    setStartError(null)
    try {
      useApp.getState().setRun(await api.startRun(picked))
    } catch (err) {
      setStartError(refusal(err))
    } finally {
      setBusy(false)
    }
  }

  const stop = async () => {
    const ok = await confirm({
      title: 'Stop the run?',
      body: 'All transmission ceases. Runtime values that were not saved are lost.',
      confirmLabel: 'Stop run',
      destructive: true,
    })
    if (ok) await runAction(api.stopRun())
  }

  if (!run.active) {
    return (
      <Panel>
        <div className="flex flex-wrap items-center gap-2 px-3 py-2">
          <span className="font-semibold">No run is active.</span>
          <span className="text-slate-500">Nothing is transmitted until a scenario is started.</span>
          <div className="ml-auto flex items-center gap-2">
            {startable.length === 0 ? (
              <span className="text-slate-500">
                There is no scenario to start.{' '}
                <Link to="/scenarios" className="underline">
                  Create one
                </Link>
              </span>
            ) : (
              <>
                {blockers > 0 && (
                  <Tip text="This scenario has problems that will prevent a start. Open it to see them.">
                    <Link to={`/scenarios/${encodeURIComponent(picked)}`} className="flex items-center gap-1 text-xs text-amber-700 hover:underline">
                      <TriangleAlert className="size-3.5" />
                      has problems
                    </Link>
                  </Tip>
                )}
                <Select
                  className="w-64"
                  aria-label="Scenario to start"
                  value={picked}
                  onChange={(e) => {
                    setPick(e.target.value)
                    setStartError(null)
                  }}
                >
                  {startable.map((d) => (
                    <option key={d.id} value={d.id}>
                      {d.scenario!.name}
                    </option>
                  ))}
                </Select>
                <Button variant="ghost" onClick={() => navigate(`/scenarios/${encodeURIComponent(picked)}`)}>
                  Edit
                </Button>
              </>
            )}
            <Button variant="success" size="default" disabled={!picked || busy} onClick={() => void start()}>
              <Play />
              Start
            </Button>
          </div>
        </div>
        {startError && (
          <div className="border-t border-red-200 bg-red-50 px-3 py-2 text-red-900">
            <span className="font-semibold">The scenario did not start. </span>
            {startError.field && <span className="mr-1 rounded bg-red-100 px-1 font-mono text-xs">{startError.field}</span>}
            {startError.text}
          </div>
        )}
      </Panel>
    )
  }

  return (
    <Panel>
      <div className="flex flex-wrap items-center gap-2 px-3 py-2">
        <span className="size-2 animate-pulse rounded-full bg-emerald-500" />
        <span className="text-[15px] font-semibold">{run.scenario_name || run.scenario_id}</span>
        {run.started_at && <span className="text-xs text-slate-500">started {new Date(run.started_at).toLocaleTimeString()}</span>}
        {run.dirty && (
          <Tip text="Option bytes or interface bindings differ from the saved scenario. They are lost when the run stops unless saved.">
            <Badge variant="amber">Unsaved runtime changes</Badge>
          </Tip>
        )}
        <div className="ml-auto flex items-center gap-1.5">
          <Tip text="Write the current option byte values and interface bindings to the scenario file">
            <Button
              disabled={run.dirty === false}
              onClick={() => void runAction(api.saveRun()).then((ok) => ok && toast('Runtime values saved to the scenario', 'success'))}
            >
              <Save />
              Save runtime values
            </Button>
          </Tip>
          <Tip text="Put option bytes and interface bindings back to what the scenario file says">
            <Button disabled={run.dirty === false} onClick={() => void runAction(api.resetRun())}>
              <RotateCcw />
              Reset to saved
            </Button>
          </Tip>
          <Button variant="destructive" onClick={() => void stop()}>
            <Square />
            Stop
          </Button>
        </div>
      </div>
      {(run.warnings?.length ?? 0) > 0 && (
        <div className="border-t border-amber-200 bg-amber-50 px-3 py-1.5 text-amber-900">
          {run.warnings!.map((w, i) => (
            <div key={i} className="flex items-start gap-1.5">
              <TriangleAlert className="mt-0.5 size-3.5 shrink-0" />
              {w}
            </div>
          ))}
        </div>
      )}
    </Panel>
  )
}

/* ------------------------------------------------------------ transmit panel */

function TransmitPanel() {
  const run = useApp((s) => s.run)
  const interfaces = useApp((s) => s.interfaces)
  if (!run.active) return null
  const equipment = run.equipment ?? []
  if (equipment.length === 0) {
    return (
      <Panel>
        <div className="px-3 py-3 text-slate-500">The running scenario has no equipment.</div>
      </Panel>
    )
  }
  return (
    <>
      {equipment.map((eq) => (
        <EquipmentTx key={eq.id} eq={eq} iface={interfaces.find((i) => i.name === eq.interface)} />
      ))}
    </>
  )
}

function EquipmentTx({ eq, iface }: { eq: RunEquipment; iface: Interface | undefined }) {
  const cyclic = eq.messages.filter((m) => m.mode === 'cyclic')
  const anyRunning = cyclic.some((m) => !m.paused)
  const anyPaused = cyclic.some((m) => m.paused)
  const moved = eq.saved_interface !== undefined && eq.saved_interface !== eq.interface
  const unhealthy = !iface || !iface.present || iface.state === 'down' || iface.state === 'bus-off' || iface.state === 'absent'

  return (
    <Panel>
      <PanelHeader>
        <PanelTitle>{eq.name}</PanelTitle>
        <span className={cn('flex items-center gap-1.5 rounded px-1.5 py-px font-mono text-xs', unhealthy ? 'bg-red-100 text-red-800' : 'bg-slate-100 text-slate-700')}>
          <StateDot state={iface?.state ?? 'absent'} />
          {eq.interface}
        </span>
        {moved && (
          <Tip text={`The saved scenario binds it to ${eq.saved_interface}`}>
            <Badge variant="amber">moved</Badge>
          </Tip>
        )}
        {unhealthy && <span className="text-xs text-red-700">{iface?.fault || (iface ? `interface is ${iface.state}` : 'interface is not pinned')}</span>}
        <div className="ml-auto flex items-center gap-1.5">
          <Button size="xs" disabled={!anyRunning} onClick={() => void runAction(api.equipmentAction(eq.id, 'pause'))}>
            <Pause />
            Pause all
          </Button>
          <Button size="xs" disabled={!anyPaused} onClick={() => void runAction(api.equipmentAction(eq.id, 'resume'))}>
            <Play />
            Resume all
          </Button>
        </div>
      </PanelHeader>
      {eq.messages.length === 0 ? (
        <div className="px-3 py-2 text-slate-500">No message of this equipment is enabled in the scenario.</div>
      ) : (
        <div className="overflow-x-auto">
          {/* Fixed column widths, so every equipment's table lines up with the others. */}
          <table className="dt min-w-[64rem] table-fixed">
            <colgroup>
              <col className="w-56" />
              <col className="w-28" />
              <col className="w-24" />
              <col className="w-64" />
              <col />
              <col className="w-20" />
              <col className="w-28" />
            </colgroup>
            <thead>
              <tr>
                <th>Message</th>
                <th>ID</th>
                <th className="text-right">Interval</th>
                <th>Payload</th>
                <th>Option bytes</th>
                <th className="text-right">Sent</th>
                <th />
              </tr>
            </thead>
            <tbody>
              {eq.messages.map((m) => (
                <MessageTx key={m.id} eqId={eq.id} m={m} />
              ))}
            </tbody>
          </table>
        </div>
      )}
    </Panel>
  )
}

function MessageTx({ eqId, m }: { eqId: string; m: RunMessage }) {
  const cyclic = m.mode === 'cyclic'
  return (
    <>
      <tr className={cn(m.paused && 'bg-slate-50 text-slate-500', m.error && 'bg-red-50')}>
        <td className="truncate" title={m.name}>
          <span className="font-medium">{m.name}</span>
          {m.paused && (
            <Badge className="ml-2" variant="neutral">
              paused
            </Badge>
          )}
        </td>
        <td className="font-mono whitespace-nowrap">
          {fmtId(m.resolved_id, m.extended)}
        </td>
        <td className="text-right font-mono whitespace-nowrap">{cyclic ? `${m.interval_ms ?? '-'} ms` : <span className="font-sans text-slate-500">on demand</span>}</td>
        <td className="font-mono whitespace-nowrap">{fmtBytes(m.payload) || <span className="text-slate-400">no data</span>}</td>
        <td>
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
            {(m.option_bytes ?? []).map((ob) => (
              <OptionSelect key={ob.index} eqId={eqId} msgId={m.id} ob={ob} />
            ))}
          </div>
        </td>
        <td className="text-right font-mono">{m.send_count ?? 0}</td>
        <td className="text-right">
          {cyclic ? (
            m.paused ? (
              <Button size="xs" className="w-20" onClick={() => void runAction(api.messageAction(eqId, m.id, 'resume'))}>
                <Play />
                Resume
              </Button>
            ) : (
              <Button size="xs" className="w-20" onClick={() => void runAction(api.messageAction(eqId, m.id, 'pause'))}>
                <Pause />
                Pause
              </Button>
            )
          ) : (
            <Button size="xs" variant="default" className="w-20" onClick={() => void runAction(api.messageAction(eqId, m.id, 'send'))}>
              <Send />
              Send
            </Button>
          )}
        </td>
      </tr>
      {m.error && (
        <tr className="bg-red-50">
          <td colSpan={7} className="text-red-800">
            <span className="flex items-center gap-1.5">
              <TriangleAlert className="size-3.5 shrink-0" />
              Transmit failed: {m.error}
            </span>
          </td>
        </tr>
      )}
    </>
  )
}

function OptionSelect({ eqId, msgId, ob }: { eqId: string; msgId: string; ob: RunOptionByte }) {
  const changed = ob.saved_value !== undefined && ob.saved_value !== ob.value
  const listed = ob.options.some((o) => o.value === ob.value)
  const saved = ob.options.find((o) => o.value === ob.saved_value)
  return (
    <label className="flex items-center gap-1.5">
      <span className="text-xs whitespace-nowrap text-slate-500">{ob.label || `Byte ${ob.index}`}</span>
      <Tip
        text={
          changed
            ? `Byte ${ob.index}. The saved scenario starts with ${saved ? saved.name : hexByte(ob.saved_value ?? 0)}.`
            : `Byte ${ob.index}. Takes effect on the next transmission.`
        }
      >
        <Select
          className={cn('h-6 w-40', changed && 'border-amber-500 bg-amber-50 font-semibold')}
          value={ob.value}
          onChange={(e) => void runAction(api.setByte(eqId, msgId, ob.index, Number(e.target.value)))}
        >
          {!listed && <option value={ob.value}>{hexByte(ob.value)}</option>}
          {ob.options.map((o, k) => (
            <option key={k} value={o.value}>
              {o.name} ({hexByte(o.value)})
            </option>
          ))}
        </Select>
      </Tip>
    </label>
  )
}

/* ------------------------------------------------------------------ raw send */

function RawSendPanel() {
  const interfaces = useApp((s) => s.interfaces)
  const history = useApp((s) => s.rawHistory)
  return (
    <Panel>
      <PanelHeader>
        <PanelTitle>Raw send</PanelTitle>
        <span className="text-xs text-slate-500">One frame per press, on the chosen interface. Works with or without a run.</span>
      </PanelHeader>
      {interfaces.length === 0 ? (
        <div className="px-3 py-3 text-slate-500">No interface is available.</div>
      ) : (
        <div className="divide-y divide-slate-100">
          {interfaces.map((i) => (
            <RawSendRow key={i.name} iface={i} history={history[i.name] ?? []} />
          ))}
        </div>
      )}
    </Panel>
  )
}

interface RawForm {
  id: string
  extended: boolean
  data: string
}

function checkRaw(f: RawForm): { frame: Omit<RawFrame, 'interface'> | null; idError: string | null; dataError: string | null } {
  let idError: string | null = null
  let dataError: string | null = null
  const id = parseHex(f.id)
  if (f.id.trim() === '') idError = 'Enter an identifier'
  else if (id === null) idError = 'Not a hex number'
  else if (id > (f.extended ? EXT_MAX : STD_MAX)) idError = f.extended ? 'Above 1FFFFFFF' : 'Above 7FF: use extended'
  const bytes = parseHexBytes(f.data)
  if (bytes === null) dataError = 'Not hex bytes'
  else if (bytes.length > 8) dataError = `${bytes.length} bytes: a CAN frame carries at most 8`
  if (idError || dataError || id === null || bytes === null) return { frame: null, idError, dataError }
  return { frame: { id, extended: f.extended, data: fmtBytes(bytes) }, idError, dataError }
}

function RawSendRow({ iface, history }: { iface: Interface; history: RawFrame[] }) {
  const [form, setForm] = useState<RawForm>({ id: '', extended: false, data: '' })
  const [touched, setTouched] = useState(false)
  const [sending, setSending] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const { frame, idError, dataError } = checkRaw(form)
  const patch = (p: Partial<RawForm>) => {
    setForm((f) => ({ ...f, ...p }))
    setError(null)
  }

  const send = async (f: Omit<RawFrame, 'interface'>) => {
    setSending(true)
    setError(null)
    try {
      await api.sendRaw({ interface: iface.name, id: f.id, extended: !!f.extended, data: normData(f.data) })
    } catch (err) {
      setError(errorText(err))
    } finally {
      setSending(false)
    }
  }

  const problem = error ?? (touched ? (idError ?? dataError) : form.data.trim() ? dataError : null)

  return (
    <div className={cn('px-3 py-2', !iface.present && 'opacity-60')}>
      <form
        className="flex flex-wrap items-center gap-2"
        onSubmit={(e) => {
          e.preventDefault()
          setTouched(true)
          if (frame && iface.present) void send(frame)
        }}
      >
        <span className="flex w-28 shrink-0 items-center gap-1.5 truncate font-mono font-semibold">
          <StateDot state={iface.state} />
          {iface.name}
        </span>
        <Input
          className="w-28 font-mono uppercase"
          aria-label={`Identifier in hex for ${iface.name}`}
          placeholder="ID hex"
          value={form.id}
          invalid={touched && !!idError}
          onChange={(e) => patch({ id: e.target.value })}
        />
        <Select className="w-32 shrink-0" aria-label="Identifier format" value={form.extended ? 'ext' : 'std'} onChange={(e) => patch({ extended: e.target.value === 'ext' })}>
          <option value="std">Standard</option>
          <option value="ext">Extended</option>
        </Select>
        <Input
          className="min-w-[16rem] flex-1 font-mono uppercase"
          aria-label={`Data bytes in hex for ${iface.name}`}
          placeholder="Data hex, e.g. 01 02 FF"
          value={form.data}
          invalid={!!dataError && (touched || !!form.data.trim())}
          onChange={(e) => patch({ data: e.target.value })}
        />
        <Button type="submit" variant="default" disabled={!iface.present || sending}>
          <Send />
          Send
        </Button>
      </form>
      {problem && <div className="mt-1 pl-30 text-xs text-red-700">{problem}</div>}
      {!iface.present && <div className="mt-1 text-xs text-slate-500">The adapter is not present.</div>}
      {history.length > 0 && (
        <div className="mt-1.5 flex flex-wrap items-center gap-1">
          <span className="mr-1 text-[11px] font-semibold tracking-wide text-slate-500 uppercase">Recent</span>
          {history.slice(0, 10).map((h, k) => (
            <span key={k} className="inline-flex items-stretch overflow-hidden rounded border border-slate-200 bg-slate-50 font-mono text-xs">
              <Tip text="Load into the form">
                <button
                  type="button"
                  className="max-w-[22rem] cursor-pointer truncate px-1.5 py-0.5 hover:bg-slate-200"
                  onClick={() => {
                    setForm({ id: fmtId(h.id, !!h.extended), extended: !!h.extended, data: normData(h.data) })
                    setError(null)
                  }}
                >
                  <span className="font-semibold">{fmtId(h.id, !!h.extended)}</span>
                  <span className="ml-1.5 text-slate-600">{normData(h.data) || '(no data)'}</span>
                </button>
              </Tip>
              <Tip text="Send again">
                <button
                  type="button"
                  aria-label={`Resend ${fmtId(h.id, !!h.extended)}`}
                  disabled={!iface.present || sending}
                  className="cursor-pointer border-l border-slate-200 px-1.5 text-slate-600 hover:bg-slate-800 hover:text-white disabled:pointer-events-none disabled:opacity-40"
                  onClick={() => void send(h)}
                >
                  <Send className="size-3" />
                </button>
              </Tip>
            </span>
          ))}
        </div>
      )}
    </div>
  )
}

/* ------------------------------------------------------------------ bus view */

type View = 'grouped' | 'trace'

function BusView() {
  const interfaces = useApp((s) => s.interfaces)
  const [tab, setTab] = useState('')
  const [views, setViews] = useState<Record<string, View>>({})
  const [filters, setFilters] = useState<Record<string, string>>({})

  if (interfaces.length === 0) {
    return (
      <Panel>
        <PanelHeader>
          <PanelTitle>Bus view</PanelTitle>
        </PanelHeader>
        <div className="px-3 py-3 text-slate-500">No CAN interface has been detected on this host. Adapters appear here as they are plugged in.</div>
      </Panel>
    )
  }

  const current = interfaces.find((i) => i.name === tab) ?? interfaces.find((i) => i.present) ?? interfaces[0]

  return (
    <Panel className="min-w-0">
      <Tabs value={current.name} onValueChange={setTab}>
        <TabsList className="flex-wrap">
          <span className="mr-2 self-center font-semibold">Bus view</span>
          {interfaces.map((i) => (
            <TabsTrigger key={i.name} value={i.name} className={cn('font-mono', !i.present && 'opacity-60')}>
              <StateDot state={i.state} />
              {i.name}
              {i.fault && <TriangleAlert className="size-3.5 text-red-600" />}
            </TabsTrigger>
          ))}
        </TabsList>
        <TabsContent value={current.name}>
          <InterfaceBus
            iface={current}
            view={views[current.name] ?? 'grouped'}
            onView={(v) => setViews((s) => ({ ...s, [current.name]: v }))}
            filter={filters[current.name] ?? ''}
            onFilter={(f) => setFilters((s) => ({ ...s, [current.name]: f }))}
          />
        </TabsContent>
      </Tabs>
    </Panel>
  )
}

function InterfaceBus({
  iface,
  view,
  onView,
  filter,
  onFilter,
}: {
  iface: Interface
  view: View
  onView: (v: View) => void
  filter: string
  onFilter: (f: string) => void
}) {
  useBusTick()
  const bus = getBus(iface.name)
  const parsed = useMemo(() => parseIdFilter(filter), [filter])
  const paused = bus.frozen !== null
  const command = iface.kernel_name ? `sudo wireshark -k -i ${iface.kernel_name}` : ''

  const copyWireshark = async () => {
    if (!command) return
    if (await copyText(command)) toast(`Copied to clipboard: ${command}`, 'success')
    else toast(`The browser refused clipboard access. Copy it by hand: ${command}`, 'error')
  }

  const clearStats = async () => {
    try {
      await api.clearStats(iface.name)
    } catch (err) {
      toastError(err)
    }
  }

  const fpsIn = bus.fpsIn ?? iface.fps_in ?? 0
  const fpsOut = bus.fpsOut ?? iface.fps_out ?? 0
  const errors = (iface.tx_errors ?? 0) > 0 || (iface.rx_errors ?? 0) > 0

  return (
    <div>
      {/* Status line */}
      <div className="flex flex-wrap items-center gap-x-4 gap-y-1 border-b border-slate-100 px-3 py-1.5 text-xs">
        <StateBadge state={iface.state} />
        <span className="text-slate-500">
          kernel <span className="font-mono text-slate-800">{iface.kernel_name || 'none'}</span>
        </span>
        <span className="font-mono text-slate-800">
          {fmtBitrate(iface.bitrate)}
        </span>
        <span className="text-slate-500">
          errors TX <span className={cn('font-mono text-slate-800', errors && 'font-semibold text-amber-700')}>{iface.tx_errors ?? 0}</span> RX{' '}
          <span className={cn('font-mono text-slate-800', errors && 'font-semibold text-amber-700')}>{iface.rx_errors ?? 0}</span>
        </span>
        <span className="text-slate-500">
          in <span className="font-mono text-slate-800">{fpsIn.toFixed(0)}</span> fps
        </span>
        <span className="text-slate-500">
          out <span className="font-mono text-slate-800">{fpsOut.toFixed(0)}</span> fps
        </span>
        {iface.fault && (
          <span className="flex items-center gap-1 font-semibold text-red-700">
            <TriangleAlert className="size-3.5" />
            {iface.fault}
          </span>
        )}
      </div>

      {/* Toolbar */}
      <div className="flex flex-wrap items-center gap-2 border-b border-slate-100 px-3 py-1.5">
        <Tip text="Show only one identifier (123) or a range (100-1FF). Hex, with or without 0x. Applies to the tables and the trace.">
          <Input
            className="w-56 font-mono uppercase placeholder:normal-case"
            aria-label="Identifier filter"
            placeholder="Filter ID: 123 or 100-1FF"
            value={filter}
            invalid={!parsed.ok}
            onChange={(e) => onFilter(e.target.value)}
          />
        </Tip>
        {filter && (
          <Button variant="ghost" size="xs" onClick={() => onFilter('')}>
            Clear filter
          </Button>
        )}
        {!parsed.ok && <span className="text-xs text-red-700">Not a hex identifier or range</span>}

        <div className="ml-auto flex items-center gap-1.5">
          {view === 'trace' && (
            <>
              <Button size="xs" onClick={() => setTracePaused(iface.name, !paused)}>
                {paused ? <Play /> : <Pause />}
                {paused ? 'Resume trace' : 'Pause trace'}
              </Button>
              <Button size="xs" onClick={() => clearTrace(iface.name)}>
                <Trash2 />
                Clear trace
              </Button>
            </>
          )}
          <Tip text="Reset the frame counts and cycle times of the received and transmitted tables">
            <Button size="xs" onClick={() => void clearStats()}>
              <Eraser />
              Clear statistics
            </Button>
          </Tip>
          <div className="flex overflow-hidden rounded border border-slate-300">
            <button
              type="button"
              aria-pressed={view === 'grouped'}
              className={cn('flex h-6 cursor-pointer items-center gap-1 px-2 text-xs font-medium', view === 'grouped' ? 'bg-slate-800 text-white' : 'bg-white hover:bg-slate-50')}
              onClick={() => onView('grouped')}
            >
              <Table2 className="size-3.5" />
              By identifier
            </button>
            <button
              type="button"
              aria-pressed={view === 'trace'}
              className={cn('flex h-6 cursor-pointer items-center gap-1 border-l border-slate-300 px-2 text-xs font-medium', view === 'trace' ? 'bg-slate-800 text-white' : 'bg-white hover:bg-slate-50')}
              onClick={() => onView('trace')}
            >
              <List className="size-3.5" />
              Trace
            </button>
          </div>
          <Tip text={command ? `Copy the Wireshark command: ${command}` : 'The adapter is absent, so there is no kernel interface to capture on'}>
            <span className="inline-flex">
              <Button size="icon-xs" aria-label="Copy Wireshark command" disabled={!command} onClick={() => void copyWireshark()}>
                <WiresharkIcon />
              </Button>
            </span>
          </Tip>
        </div>
      </div>

      {view === 'grouped' ? (
        <div className="grid min-w-0 gap-px bg-slate-200">
          <BusTable title="Received" rows={bus.rx} test={parsed.test} />
          <BusTable title="Transmitted" rows={bus.tx} test={parsed.test} />
        </div>
      ) : (
        <TraceView entries={bus.frozen ?? bus.trace} test={parsed.test} paused={paused} dropped={bus.dropped} />
      )}
    </div>
  )
}

function BusTable({ title, rows, test }: { title: string; rows: BusRow[]; test: IdTest | null }) {
  const shown = (test ? rows.filter((r) => test(r.id)) : rows.slice()).sort((a, b) => a.id - b.id || Number(a.extended) - Number(b.extended))
  return (
    <div className="min-w-0 bg-white">
      <div className="flex items-baseline gap-2 px-3 pt-2 pb-1">
        <h3 className="font-semibold">{title}</h3>
        <span className="text-xs text-slate-500">
          {shown.length} identifier{shown.length === 1 ? '' : 's'}
          {test && rows.length !== shown.length ? ` of ${rows.length}` : ''}
        </span>
      </div>
      <div className="max-h-[32rem] min-h-24 overflow-auto">
        {shown.length === 0 ? (
          <div className="px-3 py-2 text-slate-500">{rows.length === 0 ? 'No frames yet.' : 'No identifier matches the filter.'}</div>
        ) : (
          <table className="dt min-w-[44rem] table-fixed font-mono whitespace-nowrap">
            <colgroup>
              <col className="w-28" />
              <col className="w-20" />
              <col className="w-14" />
              <col />
              <col className="w-24" />
              <col className="w-24" />
              <col className="w-24" />
            </colgroup>
            <thead className="sticky top-0">
              <tr>
                <th>ID</th>
                <th>Format</th>
                <th className="text-right">Len</th>
                <th>Data</th>
                <th className="text-right">Count</th>
                <th className="text-right">Cycle, ms</th>
                <th className="text-right">Age</th>
              </tr>
            </thead>
            <tbody>
              {shown.map((r) => (
                <tr key={`${r.extended ? 'x' : 's'}${r.id}`} className={cn((r.age_ms ?? 0) > 5000 && 'text-slate-400')}>
                  <td className="font-semibold">{fmtId(r.id, r.extended)}</td>
                  <td className="font-sans">{r.extended ? 'Ext' : 'Std'}</td>
                  <td className="text-right">{r.length}</td>
                  <td>{r.data}</td>
                  <td className="text-right">{r.count}</td>
                  <td className="text-right">{fmtCycle(r.cycle_ms)}</td>
                  <td className="text-right whitespace-nowrap">{fmtAge(r.age_ms)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
    </div>
  )
}

const ROW_PX = 22
const TRACE_COLS = 'grid grid-cols-[8.5rem_2.5rem_6.5rem_4.5rem_minmax(0,1fr)] gap-x-2 px-3'

/** Chronological trace, newest first. Only the rows in view are in the DOM. */
function TraceView({ entries, test, paused, dropped }: { entries: TraceEntry[]; test: IdTest | null; paused: boolean; dropped: number }) {
  const ref = useRef<HTMLDivElement>(null)
  const [top, setTop] = useState(0)
  const [height, setHeight] = useState(480)
  useLayoutEffect(() => {
    if (ref.current) setHeight(ref.current.clientHeight)
  }, [])

  // Error and state entries are not frames, so the identifier filter leaves them in.
  const shown = test ? entries.filter((e) => e.kind === 'error' || e.kind === 'state' || test(e.id ?? 0)) : entries
  const n = shown.length
  const first = Math.min(Math.max(0, Math.floor(top / ROW_PX) - 8), Math.max(0, n - 1))
  const last = Math.min(n, first + Math.ceil(height / ROW_PX) + 16)
  const rows: ReactNode[] = []
  for (let i = first; i < last; i++) {
    const e = shown[n - 1 - i]
    const special = e.kind === 'error' || e.kind === 'state'
    rows.push(
      <div
        key={i}
        style={{ height: ROW_PX, lineHeight: `${ROW_PX}px` }}
        className={cn(
          TRACE_COLS,
          'whitespace-nowrap',
          e.kind === 'error' && 'bg-red-100 font-semibold text-red-900',
          e.kind === 'state' && 'bg-sky-100 font-semibold text-sky-900',
          e.kind === 'tx' && 'text-slate-900',
          e.kind === 'rx' && 'text-emerald-900',
        )}
      >
        <span className="text-slate-500">{fmtTime(e.t)}</span>
        {special ? (
          <>
            <span>{e.kind === 'error' ? 'ERR' : 'STA'}</span>
            <span className="col-span-3 truncate font-sans">{e.text || (e.kind === 'error' ? 'Error frame' : 'State change')}</span>
          </>
        ) : (
          <>
            <span className={e.kind === 'tx' ? 'text-slate-500' : 'text-emerald-700'}>{e.kind === 'tx' ? 'TX' : 'RX'}</span>
            <span className="font-semibold">{fmtId(e.id ?? 0, !!e.extended)}</span>
            <span className="font-sans text-xs text-slate-500">{e.extended ? 'Ext' : 'Std'}</span>
            <span>{e.data}</span>
          </>
        )}
      </div>,
    )
  }

  return (
    <div className="font-mono">
      <div className="flex flex-wrap items-center gap-x-3 px-3 py-1 font-sans text-xs text-slate-500">
        <span>
          {n} of {entries.length} entries shown, newest first. The browser keeps the latest {TRACE_LIMIT} per interface.
        </span>
        {paused && <Badge variant="amber">Paused: capture continues in the background</Badge>}
        {dropped > 0 && (
          <Tip text="The service discarded these trace entries under load. The statistics tables are not affected.">
            <Badge variant="red">{dropped} dropped by the service</Badge>
          </Tip>
        )}
      </div>
      <div className={cn(TRACE_COLS, 'border-y border-slate-200 bg-slate-50 py-1 font-sans text-[11px] font-semibold tracking-wide text-slate-500 uppercase')}>
        <span>Time</span>
        <span>Dir</span>
        <span>ID</span>
        <span>Flags</span>
        <span>Data</span>
      </div>
      <div ref={ref} className="h-[32rem] overflow-auto" onScroll={(e) => setTop(e.currentTarget.scrollTop)}>
        {n === 0 ? (
          <div className="px-3 py-2 font-sans text-slate-500">{entries.length === 0 ? 'No frames in the trace yet.' : 'No trace entry matches the filter.'}</div>
        ) : (
          <div style={{ height: n * ROW_PX, minWidth: 'max-content' }}>
            <div style={{ transform: `translateY(${first * ROW_PX}px)` }}>{rows}</div>
          </div>
        )}
      </div>
    </div>
  )
}
