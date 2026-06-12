// Thin fetch wrapper: unwraps the {data}/{error} envelope, echoes the CSRF
// cookie as a header on mutations (double-submit), and surfaces typed ApiError
// (incl. 401 unauthenticated / 403 forbidden / 428 confirm).

export class ApiError extends Error {
  code: string
  status: number
  details: unknown
  constructor(message: string, code: string, status: number, details?: unknown) {
    super(message)
    this.code = code
    this.status = status
    this.details = details
  }
}

function readCookie(name: string): string {
  for (const part of document.cookie.split('; ')) {
    const i = part.indexOf('=')
    if (part.slice(0, i) === name) return decodeURIComponent(part.slice(i + 1))
  }
  return ''
}

// Called by AuthContext so a 401 anywhere bounces the SPA to the login screen.
let onUnauthorized: (() => void) | null = null
export function setUnauthorizedHandler(fn: () => void) {
  onUnauthorized = fn
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const headers: Record<string, string> = { 'Content-Type': 'application/json' }
  if (method !== 'GET') {
    const csrf = readCookie('cicd_csrf')
    if (csrf) headers['X-CSRF-Token'] = csrf
  }
  const res = await fetch(path, {
    method,
    headers,
    body: body === undefined ? undefined : JSON.stringify(body),
    credentials: 'include',
  })
  const text = await res.text()
  const json = text ? JSON.parse(text) : {}
  if (!res.ok) {
    if (res.status === 401 && !path.startsWith('/api/auth/')) onUnauthorized?.()
    const e = (json && json.error) || {}
    throw new ApiError(e.message || res.statusText, e.code || 'error', res.status, e.details)
  }
  return json.data as T
}

export const api = {
  get: <T>(path: string) => request<T>('GET', path),
  post: <T>(path: string, body?: unknown) => request<T>('POST', path, body),
  put: <T>(path: string, body?: unknown) => request<T>('PUT', path, body),
  del: <T>(path: string) => request<T>('DELETE', path),
}
