import { useState } from 'react'
import { AlertTriangle } from 'lucide-react'
import { useErrors } from '../hooks/useApi'

const PAGE_SIZE = 20

export function ErrorLog() {
  const [page, setPage] = useState(0)
  const { data: errors = [], isLoading, error } = useErrors(PAGE_SIZE, page * PAGE_SIZE)

  const statusBadgeColor = (code: number) => {
    if (code === 0) return 'bg-gray-700 text-gray-300'
    if (code >= 500) return 'bg-red-900/50 text-red-300'
    if (code >= 400) return 'bg-yellow-900/50 text-yellow-300'
    return 'bg-gray-700 text-gray-300'
  }

  return (
    <div className="space-y-6">
      <div className="flex items-center gap-2">
        <AlertTriangle className="w-5 h-5 text-yellow-400" />
        <h1 className="text-xl font-semibold text-gray-100">Error Log</h1>
      </div>

      <div className="bg-gray-900 border border-gray-700 rounded-xl overflow-hidden">
        {isLoading ? (
          <div className="py-12 text-center text-gray-500 text-sm">Loading…</div>
        ) : error ? (
          <div className="py-12 text-center text-red-400 text-sm">Failed to load errors</div>
        ) : errors.length === 0 ? (
          <div className="py-12 text-center text-gray-600 text-sm">No errors recorded — crawler is healthy.</div>
        ) : (
          <>
            <table className="w-full text-sm">
              <thead>
                <tr className="border-b border-gray-700 text-left">
                  <th className="px-4 py-3 text-xs text-gray-500 uppercase tracking-wider">URL</th>
                  <th className="px-4 py-3 text-xs text-gray-500 uppercase tracking-wider">Type</th>
                  <th className="px-4 py-3 text-xs text-gray-500 uppercase tracking-wider">Status</th>
                  <th className="px-4 py-3 text-xs text-gray-500 uppercase tracking-wider">Message</th>
                  <th className="px-4 py-3 text-xs text-gray-500 uppercase tracking-wider">Time</th>
                </tr>
              </thead>
              <tbody>
                {errors.map((e) => (
                  <tr key={e.id} className="border-b border-gray-800 hover:bg-gray-800/40 text-xs">
                    <td className="px-4 py-3 font-mono text-gray-300 max-w-xs truncate" title={e.url}>
                      {e.url}
                    </td>
                    <td className="px-4 py-3 text-gray-400">{e.error_type}</td>
                    <td className="px-4 py-3">
                      {e.status_code > 0 && (
                        <span className={`px-1.5 py-0.5 rounded text-xs font-mono ${statusBadgeColor(e.status_code)}`}>
                          {e.status_code}
                        </span>
                      )}
                    </td>
                    <td className="px-4 py-3 text-gray-400 max-w-xs truncate" title={e.message}>
                      {e.message}
                    </td>
                    <td className="px-4 py-3 text-gray-500 whitespace-nowrap">
                      {new Date(e.occurred_at).toLocaleTimeString()}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>

            {/* Pagination */}
            <div className="px-4 py-3 border-t border-gray-700 flex items-center gap-2 text-sm">
              <button
                onClick={() => setPage((p) => Math.max(0, p - 1))}
                disabled={page === 0}
                className="px-3 py-1 bg-gray-800 rounded-lg disabled:opacity-40 hover:bg-gray-700 transition-colors text-gray-300"
              >
                ← Prev
              </button>
              <span className="text-gray-500 text-xs">Page {page + 1}</span>
              <button
                onClick={() => setPage((p) => p + 1)}
                disabled={errors.length < PAGE_SIZE}
                className="px-3 py-1 bg-gray-800 rounded-lg disabled:opacity-40 hover:bg-gray-700 transition-colors text-gray-300"
              >
                Next →
              </button>
            </div>
          </>
        )}
      </div>
    </div>
  )
}
