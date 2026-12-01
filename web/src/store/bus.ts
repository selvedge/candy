import { useSyncExternalStore } from 'react'
import type { BusMessage, BusRow, TraceEntry } from '@/lib/types'

/**
 * Bus data lives outside React: plain arrays mutated in place, with a version
 * counter that views subscribe to. Notifications are throttled so the grouped
 * tables and the trace re-render at most five times a second (spec 6.4), no
 * matter how fast messages arrive.
 */

export const TRACE_LIMIT = 2000 // MON-4
const TICK_MS = 200

export interface BusBuffer {
  rx: BusRow[]
  tx: BusRow[]
  trace: TraceEntry[]
  /** Frozen copy shown while the trace is paused; capture continues underneath. */
  frozen: TraceEntry[] | null
  dropped: number
  fpsIn?: number
  fpsOut?: number
}

const buffers = new Map<string, BusBuffer>()
const listeners = new Set<() => void>()
let version = 0
let timer: number | null = null
let lastNotify = 0

function buffer(name: string): BusBuffer {
  let b = buffers.get(name)
  if (!b) {
    b = { rx: [], tx: [], trace: [], frozen: null, dropped: 0 }
    buffers.set(name, b)
  }
  return b
}

function notifyNow() {
  timer = null
  lastNotify = Date.now()
  version++
  listeners.forEach((l) => l())
}

function schedule() {
  if (timer !== null) return
  const wait = Math.max(0, TICK_MS - (Date.now() - lastNotify))
  timer = window.setTimeout(notifyNow, wait)
}

export function ingestBus(msg: BusMessage) {
  for (const [name, data] of Object.entries(msg.interfaces ?? {})) {
    const b = buffer(name)
    b.rx = data.rx ?? []
    b.tx = data.tx ?? []
    b.fpsIn = data.fps_in
    b.fpsOut = data.fps_out
    b.dropped += data.trace_dropped ?? 0
    const add = data.trace
    if (add?.length) {
      if (add.length >= TRACE_LIMIT) {
        b.trace = add.slice(add.length - TRACE_LIMIT)
      } else {
        for (let i = 0; i < add.length; i++) b.trace.push(add[i])
        const over = b.trace.length - TRACE_LIMIT
        if (over > 0) b.trace.splice(0, over)
      }
    }
  }
  schedule()
}

export function getBus(name: string): BusBuffer {
  return buffer(name)
}

export function setTracePaused(name: string, paused: boolean) {
  const b = buffer(name)
  b.frozen = paused ? b.trace.slice() : null
  schedule()
}

export function clearTrace(name: string) {
  const b = buffer(name)
  b.trace = []
  b.dropped = 0
  if (b.frozen) b.frozen = []
  schedule()
}

/** Called when a pinned name changes so its buffer follows it. */
export function renameBus(from: string, to: string) {
  const b = buffers.get(from)
  if (!b) return
  buffers.delete(from)
  buffers.set(to, b)
  schedule()
}

function subscribe(l: () => void) {
  listeners.add(l)
  return () => {
    listeners.delete(l)
  }
}

/** Re-renders the caller on the throttled bus tick. */
export function useBusTick(): number {
  return useSyncExternalStore(subscribe, () => version)
}
