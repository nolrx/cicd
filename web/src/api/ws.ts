// Builds WebSocket URLs. Authentication rides on the session cookie, which the
// browser sends automatically during the handshake.

export function wsURL(path: string, params: Record<string, string | number> = {}): string {
  const proto = location.protocol === 'https:' ? 'wss' : 'ws'
  const q = new URLSearchParams()
  for (const [k, v] of Object.entries(params)) q.set(k, String(v))
  const qs = q.toString()
  return `${proto}://${location.host}${path}${qs ? `?${qs}` : ''}`
}

export interface Frame<T = unknown> {
  type: string
  ts: number
  seq?: number
  payload?: T
}
