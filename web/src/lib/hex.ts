import type { Equipment, Message } from './types'

export const STD_MAX = 0x7ff
export const EXT_MAX = 0x1fffffff
export const LENGTHS = [0, 1, 2, 3, 4, 5, 6, 7, 8]

export function hexByte(n: number): string {
  return (n & 0xff).toString(16).toUpperCase().padStart(2, '0')
}

export function fmtHex(n: number, digits: number): string {
  return Math.max(0, Math.trunc(n)).toString(16).toUpperCase().padStart(digits, '0')
}

/** Three hex digits for standard identifiers, eight for extended (spec 6.4). */
export function fmtId(id: number, extended: boolean): string {
  return fmtHex(id, extended ? 8 : 3)
}

export function fmtBytes(bytes: number[]): string {
  return bytes.map(hexByte).join(' ')
}

/** Parses hex typed with or without a 0x prefix. Returns null when not valid hex. */
export function parseHex(s: string): number | null {
  const t = s.trim().replace(/^0x/i, '')
  if (!/^[0-9a-fA-F]{1,8}$/.test(t)) return null
  return parseInt(t, 16)
}

/**
 * Parses hex data bytes. Accepts "01 02 FF", "0102FF", "0x01,0x02", "1 2 ff".
 * Returns null when the text is not valid.
 */
export function parseHexBytes(s: string): number[] | null {
  const out: number[] = []
  const tokens = s.split(/[\s,;:]+/).filter(Boolean)
  for (const raw of tokens) {
    const t = raw.replace(/^0x/i, '')
    if (!/^[0-9a-fA-F]+$/.test(t)) return null
    if (t.length <= 2) {
      out.push(parseInt(t, 16))
    } else {
      if (t.length % 2 !== 0) return null
      for (let i = 0; i < t.length; i += 2) out.push(parseInt(t.slice(i, i + 2), 16))
    }
  }
  return out
}

/** Re-formats any accepted hex data string as uppercase, space separated pairs. */
export function normData(s: string | undefined): string {
  if (!s) return ''
  const b = parseHexBytes(s)
  return b ? fmtBytes(b) : s
}

export type IdTest = (id: number) => boolean

/**
 * Identifier filter: a single hex id ("123"), a range ("100-1FF"), or several
 * of either separated by commas. Empty text means no filter (test is null).
 */
export function parseIdFilter(text: string): { ok: boolean; test: IdTest | null } {
  const t = text.trim()
  if (!t) return { ok: true, test: null }
  const ranges: [number, number][] = []
  for (const part of t.split(/[,\s]+/).filter(Boolean)) {
    const m = part.split('-')
    if (m.length === 1) {
      const v = parseHex(m[0])
      if (v === null) return { ok: false, test: null }
      ranges.push([v, v])
    } else if (m.length === 2) {
      const a = parseHex(m[0])
      const b = parseHex(m[1])
      if (a === null || b === null) return { ok: false, test: null }
      ranges.push([Math.min(a, b), Math.max(a, b)])
    } else {
      return { ok: false, test: null }
    }
  }
  return { ok: true, test: (id) => ranges.some(([a, b]) => id >= a && id <= b) }
}

/** Resolved transmit identifier (EQ-5): base_id | (node_id << shift) when the message opts in. */
export function resolveId(eq: Pick<Equipment, 'node_id' | 'node_id_shift'>, msg: Pick<Message, 'base_id' | 'uses_node_id'>): number {
  const base = msg.base_id || 0
  if (!msg.uses_node_id || eq.node_id === null || eq.node_id === undefined) return base
  const shift = eq.node_id_shift ?? 0
  // Multiplication instead of << so values past 31 bits do not wrap negative.
  const shifted = eq.node_id * 2 ** shift
  const lo = ((base >>> 0) | (shifted >>> 0)) >>> 0
  return shifted > 0xffffffff ? Number.MAX_SAFE_INTEGER : lo
}

export function idFits(id: number, extended: boolean): boolean {
  return id >= 0 && id <= (extended ? EXT_MAX : STD_MAX)
}

export function fmtBitrate(b: number | undefined): string {
  if (!b) return '-'
  if (b >= 1_000_000) return `${trim(b / 1_000_000)} Mbit/s`
  return `${trim(b / 1000)} kbit/s`
}

function trim(n: number): string {
  return String(Math.round(n * 1000) / 1000)
}

export function fmtTime(t: number): string {
  const d = new Date(t)
  const p = (n: number, w = 2) => String(n).padStart(w, '0')
  return `${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}.${p(d.getMilliseconds(), 3)}`
}

export function fmtAge(ms: number | undefined): string {
  if (ms === undefined) return '-'
  if (ms < 1000) return `${Math.round(ms)} ms`
  if (ms < 60_000) return `${(ms / 1000).toFixed(1)} s`
  return `${Math.floor(ms / 60_000)} min`
}

export function fmtCycle(ms: number | undefined): string {
  if (!ms) return '-'
  return ms < 100 ? ms.toFixed(2) : ms.toFixed(1)
}
