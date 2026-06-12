import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from 'react-router-dom'
import { Plus } from 'lucide-react'

import { Api } from '../api/endpoints'
import { Badge, Button, Card, EmptyState, Field, Input, Modal, PageHeader, Spinner } from '../components/ui'
import { useRole } from '../context/RoleContext'
import { useToast } from '../context/ToastContext'
import { projectTypeLabel, scanStatusLabel, scanStatusVariant } from '../labels'
import { Act } from '../rbac'

export function ReposPage() {
  const { can } = useRole()
  const navigate = useNavigate()
  const { data: repos, isLoading } = useQuery({ queryKey: ['repos'], queryFn: Api.listRepos })
  const [adding, setAdding] = useState(false)

  return (
    <div>
      <PageHeader
        title="仓库 / 项目"
        subtitle="代码仓库扫描、发布与自动更新"
        actions={
          can(Act.RepoCreate) && (
            <Button variant="primary" onClick={() => setAdding(true)}>
              <Plus className="h-4 w-4" />
              添加仓库
            </Button>
          )
        }
      />
      {isLoading ? (
        <Spinner className="h-6 w-6" />
      ) : !repos || repos.length === 0 ? (
        <EmptyState title="暂无仓库" hint="添加一个 Git 仓库后即可扫描与发布" />
      ) : (
        <div className="grid gap-3 md:grid-cols-2 lg:grid-cols-3">
          {repos.map((r) => (
            <Card key={r.id} className="cursor-pointer p-4 transition-colors hover:border-primary">
              <div onClick={() => navigate(`/repos/${r.id}`)}>
                <div className="flex items-center justify-between">
                  <span className="font-medium text-text">{r.name}</span>
                  <Badge variant={scanStatusVariant[r.scanStatus]}>{scanStatusLabel[r.scanStatus]}</Badge>
                </div>
                <div className="mt-1 truncate font-mono text-xs text-muted">{r.url}</div>
                <div className="mt-3 flex items-center gap-2 text-xs">
                  <Badge variant="info">{projectTypeLabel[r.projectType]}</Badge>
                  <span className="text-muted">分支 {r.defaultBranch}</span>
                  {r.currentVersion && (
                    <span className="font-mono text-muted">@ {r.currentVersion}</span>
                  )}
                </div>
              </div>
            </Card>
          ))}
        </div>
      )}
      {adding && <AddRepoModal onClose={() => setAdding(false)} />}
    </div>
  )
}

function AddRepoModal({ onClose }: { onClose: () => void }) {
  const qc = useQueryClient()
  const { notifyError } = useToast()
  const [url, setUrl] = useState('')
  const [name, setName] = useState('')
  const [fixturePath, setFixturePath] = useState('')

  const add = useMutation({
    mutationFn: () => Api.createRepo({ url, name, fixturePath }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['repos'] })
      onClose()
    },
    onError: notifyError,
  })

  return (
    <Modal
      title="添加 Git 仓库"
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>取消</Button>
          <Button variant="primary" disabled={!url} loading={add.isPending} onClick={() => add.mutate()}>
            添加
          </Button>
        </>
      }
    >
      <div className="space-y-3">
        <Field label="仓库地址 (URL)">
          <Input value={url} onChange={(e) => setUrl(e.target.value)} placeholder="git@github.com:acme/shop-web.git" />
        </Field>
        <Field label="名称 (可选)">
          <Input value={name} onChange={(e) => setName(e.target.value)} placeholder="留空则从 URL 推断" />
        </Field>
        <Field label="本地 fixture 目录 (可选)">
          <Input
            value={fixturePath}
            onChange={(e) => setFixturePath(e.target.value)}
            placeholder="shop-web / billing-svc / edge-proxy / infra-config"
          />
        </Field>
        <p className="text-xs text-muted">
          扫描会读取 data/fixtures 下对应目录。可用示例：shop-web、billing-svc、edge-proxy、infra-config。
        </p>
      </div>
    </Modal>
  )
}
