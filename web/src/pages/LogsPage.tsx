import { useEffect, useMemo, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Pause, Play, Search } from 'lucide-react'

import { Api } from '../api/endpoints'
import { Badge, Button, Card, Input, PageHeader, cx } from '../components/ui'
import { useWebSocket } from '../hooks/useWebSocket'
import {
  actionLabel,
  fmtTime,
  fmtTimeShort,
  levelVariant,
  outcomeLabel,
  outcomeVariant,
} from '../labels'
import type { AppLog, AuditEntry, DeployLog } from '../types'

type Tab = 'app' | 'deploy' | 'audit'

// Highlight occurrences of `q` inside text (case-insensitive).
function Highlight({ text, q }: { text: string; q: string }) {
  if (!q) return <>{text}</>
  const lower = text.toLowerCase()
  const needle = q.toLowerCase()
  const parts: Array<{ s: string; hit: boolean }> = []
  let i = 0
  for (;;) {
    const j = lower.indexOf(needle, i)
    if (j < 0) {
      parts.push({ s: text.slice(i), hit: false })
      break
    }
    if (j > i) parts.push({ s: text.slice(i, j), hit: false })
    parts.push({ s: text.slice(j, j + q.length), hit: true })
    i = j + q.length
  }
  return (
    <>
      {parts.map((p, k) =>
        p.hit ? (
          <mark key={k} className="rounded-sm bg-warning/40 px-0.5 text-text">
            {p.s}
          </mark>
        ) : (
          <span key={k}>{p.s}</span>
        ),
      )}
    </>
  )
}

export function LogsPage() {
  const [tab, setTab] = useState<Tab>('app')
  const [search, setSearch] = useState('')
  const [paused, setPaused] = useState(false)

  // Base data via REST (newest first; reversed for display).
  const { data: appBase } = useQuery({ queryKey: ['logs-app'], queryFn: () => Api.appLogs({ limit: 200 }) })
  const { data: deployBase } = useQuery({
    queryKey: ['logs-deploy'],
    queryFn: () => Api.deployLogs({ limit: 200 }),
  })
  const { data: auditBase } = useQuery({
    queryKey: ['logs-audit'],
    queryFn: () => Api.auditLogs({ limit: 200 }),
  })

  // Live tail over /ws/logs, accumulated per stream and deduped by id.
  const [liveApp, setLiveApp] = useState<AppLog[]>([])
  const [liveDeploy, setLiveDeploy] = useState<DeployLog[]>([])
  const [liveAudit, setLiveAudit] = useState<AuditEntry[]>([])
  const seenApp = useRef(new Set<number>())
  const seenDeploy = useRef(new Set<number>())
  const seenAudit = useRef(new Set<number>())
  const pausedRef = useRef(paused)
  pausedRef.current = paused

  const { connected } = useWebSocket('/ws/logs', {}, (f) => {
    if (pausedRef.current) return
    switch (f.type) {
      case 'app': {
        const l = f.payload as AppLog
        if (!seenApp.current.has(l.id)) {
          seenApp.current.add(l.id)
          setLiveApp((prev) => [...prev.slice(-400), l])
        }
        break
      }
      case 'deploy': {
        const l = f.payload as DeployLog
        if (!seenDeploy.current.has(l.id)) {
          seenDeploy.current.add(l.id)
          setLiveDeploy((prev) => [...prev.slice(-400), l])
        }
        break
      }
      case 'audit': {
        const l = f.payload as AuditEntry
        if (!seenAudit.current.has(l.id)) {
          seenAudit.current.add(l.id)
          setLiveAudit((prev) => [...prev.slice(-400), l])
        }
        break
      }
    }
  })

  // Merge base + live, dedupe by id, ascending order.
  const appLogs = useMemo(
    () => mergeById([...(appBase ?? [])].reverse(), liveApp),
    [appBase, liveApp],
  )
  const deployLogs = useMemo(
    () => mergeById([...(deployBase ?? [])].reverse(), liveDeploy),
    [deployBase, liveDeploy],
  )
  const auditLogs = useMemo(
    () => mergeById([...(auditBase ?? [])].reverse(), liveAudit),
    [auditBase, liveAudit],
  )

  const q = search.trim()
  const filteredApp = useMemo(
    () => (q ? appLogs.filter((l) => matches(l.message + ' ' + l.source, q)) : appLogs),
    [appLogs, q],
  )
  const filteredDeploy = useMemo(
    () => (q ? deployLogs.filter((l) => matches(l.message + ' ' + l.step, q)) : deployLogs),
    [deployLogs, q],
  )
  const filteredAudit = useMemo(
    () =>
      q
        ? auditLogs.filter((l) => matches(`${l.action} ${l.reason} ${l.targetId} ${l.meta}`, q))
        : auditLogs,
    [auditLogs, q],
  )

  const scrollRef = useRef<HTMLDivElement>(null)
  const count = tab === 'app' ? filteredApp.length : tab === 'deploy' ? filteredDeploy.length : filteredAudit.length
  useEffect(() => {
    if (!paused && scrollRef.current) scrollRef.current.scrollTop = scrollRef.current.scrollHeight
  }, [count, tab, paused])

  return (
    <div className="flex h-full flex-col">
      <PageHeader
        title="日志审计"
        subtitle="应用日志、部署日志与审计日志（实时流）"
        actions={
          <div className="flex items-center gap-2">
            <Badge variant={connected ? 'success' : 'neutral'}>{connected ? '实时' : '已断开'}</Badge>
            <Button onClick={() => setPaused((p) => !p)}>
              {paused ? <Play className="h-3.5 w-3.5" /> : <Pause className="h-3.5 w-3.5" />}
              {paused ? '恢复' : '暂停'}
            </Button>
          </div>
        }
      />

      <div className="mb-3 flex items-center gap-2">
        <div className="flex rounded-lg border border-border bg-panel p-0.5">
          {(
            [
              ['app', '应用日志'],
              ['deploy', '部署日志'],
              ['audit', '审计日志'],
            ] as Array<[Tab, string]>
          ).map(([t, label]) => (
            <button
              key={t}
              onClick={() => setTab(t)}
              className={cx(
                'rounded-md px-3 py-1.5 text-sm font-medium transition-colors cursor-pointer',
                tab === t ? 'bg-primary/15 text-primary' : 'text-muted hover:text-text',
              )}
            >
              {label}
            </button>
          ))}
        </div>
        <div className="relative flex-1 max-w-sm">
          <Search className="absolute left-2.5 top-2 h-4 w-4 text-muted" />
          <Input
            className="pl-8"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder="搜索关键字，如 error"
          />
        </div>
      </div>

      <Card className="flex min-h-0 flex-1 flex-col">
        <div ref={scrollRef} className="min-h-0 flex-1 overflow-y-auto p-3 font-mono text-xs leading-relaxed">
          {tab === 'app' &&
            (filteredApp.length === 0 ? (
              <Empty />
            ) : (
              filteredApp.map((l) => (
                <div key={l.id} className="flex gap-2 py-0.5">
                  <span className="shrink-0 text-muted">{fmtTimeShort(l.ts)}</span>
                  <Badge variant={levelVariant[l.level]} className="shrink-0">
                    {l.level}
                  </Badge>
                  <span className="shrink-0 text-muted">[{l.source || '-'}]</span>
                  <span className="text-text">
                    <Highlight text={l.message} q={q} />
                  </span>
                </div>
              ))
            ))}
          {tab === 'deploy' &&
            (filteredDeploy.length === 0 ? (
              <Empty />
            ) : (
              filteredDeploy.map((l) => (
                <div key={l.id} className="flex gap-2 py-0.5">
                  <span className="shrink-0 text-muted">{fmtTimeShort(l.ts)}</span>
                  <Badge variant={levelVariant[l.level]} className="shrink-0">
                    {l.level}
                  </Badge>
                  <span className="shrink-0 text-muted">[{l.step || l.jobType}]</span>
                  <span className="text-text">
                    <Highlight text={l.message} q={q} />
                  </span>
                </div>
              ))
            ))}
          {tab === 'audit' &&
            (filteredAudit.length === 0 ? (
              <Empty />
            ) : (
              filteredAudit.map((l) => (
                <div key={l.id} className="flex flex-wrap items-center gap-2 py-0.5">
                  <span className="shrink-0 text-muted">{fmtTime(l.ts)}</span>
                  <Badge variant={outcomeVariant[l.outcome]} className="shrink-0">
                    {outcomeLabel[l.outcome]}
                  </Badge>
                  <span className="text-text">
                    <Highlight text={actionLabel[l.action] ?? l.action} q={q} />
                  </span>
                  <span className="text-muted">
                    {l.actorUser ? `${l.actorUser} · ` : ''}角色 {l.actorRole || '-'}
                  </span>
                  {l.targetId && (
                    <span className="text-muted">
                      目标 <Highlight text={l.targetId} q={q} />
                    </span>
                  )}
                  {(l.reason || l.meta) && (
                    <span className="text-muted">
                      <Highlight text={l.reason || l.meta} q={q} />
                    </span>
                  )}
                </div>
              ))
            ))}
        </div>
      </Card>
    </div>
  )
}

function Empty() {
  return <div className="py-8 text-center text-muted">暂无日志</div>
}

function matches(text: string, q: string): boolean {
  return text.toLowerCase().includes(q.toLowerCase())
}

function mergeById<T extends { id: number }>(base: T[], live: T[]): T[] {
  const seen = new Set<number>()
  const out: T[] = []
  for (const l of [...base, ...live]) {
    if (!seen.has(l.id)) {
      seen.add(l.id)
      out.push(l)
    }
  }
  out.sort((a, b) => a.id - b.id)
  return out
}
