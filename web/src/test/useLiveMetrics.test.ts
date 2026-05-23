import { renderHook, act } from '@testing-library/react'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { useLiveMetrics } from '../hooks/useLiveMetrics'
import type { MetricsSnapshot } from '../types'

// Mock WebSocket
interface MockWSInstance {
  url: string
  onopen: (() => void) | null
  onclose: (() => void) | null
  onmessage: ((e: { data: string }) => void) | null
  onerror: (() => void) | null
  readyState: number
  send: (_: string) => void
  close: () => void
  simulateOpen: () => void
  simulateMessage: (data: string) => void
}

class MockWebSocket implements MockWSInstance {
  static INSTANCES: MockWSInstance[] = []
  onopen: (() => void) | null = null
  onclose: (() => void) | null = null
  onmessage: ((e: { data: string }) => void) | null = null
  onerror: (() => void) | null = null
  readyState = 0

  constructor(public url: string) {
    MockWebSocket.INSTANCES.push(this)
  }

  send(_: string) {}
  close() { this.onclose?.() }

  simulateOpen() { this.readyState = 1; this.onopen?.() }
  simulateMessage(data: string) { this.onmessage?.({ data }) }
}

vi.stubGlobal('WebSocket', MockWebSocket)

const makeSnap = (qps: number): MetricsSnapshot => ({
  timestamp: new Date().toISOString(),
  qps,
  pages_total: 100,
  pages_deduped: 10,
  urls_discovered: 500,
  errors: 0,
  frontier_depth: 50,
  active_workers: 5,
})

describe('useLiveMetrics', () => {
  beforeEach(() => { MockWebSocket.INSTANCES.length = 0 })

  it('starts disconnected with empty history', () => {
    const { result } = renderHook(() => useLiveMetrics())
    expect(result.current.connected).toBe(false)
    expect(result.current.history).toHaveLength(0)
    expect(result.current.latest).toBeNull()
  })

  it('sets connected=true on open', () => {
    const { result } = renderHook(() => useLiveMetrics())
    act(() => { MockWebSocket.INSTANCES[0].simulateOpen() })
    expect(result.current.connected).toBe(true)
  })

  it('updates history on message', () => {
    const { result } = renderHook(() => useLiveMetrics())
    const ws = MockWebSocket.INSTANCES[0]
    act(() => { ws.simulateOpen() })
    act(() => { ws.simulateMessage(JSON.stringify(makeSnap(10.5))) })

    expect(result.current.history).toHaveLength(1)
    expect(result.current.latest?.qps).toBe(10.5)
  })

  it('accumulates up to 60 history points', () => {
    const { result } = renderHook(() => useLiveMetrics())
    const ws = MockWebSocket.INSTANCES[0]
    act(() => { ws.simulateOpen() })

    // Send 65 messages
    for (let i = 0; i < 65; i++) {
      act(() => { ws.simulateMessage(JSON.stringify(makeSnap(i))) })
    }
    // Should be capped at 60
    expect(result.current.history.length).toBeLessThanOrEqual(60)
    // Latest should be the last one
    expect(result.current.latest?.qps).toBe(64)
  })

  it('ignores malformed JSON', () => {
    const { result } = renderHook(() => useLiveMetrics())
    const ws = MockWebSocket.INSTANCES[0]
    act(() => { ws.simulateOpen() })
    act(() => { ws.simulateMessage('not-json') })
    expect(result.current.history).toHaveLength(0)
  })
})
