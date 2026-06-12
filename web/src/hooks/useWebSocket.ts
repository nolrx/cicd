import { useCallback, useEffect, useRef, useState } from 'react'

import { wsURL } from '../api/ws'
import type { Frame } from '../api/ws'

// useWebSocket opens a reconnecting WebSocket to a path (or stays idle when path
// is null) and dispatches parsed frames to onMessage. Returns the live state and
// a send() for outbound JSON messages.
export function useWebSocket(
  path: string | null,
  params: Record<string, string | number>,
  onMessage: (frame: Frame) => void,
) {
  const [connected, setConnected] = useState(false)
  const wsRef = useRef<WebSocket | null>(null)
  const onMsgRef = useRef(onMessage)
  onMsgRef.current = onMessage
  const paramsKey = JSON.stringify(params)

  useEffect(() => {
    if (!path) return
    let closed = false
    let retry: ReturnType<typeof setTimeout> | undefined
    let ws: WebSocket

    const connect = () => {
      ws = new WebSocket(wsURL(path, params))
      wsRef.current = ws
      ws.onopen = () => setConnected(true)
      ws.onmessage = (e) => {
        try {
          onMsgRef.current(JSON.parse(e.data) as Frame)
        } catch {
          /* ignore malformed frame */
        }
      }
      ws.onclose = () => {
        setConnected(false)
        if (!closed) retry = setTimeout(connect, 1500)
      }
      ws.onerror = () => ws.close()
    }
    connect()

    return () => {
      closed = true
      if (retry) clearTimeout(retry)
      wsRef.current = null
      ws.close()
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [path, paramsKey])

  const send = useCallback((obj: unknown) => {
    const ws = wsRef.current
    if (ws && ws.readyState === WebSocket.OPEN) ws.send(JSON.stringify(obj))
  }, [])

  return { connected, send }
}
