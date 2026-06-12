import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { FolderTree, Plug, Plus, Trash2 } from 'lucide-react'

import { Api, type ServerInput } from '../api/endpoints'
import { ConfirmDialog } from '../components/ConfirmDialog'
import { Badge, Button, Card, EmptyState, Field, Input, Modal, PageHeader, Select, Spinner } from '../components/ui'
import { useRole } from '../context/RoleContext'
import { useToast } from '../context/ToastContext'
import {
  dirStatusLabel,
  dirStatusVariant,
  envLabel,
  envVariant,
  fmtTime,
  serverStatusLabel,
  serverStatusVariant,
} from '../labels'
import { Act } from '../rbac'
import type { ResourceDir, Server } from '../types'

const emptyForm: ServerInput = {
  name: '',
  host: '',
  port: 22,
  environment: 'dev',
  tags: [],
  driver: 'mock',
  username: 'deploy',
  mockOutcome: 'success',
  mockLatencyMs: 400,
  sshKeyId: '',
}

export function ServersPage() {
  const { can } = useRole()
  const qc = useQueryClient()
  const { notifyError } = useToast()
  const { data: servers, isLoading } = useQuery({ queryKey: ['servers'], queryFn: Api.listServers })
  const { data: keys } = useQuery({ queryKey: ['keys'], queryFn: Api.listKeys })
  const keyName = (id: string) => keys?.find((k) => k.id === id)?.name

  const [form, setForm] = useState<{ open: boolean; edit?: Server }>({ open: false })
  const [dirsFor, setDirsFor] = useState<Server | null>(null)
  const [del, setDel] = useState<Server | null>(null)

  const invalidate = () => qc.invalidateQueries({ queryKey: ['servers'] })

  const test = useMutation({
    mutationFn: (id: string) => Api.testServer(id),
    onSuccess: invalidate,
    onError: notifyError,
  })
  const remove = useMutation({
    mutationFn: (id: string) => Api.deleteServer(id),
    onSuccess: () => {
      setDel(null)
      invalidate()
    },
    onError: notifyError,
  })

  return (
    <div>
      <PageHeader
        title="服务器"
        subtitle="管理目标服务器、连接测试与资源目录"
        actions={
          can(Act.ServerCreate) && (
            <Button variant="primary" onClick={() => setForm({ open: true })}>
              <Plus className="h-4 w-4" />
              新增服务器
            </Button>
          )
        }
      />

      {isLoading ? (
        <Spinner className="h-6 w-6" />
      ) : !servers || servers.length === 0 ? (
        <EmptyState title="暂无服务器" hint="点击右上角新增服务器" />
      ) : (
        <Card>
          <table className="w-full text-sm">
            <thead>
              <tr className="border-b border-border text-left text-xs text-muted">
                <th className="px-4 py-2.5 font-medium">名称</th>
                <th className="px-4 py-2.5 font-medium">地址</th>
                <th className="px-4 py-2.5 font-medium">环境</th>
                <th className="px-4 py-2.5 font-medium">密钥</th>
                <th className="px-4 py-2.5 font-medium">状态</th>
                <th className="px-4 py-2.5 font-medium">最近检查</th>
                <th className="px-4 py-2.5 font-medium text-right">操作</th>
              </tr>
            </thead>
            <tbody>
              {servers.map((s) => (
                <tr key={s.id} className="border-b border-border last:border-0">
                  <td className="px-4 py-2.5">
                    <div className="font-medium text-text">{s.name}</div>
                    <div className="flex gap-1 pt-0.5">
                      {s.tags.map((t) => (
                        <span key={t} className="text-xs text-muted">
                          #{t}
                        </span>
                      ))}
                    </div>
                  </td>
                  <td className="px-4 py-2.5 font-mono text-xs text-muted">
                    {s.host}:{s.port}
                  </td>
                  <td className="px-4 py-2.5">
                    <div className="flex items-center gap-1.5">
                      <Badge variant={envVariant[s.environment]}>{envLabel[s.environment]}</Badge>
                      <Badge variant={s.driver === 'ssh' ? 'info' : 'neutral'}>
                        {s.driver === 'ssh' ? 'SSH' : '模拟'}
                      </Badge>
                    </div>
                  </td>
                  <td className="px-4 py-2.5 text-xs text-muted">
                    {s.sshKeyId ? keyName(s.sshKeyId) ?? '已绑定' : '-'}
                  </td>
                  <td className="px-4 py-2.5">
                    <Badge variant={serverStatusVariant[s.status]}>{serverStatusLabel[s.status]}</Badge>
                    {s.lastError && <div className="pt-0.5 text-xs text-danger">{s.lastError}</div>}
                  </td>
                  <td className="px-4 py-2.5 text-xs text-muted">{fmtTime(s.lastCheckedAt)}</td>
                  <td className="px-4 py-2.5">
                    <div className="flex justify-end gap-1">
                      {can(Act.ServerTest) && (
                        <Button
                          loading={test.isPending && test.variables === s.id}
                          onClick={() => test.mutate(s.id)}
                        >
                          <Plug className="h-3.5 w-3.5" />
                          测试连接
                        </Button>
                      )}
                      <Button onClick={() => setDirsFor(s)}>
                        <FolderTree className="h-3.5 w-3.5" />
                        目录
                      </Button>
                      {can(Act.ServerUpdate) && (
                        <Button onClick={() => setForm({ open: true, edit: s })}>编辑</Button>
                      )}
                      {can(Act.ServerDelete) && (
                        <Button variant="ghost" onClick={() => setDel(s)}>
                          <Trash2 className="h-3.5 w-3.5 text-danger" />
                        </Button>
                      )}
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </Card>
      )}

      {form.open && (
        <ServerFormModal
          edit={form.edit}
          onClose={() => setForm({ open: false })}
          onSaved={() => {
            setForm({ open: false })
            invalidate()
          }}
        />
      )}
      {dirsFor && <DirsModal server={dirsFor} onClose={() => setDirsFor(null)} />}
      {del && (
        <ConfirmDialog
          title="删除服务器"
          message={`确认删除服务器 ${del.name}？该操作不可恢复。`}
          danger
          confirmLabel="删除"
          onConfirm={() => remove.mutate(del.id)}
          onClose={() => setDel(null)}
        />
      )}
    </div>
  )
}

function ServerFormModal({
  edit,
  onClose,
  onSaved,
}: {
  edit?: Server
  onClose: () => void
  onSaved: () => void
}) {
  const { notifyError } = useToast()
  const { data: keys } = useQuery({ queryKey: ['keys'], queryFn: Api.listKeys })
  const [f, setF] = useState<ServerInput>(
    edit
      ? {
          name: edit.name,
          host: edit.host,
          port: edit.port,
          environment: edit.environment,
          tags: edit.tags,
          driver: edit.driver,
          username: edit.username,
          mockOutcome: edit.mockOutcome,
          mockLatencyMs: edit.mockLatencyMs,
          sshKeyId: edit.sshKeyId,
        }
      : emptyForm,
  )
  const [tagsText, setTagsText] = useState(edit ? edit.tags.join(', ') : '')

  const save = useMutation({
    mutationFn: (body: ServerInput) =>
      edit ? Api.updateServer(edit.id, body) : Api.createServer(body),
    onSuccess: onSaved,
    onError: notifyError,
  })

  const submit = () => {
    const tags = tagsText
      .split(',')
      .map((t) => t.trim())
      .filter(Boolean)
    save.mutate({ ...f, tags, port: Number(f.port), mockLatencyMs: Number(f.mockLatencyMs) })
  }

  return (
    <Modal
      title={edit ? '编辑服务器' : '新增服务器'}
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>取消</Button>
          <Button variant="primary" loading={save.isPending} onClick={submit}>
            保存
          </Button>
        </>
      }
    >
      <div className="grid grid-cols-2 gap-3">
        <Field label="名称">
          <Input value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} />
        </Field>
        <Field label="主机">
          <Input value={f.host} onChange={(e) => setF({ ...f, host: e.target.value })} />
        </Field>
        <Field label="端口">
          <Input
            type="number"
            value={f.port}
            onChange={(e) => setF({ ...f, port: Number(e.target.value) })}
          />
        </Field>
        <Field label="环境">
          <Select
            className="w-full"
            value={f.environment}
            onChange={(e) => setF({ ...f, environment: e.target.value })}
          >
            <option value="dev">开发</option>
            <option value="staging">预发</option>
            <option value="prod">生产</option>
          </Select>
        </Field>
        <Field label="连接方式">
          <Select
            className="w-full"
            value={f.driver}
            onChange={(e) => setF({ ...f, driver: e.target.value })}
          >
            <option value="mock">模拟（演示）</option>
            <option value="ssh">SSH（真实连接）</option>
          </Select>
        </Field>
        <Field label="SSH 用户名">
          <Input
            value={f.username}
            onChange={(e) => setF({ ...f, username: e.target.value })}
            placeholder="deploy"
          />
        </Field>
        {f.driver === 'mock' && (
          <>
            <Field label="模拟连接结果">
              <Select
                className="w-full"
                value={f.mockOutcome}
                onChange={(e) => setF({ ...f, mockOutcome: e.target.value })}
              >
                <option value="success">成功</option>
                <option value="timeout">SSH 超时</option>
                <option value="refused">连接拒绝</option>
                <option value="auth_failed">认证失败</option>
              </Select>
            </Field>
            <Field label="模拟延迟 (ms)">
              <Input
                type="number"
                value={f.mockLatencyMs}
                onChange={(e) => setF({ ...f, mockLatencyMs: Number(e.target.value) })}
              />
            </Field>
          </>
        )}
        <Field label={f.driver === 'ssh' ? 'SSH 密钥（必选）' : 'SSH 密钥'}>
          <Select
            className="w-full"
            value={f.sshKeyId}
            onChange={(e) => setF({ ...f, sshKeyId: e.target.value })}
          >
            <option value="">不使用密钥</option>
            {keys?.map((k) => (
              <option key={k.id} value={k.id}>
                {k.name}
              </option>
            ))}
          </Select>
        </Field>
        <div className="col-span-2">
          <Field label="标签 (逗号分隔)">
            <Input value={tagsText} onChange={(e) => setTagsText(e.target.value)} placeholder="web, prod" />
          </Field>
        </div>
      </div>
    </Modal>
  )
}

function DirsModal({ server, onClose }: { server: Server; onClose: () => void }) {
  const { can } = useRole()
  const qc = useQueryClient()
  const { notifyError } = useToast()
  const { data: dirs } = useQuery({
    queryKey: ['dirs', server.id],
    queryFn: () => Api.listDirs(server.id),
  })
  const [relPath, setRelPath] = useState('')
  const [purpose, setPurpose] = useState('generic')

  const invalidate = () => qc.invalidateQueries({ queryKey: ['dirs', server.id] })
  const add = useMutation({
    mutationFn: () => Api.createDir(server.id, { relPath, purpose }),
    onSuccess: () => {
      setRelPath('')
      invalidate()
    },
    onError: notifyError,
  })
  const check = useMutation({
    mutationFn: (d: ResourceDir) => Api.checkDir(server.id, d.id),
    onSuccess: invalidate,
    onError: notifyError,
  })
  const create = useMutation({
    mutationFn: (d: ResourceDir) => Api.createDirOnDisk(server.id, d.id),
    onSuccess: invalidate,
    onError: notifyError,
  })

  return (
    <Modal title={`资源目录 · ${server.name}`} onClose={onClose} wide>
      <div className="space-y-3">
        {dirs && dirs.length > 0 ? (
          <table className="w-full text-sm">
            <thead>
              <tr className="border-b border-border text-left text-xs text-muted">
                <th className="py-2 font-medium">路径</th>
                <th className="py-2 font-medium">用途</th>
                <th className="py-2 font-medium">状态</th>
                <th className="py-2 font-medium text-right">操作</th>
              </tr>
            </thead>
            <tbody>
              {dirs.map((d) => (
                <tr key={d.id} className="border-b border-border last:border-0">
                  <td className="py-2 font-mono text-xs text-text">{d.relPath}</td>
                  <td className="py-2 text-xs text-muted">{d.purpose}</td>
                  <td className="py-2">
                    <Badge variant={dirStatusVariant[d.status]}>{dirStatusLabel[d.status]}</Badge>
                    {d.lastError && <div className="text-xs text-danger">{d.lastError}</div>}
                  </td>
                  <td className="py-2">
                    <div className="flex justify-end gap-1">
                      <Button onClick={() => check.mutate(d)}>检查</Button>
                      {can(Act.DirCreate) && (
                        <Button variant="primary" onClick={() => create.mutate(d)}>
                          创建
                        </Button>
                      )}
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        ) : (
          <p className="text-sm text-muted">暂无目录，请在下方添加。</p>
        )}

        {can(Act.DirCreate) && (
          <div className="flex items-end gap-2 border-t border-border pt-3">
            <div className="flex-1">
              <Field label="新目录路径">
                <Input
                  value={relPath}
                  onChange={(e) => setRelPath(e.target.value)}
                  placeholder="releases / logs / backups"
                />
              </Field>
            </div>
            <Select value={purpose} onChange={(e) => setPurpose(e.target.value)}>
              <option value="generic">通用</option>
              <option value="releases">发布</option>
              <option value="logs">日志</option>
              <option value="config">配置</option>
              <option value="current">当前</option>
            </Select>
            <Button variant="primary" disabled={!relPath} loading={add.isPending} onClick={() => add.mutate()}>
              添加
            </Button>
          </div>
        )}
      </div>
    </Modal>
  )
}
