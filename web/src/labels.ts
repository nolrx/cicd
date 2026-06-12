// Chinese labels + badge variants for the various enums. The UI is zh-CN only,
// so labels live here rather than in a full i18n system.

export type Variant = 'neutral' | 'success' | 'warning' | 'danger' | 'info' | 'accent' | 'primary'

export const roleLabel: Record<string, string> = {
  admin: '管理员',
  operator: '运维',
  viewer: '只读',
}

export const envLabel: Record<string, string> = {
  prod: '生产',
  staging: '预发',
  dev: '开发',
}

export const envVariant: Record<string, Variant> = {
  prod: 'danger',
  staging: 'warning',
  dev: 'info',
}

export const serverStatusLabel: Record<string, string> = {
  unknown: '未知',
  online: '在线',
  offline: '离线',
  error: '错误',
}

export const serverStatusVariant: Record<string, Variant> = {
  unknown: 'neutral',
  online: 'success',
  offline: 'warning',
  error: 'danger',
}

export const dirStatusLabel: Record<string, string> = {
  unknown: '未知',
  missing: '缺失',
  present: '存在',
  created: '已创建',
  error: '错误',
}

export const dirStatusVariant: Record<string, Variant> = {
  unknown: 'neutral',
  missing: 'warning',
  present: 'success',
  created: 'success',
  error: 'danger',
}

export const scanStatusLabel: Record<string, string> = {
  idle: '未扫描',
  scanning: '扫描中',
  success: '成功',
  failed: '失败',
}

export const scanStatusVariant: Record<string, Variant> = {
  idle: 'neutral',
  scanning: 'info',
  success: 'success',
  failed: 'danger',
}

export const projectTypeLabel: Record<string, string> = {
  unknown: '未知',
  node: 'Node',
  go: 'Go',
  docker: 'Docker',
  generic: '通用',
}

export const jobTypeLabel: Record<string, string> = {
  release: '发布',
  rollback: '回滚',
  auto_update: '自动更新',
  scan: '扫描',
}

export const jobStatusLabel: Record<string, string> = {
  created: '已创建',
  pending_approval: '待审批',
  queued: '排队中',
  running: '执行中',
  success: '成功',
  failed: '失败',
  watching: '监听中',
  commit_detected: '检测到提交',
  rejected: '已拒绝',
  cancelled: '已取消',
}

export const jobStatusVariant: Record<string, Variant> = {
  created: 'neutral',
  pending_approval: 'warning',
  queued: 'info',
  running: 'primary',
  success: 'success',
  failed: 'danger',
  watching: 'info',
  commit_detected: 'accent',
  rejected: 'danger',
  cancelled: 'neutral',
}

export const stepStatusVariant: Record<string, Variant> = {
  pending: 'neutral',
  running: 'primary',
  success: 'success',
  failed: 'danger',
  skipped: 'neutral',
}

export const outcomeLabel: Record<string, string> = {
  allowed: '允许',
  denied: '拒绝',
  blocked: '拦截',
  failed: '失败',
}

export const outcomeVariant: Record<string, Variant> = {
  allowed: 'success',
  denied: 'danger',
  blocked: 'danger',
  failed: 'warning',
}

export const levelVariant: Record<string, Variant> = {
  debug: 'neutral',
  info: 'info',
  warn: 'warning',
  error: 'danger',
}

// Short human action labels for the audit table.
export const actionLabel: Record<string, string> = {
  'server.create': '创建服务器',
  'server.update': '更新服务器',
  'server.delete': '删除服务器',
  'server.test': '连接测试',
  'server.dir.create': '创建目录',
  'key.create': '上传密钥',
  'key.delete': '删除密钥',
  'key.reveal': '查看私钥明文',
  'repo.create': '添加仓库',
  'repo.delete': '删除仓库',
  'repo.scan': '扫描仓库',
  'job.release': '发起发布',
  'job.rollback': '发起回滚',
  'job.approve': '审批通过',
  'job.reject': '审批拒绝',
  'job.cancel': '取消任务',
  'autoupdate.toggle': '自动更新开关',
  'autoupdate.simulate': '模拟提交',
  'config.edit': '编辑配置',
  'config.reveal': '查看明文',
  'config.rollback': '回滚配置',
  'config.scan': '扫描配置',
  'terminal.open': '打开终端',
  'terminal.cmd.blocked': '拦截高危命令',
  'role.set': '切换角色',
  'prod.confirm': '生产确认',
}

export function fmtTime(s: string | null | undefined): string {
  if (!s) return '-'
  const d = new Date(s)
  if (isNaN(d.getTime())) return '-'
  return d.toLocaleString('zh-CN', { hour12: false })
}

export function fmtTimeShort(s: string | null | undefined): string {
  if (!s) return '-'
  const d = new Date(s)
  if (isNaN(d.getTime())) return '-'
  return d.toLocaleTimeString('zh-CN', { hour12: false })
}
