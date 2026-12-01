// Mirrors api/openapi.yaml. Keep in step with the contract.

export interface ApiErrorBody {
  error: string
  field?: string
  scenarios?: string[]
}

export interface Option {
  name: string
  value: number
}

export interface Byte {
  value: number
  label?: string
  options?: Option[]
}

export type MessageMode = 'cyclic' | 'on_demand'
export type ScenarioMode = MessageMode | 'disabled'

export interface Message {
  id: string
  name: string
  base_id: number
  extended: boolean
  uses_node_id?: boolean
  length: number
  default_mode: MessageMode
  default_interval_ms?: number
  payload: Byte[]
}

export interface Equipment {
  id: string
  name: string
  /** Free text, e.g. CANopen, CAN Custom. */
  protocol?: string
  node_id?: number | null
  node_id_shift?: number
  node_id_width?: number
  messages: Message[]
}

export interface EquipmentDoc {
  id: string
  version: string
  equipment?: Equipment
  resolved_ids?: Record<string, number>
  used_by?: string[]
  locked?: boolean
  error?: string
}

export interface ScenarioInterface {
  name: string
  bitrate: number
}

export interface ScenarioMessage {
  mode?: ScenarioMode
  interval_ms?: number
  overrides?: Record<string, number>
}

export interface ScenarioEquipment {
  equipment_id: string
  interface: string
  messages?: Record<string, ScenarioMessage>
}

export interface Scenario {
  id: string
  name: string
  interfaces: ScenarioInterface[]
  equipment: ScenarioEquipment[]
}

export interface Issue {
  field?: string
  message: string
}

export interface ScenarioDoc {
  id: string
  version: string
  scenario?: Scenario
  errors?: Issue[]
  warnings?: string[]
  missing_interfaces?: string[]
  locked?: boolean
  error?: string
}

export interface InterfaceConfig {
  bitrate: number
}

export type InterfaceState = 'up' | 'down' | 'error-warning' | 'error-passive' | 'bus-off' | 'absent'

export interface Interface {
  name: string
  kernel_name?: string
  present: boolean
  identity_kind: 'usb-serial' | 'usb-port' | 'device-path' | 'vcan' | 'sim'
  identity: string
  by_port?: boolean
  adapter_type?: string
  state: InterfaceState
  bitrate?: number
  configurable?: boolean
  tx_errors?: number
  rx_errors?: number
  fps_in?: number
  fps_out?: number
  equipment?: { id?: string; name?: string }[]
  fault?: string
}

export interface RunOptionByte {
  index: number
  label?: string
  value: number
  saved_value?: number
  options: Option[]
}

export interface RunMessage {
  id: string
  name: string
  resolved_id: number
  extended: boolean
  length: number
  mode: MessageMode
  interval_ms?: number
  paused?: boolean
  payload: number[]
  option_bytes?: RunOptionByte[]
  send_count?: number
  error?: string
}

export interface RunEquipment {
  id: string
  name: string
  interface: string
  saved_interface?: string
  messages: RunMessage[]
}

export interface RunState {
  active: boolean
  scenario_id?: string
  scenario_name?: string
  started_at?: string
  dirty?: boolean
  warnings?: string[]
  equipment?: RunEquipment[]
}

export interface RawFrame {
  interface: string
  id: number
  extended?: boolean
  data: string
}

export interface StateMessage {
  type: 'state'
  clients: number
  run: RunState
  interfaces: Interface[]
  raw_history?: Record<string, RawFrame[]>
}

export interface BusRow {
  id: number
  extended: boolean
  length: number
  data: string
  count: number
  cycle_ms?: number
  age_ms?: number
}

export interface TraceEntry {
  t: number
  kind: 'rx' | 'tx' | 'error' | 'state'
  id?: number
  extended?: boolean
  data?: string
  text?: string
}

export interface BusInterface {
  rx: BusRow[]
  tx: BusRow[]
  trace: TraceEntry[]
  trace_dropped?: number
  fps_in?: number
  fps_out?: number
}

export interface BusMessage {
  type: 'bus'
  interfaces: Record<string, BusInterface>
}

export type WsMessage = StateMessage | BusMessage | { type: 'defs' }
