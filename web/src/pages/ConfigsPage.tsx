import { useEffect, useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { diffLines } from 'diff'
import { Eye, RotateCcw, Save, ScanSearch } from 'lucide-react'

import { Api, type ConfigVersionView } from '../api/endpoints'
import { Badge, Button, Card, EmptyState, PageHeader, Select, Spinner, Textarea } from '../components/ui'
import { useRole } from '../context/RoleContext'
import { useToast } from '../context/ToastContext'
import { fmtTime } from '../labels'
import { Act } from '../rbac'

export function ConfigsPage() {
  const { can } = useRole()
  const qc = useQueryClient()
  const { notify, notifyError } = useToast()
  const { data: servers } = useQuery({ queryKey: ['servers'], queryFn: Api.listServers })
  const [serverId, setServerId] = useState('')
  const [selected, setSelected] = useState<string | null>(null)

  useEffect(() => {
    if (!serverId && servers && servers.length > 0) setServerId(servers[0].id)
  }, [servers, serverId])

  const { data: files } = useQuery({
    queryKey: ['configs', serverId],
    queryFn: () => Api.listConfigs(serverId),
    enabled: !!serverId,
  })

  const scan = useMutation({
    mutationFn: () => Api.scanConfigs(serverId),
    onSuccess: () => {
      notify('配置扫描完成', 'success')
      qc.invalidateQueries({ queryKey: ['configs', serverId] })
    },
    onError: notifyError,
  })

  return (
    <div>
      <PageHeader
        title="配置管理"
        subtitle="扫描资源目录下的 YAML / ENV 配置，编辑、版本与回滚"
        actions={
          <div className="flex items-center gap-2">
            <Select value={serverId} onChange={(e) => setServerId(e.target.value)}>
              {servers?.map((s) => (
                <option key={s.id} value={s.id}>
                  {s.name}
                </option>
              ))}
            </Select>
            {can(Act.ConfigEdit) && (
              <Button variant="primary" loading={scan.isPending} onClick={() => scan.mutate()} disabled={!serverId}>
                <ScanSearch className="h-4 w-4" />
                扫描配置
              </Button>
            )}
          </div>
        }
      />

      <div className="grid gap-4 lg:grid-cols-[260px_1fr]">
        <Card className="p-2">
          {files && files.length > 0 ? (
            <div className="space-y-0.5">
              {files.map((f) => (
                <button
                  key={f.id}
                  onClick={() => setSelected(f.id)}
                  className={`flex w-full items-center justify-between rounded-md px-3 py-2 text-left text-sm cursor-pointer ${
                    selected === f.id ? 'bg-primary/15 text-primary' : 'text-text hover:bg-panel-2'
                  }`}
                >
                  <span className="truncate font-mono text-xs">{f.relPath}</span>
                  <Badge variant="neutral">{f.format}</Badge>
                </button>
              ))}
            </div>
          ) : (
            <p className="p-3 text-xs text-muted">暂无配置，点击「扫描配置」。</p>
          )}
        </Card>

        {selected ? (
          <ConfigEditor configId={selected} />
        ) : (
          <EmptyState title="请选择一个配置文件" />
        )}
      </div>
    </div>
  )
}

function ConfigEditor({ configId }: { configId: string }) {
  const { can } = useRole()
  const qc = useQueryClient()
  const { notify, notifyError } = useToast()
  const { data, isLoading } = useQuery({ queryKey: ['config', configId], queryFn: () => Api.getConfig(configId) })
  const { data: versions } = useQuery({
    queryKey: ['config-versions', configId],
    queryFn: () => Api.listConfigVersions(configId),
  })

  const [content, setContent] = useState('')
  const [revealed, setRevealed] = useState(false)
  const [diffPair, setDiffPair] = useState<{ from?: string; to?: string }>({})

  useEffect(() => {
    setContent(data?.version?.content ?? '')
    setRevealed(false)
  }, [data?.version?.id])

  const reveal = useMutation({
    mutationFn: () => Api.revealConfig(configId),
    onSuccess: (res) => {
      setContent(res.version.content)
      setRevealed(true)
      notify('已显示明文（操作已记入审计）', 'warning')
    },
    onError: notifyError,
  })

  const save = useMutation({
    mutationFn: () => Api.saveConfigVersion(configId, { content, comment: '编辑保存' }),
    onSuccess: () => {
      notify('已保存新版本', 'success')
      qc.invalidateQueries({ queryKey: ['config', configId] })
      qc.invalidateQueries({ queryKey: ['config-versions', configId] })
    },
    onError: notifyError,
  })

  const rollback = useMutation({
    mutationFn: (versionId: string) => Api.rollbackConfig(configId, versionId),
    onSuccess: () => {
      notify('已回滚到所选版本', 'success')
      qc.invalidateQueries({ queryKey: ['config', configId] })
      qc.invalidateQueries({ queryKey: ['config-versions', configId] })
    },
    onError: notifyError,
  })

  const diff = useMemo(() => {
    if (!diffPair.from || !diffPair.to || !versions) return null
    const a = versions.find((v) => v.id === diffPair.from)
    const b = versions.find((v) => v.id === diffPair.to)
    if (!a || !b) return null
    return diffLines(a.content, b.content)
  }, [diffPair, versions])

  if (isLoading || !data) return <Spinner className="h-6 w-6" />

  return (
    <div className="space-y-4">
      <Card className="p-4">
        <div className="mb-2 flex items-center justify-between">
          <div className="font-mono text-sm text-text">{data.file.relPath}</div>
          <div className="flex gap-2">
            {can(Act.ConfigReveal) && !revealed && (
              <Button onClick={() => reveal.mutate()}>
                <Eye className="h-3.5 w-3.5" />
                查看明文
              </Button>
            )}
            {revealed && <Badge variant="warning">明文已显示</Badge>}
            {can(Act.ConfigEdit) && (
              <Button variant="primary" loading={save.isPending} onClick={() => save.mutate()}>
                <Save className="h-3.5 w-3.5" />
                保存版本
              </Button>
            )}
          </div>
        </div>
        <Textarea
          rows={14}
          value={content}
          onChange={(e) => setContent(e.target.value)}
          readOnly={!can(Act.ConfigEdit)}
          spellCheck={false}
        />
        {!revealed && (
          <p className="mt-1 text-xs text-muted">敏感字段已脱敏为 ****** ，保存时按原文写回。</p>
        )}
      </Card>

      <Card className="p-4">
        <h3 className="mb-2 text-sm font-semibold text-text">版本历史</h3>
        <table className="w-full text-sm">
          <thead>
            <tr className="border-b border-border text-left text-xs text-muted">
              <th className="py-2 font-medium">版本</th>
              <th className="py-2 font-medium">作者</th>
              <th className="py-2 font-medium">说明</th>
              <th className="py-2 font-medium">时间</th>
              <th className="py-2 font-medium text-right">操作</th>
            </tr>
          </thead>
          <tbody>
            {versions?.map((v: ConfigVersionView) => (
              <tr key={v.id} className="border-b border-border last:border-0">
                <td className="py-2 font-mono text-text">v{v.versionNo}</td>
                <td className="py-2 text-xs text-muted">{v.authorRole}</td>
                <td className="py-2 text-xs text-muted">{v.comment}</td>
                <td className="py-2 text-xs text-muted">{fmtTime(v.createdAt)}</td>
                <td className="py-2">
                  <div className="flex justify-end gap-1">
                    <Button onClick={() => setDiffPair((p) => ({ from: v.id, to: p.to ?? v.id }))}>
                      左
                    </Button>
                    <Button onClick={() => setDiffPair((p) => ({ from: p.from ?? v.id, to: v.id }))}>
                      右
                    </Button>
                    {can(Act.ConfigRollback) && (
                      <Button variant="ghost" onClick={() => rollback.mutate(v.id)}>
                        <RotateCcw className="h-3.5 w-3.5" />
                        回滚
                      </Button>
                    )}
                  </div>
                </td>
              </tr>
            ))}
          </tbody>
        </table>

        {diff && (
          <div className="mt-3 max-h-72 overflow-y-auto rounded-lg border border-border bg-bg p-3 font-mono text-xs">
            {diff.map((part, i) => (
              <div
                key={i}
                className={
                  part.added ? 'text-success' : part.removed ? 'text-danger' : 'text-muted'
                }
              >
                {part.value
                  .replace(/\n$/, '')
                  .split('\n')
                  .map((line, j) => (
                    <div key={j} className="whitespace-pre-wrap">
                      {part.added ? '+ ' : part.removed ? '- ' : '  '}
                      {line}
                    </div>
                  ))}
              </div>
            ))}
          </div>
        )}
      </Card>
    </div>
  )
}
