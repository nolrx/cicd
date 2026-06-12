import { useCallback, useEffect, useState } from 'react'

import { useWebSocket } from './useWebSocket'

export interface TermLine {
  kind: 'command' | 'output' | 'blocked' | 'system'
  text: string
  cwd?: string
}

// useTerminal connects to /ws/terminal/{serverId}, maintaining the scrollback and
// current working directory of the per-server simulated shell.
export function useTerminal(serverId: string | null) {
  const [lines, setLines] = useState<TermLine[]>([])
  const [cwd, setCwd] = useState('~')

  useEffect(() => {
    setLines([])
    setCwd('~')
  }, [serverId])

  const { connected, send } = useWebSocket(
    serverId ? `/ws/terminal/${serverId}` : null,
    {},
    (f) => {
      switch (f.type) {
        case 'ready': {
          const p = f.payload as { cwd: string; serverId: string }
          setCwd(p.cwd)
          setLines((l) => [...l, { kind: 'system', text: `已连接到服务器 ${p.serverId}` }])
          break
        }
        case 'history': {
          const h = f.payload as { command: string; output: string; blocked: boolean }
          setLines((l) => [
            ...l,
            { kind: 'command', text: h.command },
            ...(h.output ? [{ kind: h.blocked ? 'blocked' : 'output', text: h.output } as TermLine] : []),
          ])
          break
        }
        case 'output': {
          const p = f.payload as { output: string; cwd: string; isError: boolean }
          setCwd(p.cwd)
          if (p.output) setLines((l) => [...l, { kind: 'output', text: p.output }])
          break
        }
        case 'blocked': {
          const p = f.payload as { message: string }
          setLines((l) => [...l, { kind: 'blocked', text: p.message }])
          break
        }
      }
    },
  )

  const run = useCallback(
    (command: string) => {
      const cmd = command.trim()
      if (!cmd) return
      setLines((l) => [...l, { kind: 'command', text: cmd, cwd }])
      send({ type: 'input', command: cmd })
    },
    [send, cwd],
  )

  const clear = useCallback(() => setLines([]), [])

  return { lines, cwd, connected, run, clear }
}
