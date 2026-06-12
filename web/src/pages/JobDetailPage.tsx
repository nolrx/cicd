import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useNavigate, useParams } from 'react-router-dom'
import { ArrowLeft } from 'lucide-react'

import { Api } from '../api/endpoints'
import { JobStreamPanel } from '../components/JobStreamPanel'
import { Badge, Button, Card, PageHeader, Spinner } from '../components/ui'
import { useRole } from '../context/RoleContext'
import { useToast } from '../context/ToastContext'
import { useJobStream } from '../hooks/useJobStream'
import { envLabel, fmtTime, jobTypeLabel } from '../labels'
import { Act } from '../rbac'

export function JobDetailPage() {
  const { id = '' } = useParams()
  const navigate = useNavigate()
  const qc = useQueryClient()
  const { can } = useRole()
  const { notifyError } = useToast()
  const { job, steps, logs, connected } = useJobStream(id)

  const refresh = () => qc.invalidateQueries({ queryKey: ['jobs'] })
  const approve = useMutation({ mutationFn: () => Api.approveJob(id), onSuccess: refresh, onError: notifyError })
  const reject = useMutation({ mutationFn: () => Api.rejectJob(id), onSuccess: refresh, onError: notifyError })
  const cancel = useMutation({ mutationFn: () => Api.cancelJob(id), onSuccess: refresh, onError: notifyError })

  if (!job) {
    return (
      <div className="flex items-center gap-2 text-sm text-muted">
        <Spinner /> 正在连接任务流...
      </div>
    )
  }

  return (
    <div>
      <button
        onClick={() => navigate('/jobs')}
        className="mb-3 flex items-center gap-1 text-sm text-muted hover:text-text cursor-pointer"
      >
        <ArrowLeft className="h-4 w-4" /> 返回任务列表
      </button>
      <PageHeader
        title={`${jobTypeLabel[job.type] ?? job.type} 任务`}
        subtitle={job.id}
        actions={
          <div className="flex gap-2">
            {job.status === 'pending_approval' && can(Act.JobApprove) && (
              <Button variant="primary" loading={approve.isPending} onClick={() => approve.mutate()}>
                审批通过
              </Button>
            )}
            {job.status === 'pending_approval' && can(Act.JobReject) && (
              <Button loading={reject.isPending} onClick={() => reject.mutate()}>
                拒绝
              </Button>
            )}
            {(job.status === 'queued' || job.status === 'pending_approval') && can(Act.JobCancel) && (
              <Button variant="ghost" loading={cancel.isPending} onClick={() => cancel.mutate()}>
                取消
              </Button>
            )}
          </div>
        }
      />

      <Card className="mb-4 grid grid-cols-2 gap-3 p-4 text-sm md:grid-cols-4">
        <Meta label="环境" value={job.environment ? envLabel[job.environment] ?? job.environment : '-'} />
        <Meta label="版本" value={job.targetVersion || '-'} mono />
        <Meta label="触发" value={job.trigger} />
        <Meta label="创建时间" value={fmtTime(job.createdAt)} />
        <Meta label="开始" value={fmtTime(job.startedAt)} />
        <Meta label="结束" value={fmtTime(job.finishedAt)} />
        <Meta label="发起角色" value={job.createdByRole || '-'} />
        <div>
          <div className="text-xs text-muted">连接</div>
          <Badge variant={connected ? 'success' : 'neutral'}>{connected ? '实时' : '断开'}</Badge>
        </div>
      </Card>

      {job.errorReason && (
        <div className="mb-4 rounded-lg border border-danger/40 bg-danger/10 px-4 py-2 text-sm text-danger">
          {job.errorReason}
        </div>
      )}

      <Card className="p-4">
        <JobStreamPanel status={job.status} steps={steps} logs={logs} />
      </Card>
    </div>
  )
}

function Meta({ label, value, mono }: { label: string; value: string; mono?: boolean }) {
  return (
    <div>
      <div className="text-xs text-muted">{label}</div>
      <div className={mono ? 'font-mono text-sm text-text' : 'text-sm text-text'}>{value}</div>
    </div>
  )
}
