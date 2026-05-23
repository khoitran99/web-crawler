import { useEffect, useRef, useState } from 'react'
import type { MetricsSnapshot } from '../types'

const HISTORY_SIZE = 60 // 60 seconds of data

export function useLiveMetrics() {
  const [history, setHistory] = useState<MetricsSnapshot[]>([])
  const [latest, setLatest] = useState<MetricsSnapshot | null>(null)
  const [connected, setConnected] = useState(false)
  const wsRef = useRef<WebSocket | null>(null)

  useEffect(() => {
    const wsURL = `ws://${window.location.host}/ws/metrics`

    function connect() {
      const ws = new WebSocket(wsURL)
      wsRef.current = ws

      ws.onopen = () => setConnected(true)
      ws.onclose = () => {
        setConnected(false)
        // Reconnect after 3s
        setTimeout(connect, 3000)
      }
      ws.onerror = () => ws.close()
      ws.onmessage = (e) => {
        try {
          const snap: MetricsSnapshot = JSON.parse(e.data)
          setLatest(snap)
          setHistory((h) => [...h.slice(-(HISTORY_SIZE - 1)), snap])
        } catch {
          // ignore malformed messages
        }
      }
    }

    connect()
    return () => {
      wsRef.current?.close()
    }
  }, [])

  return { history, latest, connected }
}
