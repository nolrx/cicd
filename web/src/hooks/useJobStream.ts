import { useEffect, useRef, useState } from 'react'

import type { Job, JobLog, JobStatus, JobStep } from '../types'
import { useWebSocket } from './useWebSocket'

// useJobStream subscribes to /ws/jobs/{id}, accumulating the job, its steps, and
// its log lines (deduped by seq) with reconnect backfill.
export function useJobStream(jobId: string | null) {
  const [job, setJob] = useState<Job | null>(null)
  const [steps, setSteps] = useState<JobStep[]>([])
  const [logs, setLogs] = useState<JobLog[]>([])
  const [done, setDone] = useState(false)
  const seen = useRef<Set<number>>(new Set())

  useEffect(() => {
    setJob(null)
    setSteps([])
    setLogs([])
    setDone(false)
    seen.current = new Set()
  }, [jobId])

  const { connected } = useWebSocket(jobId ? `/ws/jobs/${jobId}` : null, {}, (f) => {
    switch (f.type) {
      case 'snapshot': {
        const p = f.payload as { job: Job; steps: JobStep[] }
        setJob(p.job)
        setSteps(p.steps || [])
        break
      }
      case 'step': {
        const st = f.payload as JobStep
        setSteps((prev) => {
          const next = prev.filter((s) => s.seq !== st.seq)
          next.push(st)
          next.sort((a, b) => a.seq - b.seq)
          return next
        })
        break
      }
      case 'log': {
        const l = f.payload as JobLog
        if (!seen.current.has(l.seq)) {
          seen.current.add(l.seq)
          setLogs((prev) => [...prev, l])
        }
        break
      }
      case 'status': {
        const p = f.payload as { status: JobStatus }
        setJob((prev) => (prev ? { ...prev, status: p.status } : prev))
        break
      }
      case 'done': {
        const p = f.payload as { status: JobStatus }
        setJob((prev) => (prev ? { ...prev, status: p.status } : prev))
        setDone(true)
        break
      }
    }
  })

  return { job, steps, logs, connected, done }
}
