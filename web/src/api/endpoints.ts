import { api } from './http'
import type {
  AppLog,
  AuditEntry,
  AutoUpdatePolicy,
  ConfigFile,
  ConfigVersion,
  DashboardSummary,
  DeployConfig,
  DeployLog,
  Job,
  Me,
  ReleaseHistory,
  Repo,
  ResourceDir,
  ScanResult,
  Server,
  SshKey,
  TerminalRecording,
  TerminalRecordingFrame,
  User,
} from '../types'

function qs(params: Record<string, string | number | undefined>): string {
  const q = new URLSearchParams()
  for (const [k, v] of Object.entries(params)) {
    if (v !== undefined && v !== '') q.set(k, String(v))
  }
  const s = q.toString()
  return s ? `?${s}` : ''
}

export interface ServerInput {
  name: string
  host: string
  port: number
  environment: string
  tags: string[]
  driver: string
  username: string
  mockOutcome: string
  mockLatencyMs: number
  // required so update forms can't omit it (backend overwrites all fields; omission = unbind)
  sshKeyId: string
}

export interface ConfigVersionView extends ConfigVersion {}

export const Api = {
  // auth
  login: (b: { username: string; password: string }) => api.post<Me>('/api/auth/login', b),
  logout: () => api.post<{ ok: boolean }>('/api/auth/logout'),
  me: () => api.get<Me>('/api/auth/me'),
  changePassword: (b: { oldPassword: string; newPassword: string }) =>
    api.post<{ ok: boolean }>('/api/auth/password', b),

  // users (admin)
  listUsers: () => api.get<User[]>('/api/users'),
  createUser: (b: { username: string; password: string; role: string }) =>
    api.post<User>('/api/users', b),
  updateUser: (id: string, b: { role: string; isActive: boolean; password?: string }) =>
    api.put<User>(`/api/users/${id}`, b),
  deleteUser: (id: string) => api.del<{ ok: boolean }>(`/api/users/${id}`),

  // servers
  listServers: () => api.get<Server[]>('/api/servers'),
  createServer: (b: ServerInput) => api.post<Server>('/api/servers', b),
  getServer: (id: string) => api.get<{ server: Server; dirs: ResourceDir[] }>(`/api/servers/${id}`),
  updateServer: (id: string, b: ServerInput) => api.put<Server>(`/api/servers/${id}`, b),
  deleteServer: (id: string) => api.del<{ ok: boolean }>(`/api/servers/${id}`),
  testServer: (id: string) => api.post<Server>(`/api/servers/${id}/test`),
  resetHostKey: (id: string) => api.post<{ ok: boolean }>(`/api/servers/${id}/reset-hostkey`),
  listDirs: (id: string) => api.get<ResourceDir[]>(`/api/servers/${id}/dirs`),
  createDir: (id: string, b: { relPath: string; purpose: string }) =>
    api.post<ResourceDir>(`/api/servers/${id}/dirs`, b),
  checkDir: (id: string, dirId: string) => api.post<ResourceDir>(`/api/servers/${id}/dirs/${dirId}/check`),
  createDirOnDisk: (id: string, dirId: string) =>
    api.post<ResourceDir>(`/api/servers/${id}/dirs/${dirId}/create`),
  listRecordings: (id: string) => api.get<TerminalRecording[]>(`/api/servers/${id}/recordings`),
  getRecordingFrames: (recId: string) =>
    api.get<TerminalRecordingFrame[]>(`/api/recordings/${recId}/frames`),

  // ssh keys
  listKeys: () => api.get<SshKey[]>('/api/keys'),
  createKey: (b: { name: string; privateKey: string; publicKey?: string }) =>
    api.post<SshKey>('/api/keys', b),
  deleteKey: (id: string) => api.del<{ ok: boolean }>(`/api/keys/${id}`),
  revealKey: (id: string) =>
    api.get<{ id: string; name: string; privateKey: string }>(`/api/keys/${id}/reveal`),

  // repos
  listRepos: () => api.get<Repo[]>('/api/repos'),
  createRepo: (b: { name?: string; url: string; fixturePath?: string; defaultBranch?: string }) =>
    api.post<Repo>('/api/repos', b),
  getRepo: (id: string) => api.get<{ repo: Repo; scan: ScanResult | null }>(`/api/repos/${id}`),
  deleteRepo: (id: string) => api.del<{ ok: boolean }>(`/api/repos/${id}`),
  scanRepo: (id: string) => api.post<Job>(`/api/repos/${id}/scan`),
  listScans: (id: string) => api.get<ScanResult[]>(`/api/repos/${id}/scans`),

  // jobs
  listJobs: (params: { type?: string; status?: string; repoId?: string; limit?: number } = {}) =>
    api.get<Job[]>(`/api/jobs${qs(params)}`),
  getJob: (id: string) => api.get<Job>(`/api/jobs/${id}`),
  release: (b: { repoId: string; serverId: string; confirm?: boolean; confirmText?: string }) =>
    api.post<Job>('/api/jobs/release', b),
  rollback: (b: {
    historyId: string
    serverId?: string
    confirm?: boolean
    confirmText?: string
  }) => api.post<Job>('/api/jobs/rollback', b),
  approveJob: (id: string) => api.post<Job>(`/api/jobs/${id}/approve`),
  rejectJob: (id: string) => api.post<Job>(`/api/jobs/${id}/reject`),
  cancelJob: (id: string) => api.post<Job>(`/api/jobs/${id}/cancel`),

  // projects (repo aliases)
  projectHistory: (repoId: string) => api.get<ReleaseHistory[]>(`/api/projects/${repoId}/history`),
  getAutoUpdate: (repoId: string) => api.get<AutoUpdatePolicy>(`/api/projects/${repoId}/autoupdate`),
  setAutoUpdate: (
    repoId: string,
    b: { isEnabled: boolean; requiresApproval: boolean; branch: string; serverId: string },
  ) => api.put<AutoUpdatePolicy>(`/api/projects/${repoId}/autoupdate`, b),
  simulateCommit: (repoId: string) => api.post<Job>(`/api/projects/${repoId}/simulate-commit`),
  getWebhookStatus: (repoId: string) =>
    api.get<{ enabled: boolean }>(`/api/projects/${repoId}/webhook`),
  rotateWebhookSecret: (repoId: string, disable = false) =>
    api.post<{ secret: string; enabled: boolean }>(`/api/projects/${repoId}/webhook`, { disable }),
  listDeployConfigs: (repoId: string) =>
    api.get<DeployConfig[]>(`/api/projects/${repoId}/deploy-configs`),
  upsertDeployConfig: (
    repoId: string,
    b: {
      serverId: string
      deployPath: string
      restartCommand: string
      healthCheckUrl: string
      keepReleases: number
    },
  ) => api.put<DeployConfig>(`/api/projects/${repoId}/deploy-configs`, b),

  // configs
  scanConfigs: (serverId: string) => api.post<ConfigFile[]>('/api/configs/scan', { serverId }),
  listConfigs: (serverId?: string) => api.get<ConfigFile[]>(`/api/configs${qs({ serverId })}`),
  getConfig: (id: string) =>
    api.get<{ file: ConfigFile; version: ConfigVersionView | null }>(`/api/configs/${id}`),
  revealConfig: (id: string) =>
    api.get<{ file: ConfigFile; version: ConfigVersionView }>(`/api/configs/${id}/reveal`),
  listConfigVersions: (id: string) => api.get<ConfigVersionView[]>(`/api/configs/${id}/versions`),
  saveConfigVersion: (id: string, b: { content: string; comment: string }) =>
    api.post<ConfigVersionView>(`/api/configs/${id}/version`, b),
  rollbackConfig: (id: string, versionId: string) =>
    api.post<ConfigVersionView>(`/api/configs/${id}/rollback`, { versionId }),
  diffConfig: (id: string, from: string, to: string) =>
    api.get<{ from: ConfigVersionView; to: ConfigVersionView }>(`/api/configs/${id}/diff${qs({ from, to })}`),

  // logs + dashboard
  appLogs: (params: { level?: string; search?: string; limit?: number } = {}) =>
    api.get<AppLog[]>(`/api/logs/app${qs(params)}`),
  deployLogs: (params: { search?: string; repoId?: string; limit?: number } = {}) =>
    api.get<DeployLog[]>(`/api/logs/deploy${qs(params)}`),
  auditLogs: (params: { action?: string; search?: string; limit?: number } = {}) =>
    api.get<AuditEntry[]>(`/api/logs/audit${qs(params)}`),
  dashboard: () => api.get<DashboardSummary>('/api/dashboard/summary'),
}
