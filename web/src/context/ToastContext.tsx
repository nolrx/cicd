import { createContext, useCallback, useContext, useState, type ReactNode } from 'react'
import { CheckCircle2, AlertTriangle, XCircle, Info } from 'lucide-react'

import { ApiError } from '../api/http'

type ToastType = 'success' | 'error' | 'warning' | 'info'
interface Toast {
  id: number
  type: ToastType
  message: string
}

interface ToastCtx {
  notify: (message: string, type?: ToastType) => void
  notifyError: (err: unknown) => void
}

const Ctx = createContext<ToastCtx>({ notify: () => {}, notifyError: () => {} })

let seq = 1

export function ToastProvider({ children }: { children: ReactNode }) {
  const [toasts, setToasts] = useState<Toast[]>([])

  const notify = useCallback((message: string, type: ToastType = 'info') => {
    const id = seq++
    setToasts((t) => [...t, { id, type, message }])
    setTimeout(() => setToasts((t) => t.filter((x) => x.id !== id)), 4000)
  }, [])

  const notifyError = useCallback(
    (err: unknown) => {
      let msg = '操作失败'
      if (err instanceof ApiError) {
        if (err.status === 403) msg = err.message || '当前角色无权执行该操作'
        else msg = err.message
      } else if (err instanceof Error) {
        msg = err.message
      }
      notify(msg, 'error')
    },
    [notify],
  )

  return (
    <Ctx.Provider value={{ notify, notifyError }}>
      {children}
      <div className="fixed bottom-4 right-4 z-50 flex flex-col gap-2">
        {toasts.map((t) => (
          <ToastItem key={t.id} toast={t} />
        ))}
      </div>
    </Ctx.Provider>
  )
}

function ToastItem({ toast }: { toast: Toast }) {
  const Icon =
    toast.type === 'success'
      ? CheckCircle2
      : toast.type === 'warning'
        ? AlertTriangle
        : toast.type === 'error'
          ? XCircle
          : Info
  const color =
    toast.type === 'success'
      ? 'text-success'
      : toast.type === 'warning'
        ? 'text-warning'
        : toast.type === 'error'
          ? 'text-danger'
          : 'text-info'
  return (
    <div className="flex items-center gap-2 rounded-lg border border-border bg-panel px-4 py-3 shadow-panel min-w-[260px] max-w-[420px]">
      <Icon className={`h-5 w-5 shrink-0 ${color}`} />
      <span className="text-sm text-text">{toast.message}</span>
    </div>
  )
}

export const useToast = () => useContext(Ctx)
