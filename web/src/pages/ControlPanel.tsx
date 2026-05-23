import { Play, Pause, Square, Activity } from 'lucide-react'
import { useCrawlerControl, useCrawlerState } from '../hooks/useApi'
import { useLiveMetrics } from '../hooks/useLiveMetrics'

function StateIndicator({ state }: { state: string }) {
  const colors: Record<string, string> = {
    running: 'bg-green-400',
    paused:  'bg-yellow-400',
    stopped: 'bg-red-400',
  }
  const labels: Record<string, string> = {
    running: 'Running',
    paused:  'Paused',
    stopped: 'Stopped',
  }
  const bg = colors[state] ?? 'bg-gray-400'
  return (
    <span className="inline-flex items-center gap-2 text-sm">
      <span className={`w-2.5 h-2.5 rounded-full ${bg} animate-pulse`} />
      <span className="text-gray-300 font-medium capitalize">{labels[state] ?? state}</span>
    </span>
  )
}

export function ControlPanel() {
  const { data: crawlerState } = useCrawlerState()
  const controlMutation = useCrawlerControl()
  const { latest } = useLiveMetrics()

  const state = crawlerState?.state ?? 'unknown'

  return (
    <div className="space-y-6">
      <div className="flex items-center gap-2">
        <Activity className="w-5 h-5 text-cyan-400" />
        <h1 className="text-xl font-semibold text-gray-100">Crawler Control</h1>
      </div>

      {/* Status card */}
      <div className="bg-gray-900 border border-gray-700 rounded-xl p-6 space-y-4">
        <div className="flex items-center justify-between">
          <span className="text-sm text-gray-400">Status</span>
          <StateIndicator state={state} />
        </div>
        <div className="grid grid-cols-3 gap-4 pt-2 border-t border-gray-700">
          <div>
            <p className="text-xs text-gray-500 uppercase tracking-wider">Active Workers</p>
            <p className="text-2xl font-bold text-cyan-400">{crawlerState?.active_workers ?? '—'}</p>
          </div>
          <div>
            <p className="text-xs text-gray-500 uppercase tracking-wider">Pages Crawled</p>
            <p className="text-2xl font-bold text-green-400">{crawlerState?.pages_total ?? '—'}</p>
          </div>
          <div>
            <p className="text-xs text-gray-500 uppercase tracking-wider">Frontier Depth</p>
            <p className="text-2xl font-bold text-purple-400">{crawlerState?.frontier_depth ?? '—'}</p>
          </div>
        </div>
      </div>

      {/* Control buttons */}
      <div className="bg-gray-900 border border-gray-700 rounded-xl p-6">
        <h2 className="text-sm font-medium text-gray-400 mb-4">Actions</h2>
        <div className="flex gap-3">
          <button
            onClick={() => controlMutation.mutate('start')}
            disabled={controlMutation.isPending || state === 'running'}
            className="flex items-center gap-2 bg-green-700 hover:bg-green-600 disabled:opacity-40 text-white text-sm font-medium px-5 py-2.5 rounded-xl transition-colors"
          >
            <Play className="w-4 h-4" />
            Resume
          </button>
          <button
            onClick={() => controlMutation.mutate('pause')}
            disabled={controlMutation.isPending || state !== 'running'}
            className="flex items-center gap-2 bg-yellow-700 hover:bg-yellow-600 disabled:opacity-40 text-white text-sm font-medium px-5 py-2.5 rounded-xl transition-colors"
          >
            <Pause className="w-4 h-4" />
            Pause
          </button>
          <button
            onClick={() => {
              if (confirm('Stop the crawler permanently?')) {
                controlMutation.mutate('stop')
              }
            }}
            disabled={controlMutation.isPending || state === 'stopped'}
            className="flex items-center gap-2 bg-red-800 hover:bg-red-700 disabled:opacity-40 text-white text-sm font-medium px-5 py-2.5 rounded-xl transition-colors"
          >
            <Square className="w-4 h-4" />
            Stop
          </button>
        </div>
        {controlMutation.isError && (
          <p className="mt-3 text-red-400 text-xs">Action failed — is the API server running?</p>
        )}
      </div>

      {/* Live QPS mini-gauge */}
      <div className="bg-gray-900 border border-gray-700 rounded-xl p-4">
        <h2 className="text-sm font-medium text-gray-400 mb-2">Live QPS</h2>
        <p className="text-4xl font-bold text-cyan-400 font-mono">
          {latest?.qps.toFixed(1) ?? '—'}
          <span className="text-sm text-gray-500 ml-1 font-normal">pages/sec</span>
        </p>
      </div>
    </div>
  )
}
