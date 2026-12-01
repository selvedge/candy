import { create } from 'zustand'
import { errorText } from '@/lib/api'

export type ToastKind = 'info' | 'success' | 'error'
export interface Toast {
  id: number
  kind: ToastKind
  text: string
}

interface ToastState {
  toasts: Toast[]
  dismiss: (id: number) => void
}

export const useToasts = create<ToastState>((set) => ({
  toasts: [],
  dismiss: (id) => set((s) => ({ toasts: s.toasts.filter((t) => t.id !== id) })),
}))

let nextId = 1

export function toast(text: string, kind: ToastKind = 'info') {
  const id = nextId++
  useToasts.setState((s) => ({ toasts: [...s.toasts.slice(-4), { id, kind, text }] }))
  window.setTimeout(() => useToasts.getState().dismiss(id), kind === 'error' ? 8000 : 3000)
}

export function toastError(err: unknown) {
  toast(errorText(err), 'error')
}
