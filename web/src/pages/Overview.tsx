import {
  LineChart, Line, XAxis, YAxis, Tooltip, ResponsiveContainer, CartesianGrid,
} from 'recharts'
import { useLiveMetrics } from '../hooks/useLiveMetrics'
import type { MetricsSnapshot } from '../types'

function StatCard({
  label, value, color = 'text-blue-400',
}: { label: string; value: string | number; color?: string }) {
  return (
    <div className="bg-gray-900 border border-gray-700 rounded-xl p-4">
      <p className="text-xs text-gray-500 uppercase tracking-widest mb-1">{label}</p>
      <p className={`text-2xl font-bold ${color}`}>{value}</p>
    </div>
  )
}

function ConnectionBadge({ connected }: { connected: boolean }) {
  return (
    <span
      className={`inline-flex items-center gap-1.5 text-xs px-2 py-0.5 rounded-full ${
        connected ? 'bg-green-900/40 text-green-400' : 'bg-red-900/40 text-red-400'
      }`}
    >
      <span className={`w-1.5 h-1.5 rounded-full ${connected ? 'bg-green-400' : 'bg-red-400'}`} />
      {connected ? 'Live' : 'Reconnecting…'}
    </span>
  )
}

function fmt(n?: number) {
  if (n === undefined) return '—'
  if (n >= 1_000_000) return (n / 1_000_000).toFixed(1) + 'M'
  if (n >= 1_000) return (n / 1_000).toFixed(1) + 'K'
  return n.toString()
}

function dedupRate(snap: MetricsSnapshot | null): string {
  if (!snap || snap.pages_total + snap.pages_deduped === 0) return '—'
  const pct = (snap.pages_deduped / (snap.pages_total + snap.pages_deduped)) * 100
  return pct.toFixed(1) + '%'
}

export function Overview() {
  const { history, latest, connected } = useLiveMetrics()

  const chartData = history.map((s) => ({
    t: new Date(s.timestamp).toLocaleTimeString(),
    qps: parseFloat(s.qps.toFixed(1)),
    depth: s.frontier_depth,
    errors: s.errors,
  }))

  return (
    <div className="space-y-6">
      {/* Header */}
      <div className="flex items-center justify-between">
        <h1 className="text-xl font-semibold text-gray-100">Crawl Overview</h1>
        <ConnectionBadge connected={connected} />
      </div>

      {/* Stat cards */}
      <div className="grid grid-cols-2 lg:grid-cols-4 gap-4">
        <StatCard label="Pages / sec"       value={latest?.qps.toFixed(1) ?? '—'} color="text-cyan-400" />
        <StatCard label="Pages total"        value={fmt(latest?.pages_total)}      color="text-green-400" />
        <StatCard label="Dedup hit rate"     value={dedupRate(latest)}              color="text-purple-400" />
        <StatCard label="Frontier depth"     value={fmt(latest?.frontier_depth)}   color="text-yellow-400" />
        <StatCard label="URLs discovered"    value={fmt(latest?.urls_discovered)}  color="text-blue-400" />
        <StatCard label="Pages deduped"      value={fmt(latest?.pages_deduped)}    color="text-indigo-400" />
        <StatCard label="Errors"             value={latest?.errors ?? '—'}         color="text-red-400" />
        <StatCard label="Active workers"     value={latest?.active_workers ?? '—'} color="text-orange-400" />
      </div>

      {/* QPS chart */}
      <div className="bg-gray-900 border border-gray-700 rounded-xl p-4">
        <h2 className="text-sm font-medium text-gray-400 mb-4">
          QPS — last {history.length}s
        </h2>
        {chartData.length === 0 ? (
          <p className="text-gray-600 text-sm text-center py-8">
            Waiting for data…
          </p>
        ) : (
          <ResponsiveContainer width="100%" height={180}>
            <LineChart data={chartData} margin={{ top: 4, right: 16, bottom: 0, left: 0 }}>
              <CartesianGrid strokeDasharray="3 3" stroke="#374151" />
              <XAxis dataKey="t" tick={{ fontSize: 10, fill: '#6b7280' }} interval="preserveStartEnd" />
              <YAxis tick={{ fontSize: 10, fill: '#6b7280' }} width={36} />
              <Tooltip
                contentStyle={{ background: '#111827', border: '1px solid #374151', borderRadius: 8 }}
                labelStyle={{ color: '#9ca3af' }}
              />
              <Line type="monotone" dataKey="qps" stroke="#22d3ee" dot={false} strokeWidth={2} name="QPS" />
            </LineChart>
          </ResponsiveContainer>
        )}
      </div>

      {/* Frontier depth chart */}
      <div className="bg-gray-900 border border-gray-700 rounded-xl p-4">
        <h2 className="text-sm font-medium text-gray-400 mb-4">Frontier depth</h2>
        {chartData.length === 0 ? (
          <p className="text-gray-600 text-sm text-center py-8">Waiting for data…</p>
        ) : (
          <ResponsiveContainer width="100%" height={140}>
            <LineChart data={chartData} margin={{ top: 4, right: 16, bottom: 0, left: 0 }}>
              <CartesianGrid strokeDasharray="3 3" stroke="#374151" />
              <XAxis dataKey="t" tick={{ fontSize: 10, fill: '#6b7280' }} interval="preserveStartEnd" />
              <YAxis tick={{ fontSize: 10, fill: '#6b7280' }} width={36} />
              <Tooltip
                contentStyle={{ background: '#111827', border: '1px solid #374151', borderRadius: 8 }}
                labelStyle={{ color: '#9ca3af' }}
              />
              <Line type="monotone" dataKey="depth" stroke="#a78bfa" dot={false} strokeWidth={2} name="Depth" />
            </LineChart>
          </ResponsiveContainer>
        )}
      </div>
    </div>
  )
}
