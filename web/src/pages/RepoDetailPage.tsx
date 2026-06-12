import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate, useParams } from 'react-router-dom'
import { ArrowLeft, GitCommitHorizontal, RotateCcw, ScanSearch, Send } from 'lucide-react'

import { Api } from '../api/endpoints'
import { ConfirmDialog } from '../components/ConfirmDialog'
import { JobStreamPanel } from '../components/JobStreamPanel'
import { Badge, Button, Card, Field, Input, PageHeader, Select, Spinner } from '../components/ui'
import { useRole } from '../context/RoleContext'
import { useToast } from '../context/ToastContext'
import { useJobStream } from '../hooks/useJobStream'
import { envLabel, fmtTime, projectTypeLabel } from '../labels'
import { Act } from '../rbac'
import type { Job, Server } from '../types'

interface ConfirmState {
  title: string
  message: string
  confirmWord?: string
  danger?: boolean
  run: (confirm: boolean, confirmText: string) => void
}

export function RepoDetailPage() {
  const { id = '' } = useParams()
  const navigate = useNavigate()
  const qc = useQueryClient()
  const { can } = useRole()
  const { notify, notifyError } = useToast()

  const { data, isLoading } = useQuery({ queryKey: ['repo', id], queryFn: () => Api.getRepo(id) })
  const { data: servers } = useQuery({ queryKey: ['servers'], queryFn: Api.listServers })
  const { data: history } = useQuery({ queryKey: ['history', id], queryFn: () => Api.projectHistory(id) })
  const { data: policy } = useQuery({ queryKey: ['autoupdate', id], queryFn: () => Api.getAutoUpdate(id) })

  const [scanJobId, setScanJobId] = useState<string | null>(null)
  const scan = useJobStream(scanJobId)
  const [confirm, setConfirm] = useState<ConfirmState | null>(null)
  const [releaseServerId, setReleaseServerId] = useState('')

  // refresh repo when a scan finishes
  useEffect(() => {
    if (scan.done) {
      qc.invalidateQueries({ queryKey: ['repo', id] })
      qc.invalidateQueries({ queryKey: ['repos'] })
    }
  }, [scan.done, id, qc])

  const scanMut = useMutation({
    mutationFn: () => Api.scanRepo(id),
    onSuccess: (job) => setScanJobId(job.id),
    onError: notifyError,
  })

  const releaseMut = useMutation({
    mutationFn: (body: { serverId: string; confirm?: boolean; confirmText?: string }) =>
      Api.release({ repoId: id, ...body }),
    onSuccess: (job: Job) => navigate(`/jobs/${job.id}`),
    onError: notifyError,
  })

  const rollbackMut = useMutation({
    mutationFn: (body: { historyId: string; serverId: string; confirm?: boolean; confirmText?: string }) =>
      Api.rollback(body),
    onSuccess: (job: Job) => navigate(`/jobs/${job.id}`),
    onError: notifyError,
  })

  const simulateMut = useMutation({
    mutationFn: () => Api.simulateCommit(id),
    onSuccess: (job: Job) => {
      if (job.status === 'pending_approval') {
        notify('已生成待审批的自动发布任务', 'info')
        qc.invalidateQueries({ queryKey: ['jobs'] })
        navigate(`/jobs/${job.id}`)
      } else {
        navigate(`/jobs/${job.id}`)
      }
    },
    onError: notifyError,
  })

  if (isLoading || !data) {
    return <Spinner className="h-6 w-6" />
  }
  const repo = data.repo
  const serverById = (sid: string) => servers?.find((s) => s.id === sid)

  const doRelease = () => {
    const server = serverById(releaseServerId)
    if (!server) {
      notify('请选择目标服务器', 'warning')
      return
    }
    if (server.environment === 'prod') {
      setConfirm({
        title: '生产发布确认',
        message: `即将发布 ${repo.name} 到生产服务器 ${server.name}。`,
        confirmWord: server.name,
        danger: true,
        run: (confirm, confirmText) => {
          releaseMut.mutate({ serverId: server.id, confirm, confirmText })
          setConfirm(null)
        },
      })
    } else {
      releaseMut.mutate({ serverId: server.id })
    }
  }

  const doRollback = (historyId: string, server: Server | undefined) => {
    if (server?.environment === 'prod') {
      setConfirm({
        title: '生产回滚确认',
        message: `即将在生产服务器 ${server.name} 上回滚 ${repo.name}。`,
        confirmWord: server.name,
        danger: true,
        run: (confirm, confirmText) => {
          rollbackMut.mutate({ historyId, serverId: server.id, confirm, confirmText })
          setConfirm(null)
        },
      })
    } else {
      rollbackMut.mutate({ historyId, serverId: server?.id ?? '' })
    }
  }

  return (
    <div>
      <button
        onClick={() => navigate('/repos')}
        className="mb-3 flex items-center gap-1 text-sm text-muted hover:text-text cursor-pointer"
      >
        <ArrowLeft className="h-4 w-4" /> 返回仓库列表
      </button>
      <PageHeader
        title={repo.name}
        subtitle={repo.url}
        actions={
          can(Act.RepoScan) && (
            <Button variant="primary" loading={scanMut.isPending} onClick={() => scanMut.mutate()}>
              <ScanSearch className="h-4 w-4" />
              扫描仓库
            </Button>
          )
        }
      />

      <div className="mb-4 flex flex-wrap items-center gap-2 text-sm">
        <Badge variant="info">{projectTypeLabel[repo.projectType]}</Badge>
        <span className="text-muted">分支 {repo.defaultBranch}</span>
        {repo.buildCommand && (
          <span className="font-mono text-xs text-muted">构建: {repo.buildCommand}</span>
        )}
        {repo.currentVersion && (
          <Badge variant="success">当前版本 {repo.currentVersion}</Badge>
        )}
      </div>

      {scanJobId && (
        <Card className="mb-4 p-4">
          <h2 className="mb-3 text-sm font-semibold text-text">扫描进度</h2>
          <JobStreamPanel status={scan.job?.status} steps={scan.steps} logs={scan.logs} />
        </Card>
      )}

      <div className="grid gap-4 lg:grid-cols-2">
        {/* release */}
        <Card className="p-4">
          <h2 className="mb-3 flex items-center gap-2 text-sm font-semibold text-text">
            <Send className="h-4 w-4" /> 发起发布
          </h2>
          {can(Act.JobRelease) ? (
            <div className="flex items-end gap-2">
              <div className="flex-1">
                <Field label="目标服务器">
                  <Select
                    className="w-full"
                    value={releaseServerId}
                    onChange={(e) => setReleaseServerId(e.target.value)}
                  >
                    <option value="">请选择...</option>
                    {servers?.map((s) => (
                      <option key={s.id} value={s.id}>
                        {s.name}（{envLabel[s.environment]}）
                      </option>
                    ))}
                  </Select>
                </Field>
              </div>
              <Button variant="primary" loading={releaseMut.isPending} onClick={doRelease}>
                发布
              </Button>
            </div>
          ) : (
            <p className="text-xs text-muted">当前角色无发布权限</p>
          )}
        </Card>

        {/* deploy config (required for ssh-driver servers) */}
        <DeployConfigCard repoId={id} servers={servers ?? []} canEdit={can(Act.DeployConfigEdit)} />

        {/* auto-update */}
        <AutoUpdateCard
          repoId={id}
          servers={servers ?? []}
          enabled={policy?.isEnabled ?? false}
          requiresApproval={policy?.requiresApproval ?? true}
          branch={policy?.branch ?? 'main'}
          serverId={policy?.serverId ?? ''}
          canEdit={can(Act.AutoUpdateToggle)}
          canSimulate={can(Act.SimulateCommit)}
          onSimulate={() => simulateMut.mutate()}
          simulating={simulateMut.isPending}
        />
      </div>

      {/* history + rollback */}
      <Card className="mt-4 p-4">
        <h2 className="mb-3 flex items-center gap-2 text-sm font-semibold text-text">
          <GitCommitHorizontal className="h-4 w-4" /> 发布历史
        </h2>
        {history && history.length > 0 ? (
          <table className="w-full text-sm">
            <thead>
              <tr className="border-b border-border text-left text-xs text-muted">
                <th className="py-2 font-medium">版本</th>
                <th className="py-2 font-medium">Commit</th>
                <th className="py-2 font-medium">服务器</th>
                <th className="py-2 font-medium">时间</th>
                <th className="py-2 font-medium text-right">操作</th>
              </tr>
            </thead>
            <tbody>
              {history.map((h) => {
                const server = serverById(h.serverId)
                return (
                  <tr key={h.id} className="border-b border-border last:border-0">
                    <td className="py-2">
                      <span className="font-mono text-text">{h.version}</span>
                      {h.isCurrent && (
                        <Badge variant="success" className="ml-2">
                          当前
                        </Badge>
                      )}
                    </td>
                    <td className="py-2 font-mono text-xs text-muted">{h.commitSha || '-'}</td>
                    <td className="py-2 text-xs text-muted">{server?.name ?? h.serverId}</td>
                    <td className="py-2 text-xs text-muted">{fmtTime(h.createdAt)}</td>
                    <td className="py-2 text-right">
                      {can(Act.JobRollback) && !h.isCurrent && (
                        <Button onClick={() => doRollback(h.id, server)}>
                          <RotateCcw className="h-3.5 w-3.5" />
                          回滚到此版本
                        </Button>
                      )}
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        ) : (
          <p className="text-xs text-muted">暂无发布历史</p>
        )}
      </Card>

      {confirm && (
        <ConfirmDialog
          title={confirm.title}
          message={confirm.message}
          confirmWord={confirm.confirmWord}
          danger={confirm.danger}
          onConfirm={() => confirm.run(true, confirm.confirmWord ?? '')}
          onClose={() => setConfirm(null)}
        />
      )}
    </div>
  )
}

function DeployConfigCard({
  repoId,
  servers,
  canEdit,
}: {
  repoId: string
  servers: Server[]
  canEdit: boolean
}) {
  const qc = useQueryClient()
  const { notify, notifyError } = useToast()
  const { data: configs } = useQuery({
    queryKey: ['deployConfigs', repoId],
    queryFn: () => Api.listDeployConfigs(repoId),
  })

  const [serverId, setServerId] = useState('')
  const [form, setForm] = useState({
    deployPath: '',
    restartCommand: '',
    healthCheckUrl: '',
    keepReleases: 5,
  })

  // load the selected server's existing config into the form
  useEffect(() => {
    const cfg = configs?.find((c) => c.serverId === serverId)
    setForm({
      deployPath: cfg?.deployPath ?? '',
      restartCommand: cfg?.restartCommand ?? '',
      healthCheckUrl: cfg?.healthCheckUrl ?? '',
      keepReleases: cfg?.keepReleases ?? 5,
    })
  }, [serverId, configs])

  const save = useMutation({
    mutationFn: () => Api.upsertDeployConfig(repoId, { serverId, ...form }),
    onSuccess: () => {
      notify('部署配置已保存', 'success')
      qc.invalidateQueries({ queryKey: ['deployConfigs', repoId] })
    },
    onError: notifyError,
  })

  const sshServers = servers.filter((s) => s.driver === 'ssh')

  return (
    <Card className="p-4">
      <h2 className="mb-3 text-sm font-semibold text-text">部署配置（SSH 服务器）</h2>
      {sshServers.length === 0 ? (
        <p className="text-xs text-muted">
          暂无 SSH 模式服务器。模拟服务器无需部署配置；接入真机后在此配置部署路径与重启命令。
        </p>
      ) : (
        <div className="space-y-3">
          <Field label="目标服务器">
            <Select className="w-full" value={serverId} onChange={(e) => setServerId(e.target.value)}>
              <option value="">请选择...</option>
              {sshServers.map((s) => (
                <option key={s.id} value={s.id}>
                  {s.name}（{envLabel[s.environment]}）
                  {configs?.some((c) => c.serverId === s.id) ? ' ✓ 已配置' : ''}
                </option>
              ))}
            </Select>
          </Field>
          {serverId && (
            <>
              <Field label="部署路径（绝对路径）">
                <Input
                  className="w-full font-mono"
                  placeholder="/srv/apps/my-app"
                  value={form.deployPath}
                  disabled={!canEdit}
                  onChange={(e) => setForm({ ...form, deployPath: e.target.value })}
                />
              </Field>
              <Field label="重启命令">
                <Input
                  className="w-full font-mono"
                  placeholder="sudo systemctl restart my-app"
                  value={form.restartCommand}
                  disabled={!canEdit}
                  onChange={(e) => setForm({ ...form, restartCommand: e.target.value })}
                />
              </Field>
              <Field label="健康检查 URL（失败自动回退上一版本）">
                <Input
                  className="w-full font-mono"
                  placeholder="http://10.0.0.5:3000/healthz"
                  value={form.healthCheckUrl}
                  disabled={!canEdit}
                  onChange={(e) => setForm({ ...form, healthCheckUrl: e.target.value })}
                />
              </Field>
              <Field label="保留版本数">
                <Input
                  type="number"
                  className="w-24"
                  min={1}
                  value={form.keepReleases}
                  disabled={!canEdit}
                  onChange={(e) => setForm({ ...form, keepReleases: Number(e.target.value) || 5 })}
                />
              </Field>
              {canEdit && (
                <Button
                  variant="primary"
                  loading={save.isPending}
                  disabled={!form.deployPath.startsWith('/')}
                  onClick={() => save.mutate()}
                >
                  保存部署配置
                </Button>
              )}
            </>
          )}
        </div>
      )}
    </Card>
  )
}

function AutoUpdateCard({
  repoId,
  servers,
  enabled,
  requiresApproval,
  branch,
  serverId,
  canEdit,
  canSimulate,
  onSimulate,
  simulating,
}: {
  repoId: string
  servers: Server[]
  enabled: boolean
  requiresApproval: boolean
  branch: string
  serverId: string
  canEdit: boolean
  canSimulate: boolean
  onSimulate: () => void
  simulating: boolean
}) {
  const qc = useQueryClient()
  const { notifyError, notify } = useToast()
  const [form, setForm] = useState({ enabled, requiresApproval, branch, serverId })
  useEffect(() => {
    setForm({ enabled, requiresApproval, branch, serverId })
  }, [enabled, requiresApproval, branch, serverId])

  const save = useMutation({
    mutationFn: () =>
      Api.setAutoUpdate(repoId, {
        isEnabled: form.enabled,
        requiresApproval: form.requiresApproval,
        branch: form.branch || 'main',
        serverId: form.serverId,
      }),
    onSuccess: () => {
      notify('自动更新设置已保存', 'success')
      qc.invalidateQueries({ queryKey: ['autoupdate', repoId] })
    },
    onError: notifyError,
  })

  return (
    <Card className="p-4">
      <h2 className="mb-3 text-sm font-semibold text-text">自动更新</h2>
      <div className="space-y-3">
        <label className="flex items-center gap-2 text-sm text-text">
          <input
            type="checkbox"
            checked={form.enabled}
            disabled={!canEdit}
            onChange={(e) => setForm({ ...form, enabled: e.target.checked })}
          />
          开启自动更新
        </label>
        <label className="flex items-center gap-2 text-sm text-text">
          <input
            type="checkbox"
            checked={form.requiresApproval}
            disabled={!canEdit}
            onChange={(e) => setForm({ ...form, requiresApproval: e.target.checked })}
          />
          发布前需要审批
        </label>
        <Field label="目标服务器">
          <Select
            className="w-full"
            value={form.serverId}
            disabled={!canEdit}
            onChange={(e) => setForm({ ...form, serverId: e.target.value })}
          >
            <option value="">请选择...</option>
            {servers.map((s) => (
              <option key={s.id} value={s.id}>
                {s.name}（{envLabel[s.environment]}）
              </option>
            ))}
          </Select>
        </Field>
        <div className="flex gap-2">
          {canEdit && (
            <Button variant="primary" loading={save.isPending} onClick={() => save.mutate()}>
              保存设置
            </Button>
          )}
          {canSimulate && (
            <Button loading={simulating} onClick={onSimulate} disabled={!form.enabled}>
              <GitCommitHorizontal className="h-3.5 w-3.5" />
              模拟新提交
            </Button>
          )}
        </div>
        <WebhookSection repoId={repoId} canEdit={canEdit} />
      </div>
    </Card>
  )
}

function WebhookSection({ repoId, canEdit }: { repoId: string; canEdit: boolean }) {
  const qc = useQueryClient()
  const { notify, notifyError } = useToast()
  const { data: status } = useQuery({
    queryKey: ['webhook', repoId],
    queryFn: () => Api.getWebhookStatus(repoId),
  })
  const [secret, setSecret] = useState<string | null>(null)

  const rotate = useMutation({
    mutationFn: (disable: boolean) => Api.rotateWebhookSecret(repoId, disable),
    onSuccess: (res) => {
      setSecret(res.enabled ? res.secret : null)
      notify(res.enabled ? 'Webhook 密钥已生成（仅显示一次）' : 'Webhook 已停用', 'success')
      qc.invalidateQueries({ queryKey: ['webhook', repoId] })
    },
    onError: notifyError,
  })

  const webhookUrl = `${window.location.origin}/api/webhooks/git/${repoId}`

  return (
    <div className="border-t border-border pt-3">
      <div className="mb-2 flex items-center gap-2 text-sm text-text">
        <span className="font-medium">Webhook 推送触发</span>
        <Badge variant={status?.enabled ? 'success' : 'neutral'}>
          {status?.enabled ? '已启用' : '未启用'}
        </Badge>
      </div>
      <p className="mb-2 break-all font-mono text-xs text-muted">{webhookUrl}</p>
      {secret && (
        <p className="mb-2 break-all rounded bg-surface px-2 py-1 font-mono text-xs text-text">
          密钥（GitHub Secret / GitLab Token，仅显示一次）: {secret}
        </p>
      )}
      {canEdit && (
        <div className="flex gap-2">
          <Button loading={rotate.isPending} onClick={() => rotate.mutate(false)}>
            {status?.enabled ? '轮换密钥' : '启用并生成密钥'}
          </Button>
          {status?.enabled && (
            <Button variant="danger" loading={rotate.isPending} onClick={() => rotate.mutate(true)}>
              停用
            </Button>
          )}
        </div>
      )}
    </div>
  )
}
