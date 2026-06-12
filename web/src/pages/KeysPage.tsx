import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Eye, Plus, Trash2 } from 'lucide-react'

import { Api } from '../api/endpoints'
import { ConfirmDialog } from '../components/ConfirmDialog'
import { Badge, Button, Card, EmptyState, Field, Input, Modal, PageHeader, Spinner, Textarea } from '../components/ui'
import { useRole } from '../context/RoleContext'
import { useToast } from '../context/ToastContext'
import { fmtTime } from '../labels'
import { Act } from '../rbac'
import type { SshKey } from '../types'

export function KeysPage() {
  const { can } = useRole()
  const qc = useQueryClient()
  const { notify, notifyError } = useToast()
  const { data: keys, isLoading } = useQuery({ queryKey: ['keys'], queryFn: Api.listKeys })

  const [formOpen, setFormOpen] = useState(false)
  const [del, setDel] = useState<SshKey | null>(null)
  const [revealed, setRevealed] = useState<{ name: string; privateKey: string } | null>(null)

  const invalidate = () => qc.invalidateQueries({ queryKey: ['keys'] })

  const reveal = useMutation({
    mutationFn: (id: string) => Api.revealKey(id),
    onSuccess: (res) => {
      setRevealed({ name: res.name, privateKey: res.privateKey })
      notify('已显示私钥明文（操作已记入审计）', 'warning')
    },
    onError: notifyError,
  })
  const remove = useMutation({
    mutationFn: (id: string) => Api.deleteKey(id),
    onSuccess: () => {
      setDel(null)
      invalidate()
    },
    onError: (e) => {
      setDel(null)
      notifyError(e)
    },
  })

  return (
    <div>
      <PageHeader
        title="密钥"
        subtitle="上传与管理用于服务器连接的 SSH 密钥（模拟）"
        actions={
          can(Act.KeyCreate) && (
            <Button variant="primary" onClick={() => setFormOpen(true)}>
              <Plus className="h-4 w-4" />
              新增密钥
            </Button>
          )
        }
      />

      {isLoading ? (
        <Spinner className="h-6 w-6" />
      ) : !keys || keys.length === 0 ? (
        <EmptyState title="暂无密钥" hint="点击右上角新增密钥" />
      ) : (
        <Card>
          <table className="w-full text-sm">
            <thead>
              <tr className="border-b border-border text-left text-xs text-muted">
                <th className="px-4 py-2.5 font-medium">名称</th>
                <th className="px-4 py-2.5 font-medium">指纹</th>
                <th className="px-4 py-2.5 font-medium">公钥</th>
                <th className="px-4 py-2.5 font-medium">私钥</th>
                <th className="px-4 py-2.5 font-medium">创建时间</th>
                <th className="px-4 py-2.5 font-medium text-right">操作</th>
              </tr>
            </thead>
            <tbody>
              {keys.map((k) => (
                <tr key={k.id} className="border-b border-border last:border-0">
                  <td className="px-4 py-2.5 font-medium text-text">{k.name}</td>
                  <td className="max-w-[220px] truncate px-4 py-2.5 font-mono text-xs text-muted" title={k.fingerprint}>
                    {k.fingerprint}
                  </td>
                  <td className="max-w-[220px] truncate px-4 py-2.5 font-mono text-xs text-muted" title={k.publicKey}>
                    {k.publicKey || '-'}
                  </td>
                  <td className="px-4 py-2.5">
                    <div className="flex items-center gap-2">
                      <span className="font-mono text-xs text-muted">******</span>
                      {can(Act.KeyReveal) && (
                        <Button
                          variant="ghost"
                          loading={reveal.isPending && reveal.variables === k.id}
                          onClick={() => reveal.mutate(k.id)}
                        >
                          <Eye className="h-3.5 w-3.5" />
                          查看明文
                        </Button>
                      )}
                    </div>
                  </td>
                  <td className="px-4 py-2.5 text-xs text-muted">{fmtTime(k.createdAt)}</td>
                  <td className="px-4 py-2.5">
                    <div className="flex justify-end gap-1">
                      {can(Act.KeyDelete) && (
                        <Button variant="ghost" onClick={() => setDel(k)}>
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

      {formOpen && (
        <KeyFormModal
          onClose={() => setFormOpen(false)}
          onSaved={() => {
            setFormOpen(false)
            invalidate()
          }}
        />
      )}
      {revealed && (
        <Modal
          title={`私钥明文 · ${revealed.name}`}
          onClose={() => setRevealed(null)}
          footer={<Button onClick={() => setRevealed(null)}>关闭</Button>}
          wide
        >
          <div className="space-y-2">
            <Badge variant="warning">明文已显示，本次查看已记入审计日志</Badge>
            <Textarea readOnly rows={8} value={revealed.privateKey} className="w-full" />
          </div>
        </Modal>
      )}
      {del && (
        <ConfirmDialog
          title="删除密钥"
          message={`确认删除密钥 ${del.name}？仍被服务器绑定的密钥将无法删除。`}
          danger
          confirmLabel="删除"
          onConfirm={() => remove.mutate(del.id)}
          onClose={() => setDel(null)}
        />
      )}
    </div>
  )
}

function KeyFormModal({ onClose, onSaved }: { onClose: () => void; onSaved: () => void }) {
  const { notifyError } = useToast()
  const [name, setName] = useState('')
  const [privateKey, setPrivateKey] = useState('')
  const [publicKey, setPublicKey] = useState('')

  const save = useMutation({
    mutationFn: () => Api.createKey({ name, privateKey, publicKey: publicKey || undefined }),
    onSuccess: onSaved,
    onError: notifyError,
  })

  return (
    <Modal
      title="新增密钥"
      onClose={onClose}
      wide
      footer={
        <>
          <Button onClick={onClose}>取消</Button>
          <Button
            variant="primary"
            disabled={!name || !privateKey}
            loading={save.isPending}
            onClick={() => save.mutate()}
          >
            上传
          </Button>
        </>
      }
    >
      <div className="space-y-3">
        <Field label="名称">
          <Input value={name} onChange={(e) => setName(e.target.value)} placeholder="deploy-bot" />
        </Field>
        <Field label="私钥">
          <Textarea
            rows={7}
            value={privateKey}
            onChange={(e) => setPrivateKey(e.target.value)}
            placeholder={'-----BEGIN OPENSSH PRIVATE KEY-----\n...\n-----END OPENSSH PRIVATE KEY-----'}
          />
        </Field>
        <Field label="公钥（可选，留空将自动派生）">
          <Textarea
            rows={2}
            value={publicKey}
            onChange={(e) => setPublicKey(e.target.value)}
            placeholder="ssh-ed25519 AAAA..."
          />
        </Field>
        <p className="text-xs text-muted">私钥上传后默认脱敏显示为 ******，查看明文需相应权限并记入审计。</p>
      </div>
    </Modal>
  )
}
