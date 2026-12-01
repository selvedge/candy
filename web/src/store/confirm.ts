import { create } from 'zustand'

export interface ConfirmRequest {
  title: string
  body?: string
  confirmLabel?: string
  destructive?: boolean
  /** Notice only: a single dismiss button, no cancel. */
  notice?: boolean
}

interface ConfirmState {
  request: (ConfirmRequest & { resolve: (ok: boolean) => void }) | null
  settle: (ok: boolean) => void
}

export const useConfirm = create<ConfirmState>((set, get) => ({
  request: null,
  settle: (ok) => {
    get().request?.resolve(ok)
    set({ request: null })
  },
}))

/** Asks the operator to confirm. Resolves true when confirmed. */
export function confirm(req: ConfirmRequest): Promise<boolean> {
  return new Promise((resolve) => {
    useConfirm.getState().request?.resolve(false)
    useConfirm.setState({ request: { ...req, resolve } })
  })
}
