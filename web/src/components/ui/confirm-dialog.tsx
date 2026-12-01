import { useConfirm } from '@/store/confirm'
import { Button } from './button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from './dialog'

/** Single host for confirm() prompts; mounted once in App. */
export function ConfirmHost() {
  const request = useConfirm((s) => s.request)
  const settle = useConfirm((s) => s.settle)
  return (
    <Dialog open={!!request} onOpenChange={(open) => !open && settle(false)}>
      {request && (
        <DialogContent hideClose>
          <DialogHeader>
            <DialogTitle>{request.title}</DialogTitle>
            {request.body && <DialogDescription className="whitespace-pre-line">{request.body}</DialogDescription>}
          </DialogHeader>
          <DialogFooter>
            {!request.notice && <Button onClick={() => settle(false)}>Cancel</Button>}
            <Button variant={request.destructive ? 'destructive' : 'default'} autoFocus onClick={() => settle(true)}>
              {request.confirmLabel ?? (request.notice ? 'OK' : 'Confirm')}
            </Button>
          </DialogFooter>
        </DialogContent>
      )}
    </Dialog>
  )
}
