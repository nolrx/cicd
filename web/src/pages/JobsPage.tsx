import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from 'react-router-dom'

import { Api } from '../api/endpoints'
import { Badge, Button, Card, EmptyState, PageHeader, Select, Spinner } from '../components/ui'
import { useRole } from '../context/RoleContext'
import { useToast } from '../context/ToastContext'
import { fmtTime, jobStatusLabel, jobStatusVariant, jobTypeLabel } from '../labels'
import { Act } from '../rbac'

export function JobsPage() {
  const { can } = useRole()
  const qc = useQueryClient()
  const { notifyError } = useToast()
  const [type, setType] = useState('')
  const [status, setStatus] = useState('')

  const { data: jobs, isLoading } = useQuery({
    queryKey: ['jobs', type, status],
    queryFn: () => Api.listJobs({ type, status, limit: 100 }),
    refetchInterval: 4000,
  })
  const { data: repos } = useQuery({ queryKey: ['repos'], queryFn: Api.listRepos })
  const repoName = useMemo(() => {
    const m = new Map<string, string>()
    repos?.forEach((r) => m.set(r.id, r.name))
    return m
  }, [repos])

  const invalidate = () => qc.invalidateQueries({ queryKey: ['jobs'] })
  const approve = useMutation({ mutationFn: Api.approveJob, onSuccess: invalidate, onError: notifyError })
  const reject = useMutation({ mutationFn: Api.rejectJob, onSuccess: invalidate, onError: notifyError })
  const cancel = useMutation({ mutationFn: Api.cancelJob, onSuccess: invalidate, onError: notifyError })

  return (
    <div>
      <PageHeader title="发布任务" subtitle="所有发布、回滚、自动更新与扫描任务" />
      <div className="mb-4 flex gap-2">
        <Select value={type} onChange={(e) => setType(e.target.value)}>
          <option value="">全部类型</option>
          <option value="release">发布</option>
          <option value="rollback">回滚</option>
          <option value="auto_update">自动更新</option>
          <option value="scan">扫描</option>
        </Select>
        <Select value={status} onChange={(e) => setStatus(e.target.value)}>
          <option value="">全部状态</option>
          <option value="pending_approval">待审批</option>
          <option value="queued">排队中</option>
          <option value="running">执行中</option>
          <option value="success">成功</option>
          <option value="failed">失败</option>
        </Select>
      </div>

      {isLoading ? (
        <Spinner className="h-6 w-6" />
      ) : !jobs || jobs.length === 0 ? (
        <EmptyState title="暂无任务" />
      ) : (
        <Card>
          <table className="w-full text-sm">
            <thead>
              <tr className="border-b border-border text-left text-xs text-muted">
                <th className="px-4 py-2.5 font-medium">类型</th>
                <th className="px-4 py-2.5 font-medium">项目</th>
                <th className="px-4 py-2.5 font-medium">状态</th>
                <th className="px-4 py-2.5 font-medium">版本</th>
                <th className="px-4 py-2.5 font-medium">创建时间</th>
                <th className="px-4 py-2.5 font-medium text-right">操作</th>
              </tr>
            </thead>
            <tbody>
              {jobs.map((j) => (
                <tr key={j.id} className="border-b border-border last:border-0">
                  <td className="px-4 py-2.5">
                    <Link to={`/jobs/${j.id}`} className="text-primary hover:underline">
                      {jobTypeLabel[j.type] ?? j.type}
                    </Link>
                  </td>
                  <td className="px-4 py-2.5 text-text">{repoName.get(j.repoId) ?? '-'}</td>
                  <td className="px-4 py-2.5">
                    <Badge variant={jobStatusVariant[j.status]}>{jobStatusLabel[j.status]}</Badge>
                    {j.errorReason && <div className="pt-0.5 text-xs text-danger">{j.errorReason}</div>}
                  </td>
                  <td className="px-4 py-2.5 font-mono text-xs text-muted">{j.targetVersion || '-'}</td>
                  <td className="px-4 py-2.5 text-xs text-muted">{fmtTime(j.createdAt)}</td>
                  <td className="px-4 py-2.5">
                    <div className="flex justify-end gap-1">
                      {j.status === 'pending_approval' && can(Act.JobApprove) && (
                        <Button variant="primary" onClick={() => approve.mutate(j.id)}>
                          审批
                        </Button>
                      )}
                      {j.status === 'pending_approval' && can(Act.JobReject) && (
                        <Button onClick={() => reject.mutate(j.id)}>拒绝</Button>
                      )}
                      {(j.status === 'queued' || j.status === 'pending_approval' || j.status === 'created') &&
                        can(Act.JobCancel) && (
                          <Button variant="ghost" onClick={() => cancel.mutate(j.id)}>
                            取消
                          </Button>
                        )}
                      <Link to={`/jobs/${j.id}`}>
                        <Button>查看</Button>
                      </Link>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </Card>
      )}
    </div>
  )
}
