export interface MetricsSnapshot {
  timestamp: string
  qps: number
  pages_total: number
  pages_deduped: number
  urls_discovered: number
  errors: number
  frontier_depth: number
  active_workers: number
}

export interface BlacklistEntry {
  id: number
  domain: string
  reason: string
  added_at: string
}

export interface ErrorLogEntry {
  id: number
  url: string
  host: string
  error_type: string
  status_code: number
  message: string
  occurred_at: string
}

export interface CrawlerState {
  state: 'running' | 'paused' | 'stopped' | string
  active_workers: number
  pages_total: number
  frontier_depth: number
}

export interface CrawlStatEntry {
  id: number
  recorded_at: string
  qps: number
  pages_total: number
  pages_deduped: number
  urls_discovered: number
  errors: number
  frontier_depth: number
  active_workers: number
}
