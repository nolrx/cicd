import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { AlertCircle, GitBranch, Rocket, Server } from 'lucide-react'

import { Api } from '../api/endpoints'
import { Badge, Card, PageHeader, Spinner } from '../components/ui'
import { jobStatusLabel, jobStatusVariant, jobTypeLabel, fmtTime } from '../labels'
import type { Job } from '../types'

function Stat({
  icon: Icon,
  label,
  value,
  hint,
}: {
  icon: typeof Server
  label: string
  value: number | string
  hint?: string
}) {
  return (
    <Card className="flex items-center gap-4 p-4">
      <div className="flex h-11 w-11 items-center justify-center rounded-lg bg-primary/15 text-primary">
        <Icon className="h-5 w-5" />
      </div>
      <div>
        <div className="text-2xl font-semibold text-text">{value}</div>
        <div className="text-xs text-muted">
          {label}
          {hint && <span className="ml-1 text-muted">· {hint}</span>}
        </div>
      </div>
    </Card>
  )
}

function JobRow({ job }: { job: Job }) {
  return (
    <Link
      to={`/jobs/${job.id}`}
      className="flex items-center justify-between rounded-md px-3 py-2 text-sm hover:bg-panel-2"
    >
      <div className="flex items-center gap-2">
        <Badge variant={jobStatusVariant[job.status]}>{jobStatusLabel[job.status]}</Badge>
        <span className="text-text">{jobTypeLabel[job.type] ?? job.type}</span>
        {job.targetVersion && <span className="font-mono text-xs text-muted">{job.targetVersion}</span>}
      </div>
      <span className="text-xs text-muted">{fmtTime(job.createdAt)}</span>
    </Link>
  )
}

export function DashboardPage() {
  const { data, isLoading } = useQuery({
    queryKey: ['dashboard'],
    queryFn: Api.dashboard,
    refetchInterval: 5000,
  })

  if (isLoading || !data) {
    return (
      <div className="flex h-40 items-center justify-center">
        <Spinner className="h-6 w-6" />
      </div>
    )
  }

  return (
    <div>
      <PageHeader title="仪表盘" subtitle="集群与发布概览" />
      <div className="grid grid-cols-2 gap-4 lg:grid-cols-4">
        <Stat
          icon={Server}
          label="服务器在线"
          value={`${data.servers.online}/${data.servers.total}`}
          hint={data.servers.error ? `${data.servers.error} 异常` : undefined}
        />
        <Stat icon={Rocket} label="执行中任务" value={data.jobs.running} />
        <Stat icon={AlertCircle} label="待审批" value={data.jobs.pendingApproval} />
        <Stat icon={GitBranch} label="仓库数" value={data.repos} />
      </div>

      <div className="mt-6 grid gap-4 lg:grid-cols-2">
        <Card className="p-4">
          <h2 className="mb-2 text-sm font-semibold text-text">最近任务</h2>
          <div className="space-y-1">
            {data.recentJobs.length === 0 && <p className="px-3 py-2 text-xs text-muted">暂无任务</p>}
            {data.recentJobs.map((j) => (
              <JobRow key={j.id} job={j} />
            ))}
          </div>
        </Card>
        <Card className="p-4">
          <h2 className="mb-2 text-sm font-semibold text-text">待审批任务</h2>
          <div className="space-y-1">
            {data.pendingApprovals.length === 0 && (
              <p className="px-3 py-2 text-xs text-muted">没有待审批任务</p>
            )}
            {data.pendingApprovals.map((j) => (
              <JobRow key={j.id} job={j} />
            ))}
          </div>
        </Card>
      </div>
    </div>
  )
}
