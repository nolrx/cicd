import { useState, type FormEvent } from 'react'
import { Rocket } from 'lucide-react'

import { ApiError } from '../api/http'
import { useAuth } from '../context/AuthContext'
import { Button, Card, Input } from '../components/ui'

export function LoginPage() {
  const { login } = useAuth()
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (!username || !password || busy) return
    setBusy(true)
    setError('')
    try {
      await login(username, password)
    } catch (err) {
      if (err instanceof ApiError) {
        setError(err.status === 429 ? '尝试次数过多，请稍后再试' : '用户名或密码错误')
      } else {
        setError('登录失败，请检查网络后重试')
      }
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="flex h-screen items-center justify-center bg-bg text-text">
      <Card className="w-96 p-8">
        <div className="mb-6 flex items-center gap-3">
          <div className="flex h-10 w-10 items-center justify-center rounded-lg bg-primary text-primary-fg">
            <Rocket className="h-6 w-6" />
          </div>
          <div>
            <div className="text-base font-semibold">CICD 控制台</div>
            <div className="text-xs text-muted">请登录以继续</div>
          </div>
        </div>
        <form onSubmit={submit} className="space-y-4">
          <div>
            <label className="mb-1 block text-xs text-muted">用户名</label>
            <Input
              value={username}
              onChange={(e) => setUsername(e.target.value)}
              autoComplete="username"
              autoFocus
            />
          </div>
          <div>
            <label className="mb-1 block text-xs text-muted">密码</label>
            <Input
              type="password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              autoComplete="current-password"
            />
          </div>
          {error && <div className="text-sm text-red-500">{error}</div>}
          <Button type="submit" disabled={busy || !username || !password} className="w-full">
            {busy ? '登录中…' : '登录'}
          </Button>
        </form>
      </Card>
    </div>
  )
}
