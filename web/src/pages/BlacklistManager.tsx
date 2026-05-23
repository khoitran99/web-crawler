import { useState } from 'react'
import { Trash2, Plus, ShieldOff } from 'lucide-react'
import { useBlacklist, useAddBlacklist, useRemoveBlacklist } from '../hooks/useApi'

export function BlacklistManager() {
  const { data: entries = [], isLoading, error } = useBlacklist()
  const addMutation    = useAddBlacklist()
  const removeMutation = useRemoveBlacklist()

  const [domain, setDomain] = useState('')
  const [reason, setReason] = useState('')

  function handleAdd(e: React.FormEvent) {
    e.preventDefault()
    if (!domain.trim()) return
    addMutation.mutate({ domain: domain.trim(), reason: reason.trim() })
    setDomain('')
    setReason('')
  }

  return (
    <div className="space-y-6">
      <div className="flex items-center gap-2">
        <ShieldOff className="w-5 h-5 text-red-400" />
        <h1 className="text-xl font-semibold text-gray-100">Domain Blacklist</h1>
        <span className="ml-auto text-xs text-gray-500">{entries.length} domains blocked</span>
      </div>

      {/* Add form */}
      <form
        onSubmit={handleAdd}
        className="bg-gray-900 border border-gray-700 rounded-xl p-4 space-y-3"
      >
        <h2 className="text-sm font-medium text-gray-400">Add domain</h2>
        <div className="flex gap-3">
          <input
            type="text"
            placeholder="example.com"
            value={domain}
            onChange={(e) => setDomain(e.target.value)}
            className="flex-1 bg-gray-800 border border-gray-600 rounded-lg px-3 py-2 text-sm text-gray-100 placeholder-gray-500 focus:outline-none focus:border-blue-500"
            required
          />
          <input
            type="text"
            placeholder="Reason (optional)"
            value={reason}
            onChange={(e) => setReason(e.target.value)}
            className="flex-1 bg-gray-800 border border-gray-600 rounded-lg px-3 py-2 text-sm text-gray-100 placeholder-gray-500 focus:outline-none focus:border-blue-500"
          />
          <button
            type="submit"
            disabled={addMutation.isPending || !domain.trim()}
            className="flex items-center gap-1.5 bg-red-700 hover:bg-red-600 disabled:opacity-50 text-white text-sm font-medium px-4 py-2 rounded-lg transition-colors"
          >
            <Plus className="w-4 h-4" />
            Block
          </button>
        </div>
        {addMutation.isError && (
          <p className="text-red-400 text-xs">Failed to add domain. Please try again.</p>
        )}
      </form>

      {/* Table */}
      <div className="bg-gray-900 border border-gray-700 rounded-xl overflow-hidden">
        {isLoading ? (
          <div className="py-12 text-center text-gray-500 text-sm">Loading…</div>
        ) : error ? (
          <div className="py-12 text-center text-red-400 text-sm">Failed to load blacklist</div>
        ) : entries.length === 0 ? (
          <div className="py-12 text-center text-gray-600 text-sm">No domains blacklisted yet.</div>
        ) : (
          <table className="w-full text-sm">
            <thead>
              <tr className="border-b border-gray-700 text-left">
                <th className="px-4 py-3 text-xs text-gray-500 uppercase tracking-wider">Domain</th>
                <th className="px-4 py-3 text-xs text-gray-500 uppercase tracking-wider">Reason</th>
                <th className="px-4 py-3 text-xs text-gray-500 uppercase tracking-wider">Added</th>
                <th className="px-4 py-3 w-12" />
              </tr>
            </thead>
            <tbody>
              {entries.map((e) => (
                <tr key={e.id} className="border-b border-gray-800 hover:bg-gray-800/40 transition-colors">
                  <td className="px-4 py-3 font-mono text-gray-200">{e.domain}</td>
                  <td className="px-4 py-3 text-gray-400">{e.reason || <span className="text-gray-600">—</span>}</td>
                  <td className="px-4 py-3 text-gray-500 text-xs">
                    {new Date(e.added_at).toLocaleString()}
                  </td>
                  <td className="px-4 py-3">
                    <button
                      onClick={() => removeMutation.mutate(e.domain)}
                      disabled={removeMutation.isPending}
                      className="p-1.5 text-gray-500 hover:text-red-400 hover:bg-red-900/30 rounded-lg transition-colors"
                      title="Remove from blacklist"
                    >
                      <Trash2 className="w-4 h-4" />
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
    </div>
  )
}
