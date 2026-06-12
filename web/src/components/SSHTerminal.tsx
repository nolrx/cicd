import { useEffect, useRef, useState } from 'react'
import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import '@xterm/xterm/css/xterm.css'

import { wsURL } from '../api/ws'
import type { Frame } from '../api/ws'

// base64 <-> Uint8Array without Node Buffer (PTY bytes are arbitrary binary,
// so TextEncoder round-trips are not safe).
function b64ToBytes(b64: string): Uint8Array {
  const bin = atob(b64)
  const out = new Uint8Array(bin.length)
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i)
  return out
}

function bytesToB64(bytes: Uint8Array): string {
  let bin = ''
  for (let i = 0; i < bytes.length; i++) bin += String.fromCharCode(bytes[i])
  return btoa(bin)
}

export type SSHTermStatus = 'connecting' | 'connected' | 'closed' | 'error'

// SSHTerminal renders a full-duplex xterm.js terminal bridged to
// /ws/terminal/{serverId} (driver=ssh PTY mode). For prod servers the caller
// passes confirmText (the server name) after its own confirmation dialog.
export function SSHTerminal({
  serverId,
  confirmText,
  onStatus,
}: {
  serverId: string
  confirmText?: string
  onStatus?: (status: SSHTermStatus, message?: string) => void
}) {
  const containerRef = useRef<HTMLDivElement>(null)
  const onStatusRef = useRef(onStatus)
  onStatusRef.current = onStatus
  const [errorMsg, setErrorMsg] = useState<string | null>(null)

  useEffect(() => {
    const el = containerRef.current
    if (!el) return
    setErrorMsg(null)

    const term = new Terminal({
      fontFamily: 'ui-monospace, SFMono-Regular, Menlo, Consolas, monospace',
      fontSize: 13,
      cursorBlink: true,
      theme: { background: '#0a0e14' },
    })
    const fit = new FitAddon()
    term.loadAddon(fit)
    term.open(el)
    fit.fit()

    const params: Record<string, string | number> = { cols: term.cols, rows: term.rows }
    if (confirmText) params.confirm = confirmText
    const ws = new WebSocket(wsURL(`/ws/terminal/${serverId}`, params))
    let closed = false
    const report = (s: SSHTermStatus, msg?: string) => {
      if (!closed) onStatusRef.current?.(s, msg)
    }
    report('connecting')

    ws.onmessage = (e) => {
      let f: Frame
      try {
        f = JSON.parse(e.data) as Frame
      } catch {
        return
      }
      switch (f.type) {
        case 'ready':
          report('connected')
          term.focus()
          break
        case 'data': {
          const p = f.payload as { data: string }
          term.write(b64ToBytes(p.data))
          break
        }
        case 'error': {
          const p = f.payload as { code: string; message: string }
          setErrorMsg(p.message)
          report('error', p.message)
          break
        }
        case 'exit':
          term.write('\r\n\x1b[33m— 会话已结束 —\x1b[0m\r\n')
          report('closed')
          break
      }
    }
    ws.onclose = () => report('closed')

    const enc = new TextEncoder()
    const dataSub = term.onData((d) => {
      if (ws.readyState === WebSocket.OPEN) {
        ws.send(JSON.stringify({ type: 'data', data: bytesToB64(enc.encode(d)) }))
      }
    })
    const resizeSub = term.onResize(({ cols, rows }) => {
      if (ws.readyState === WebSocket.OPEN) {
        ws.send(JSON.stringify({ type: 'resize', cols, rows }))
      }
    })
    const ro = new ResizeObserver(() => fit.fit())
    ro.observe(el)

    return () => {
      closed = true
      ro.disconnect()
      dataSub.dispose()
      resizeSub.dispose()
      ws.close()
      term.dispose()
    }
  }, [serverId, confirmText])

  return (
    <div className="relative h-full w-full">
      <div ref={containerRef} className="h-full w-full" />
      {errorMsg && (
        <div className="absolute inset-0 flex items-center justify-center bg-bg/80">
          <div className="rounded border border-danger/40 bg-bg px-4 py-3 text-sm text-danger">
            {errorMsg}
          </div>
        </div>
      )}
    </div>
  )
}
