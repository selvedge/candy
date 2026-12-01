import type { WsMessage } from '@/lib/types'
import { useApp } from './app'
import { ingestBus } from './bus'

let socket: WebSocket | null = null
let attempt = 0
let retry: number | null = null
let started = false

function wsUrl(): string {
  const scheme = location.protocol === 'https:' ? 'wss' : 'ws'
  return `${scheme}://${location.host}/api/ws`
}

function connect() {
  retry = null
  let ws: WebSocket
  try {
    ws = new WebSocket(wsUrl())
  } catch {
    scheduleReconnect()
    return
  }
  socket = ws

  ws.onopen = () => {
    attempt = 0
    useApp.setState({ connected: true })
    // Anything may have changed while we were away.
    void useApp.getState().refreshAll()
  }

  ws.onmessage = (ev) => {
    let msg: WsMessage
    try {
      msg = JSON.parse(ev.data as string) as WsMessage
    } catch {
      return
    }
    switch (msg.type) {
      case 'state':
        useApp.getState().applyState(msg)
        break
      case 'bus':
        ingestBus(msg)
        break
      case 'defs':
        void useApp.getState().refreshDefs()
        break
    }
  }

  ws.onclose = () => {
    if (socket !== ws) return
    socket = null
    useApp.setState({ connected: false })
    scheduleReconnect()
  }

  ws.onerror = () => {
    ws.close()
  }
}

function scheduleReconnect() {
  if (retry !== null) return
  const delay = Math.min(10_000, 500 * 2 ** attempt) * (0.75 + Math.random() * 0.5)
  attempt++
  retry = window.setTimeout(connect, delay)
}

/** Opens the live link and keeps it open, reconnecting with backoff. */
export function startLive() {
  if (started) return
  started = true
  connect()
  // Initial data even if the socket is slow to open.
  void useApp.getState().refreshAll()
}
