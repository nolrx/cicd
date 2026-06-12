import { Link } from 'react-router-dom'

export function NotFoundPage() {
  return (
    <div className="flex h-full flex-col items-center justify-center text-center">
      <h1 className="text-4xl font-bold text-text">404</h1>
      <p className="mt-2 text-sm text-muted">页面不存在</p>
      <Link to="/" className="mt-4 text-sm text-primary hover:underline">
        返回仪表盘
      </Link>
    </div>
  )
}
