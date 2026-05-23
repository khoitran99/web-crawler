import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { BlacklistEntry, CrawlStatEntry, CrawlerState, ErrorLogEntry } from '../types'

const BASE = '/api/v1'

async function fetchJSON<T>(url: string): Promise<T> {
  const res = await fetch(url)
  if (!res.ok) throw new Error(`${res.status} ${res.statusText}`)
  return res.json()
}

// ── Blacklist ─────────────────────────────────────────────────────────────────

export function useBlacklist() {
  return useQuery<BlacklistEntry[]>({
    queryKey: ['blacklist'],
    queryFn: () => fetchJSON(`${BASE}/blacklist`),
    staleTime: 30_000,
  })
}

export function useAddBlacklist() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (vars: { domain: string; reason: string }) =>
      fetch(`${BASE}/blacklist`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(vars),
      }).then((r) => r.json()),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['blacklist'] }),
  })
}

export function useRemoveBlacklist() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (domain: string) =>
      fetch(`${BASE}/blacklist/${encodeURIComponent(domain)}`, { method: 'DELETE' }).then((r) =>
        r.json()
      ),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['blacklist'] }),
  })
}

// ── Stats History ─────────────────────────────────────────────────────────────

export function useStatsHistory(minutes = 60) {
  return useQuery<CrawlStatEntry[]>({
    queryKey: ['stats-history', minutes],
    queryFn: () => fetchJSON(`${BASE}/stats/history?minutes=${minutes}`),
    refetchInterval: 30_000,
  })
}

// ── Errors ────────────────────────────────────────────────────────────────────

export function useErrors(limit = 50, offset = 0) {
  return useQuery<ErrorLogEntry[]>({
    queryKey: ['errors', limit, offset],
    queryFn: () => fetchJSON(`${BASE}/errors?limit=${limit}&offset=${offset}`),
    refetchInterval: 15_000,
  })
}

// ── Crawler State + Control ───────────────────────────────────────────────────

export function useCrawlerState() {
  return useQuery<CrawlerState>({
    queryKey: ['crawler-state'],
    queryFn: () => fetchJSON(`${BASE}/crawler/state`),
    refetchInterval: 5_000,
  })
}

export function useCrawlerControl() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (action: 'start' | 'pause' | 'stop') =>
      fetch(`${BASE}/crawler/control`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ action }),
      }).then((r) => r.json()),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['crawler-state'] }),
  })
}
