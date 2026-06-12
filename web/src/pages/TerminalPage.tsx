import { useEffect, useRef, useState, type KeyboardEvent } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Eraser, History, TerminalSquare } from 'lucide-react'

import { Api } from '../api/endpoints'
import { Badge, Button, Card, PageHeader, Select } from '../components/ui'
import { ConfirmDialog } from '../components/ConfirmDialog'
import { SSHTerminal, type SSHTermStatus } from '../components/SSHTerminal'
import { RecordingReplayModal } from '../components/RecordingReplay'
import { useAuth } from '../context/AuthContext'
import { useTerminal, type TermLine } from '../hooks/useTerminal'
import { Act } from '../rbac'
import { envLabel, envVariant } from '../labels'
import type { Server } from '../types'

export function TerminalPage() {
  const { data: servers } = useQuery({ queryKey: ['servers'], queryFn: Api.listServers })
  const [serverId, setServerId] = useState('')

  useEffect(() => {
    if (!serverId && servers && servers.length > 0) setServerId(servers[0].id)
  }, [servers, serverId])

  const server = servers?.find((s) => s.id === serverId)

  return (
    <div className="flex h-full flex-col">
      {server?.driver === 'ssh' ? (
        <SSHTerminalPanel
          key={server.id}
          server={server}
          servers={servers ?? []}
          onSelect={setServerId}
        />
      ) : (
        <SandboxTerminalPanel
          serverId={serverId}
          server={server}
          servers={servers ?? []}
          onSelect={setServerId}
        />
      )}
    </div>
  )
}

function ServerPicker({
  servers,
  value,
  onSelect,
}: {
  servers: Server[]
  value: string
  onSelect: (id: string) => void
}) {
  return (
    <Select value={value} onChange={(e) => onSelect(e.target.value)}>
      {servers.map((s) => (
        <option key={s.id} value={s.id}>
          {s.name}
          {s.driver === 'ssh' ? '（SSH）' : ''}
        </option>
      ))}
    </Select>
  )
}

// ---- real SSH PTY panel -----------------------------------------------------

function SSHTerminalPanel({
  server,
  servers,
  onSelect,
}: {
  server: Server
  servers: Server[]
  onSelect: (id: string) => void
}) {
  const { can } = useAuth()
  const allowed = can(Act.TerminalSSH)
  const needConfirm = server.environment === 'prod'
  // prod: confirmed === server.name once the user typed it; dev/staging: auto-confirm
  const [confirmed, setConfirmed] = useState<string | null>(needConfirm ? null : server.name)
  const [asking, setAsking] = useState(false)
  const [status, setStatus] = useState<SSHTermStatus>('connecting')
  const [replaying, setReplaying] = useState(false)

  const statusBadge: Record<SSHTermStatus, { label: string; variant: 'success' | 'neutral' | 'danger' }> = {
    connecting: { label: '连接中...', variant: 'neutral' },
    connected: { label: '已连接', variant: 'success' },
    closed: { label: '已断开', variant: 'neutral' },
    error: { label: '错误', variant: 'danger' },
  }

  return (
    <>
      <PageHeader
        title="网页终端"
        subtitle="真实 SSH 交互终端（PTY，会话全程录制）"
        actions={
          <div className="flex items-center gap-2">
            <ServerPicker servers={servers} value={server.id} onSelect={onSelect} />
            {can(Act.TerminalReplay) && (
              <Button onClick={() => setReplaying(true)}>
                <History className="h-3.5 w-3.5" />
                会话录制
              </Button>
            )}
          </div>
        }
      />

      <Card className="flex min-h-0 flex-1 flex-col p-0">
        <div className="flex items-center justify-between border-b border-border px-4 py-2">
          <div className="flex items-center gap-2 text-sm">
            <TerminalSquare className="h-4 w-4 text-muted" />
            <span className="font-mono text-xs text-text">
              {server.username || 'deploy'}@{server.name}
            </span>
            <Badge variant={envVariant[server.environment]}>{envLabel[server.environment]}</Badge>
            <Badge variant="info">SSH</Badge>
          </div>
          <Badge variant={statusBadge[status].variant}>{statusBadge[status].label}</Badge>
        </div>

        <div className="min-h-0 flex-1 bg-[#0a0e14] p-2">
          {!allowed ? (
            <CenterNote text="当前角色无权使用 SSH 终端" />
          ) : confirmed ? (
            <SSHTerminal
              serverId={server.id}
              confirmText={needConfirm ? confirmed : undefined}
              onStatus={(s) => setStatus(s)}
            />
          ) : (
            <div className="flex h-full flex-col items-center justify-center gap-3">
              <CenterNote text={`「${server.name}」是生产环境服务器，打开终端需要二次确认`} />
              <Button variant="danger" onClick={() => setAsking(true)}>
                打开生产终端
              </Button>
            </div>
          )}
        </div>
      </Card>

      {asking && (
        <ConfirmDialog
          title="打开生产环境终端"
          message={`即将在生产服务器「${server.name}」上开启交互式 SSH 终端，所有输入输出将被全程录制并审计。`}
          confirmWord={server.name}
          confirmLabel="打开终端"
          danger
          onConfirm={() => {
            setConfirmed(server.name)
            setAsking(false)
          }}
          onClose={() => setAsking(false)}
        />
      )}

      {replaying && <RecordingReplayModal server={server} onClose={() => setReplaying(false)} />}
    </>
  )
}

function CenterNote({ text }: { text: string }) {
  return <div className="flex h-full items-center justify-center text-sm text-muted">{text}</div>
}

// ---- mock sandbox panel (unchanged behavior) --------------------------------

function SandboxTerminalPanel({
  serverId,
  server,
  servers,
  onSelect,
}: {
  serverId: string
  server: Server | undefined
  servers: Server[]
  onSelect: (id: string) => void
}) {
  const { lines, cwd, connected, run, clear } = useTerminal(serverId || null)
  const [input, setInput] = useState('')
  const [histIdx, setHistIdx] = useState(-1)
  const sent = useRef<string[]>([])
  const scrollRef = useRef<HTMLDivElement>(null)
  const inputRef = useRef<HTMLInputElement>(null)

  useEffect(() => {
    if (scrollRef.current) scrollRef.current.scrollTop = scrollRef.current.scrollHeight
  }, [lines.length])

  const submit = () => {
    const cmd = input.trim()
    if (!cmd) return
    sent.current.push(cmd)
    setHistIdx(-1)
    run(cmd)
    setInput('')
  }

  const onKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'Enter') {
      submit()
    } else if (e.key === 'ArrowUp') {
      e.preventDefault()
      const h = sent.current
      if (h.length === 0) return
      const idx = histIdx < 0 ? h.length - 1 : Math.max(0, histIdx - 1)
      setHistIdx(idx)
      setInput(h[idx])
    } else if (e.key === 'ArrowDown') {
      e.preventDefault()
      const h = sent.current
      if (histIdx < 0) return
      const idx = histIdx + 1
      if (idx >= h.length) {
        setHistIdx(-1)
        setInput('')
      } else {
        setHistIdx(idx)
        setInput(h[idx])
      }
    }
  }

  return (
    <>
      <PageHeader
        title="网页终端"
        subtitle="按服务器隔离的模拟 Shell（cwd 与历史持久化）"
        actions={
          <div className="flex items-center gap-2">
            <ServerPicker servers={servers} value={serverId} onSelect={onSelect} />
            <Button onClick={clear}>
              <Eraser className="h-3.5 w-3.5" />
              清屏
            </Button>
          </div>
        }
      />

      <Card className="flex min-h-0 flex-1 flex-col p-0">
        <div className="flex items-center justify-between border-b border-border px-4 py-2">
          <div className="flex items-center gap-2 text-sm">
            <TerminalSquare className="h-4 w-4 text-muted" />
            <span className="font-mono text-xs text-text">deploy@{server?.name ?? '-'}</span>
            {server && <Badge variant={envVariant[server.environment]}>{envLabel[server.environment]}</Badge>}
          </div>
          <Badge variant={connected ? 'success' : 'neutral'}>{connected ? '已连接' : '连接中...'}</Badge>
        </div>

        <div
          ref={scrollRef}
          className="min-h-0 flex-1 overflow-y-auto bg-bg p-4 font-mono text-xs leading-relaxed"
          onClick={() => inputRef.current?.focus()}
        >
          <div className="text-muted">
            输入 <span className="text-text">help</span> 查看可用命令。试试 pwd / ls / cd releases / git
            status / npm run build / pm2 status。
          </div>
          {lines.map((l, i) => (
            <Line key={i} line={l} />
          ))}
          <div className="flex items-center gap-2 pt-1">
            <span className="shrink-0 text-success">
              deploy@{server?.name ?? '-'}:<span className="text-info">{cwd}</span>$
            </span>
            <input
              ref={inputRef}
              value={input}
              onChange={(e) => setInput(e.target.value)}
              onKeyDown={onKeyDown}
              disabled={!connected}
              spellCheck={false}
              autoComplete="off"
              className="w-full bg-transparent font-mono text-xs text-text outline-none placeholder:text-muted"
              placeholder={connected ? '' : '等待连接...'}
            />
          </div>
        </div>
      </Card>
    </>
  )
}

function Line({ line }: { line: TermLine }) {
  if (line.kind === 'command') {
    return (
      <div className="pt-1">
        <span className="text-success">$</span> <span className="text-text">{line.text}</span>
      </div>
    )
  }
  if (line.kind === 'blocked') {
    return <div className="whitespace-pre-wrap text-danger">⛔ {line.text}</div>
  }
  if (line.kind === 'system') {
    return <div className="whitespace-pre-wrap text-muted">— {line.text} —</div>
  }
  return <div className="whitespace-pre-wrap text-text/90">{line.text}</div>
}
