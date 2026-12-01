import { Plus, X } from 'lucide-react'
import { LENGTHS, fmtId, idFits, resolveId } from '@/lib/hex'
import type { Byte, Equipment, Message } from '@/lib/types'
import { cn } from '@/lib/utils'
import { Button } from './ui/button'
import { Checkbox } from './ui/checkbox'
import { Field } from './ui/field'
import { HexInput, NumInput } from './ui/hex-input'
import { Input } from './ui/input'
import { Select } from './ui/select'

export interface FieldError {
  field?: string
  text: string
}

function resize(payload: Byte[], length: number): Byte[] {
  const next = payload.slice(0, length)
  while (next.length < length) next.push({ value: 0 })
  return next
}

/** Editor for one message: the section 4.2 fields, then one row per payload byte. */
export function MessageEditor({
  eq,
  index,
  msg,
  error,
  onChange,
}: {
  eq: Equipment
  index: number
  msg: Message
  error: FieldError | null
  onChange: (next: Message) => void
}) {
  const path = `messages[${index}].`
  const errOn = (f: string) => (error?.field === path + f ? error.text : null)
  const set = (patch: Partial<Message>) => onChange({ ...msg, ...patch })
  const setByte = (i: number, b: Byte) => set({ payload: msg.payload.map((x, j) => (j === i ? b : x)) })

  const resolved = resolveId(eq, msg)
  const fits = idFits(resolved, msg.extended)
  const lengths = LENGTHS.includes(msg.length) ? LENGTHS : [...LENGTHS, msg.length].sort((a, b) => a - b)

  return (
    <div className="flex flex-col gap-4 p-3">
      <div className="grid grid-cols-[repeat(auto-fill,minmax(9.5rem,1fr))] gap-x-3 gap-y-2.5">
        <Field label="Name" error={errOn('name')} className="col-span-2">
          <Input value={msg.name} onChange={(e) => set({ name: e.target.value })} invalid={!!errOn('name')} />
        </Field>
        <Field label="Id" error={errOn('id')} hint="Scenarios refer to this key.">
          <Input className="font-mono" value={msg.id} onChange={(e) => set({ id: e.target.value })} invalid={!!errOn('id')} />
        </Field>
        <Field label="Base ID, hex" error={errOn('base_id')}>
          <HexInput
            digits={msg.extended ? 8 : 3}
            max={0xffffffff}
            value={msg.base_id}
            onValueChange={(v) => v !== null && set({ base_id: v })}
            invalid={!!errOn('base_id')}
          />
        </Field>
        <Field label="Identifier" error={errOn('extended')}>
          <Select value={msg.extended ? 'ext' : 'std'} onChange={(e) => set({ extended: e.target.value === 'ext' })}>
            <option value="std">Standard, 11-bit</option>
            <option value="ext">Extended, 29-bit</option>
          </Select>
        </Field>
        <Field label="Resolved ID" error={fits ? null : `Does not fit in ${msg.extended ? 29 : 11} bits`}>
          <div className={cn('flex h-7 items-center rounded bg-slate-100 px-2 font-mono font-semibold', !fits && 'bg-red-50 text-red-700')}>
            {fmtId(resolved, msg.extended)}
          </div>
        </Field>
        <Field label="Node ID" error={errOn('uses_node_id')}>
          <div className="flex h-7 items-center">
            <Checkbox
              checked={!!msg.uses_node_id}
              onCheckedChange={(v) => set({ uses_node_id: v })}
              label="Insert node ID"
            />
          </div>
          {msg.uses_node_id && (eq.node_id === null || eq.node_id === undefined) && (
            <span className="text-xs text-amber-700">The equipment has no node ID set.</span>
          )}
        </Field>
        <Field label="Length, bytes" error={errOn('length')}>
          <Select
            className="font-mono"
            value={msg.length}
            invalid={!!errOn('length')}
            onChange={(e) => {
              const length = Number(e.target.value)
              set({ length, payload: resize(msg.payload, length) })
            }}
          >
            {lengths.map((l) => (
              <option key={l} value={l}>
                {l}
              </option>
            ))}
          </Select>
        </Field>
        <Field label="Default mode" error={errOn('default_mode')}>
          <Select
            value={msg.default_mode}
            onChange={(e) => {
              const default_mode = e.target.value as Message['default_mode']
              set(default_mode === 'cyclic' && !msg.default_interval_ms ? { default_mode, default_interval_ms: 100 } : { default_mode })
            }}
          >
            <option value="cyclic">Cyclic</option>
            <option value="on_demand">On demand</option>
          </Select>
        </Field>
        <Field label="Default interval, ms" error={errOn('default_interval_ms')} hint={msg.default_mode === 'cyclic' ? 'Minimum 10' : 'Used when a scenario makes it cyclic'}>
          <NumInput
            nullable
            value={msg.default_interval_ms}
            invalid={!!errOn('default_interval_ms')}
            onValueChange={(v) => {
              const next = { ...msg }
              if (v === null) delete next.default_interval_ms
              else next.default_interval_ms = v
              onChange(next)
            }}
          />
        </Field>
      </div>

      <div>
        <div className="mb-1 flex items-baseline gap-2">
          <h3 className="font-semibold">Payload</h3>
          <span className="text-xs text-slate-500">
            {msg.payload.length} byte{msg.payload.length === 1 ? '' : 's'}. A byte with named values is an option byte and can be changed during a run.
          </span>
          {errOn('payload') && <span className="text-xs text-red-700">{errOn('payload')}</span>}
        </div>
        {msg.payload.length === 0 ? (
          <div className="rounded border border-dashed border-slate-300 px-3 py-2 text-slate-500">This message has no data bytes.</div>
        ) : (
          <table className="dt rounded border border-slate-200">
            <thead>
              <tr>
                <th className="w-12">Byte</th>
                <th className="w-20">Value</th>
                <th className="w-44">Label</th>
                <th>Named values</th>
              </tr>
            </thead>
            <tbody>
              {msg.payload.map((b, i) => (
                <ByteRow
                  key={i}
                  index={i}
                  byte={b}
                  error={error?.field?.startsWith(`${path}payload[${i}]`) ? error.text : null}
                  onChange={(nb) => setByte(i, nb)}
                />
              ))}
            </tbody>
          </table>
        )}
      </div>
    </div>
  )
}

function ByteRow({ index, byte, error, onChange }: { index: number; byte: Byte; error: string | null; onChange: (b: Byte) => void }) {
  const options = byte.options ?? []
  const isOption = options.length > 0
  const defaultListed = !isOption || options.some((o) => o.value === byte.value)

  const setOptions = (next: Byte['options']) => {
    const nb: Byte = { ...byte }
    if (next && next.length) nb.options = next
    else delete nb.options
    onChange(nb)
  }
  const setLabel = (label: string) => {
    const nb: Byte = { ...byte }
    if (label) nb.label = label
    else delete nb.label
    onChange(nb)
  }

  return (
    <tr className={cn(error && 'bg-red-50')}>
      <td className="font-mono text-slate-500">{index}</td>
      <td>
        <HexInput
          className="w-14"
          aria-label={`Byte ${index} value`}
          max={0xff}
          value={byte.value}
          invalid={!defaultListed || !!error}
          onValueChange={(v) => v !== null && onChange({ ...byte, value: v })}
        />
      </td>
      <td>
        <Input aria-label={`Byte ${index} label`} placeholder={isOption ? 'e.g. Mode' : ''} value={byte.label ?? ''} onChange={(e) => setLabel(e.target.value)} />
      </td>
      <td>
        <div className="flex flex-wrap items-center gap-1.5">
          {options.map((o, k) => (
            <span key={k} className="inline-flex items-center gap-1 rounded border border-slate-200 bg-slate-50 p-0.5">
              <Input
                className="h-6 w-28"
                aria-label={`Byte ${index} option ${k + 1} name`}
                placeholder="Name"
                value={o.name}
                onChange={(e) => setOptions(options.map((x, j) => (j === k ? { ...x, name: e.target.value } : x)))}
              />
              <HexInput
                className="h-6 w-11 px-1 text-center"
                aria-label={`Byte ${index} option ${k + 1} value`}
                max={0xff}
                value={o.value}
                onValueChange={(v) => v !== null && setOptions(options.map((x, j) => (j === k ? { ...x, value: v } : x)))}
              />
              <Button
                variant="ghost"
                size="icon-xs"
                aria-label={`Remove option ${o.name || k + 1}`}
                onClick={() => setOptions(options.filter((_, j) => j !== k))}
              >
                <X />
              </Button>
            </span>
          ))}
          <Button
            variant="ghost"
            size="xs"
            onClick={() => {
              const used = new Set(options.map((o) => o.value))
              let v = isOption ? 0 : byte.value
              while (used.has(v) && v < 0xff) v++
              setOptions([...options, { name: '', value: v }])
            }}
          >
            <Plus />
            {isOption ? 'Value' : 'Make option byte'}
          </Button>
          {!defaultListed && <span className="text-xs text-red-700">The default value must be one of the named values.</span>}
          {error && <span className="text-xs text-red-700">{error}</span>}
        </div>
      </td>
    </tr>
  )
}
