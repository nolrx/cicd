import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Plus, Trash2, UserCog } from 'lucide-react'

import { Api } from '../api/endpoints'
import { ConfirmDialog } from '../components/ConfirmDialog'
import {
  Badge,
  Button,
  Card,
  EmptyState,
  Field,
  Input,
  Modal,
  PageHeader,
  Select,
  Spinner,
} from '../components/ui'
import { useAuth } from '../context/AuthContext'
import { useToast } from '../context/ToastContext'
import { fmtTime, roleLabel } from '../labels'
import type { Role, User } from '../types'

const emptyForm = { username: '', password: '', role: 'viewer' as Role }

export function UsersPage() {
  const { user: me } = useAuth()
  const qc = useQueryClient()
  const { notify, notifyError } = useToast()
  const { data: users, isLoading } = useQuery({ queryKey: ['users'], queryFn: Api.listUsers })

  const [formOpen, setFormOpen] = useState(false)
  const [form, setForm] = useState(emptyForm)
  const [edit, setEdit] = useState<User | null>(null)
  const [editRole, setEditRole] = useState<Role>('viewer')
  const [editActive, setEditActive] = useState(true)
  const [editPassword, setEditPassword] = useState('')
  const [del, setDel] = useState<User | null>(null)

  const invalidate = () => qc.invalidateQueries({ queryKey: ['users'] })

  const create = useMutation({
    mutationFn: () => Api.createUser(form),
    onSuccess: () => {
      setFormOpen(false)
      setForm(emptyForm)
      notify('用户已创建')
      invalidate()
    },
    onError: notifyError,
  })
  const update = useMutation({
    mutationFn: () =>
      Api.updateUser(edit!.id, {
        role: editRole,
        isActive: editActive,
        ...(editPassword ? { password: editPassword } : {}),
      }),
    onSuccess: () => {
      setEdit(null)
      notify('用户已更新')
      invalidate()
    },
    onError: notifyError,
  })
  const remove = useMutation({
    mutationFn: (id: string) => Api.deleteUser(id),
    onSuccess: () => {
      setDel(null)
      notify('用户已删除')
      invalidate()
    },
    onError: (e) => {
      setDel(null)
      notifyError(e)
    },
  })

  const openEdit = (u: User) => {
    setEdit(u)
    setEditRole(u.role)
    setEditActive(u.isActive)
    setEditPassword('')
  }

  return (
    <div>
      <PageHeader
        title="用户管理"
        subtitle="账号、角色与启用状态（仅管理员可见）"
        actions={
          <Button variant="primary" onClick={() => setFormOpen(true)}>
            <Plus className="h-4 w-4" />
            新增用户
          </Button>
        }
      />

      {isLoading ? (
        <Spinner className="h-6 w-6" />
      ) : !users || users.length === 0 ? (
        <EmptyState title="暂无用户" />
      ) : (
        <Card>
          <table className="w-full text-sm">
            <thead>
              <tr className="border-b border-border text-left text-xs text-muted">
                <th className="px-4 py-2.5 font-medium">用户名</th>
                <th className="px-4 py-2.5 font-medium">角色</th>
                <th className="px-4 py-2.5 font-medium">状态</th>
                <th className="px-4 py-2.5 font-medium">最近登录</th>
                <th className="px-4 py-2.5 font-medium text-right">操作</th>
              </tr>
            </thead>
            <tbody>
              {users.map((u) => (
                <tr key={u.id} className="border-b border-border last:border-0">
                  <td className="px-4 py-2.5 font-medium">
                    {u.username}
                    {u.id === me?.id && <span className="ml-2 text-xs text-muted">（当前账号）</span>}
                  </td>
                  <td className="px-4 py-2.5">
                    <Badge variant={u.role === 'admin' ? 'danger' : u.role === 'operator' ? 'warning' : 'neutral'}>
                      {roleLabel[u.role] ?? u.role}
                    </Badge>
                  </td>
                  <td className="px-4 py-2.5">
                    <Badge variant={u.isActive ? 'success' : 'neutral'}>{u.isActive ? '启用' : '停用'}</Badge>
                  </td>
                  <td className="px-4 py-2.5 text-muted">{u.lastLoginAt ? fmtTime(u.lastLoginAt) : '—'}</td>
                  <td className="px-4 py-2.5 text-right">
                    <div className="flex justify-end gap-2">
                      <Button onClick={() => openEdit(u)}>
                        <UserCog className="h-4 w-4" />
                        编辑
                      </Button>
                      {u.id !== me?.id && (
                        <Button variant="danger" onClick={() => setDel(u)}>
                          <Trash2 className="h-4 w-4" />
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
      <Modal onClose={() => setFormOpen(false)} title="新增用户">
        <div className="space-y-4">
          <Field label="用户名">
            <Input value={form.username} onChange={(e) => setForm({ ...form, username: e.target.value })} />
          </Field>
          <Field label="初始密码（至少 8 位）">
            <Input
              type="password"
              value={form.password}
              onChange={(e) => setForm({ ...form, password: e.target.value })}
            />
          </Field>
          <Field label="角色">
            <Select value={form.role} onChange={(e) => setForm({ ...form, role: e.target.value as Role })}>
              <option value="admin">{roleLabel.admin}</option>
              <option value="operator">{roleLabel.operator}</option>
              <option value="viewer">{roleLabel.viewer}</option>
            </Select>
          </Field>
          <div className="flex justify-end gap-2">
            <Button onClick={() => setFormOpen(false)}>取消</Button>
            <Button
              variant="primary"
              disabled={!form.username || form.password.length < 8 || create.isPending}
              onClick={() => create.mutate()}
            >
              创建
            </Button>
          </div>
        </div>
      </Modal>
      )}

      {edit && (
      <Modal onClose={() => setEdit(null)} title={`编辑用户：${edit.username}`}>
        <div className="space-y-4">
          <Field label="角色">
            <Select value={editRole} onChange={(e) => setEditRole(e.target.value as Role)}>
              <option value="admin">{roleLabel.admin}</option>
              <option value="operator">{roleLabel.operator}</option>
              <option value="viewer">{roleLabel.viewer}</option>
            </Select>
          </Field>
          <Field label="状态">
            <Select
              value={editActive ? '1' : '0'}
              onChange={(e) => setEditActive(e.target.value === '1')}
            >
              <option value="1">启用</option>
              <option value="0">停用</option>
            </Select>
          </Field>
          <Field label="重置密码（留空则不修改）">
            <Input type="password" value={editPassword} onChange={(e) => setEditPassword(e.target.value)} />
          </Field>
          <div className="flex justify-end gap-2">
            <Button onClick={() => setEdit(null)}>取消</Button>
            <Button
              variant="primary"
              disabled={update.isPending || (editPassword !== '' && editPassword.length < 8)}
              onClick={() => update.mutate()}
            >
              保存
            </Button>
          </div>
        </div>
      </Modal>
      )}

      {del && (
        <ConfirmDialog
          title="删除用户"
          message={`确定删除用户 ${del.username}？其所有会话将立即失效。`}
          danger
          onClose={() => setDel(null)}
          onConfirm={() => remove.mutate(del.id)}
        />
      )}
    </div>
  )
}
