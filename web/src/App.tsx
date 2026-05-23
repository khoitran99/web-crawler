import { useState } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { LayoutDashboard, ShieldOff, AlertTriangle, Activity } from 'lucide-react'
import { Overview } from './pages/Overview'
import { BlacklistManager } from './pages/BlacklistManager'
import { ErrorLog } from './pages/ErrorLog'
import { ControlPanel } from './pages/ControlPanel'

const queryClient = new QueryClient()

type Page = 'overview' | 'blacklist' | 'errors' | 'control'

const NAV: { id: Page; label: string; icon: React.ReactNode }[] = [
  { id: 'overview',  label: 'Overview',      icon: <LayoutDashboard className="w-4 h-4" /> },
  { id: 'control',   label: 'Control Panel', icon: <Activity className="w-4 h-4" /> },
  { id: 'blacklist', label: 'Blacklist',      icon: <ShieldOff className="w-4 h-4" /> },
  { id: 'errors',    label: 'Error Log',      icon: <AlertTriangle className="w-4 h-4" /> },
]

function Shell() {
  const [page, setPage] = useState<Page>('overview')

  const pageMap: Record<Page, React.ReactNode> = {
    overview:  <Overview />,
    blacklist: <BlacklistManager />,
    errors:    <ErrorLog />,
    control:   <ControlPanel />,
  }

  return (
    <div className="flex min-h-screen bg-gray-950 text-gray-100">
      {/* Sidebar */}
      <nav className="w-56 shrink-0 border-r border-gray-800 flex flex-col pt-6 px-3 gap-1">
        <div className="px-3 mb-6">
          <h1 className="text-sm font-bold text-gray-100 uppercase tracking-widest">Web Crawler</h1>
          <p className="text-xs text-gray-500 mt-0.5">Monitoring Dashboard</p>
        </div>
        {NAV.map((n) => (
          <button
            key={n.id}
            onClick={() => setPage(n.id)}
            className={`flex items-center gap-2.5 px-3 py-2 rounded-lg text-sm font-medium transition-colors ${
              page === n.id
                ? 'bg-blue-900/40 text-blue-400'
                : 'text-gray-400 hover:text-gray-100 hover:bg-gray-800'
            }`}
          >
            {n.icon}
            {n.label}
          </button>
        ))}
      </nav>

      {/* Main content */}
      <main className="flex-1 overflow-auto p-8">
        {pageMap[page]}
      </main>
    </div>
  )
}

function App() {
  return (
    <QueryClientProvider client={queryClient}>
      <Shell />
    </QueryClientProvider>
  )
}

export default App
