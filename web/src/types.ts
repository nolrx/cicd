// TypeScript mirror of the backend JSON contract. Timestamps arrive as RFC3339
// strings (or null).

export type Role = 'admin' | 'operator' | 'viewer'
export type Environment = 'prod' | 'staging' | 'dev'
export type ServerStatus = 'unknown' | 'online' | 'offline' | 'error'
export type MockOutcome = 'success' | 'timeout' | 'auth_failed' | 'refused'
export type DirStatus = 'unknown' | 'missing' | 'present' | 'created' | 'error'
export type ProjectType = 'unknown' | 'node' | 'go' | 'docker' | 'generic'
export type ScanStatus = 'idle' | 'scanning' | 'success' | 'failed'
export type JobType = 'release' | 'auto_update' | 'rollback' | 'scan'
export type JobStatus =
  | 'created'
  | 'pending_approval'
  | 'queued'
  | 'running'
  | 'success'
  | 'failed'
  | 'watching'
  | 'commit_detected'
  | 'rejected'
  | 'cancelled'
export type StepStatus = 'pending' | 'running' | 'success' | 'failed' | 'skipped'
export type LogLevel = 'debug' | 'info' | 'warn' | 'error'

export type ServerDriver = 'mock' | 'ssh'

export interface Server {
  id: string
  name: string
  host: string
  port: number
  environment: Environment
  tags: string[]
  status: ServerStatus
  lastError: string
  driver: ServerDriver
  username: string
  mockOutcome: MockOutcome
  mockLatencyMs: number
  sshKeyId: string
  lastCheckedAt: string | null
  createdAt: string
  updatedAt: string
}

export interface SshKey {
  id: string
  name: string
  fingerprint: string
  publicKey: string
  createdAt: string
  updatedAt: string
}

export interface ResourceDir {
  id: string
  serverId: string
  relPath: string
  purpose: string
  status: DirStatus
  lastError: string
  checkedAt: string | null
  createdAt: string
  updatedAt: string
}

export interface Repo {
  id: string
  name: string
  url: string
  fixturePath: string
  defaultBranch: string
  projectType: ProjectType
  buildCommand: string
  currentVersion: string
  currentHistoryId: string
  scanStatus: ScanStatus
  createdAt: string
  updatedAt: string
}

export interface ScanResult {
  id: string
  repoId: string
  jobId: string
  status: 'success' | 'failed'
  projectType: ProjectType
  branch: string
  commitSha: string
  commitMsg: string
  buildCommand: string
  detected: Record<string, unknown>
  errorReason: string
  startedAt: string | null
  finishedAt: string | null
  createdAt: string
}

export interface JobStep {
  id: number
  jobId: string
  seq: number
  name: string
  status: StepStatus
  startedAt: string | null
  finishedAt: string | null
  error: string
}

export interface Job {
  id: string
  type: JobType
  repoId: string
  serverId: string
  environment: string
  status: JobStatus
  trigger: string
  requiresApproval: boolean
  prodConfirmed: boolean
  targetVersion: string
  rollbackHistoryId: string
  createdByRole: string
  errorReason: string
  createdAt: string
  updatedAt: string
  startedAt: string | null
  finishedAt: string | null
  steps?: JobStep[]
}

export interface JobLog {
  id: number
  jobId: string
  seq: number
  ts: string
  level: LogLevel
  step: string
  message: string
}

export interface ReleaseHistory {
  id: string
  repoId: string
  serverId: string
  jobId: string
  version: string
  commitSha: string
  status: string
  isCurrent: boolean
  note: string
  createdAt: string
}

export interface AutoUpdatePolicy {
  id: string
  repoId: string
  serverId: string
  isEnabled: boolean
  requiresApproval: boolean
  branch: string
  lastCommitSha: string
  createdAt: string | null
  updatedAt: string | null
}

export interface DeployConfig {
  id: string
  repoId: string
  serverId: string
  deployPath: string
  restartCommand: string
  healthCheckUrl: string
  keepReleases: number
  createdAt: string
  updatedAt: string
}

export interface ConfigFile {
  id: string
  serverId: string
  relPath: string
  format: 'yaml' | 'env'
  currentVersionId: string
  versionNo: number
  createdAt: string
  updatedAt: string
}

export interface ConfigVersion {
  id: string
  versionNo: number
  content: string
  secretPaths: string[]
  authorRole: string
  comment: string
  createdAt: string
}

export interface AuditEntry {
  id: number
  ts: string
  actorRole: string
  actorUser: string
  sessionId: string
  action: string
  targetType: string
  targetId: string
  outcome: 'allowed' | 'denied' | 'blocked' | 'failed'
  reason: string
  before: string
  after: string
  requestId: string
  ip: string
  meta: string
}

export interface AppLog {
  id: number
  ts: string
  level: LogLevel
  source: string
  serverId: string
  message: string
}

export interface DeployLog extends JobLog {
  repoId: string
  jobType: string
}

export interface DashboardSummary {
  servers: { online: number; offline: number; error: number; unknown: number; total: number }
  jobs: { running: number; queued: number; pendingApproval: number }
  repos: number
  recentJobs: Job[]
  pendingApprovals: Job[]
}

export interface TerminalRecording {
  id: string
  serverId: string
  actorUser: string
  actorRole: string
  startedAt: string
  finishedAt: string | null
  createdAt: string
}

export interface TerminalRecordingFrame {
  seq: number
  atMs: number
  stream: 'in' | 'out'
  data: string // base64 chunk
}

export interface Me {
  id: string
  username: string
  role: Role
  permissions: Record<string, boolean>
  roles: Role[]
}

export interface User {
  id: string
  username: string
  role: Role
  isActive: boolean
  lastLoginAt: string | null
  createdAt: string
  updatedAt: string
}
