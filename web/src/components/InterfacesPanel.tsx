import { useState } from 'react'
import { ArrowDownToLine, ArrowUpFromLine, Check, Pencil, RotateCw, Trash2, TriangleAlert, X } from 'lucide-react'
import { api } from '@/lib/api'
import { fmtBitrate } from '@/lib/hex'
import type { Interface, InterfaceConfig, RunEquipment } from '@/lib/types'
import { cn } from '@/lib/utils'
import { runAction, useApp } from '@/store/app'
import { renameBus } from '@/store/bus'
import { confirm } from '@/store/confirm'
import { toast, toastError } from '@/store/toast'
import { StateBadge } from './StateBadge'
import { Alert } from './ui/alert'
import { Badge } from './ui/badge'
import { Button } from './ui/button'
import { Field } from './ui/field'
import { NumInput } from './ui/hex-input'
import { Input } from './ui/input'
import { Select } from './ui/select'
import { Tip } from './ui/tooltip'

const IDENTITY_LABEL: Record<Interface['identity_kind'], string> = {
  'usb-serial': 'USB serial',
  'usb-port': 'USB port',
  'device-path': 'Device path',
  vcan: 'Virtual',
  sim: 'Simulated',
}

export function InterfacesPanel() {
  const interfaces = useApp((s) => s.interfaces)
  const run = useApp((s) => s.run)
  const bound = new Set(interfaces.map((i) => i.name))
  const orphans = run.active ? (run.equipment ?? []).filter((e) => !bound.has(e.interface)) : []

  return (
    <div className="flex flex-col gap-3">
      {run.active && (
        <Alert variant="info">
          A run is active. Moving equipment or reconfiguring an interface here is a runtime change: the saved scenario is not altered
          until you save runtime values on the Run page.
        </Alert>
      )}
      {interfaces.length === 0 && <Alert>No CAN interface has been detected on this host yet. Adapters appear here as they are plugged in.</Alert>}
      {interfaces.map((i) => (
        <InterfaceCard key={i.name} iface={i} all={interfaces} equipment={run.active ? (run.equipment ?? []) : []} />
      ))}
      {orphans.length > 0 && (
        <div className="rounded-md border border-amber-300 bg-amber-50 p-3">
          <div className="mb-2 font-semibold text-amber-900">Equipment bound to an interface that is not pinned</div>
          <div className="flex flex-col gap-1.5">
            {orphans.map((e) => (
              <Assignment key={e.id} eq={e} all={interfaces} />
            ))}
          </div>
        </div>
      )}
    </div>
  )
}

function Assignment({ eq, all }: { eq: RunEquipment; all: Interface[] }) {
  const known = all.some((i) => i.name === eq.interface)
  return (
    <div className="flex items-center gap-2">
      <span className="min-w-0 flex-1 truncate">{eq.name}</span>
      {eq.saved_interface !== undefined && eq.saved_interface !== eq.interface && (
        <Tip text={`Saved scenario binds it to ${eq.saved_interface}`}>
          <Badge variant="amber">moved</Badge>
        </Tip>
      )}
      <Select
        className="w-44"
        aria-label={`Interface for ${eq.name}`}
        value={eq.interface}
        onChange={(e) => void runAction(api.moveEquipment(eq.id, e.target.value))}
      >
        {!known && <option value={eq.interface}>{eq.interface} (not pinned)</option>}
        {all.map((i) => (
          <option key={i.name} value={i.name} disabled={!i.present && i.name !== eq.interface}>
            {i.name}
            {i.present ? '' : ' (absent)'}
          </option>
        ))}
      </Select>
    </div>
  )
}

function InterfaceCard({ iface, all, equipment }: { iface: Interface; all: Interface[]; equipment: RunEquipment[] }) {
  const [nameEdit, setNameEdit] = useState<string | null>(null)
  const [cfg, setCfg] = useState<InterfaceConfig | null>(null)
  const [busy, setBusy] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)

  const assigned = equipment.filter((e) => e.interface === iface.name)
  const shown: InterfaceConfig = cfg ?? { bitrate: iface.bitrate ?? 0 }
  const canConfigure = iface.present && iface.configurable !== false

  async function guarded(tag: string, fn: () => Promise<void>) {
    setBusy(tag)
    setError(null)
    try {
      await fn()
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
    } finally {
      setBusy(null)
    }
  }

  const rename = () => {
    const next = (nameEdit ?? '').trim()
    if (!next || next === iface.name) {
      setNameEdit(null)
      return
    }
    void guarded('name', async () => {
      const res = await api.renameInterface(iface.name, next)
      renameBus(iface.name, next)
      useApp.getState().setInterface(res, iface.name)
      setNameEdit(null)
      toast(`Renamed ${iface.name} to ${next}. Scenarios that used it were updated.`, 'success')
      void useApp.getState().refreshDefs()
    })
  }

  const action = (a: 'up' | 'down' | 'restart') =>
    guarded(a, async () => {
      useApp.getState().setInterface(await api.interfaceAction(iface.name, a))
    })

  const apply = () =>
    guarded('config', async () => {
      useApp.getState().setInterface(await api.configureInterface(iface.name, { bitrate: shown.bitrate }))
      setCfg(null)
      toast(`${iface.name} reconfigured`, 'success')
    })

  const removePin = async () => {
    const ok = await confirm({
      title: `Remove the pin for ${iface.name}?`,
      body: 'The adapter is absent. If it is plugged in again it will be pinned as a new adapter under its kernel name.',
      confirmLabel: 'Remove pin',
      destructive: true,
    })
    if (!ok) return
    try {
      await api.removePin(iface.name)
      useApp.setState((s) => ({ interfaces: s.interfaces.filter((i) => i.name !== iface.name) }))
    } catch (err) {
      toastError(err)
    }
  }

  return (
    <div className={cn('overflow-hidden rounded-lg border bg-white shadow-sm', iface.present ? 'border-slate-200' : 'border-dashed border-slate-300')}>
      <div className={cn('flex flex-wrap items-start gap-x-4 gap-y-2 px-3 py-2', !iface.present && 'opacity-60')}>
        <div className="min-w-0 flex-1">
          <div className="flex items-center gap-2">
            {nameEdit === null ? (
              <>
                <span className="truncate font-mono text-[15px] font-semibold">{iface.name}</span>
                <Tip text="Rename this pinned name. Scenarios that use it are updated.">
                  <Button variant="ghost" size="icon-xs" aria-label={`Rename ${iface.name}`} onClick={() => setNameEdit(iface.name)}>
                    <Pencil />
                  </Button>
                </Tip>
              </>
            ) : (
              <form
                className="flex items-center gap-1"
                onSubmit={(e) => {
                  e.preventDefault()
                  rename()
                }}
              >
                <Input
                  autoFocus
                  className="w-44 font-mono"
                  aria-label="Pinned name"
                  value={nameEdit}
                  onChange={(e) => setNameEdit(e.target.value)}
                  onKeyDown={(e) => e.key === 'Escape' && (e.stopPropagation(), setNameEdit(null))}
                />
                <Button type="submit" variant="default" size="icon-xs" aria-label="Save name" disabled={busy === 'name'}>
                  <Check />
                </Button>
                <Button variant="ghost" size="icon-xs" aria-label="Cancel rename" onClick={() => setNameEdit(null)}>
                  <X />
                </Button>
              </form>
            )}
            {iface.by_port && (
              <Tip text="Pinned by USB port: this adapter has no unique serial number. If it is moved to another port it appears as a new adapter, and two identical adapters that swap ports cannot be told apart.">
                <span className="inline-flex items-center gap-1 rounded bg-amber-100 px-1.5 py-px text-[11px] font-medium text-amber-800">
                  <TriangleAlert className="size-3" />
                  by port
                </span>
              </Tip>
            )}
            <StateBadge state={iface.state} />
            {iface.adapter_type && <Badge variant="outline">{iface.adapter_type}</Badge>}
          </div>
          <div className="mt-0.5 text-xs text-slate-500">
            kernel <span className="font-mono text-slate-700">{iface.kernel_name || 'none'}</span>
            <span className="mx-1.5">·</span>
            {IDENTITY_LABEL[iface.identity_kind] ?? iface.identity_kind} <span className="font-mono break-all text-slate-700">{iface.identity}</span>
          </div>
        </div>

        <div className="flex shrink-0 items-center gap-4 text-xs text-slate-600">
          <div>
            <div className="text-[11px] font-semibold tracking-wide text-slate-500 uppercase">Bitrate</div>
            <div className="font-mono text-slate-900">
              {fmtBitrate(iface.bitrate)}
            </div>
          </div>
          <div>
            <div className="text-[11px] font-semibold tracking-wide text-slate-500 uppercase">Errors TX / RX</div>
            <div className={cn('font-mono text-slate-900', ((iface.tx_errors ?? 0) > 0 || (iface.rx_errors ?? 0) > 0) && 'text-amber-700')}>
              {iface.tx_errors ?? 0} / {iface.rx_errors ?? 0}
            </div>
          </div>
        </div>
      </div>

      {iface.fault && (
        <div className="flex items-center gap-1.5 border-t border-red-200 bg-red-50 px-3 py-1 text-red-800">
          <TriangleAlert className="size-3.5 shrink-0" />
          {iface.fault}
        </div>
      )}

      {iface.present ? (
        <div className="flex flex-wrap items-end gap-x-6 gap-y-2 border-t border-slate-100 px-3 py-2">
          <fieldset disabled={!canConfigure || busy !== null} className="flex items-end gap-2">
            <Field label="Bitrate, kbit/s">
              <NumInput className="w-24" scale={1000} value={shown.bitrate || null} onValueChange={(v) => setCfg({ ...shown, bitrate: v ?? 0 })} />
            </Field>
            <Button variant="default" disabled={cfg === null || !shown.bitrate} onClick={() => void apply()}>
              {busy === 'config' ? 'Applying' : 'Apply'}
            </Button>
            {cfg !== null && (
              <Button variant="ghost" onClick={() => setCfg(null)}>
                Revert
              </Button>
            )}
          </fieldset>
          {!canConfigure && <span className="pb-1.5 text-xs text-slate-500">Bitrates cannot be set on this kind of interface.</span>}
          {canConfigure && cfg !== null && <span className="pb-1.5 text-xs text-slate-500">Applying takes the interface down and back up.</span>}

          <div className="ml-auto flex items-center gap-1.5">
            <Button disabled={busy !== null} onClick={() => void action('down')}>
              <ArrowDownToLine />
              Down
            </Button>
            <Button disabled={busy !== null} onClick={() => void action('up')}>
              <ArrowUpFromLine />
              Up
            </Button>
            <Button disabled={busy !== null} onClick={() => void action('restart')}>
              <RotateCw className={cn(busy === 'restart' && 'animate-spin')} />
              Restart
            </Button>
          </div>
        </div>
      ) : (
        <div className="flex items-center gap-3 border-t border-slate-100 px-3 py-2">
          <span className="text-slate-500">Adapter not present. Scenarios bound to this name cannot start until it returns or they are rebound.</span>
          <Button className="ml-auto" onClick={() => void removePin()}>
            <Trash2 />
            Remove pin
          </Button>
        </div>
      )}

      {error && <div className="border-t border-red-200 bg-red-50 px-3 py-1.5 text-red-800">{error}</div>}

      {assigned.length > 0 && (
        <div className="border-t border-slate-100 px-3 py-2">
          <div className="mb-1 text-[11px] font-semibold tracking-wide text-slate-500 uppercase">Equipment on this interface</div>
          <div className="flex flex-col gap-1.5">
            {assigned.map((e) => (
              <Assignment key={e.id} eq={e} all={all} />
            ))}
          </div>
        </div>
      )}
    </div>
  )
}
