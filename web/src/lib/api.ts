import type {
  ApiErrorBody,
  Equipment,
  EquipmentDoc,
  Interface,
  InterfaceConfig,
  RawFrame,
  RunState,
  Scenario,
  ScenarioDoc,
} from './types'

export class ApiError extends Error {
  status: number
  field?: string
  scenarios?: string[]
  constructor(status: number, body: Partial<ApiErrorBody>, fallback: string) {
    super(body.error || fallback)
    this.name = 'ApiError'
    this.status = status
    this.field = body.field
    this.scenarios = body.scenarios
  }
}

async function req<T>(method: string, path: string, body?: unknown): Promise<T> {
  let res: Response
  try {
    res = await fetch(path, {
      method,
      // The service refuses any non-GET request without this header (415), body or not.
      headers: method === 'GET' ? undefined : { 'Content-Type': 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body),
    })
  } catch {
    throw new ApiError(0, {}, 'Cannot reach the CANdy service')
  }
  if (!res.ok) {
    let parsed: Partial<ApiErrorBody> = {}
    try {
      parsed = (await res.json()) as Partial<ApiErrorBody>
    } catch {
      // non-JSON error body
    }
    throw new ApiError(res.status, parsed, `${method} ${path} failed (${res.status})`)
  }
  if (res.status === 204) return undefined as T
  const text = await res.text()
  return (text ? JSON.parse(text) : undefined) as T
}

const e = encodeURIComponent

export const api = {
  listEquipment: () => req<EquipmentDoc[]>('GET', '/api/equipment'),
  getEquipment: (id: string) => req<EquipmentDoc>('GET', `/api/equipment/${e(id)}`),
  createEquipment: (equipment: Equipment) => req<EquipmentDoc>('POST', '/api/equipment', { equipment }),
  saveEquipment: (id: string, version: string, equipment: Equipment) =>
    req<EquipmentDoc>('PUT', `/api/equipment/${e(id)}`, { version, equipment }),
  deleteEquipment: (id: string) => req<void>('DELETE', `/api/equipment/${e(id)}`),
  duplicateEquipment: (id: string) => req<EquipmentDoc>('POST', `/api/equipment/${e(id)}/duplicate`, {}),

  listScenarios: () => req<ScenarioDoc[]>('GET', '/api/scenarios'),
  getScenario: (id: string) => req<ScenarioDoc>('GET', `/api/scenarios/${e(id)}`),
  createScenario: (scenario: Scenario) => req<ScenarioDoc>('POST', '/api/scenarios', { scenario }),
  saveScenario: (id: string, version: string, scenario: Scenario) =>
    req<ScenarioDoc>('PUT', `/api/scenarios/${e(id)}`, { version, scenario }),
  deleteScenario: (id: string) => req<void>('DELETE', `/api/scenarios/${e(id)}`),
  duplicateScenario: (id: string) => req<ScenarioDoc>('POST', `/api/scenarios/${e(id)}/duplicate`, {}),

  listInterfaces: () => req<Interface[]>('GET', '/api/interfaces'),
  removePin: (name: string) => req<void>('DELETE', `/api/interfaces/${e(name)}`),
  renameInterface: (name: string, newName: string) =>
    req<Interface>('PUT', `/api/interfaces/${e(name)}/name`, { name: newName }),
  configureInterface: (name: string, cfg: InterfaceConfig) =>
    req<Interface>('PUT', `/api/interfaces/${e(name)}/config`, cfg),
  interfaceAction: (name: string, action: 'up' | 'down' | 'restart') =>
    req<Interface>('POST', `/api/interfaces/${e(name)}/${action}`),
  clearStats: (name: string) => req<void>('POST', `/api/interfaces/${e(name)}/stats/clear`),

  getRun: () => req<RunState>('GET', '/api/run'),
  startRun: (scenario_id: string) => req<RunState>('POST', '/api/run/start', { scenario_id }),
  stopRun: () => req<RunState>('POST', '/api/run/stop'),
  saveRun: () => req<RunState>('POST', '/api/run/save'),
  resetRun: () => req<RunState>('POST', '/api/run/reset'),
  equipmentAction: (eq: string, action: 'pause' | 'resume') =>
    req<RunState>('POST', `/api/run/equipment/${e(eq)}/${action}`),
  moveEquipment: (eq: string, iface: string) =>
    req<RunState>('PUT', `/api/run/equipment/${e(eq)}/interface`, { interface: iface }),
  messageAction: (eq: string, msg: string, action: 'pause' | 'resume' | 'send') =>
    req<RunState>('POST', `/api/run/messages/${e(eq)}/${e(msg)}/${action}`),
  setByte: (eq: string, msg: string, index: number, value: number) =>
    req<RunState>('PUT', `/api/run/messages/${e(eq)}/${e(msg)}/bytes/${index}`, { value }),

  sendRaw: (frame: RawFrame) => req<void>('POST', '/api/raw', frame),
}

export function errorText(err: unknown): string {
  if (err instanceof ApiError) {
    let s = err.field ? `${err.field}: ${err.message}` : err.message
    if (err.scenarios?.length) s += ` (${err.scenarios.join(', ')})`
    return s
  }
  return err instanceof Error ? err.message : String(err)
}

/** A refused request in the shape the editors show it. */
export interface Refusal {
  status: number
  field?: string
  text: string
}

export function refusal(err: unknown): Refusal {
  if (err instanceof ApiError) return { status: err.status, field: err.field, text: err.message }
  return { status: 0, text: err instanceof Error ? err.message : String(err) }
}
