import { useState } from 'react'
import { AlertTriangle } from 'lucide-react'

import { Button, Input, Modal } from './ui'

// ConfirmDialog gates a destructive/prod action. When `confirmWord` is provided
// the user must type it exactly (used for prod release/rollback, matching the
// server-side 428 confirmation requirement).
export function ConfirmDialog({
  title,
  message,
  confirmWord,
  confirmLabel = '确认',
  danger,
  onConfirm,
  onClose,
}: {
  title: string
  message: string
  confirmWord?: string
  confirmLabel?: string
  danger?: boolean
  onConfirm: () => void
  onClose: () => void
}) {
  const [typed, setTyped] = useState('')
  const ok = !confirmWord || typed === confirmWord
  return (
    <Modal
      title={title}
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>取消</Button>
          <Button variant={danger ? 'danger' : 'primary'} disabled={!ok} onClick={onConfirm}>
            {confirmLabel}
          </Button>
        </>
      }
    >
      <div className="flex gap-3">
        {danger && <AlertTriangle className="h-5 w-5 shrink-0 text-danger" />}
        <div className="flex-1 space-y-3">
          <p className="text-sm text-text">{message}</p>
          {confirmWord && (
            <div>
              <p className="mb-1 text-xs text-muted">
                请输入 <span className="font-mono font-semibold text-text">{confirmWord}</span> 以确认
              </p>
              <Input value={typed} onChange={(e) => setTyped(e.target.value)} placeholder={confirmWord} />
            </div>
          )}
        </div>
      </div>
    </Modal>
  )
}
