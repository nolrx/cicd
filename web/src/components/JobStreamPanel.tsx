import { useEffect, useRef } from 'react'
import { Check, CircleDashed, Loader2, X } from 'lucide-react'

import { jobStatusLabel, jobStatusVariant } from '../labels'
import type { JobLog, JobStep } from '../types'
import { Badge, cx } from './ui'

const stepLabel: Record<string, string> = {
  check_permission: '权限校验',
  pull_code: '拉取代码',
  install_deps: '安装依赖',
  build: '构建',
  sync_dir: '同步目录',
  restart_service: '重启服务',
  health_check: '健康检查',
  record_history: '记录历史',
  locate_fixture: '定位代码',
  detect_manifests: '识别清单',
  parse: '解析',
  summarize: '汇总',
}

function StepIcon({ status }: { status: string }) {
  if (status === 'success') return <Check className="h-4 w-4 text-success" />
  if (status === 'failed') return <X className="h-4 w-4 text-danger" />
  if (status === 'running') return <Loader2 className="h-4 w-4 animate-spin text-primary" />
  if (status === 'skipped') return <CircleDashed className="h-4 w-4 text-muted opacity-50" />
  return <CircleDashed className="h-4 w-4 text-muted" />
}

const logColor: Record<string, string> = {
  info: 'text-text',
  warn: 'text-warning',
  error: 'text-danger',
  debug: 'text-muted',
}

export function JobStreamPanel({
  status,
  steps,
  logs,
}: {
  status?: string
  steps: JobStep[]
  logs: JobLog[]
}) {
  const logRef = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (logRef.current) logRef.current.scrollTop = logRef.current.scrollHeight
  }, [logs.length])

  return (
    <div className="grid gap-4 lg:grid-cols-[280px_1fr]">
      <div className="space-y-1">
        <div className="mb-2 flex items-center gap-2 text-sm">
          <span className="text-muted">状态</span>
          {status && <Badge variant={jobStatusVariant[status]}>{jobStatusLabel[status] ?? status}</Badge>}
        </div>
        {steps.map((s) => (
          <div
            key={s.seq}
            className={cx(
              'flex items-center gap-2 rounded-md px-2 py-1.5 text-sm',
              s.status === 'running' && 'bg-primary/10',
            )}
          >
            <StepIcon status={s.status} />
            <span className={cx(s.status === 'skipped' ? 'text-muted line-through' : 'text-text')}>
              {stepLabel[s.name] ?? s.name}
            </span>
            {s.error && <span className="ml-auto truncate text-xs text-danger">{s.error}</span>}
          </div>
        ))}
        {steps.length === 0 && <p className="text-xs text-muted">暂无步骤</p>}
      </div>

      <div
        ref={logRef}
        className="h-80 overflow-y-auto rounded-lg border border-border bg-bg p-3 font-mono text-xs leading-relaxed"
      >
        {logs.length === 0 && <span className="text-muted">等待日志输出...</span>}
        {logs.map((l) => (
          <div key={l.seq} className={cx('whitespace-pre-wrap', logColor[l.level] ?? 'text-text')}>
            <span className="text-muted">[{l.step || '-'}]</span> {l.message}
          </div>
        ))}
      </div>
    </div>
  )
}
