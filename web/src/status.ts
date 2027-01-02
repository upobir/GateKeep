import { useEffect, useState } from 'react'
import { apiFetch } from './auth.ts'
import { createEventParser, type StreamEvent } from './events.ts'

export type LiveStatus = {
  server: 'up' | 'reconnecting'
  database: 'up' | 'down' | 'unknown'
}

// 'replaced' means another tab unlocked GateKeep and took the session.
export type SessionEnd = 'locked' | 'replaced'

const firstRetryMs = 1000
const maxRetryMs = 10_000

export function useLiveStatus(onEnd: (why: SessionEnd) => void): { status: LiveStatus; queueTick: number } {
  const [status, setStatus] = useState<LiveStatus>({
    server: 'reconnecting',
    database: 'unknown',
  })
  const [queueTick, setQueueTick] = useState(0)

  useEffect(() => {
    const controller = new AbortController()
    const { signal } = controller
    let retryTimer = 0
    let retryMs = firstRetryMs
    let connected = false

    function end(why: SessionEnd) {
      if (signal.aborted) {
        return
      }
      controller.abort()
      onEnd(why)
    }

    function onEvent({ name, data }: StreamEvent) {
      if (signal.aborted) {
        return
      }
      if (name === 'status') {
        setStatus({ server: 'up', database: field(data, 'database') === 'up' ? 'up' : 'down' })
      } else if (name === 'approvals') {
        setQueueTick((current) => current + 1)
      } else if (name === 'auth') {
        end(field(data, 'state') === 'session' ? 'replaced' : 'locked')
      }
    }

    // EventSource cannot send the session header, so the stream is read by hand.
    async function connect() {
      try {
        const response = await apiFetch('/api/events', { signal, cache: 'no-store' })
        if (response.status === 401) {
          end('locked')
          return
        }
        if (!response.ok || !response.body) {
          throw new Error('The event stream is unavailable')
        }
        retryMs = firstRetryMs
        if (connected) {
          // Changes made while disconnected were not announced.
          setQueueTick((current) => current + 1)
        }
        connected = true
        const reader = response.body.getReader()
        const decoder = new TextDecoder()
        const push = createEventParser(onEvent)
        for (;;) {
          const { done, value } = await reader.read()
          if (done) {
            break
          }
          push(decoder.decode(value, { stream: true }))
        }
      } catch {
        // Retried below, unless the page has moved on.
      }
      if (signal.aborted) {
        return
      }
      setStatus((current) => ({ ...current, server: 'reconnecting' }))
      retryTimer = window.setTimeout(() => void connect(), retryMs)
      retryMs = Math.min(retryMs * 2, maxRetryMs)
    }

    void connect()

    return () => {
      controller.abort()
      window.clearTimeout(retryTimer)
    }
  }, [onEnd])

  return { status, queueTick }
}

function field(data: string, name: string): unknown {
  try {
    return (JSON.parse(data) as Record<string, unknown>)[name]
  } catch {
    return undefined
  }
}
