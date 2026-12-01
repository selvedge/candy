import { create } from 'zustand'
import { sameJson } from '@/lib/utils'

/**
 * Unsaved edits, kept outside the pages so moving between sections does not
 * lose them. Each draft remembers the version it was based on; when the
 * server's version moves on, the draft is stale and a save would be refused
 * (MU-4).
 */
interface Entry {
  baseVersion: string
  base: unknown
  draft: unknown
}

interface DraftState {
  entries: Record<string, Entry>
}

export const useDrafts = create<DraftState>(() => ({ entries: {} }))

export function discardDraft(key: string) {
  useDrafts.setState((s) => {
    if (!(key in s.entries)) return s
    const entries = { ...s.entries }
    delete entries[key]
    return { entries }
  })
}

export interface Draft<T> {
  value: T
  /** Version to send back on save. */
  version: string
  dirty: boolean
  stale: boolean
  set: (next: T) => void
  update: (fn: (current: T) => T) => void
  discard: () => void
}

export function useDraft<T>(key: string, serverVersion: string, serverValue: T): Draft<T> {
  const entry = useDrafts((s) => s.entries[key])
  const value = entry ? (entry.draft as T) : serverValue
  const set = (next: T) => {
    const cur = useDrafts.getState().entries[key]
    const base = cur ? cur.base : serverValue
    const baseVersion = cur ? cur.baseVersion : serverVersion
    if (sameJson(next, base)) {
      discardDraft(key)
      return
    }
    useDrafts.setState((s) => ({ entries: { ...s.entries, [key]: { baseVersion, base, draft: next } } }))
  }
  return {
    value,
    version: entry ? entry.baseVersion : serverVersion,
    dirty: !!entry,
    stale: !!entry && entry.baseVersion !== serverVersion,
    set,
    update: (fn) => {
      const cur = useDrafts.getState().entries[key]
      set(fn(cur ? (cur.draft as T) : serverValue))
    },
    discard: () => discardDraft(key),
  }
}
