import { useEffect, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Play, Square } from 'lucide-react'
import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import '@xterm/xterm/css/xterm.css'

import { Api } from '../api/endpoints'
import { Badge, Button, Modal } from './ui'
import type { Server, TerminalRecording, TerminalRecordingFrame } from '../types'

function b64ToBytes(b64: string): Uint8Array {
  const bin = atob(b64)
  const out = new Uint8Array(bin.length)
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i)
  return out
}

function fmtTime(s: string | null): string {
  if (!s) return '-'
  return new Date(s).toLocaleString()
}

// RecordingReplayModal lists a server's PTY session recordings and replays the
// selected one into a read-only xterm instance, pacing frames by their original
// timing (capped so long idle gaps don't stall the replay).
export function RecordingReplayModal({ server, onClose }: { server: Server; onClose: () => void }) {
  const { data: recordings } = useQuery({
    queryKey: ['recordings', server.id],
    queryFn: () => Api.listRecordings(server.id),
  })
  const [selected, setSelected] = useState<TerminalRecording | null>(null)

  return (
    <Modal title={`会话录制 — ${server.name}`} onClose={onClose} wide>
      {selected ? (
        <ReplayView recording={selected} onBack={() => setSelected(null)} />
      ) : (
        <div className="space-y-1">
          {(recordings ?? []).length === 0 && (
            <p className="py-6 text-center text-sm text-muted">该服务器还没有终端会话录制</p>
          )}
          {(recordings ?? []).map((r) => (
            <button
              key={r.id}
              onClick={() => setSelected(r)}
              className="flex w-full items-center justify-between rounded border border-border px-3 py-2 text-left text-sm hover:bg-panel cursor-pointer"
            >
              <div className="flex items-center gap-2">
                <Play className="h-3.5 w-3.5 text-muted" />
                <span className="font-mono text-xs">{fmtTime(r.startedAt)}</span>
                <Badge variant="neutral">{r.actorUser || r.actorRole}</Badge>
              </div>
              <span className="text-xs text-muted">
                {r.finishedAt ? `结束于 ${fmtTime(r.finishedAt)}` : '未正常结束'}
              </span>
            </button>
          ))}
        </div>
      )}
    </Modal>
  )
}

function ReplayView({ recording, onBack }: { recording: TerminalRecording; onBack: () => void }) {
  const { data: frames } = useQuery({
    queryKey: ['recording-frames', recording.id],
    queryFn: () => Api.getRecordingFrames(recording.id),
  })
  const containerRef = useRef<HTMLDivElement>(null)
  const termRef = useRef<Terminal | null>(null)
  const timerRef = useRef<ReturnType<typeof setTimeout>>()
  const [playing, setPlaying] = useState(false)

  useEffect(() => {
    const el = containerRef.current
    if (!el) return
    const term = new Terminal({
      fontFamily: 'ui-monospace, SFMono-Regular, Menlo, Consolas, monospace',
      fontSize: 12,
      disableStdin: true,
      theme: { background: '#0a0e14' },
    })
    const fit = new FitAddon()
    term.loadAddon(fit)
    term.open(el)
    fit.fit()
    termRef.current = term
    return () => {
      clearTimeout(timerRef.current)
      term.dispose()
      termRef.current = null
    }
  }, [])

  const stop = () => {
    clearTimeout(timerRef.current)
    setPlaying(false)
  }

  const play = () => {
    const term = termRef.current
    if (!term || !frames || frames.length === 0) return
    stop()
    term.reset()
    setPlaying(true)
    const out = frames.filter((f: TerminalRecordingFrame) => f.stream === 'out')
    let i = 0
    const step = () => {
      if (!termRef.current || i >= out.length) {
        setPlaying(false)
        return
      }
      termRef.current.write(b64ToBytes(out[i].data))
      i++
      if (i < out.length) {
        // original pacing, capped at 1s so idle periods don't stall the replay
        const gap = Math.min(Math.max(out[i].atMs - out[i - 1].atMs, 0), 1000)
        timerRef.current = setTimeout(step, gap)
      } else {
        setPlaying(false)
      }
    }
    step()
  }

  return (
    <div className="space-y-3">
      <div className="flex items-center justify-between">
        <Button onClick={onBack}>← 返回列表</Button>
        <div className="flex items-center gap-2">
          <span className="text-xs text-muted">
            {recording.actorUser || recording.actorRole} · {fmtTime(recording.startedAt)}
          </span>
          {playing ? (
            <Button onClick={stop}>
              <Square className="h-3.5 w-3.5" />
              停止
            </Button>
          ) : (
            <Button variant="primary" onClick={play} disabled={!frames || frames.length === 0}>
              <Play className="h-3.5 w-3.5" />
              回放
            </Button>
          )}
        </div>
      </div>
      <div className="h-80 rounded border border-border bg-[#0a0e14] p-1">
        <div ref={containerRef} className="h-full w-full" />
      </div>
    </div>
  )
}
