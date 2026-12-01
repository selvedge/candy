import { create } from 'zustand'
import { api } from '@/lib/api'
import type { EquipmentDoc, Interface, RawFrame, RunState, ScenarioDoc, StateMessage } from '@/lib/types'
import { toastError } from './toast'

interface AppState {
  /** WebSocket link to the service. */
  connected: boolean
  clients: number
  run: RunState
  interfaces: Interface[]
  rawHistory: Record<string, RawFrame[]>
  equipment: EquipmentDoc[]
  scenarios: ScenarioDoc[]
  defsLoaded: boolean
  defsError: string | null

  applyState: (m: StateMessage) => void
  setRun: (run: RunState) => void
  setInterface: (iface: Interface, previousName?: string) => void
  putEquipmentDoc: (doc: EquipmentDoc) => void
  putScenarioDoc: (doc: ScenarioDoc) => void
  refreshDefs: () => Promise<void>
  refreshAll: () => Promise<void>
}

let defsSeq = 0

function upsert<T extends { id: string }>(list: T[], doc: T): T[] {
  return list.some((d) => d.id === doc.id) ? list.map((d) => (d.id === doc.id ? doc : d)) : [...list, doc]
}

export const useApp = create<AppState>((set, get) => ({
  connected: false,
  clients: 0,
  run: { active: false },
  interfaces: [],
  rawHistory: {},
  equipment: [],
  scenarios: [],
  defsLoaded: false,
  defsError: null,

  applyState: (m) =>
    set({
      clients: m.clients,
      run: m.run ?? { active: false },
      interfaces: m.interfaces ?? [],
      rawHistory: m.raw_history ?? {},
    }),
  setRun: (run) => set({ run }),
  setInterface: (iface, previousName) =>
    set((s) => {
      const key = previousName ?? iface.name
      return {
        interfaces: s.interfaces.some((i) => i.name === key)
          ? s.interfaces.map((i) => (i.name === key ? iface : i))
          : [...s.interfaces, iface],
      }
    }),
  putEquipmentDoc: (doc) => set((s) => ({ equipment: upsert(s.equipment, doc) })),
  putScenarioDoc: (doc) => set((s) => ({ scenarios: upsert(s.scenarios, doc) })),

  refreshDefs: async () => {
    const seq = ++defsSeq
    try {
      const [equipment, scenarios] = await Promise.all([api.listEquipment(), api.listScenarios()])
      if (seq !== defsSeq) return
      set({ equipment: equipment ?? [], scenarios: scenarios ?? [], defsLoaded: true, defsError: null })
    } catch (err) {
      if (seq !== defsSeq) return
      set({ defsError: err instanceof Error ? err.message : String(err) })
    }
  },

  refreshAll: async () => {
    const defs = get().refreshDefs()
    try {
      const [run, interfaces] = await Promise.all([api.getRun(), api.listInterfaces()])
      set({ run: run ?? { active: false }, interfaces: interfaces ?? [] })
    } catch {
      // The state message on the socket carries the same data.
    }
    await defs
  },
}))

/** Runs a run-control call, applies the RunState it returns and reports failures. */
export async function runAction(p: Promise<RunState>): Promise<boolean> {
  try {
    const run = await p
    if (run) useApp.getState().setRun(run)
    return true
  } catch (err) {
    toastError(err)
    return false
  }
}
