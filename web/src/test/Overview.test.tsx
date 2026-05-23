import { render, screen } from '@testing-library/react'
import { describe, it, expect, vi } from 'vitest'
import { Overview } from '../pages/Overview'

// Mock the useLiveMetrics hook
vi.mock('../hooks/useLiveMetrics', () => ({
  useLiveMetrics: () => ({
    history: [],
    latest: {
      timestamp: new Date().toISOString(),
      qps: 18.3,
      pages_total: 1024,
      pages_deduped: 87,
      urls_discovered: 5312,
      errors: 3,
      frontier_depth: 820,
      active_workers: 10,
    },
    connected: true,
  }),
}))

describe('Overview page', () => {
  it('renders stat cards', () => {
    render(<Overview />)
    expect(screen.getByText('Pages / sec')).toBeTruthy()
    expect(screen.getByText('Pages total')).toBeTruthy()
    expect(screen.getByText('Active workers')).toBeTruthy()
  })

  it('shows Live badge when connected', () => {
    render(<Overview />)
    expect(screen.getByText('Live')).toBeTruthy()
  })

  it('shows QPS value from latest snapshot', () => {
    render(<Overview />)
    expect(screen.getByText('18.3')).toBeTruthy()
  })
})
