import { render, screen, fireEvent } from '@testing-library/react'
import { describe, it, expect, vi } from 'vitest'
import { BlacklistManager } from '../pages/BlacklistManager'

const mockEntries = [
  { id: 1, domain: 'spam.com', reason: 'spider trap', added_at: new Date().toISOString() },
  { id: 2, domain: 'bad.org', reason: 'malware', added_at: new Date().toISOString() },
]

const mockAddMutation = { mutate: vi.fn(), isPending: false, isError: false }
const mockRemoveMutation = { mutate: vi.fn(), isPending: false }

vi.mock('../hooks/useApi', () => ({
  useBlacklist: () => ({ data: mockEntries, isLoading: false, error: null }),
  useAddBlacklist: () => mockAddMutation,
  useRemoveBlacklist: () => mockRemoveMutation,
}))

describe('BlacklistManager', () => {
  it('renders domain list', () => {
    render(<BlacklistManager />)
    expect(screen.getByText('spam.com')).toBeTruthy()
    expect(screen.getByText('bad.org')).toBeTruthy()
  })

  it('shows domain count', () => {
    render(<BlacklistManager />)
    expect(screen.getByText('2 domains blocked')).toBeTruthy()
  })

  it('calls addMutation on form submit', () => {
    render(<BlacklistManager />)
    const domainInput = screen.getByPlaceholderText('example.com')
    fireEvent.change(domainInput, { target: { value: 'evil.com' } })
    const form = domainInput.closest('form')!
    fireEvent.submit(form)
    expect(mockAddMutation.mutate).toHaveBeenCalledWith({ domain: 'evil.com', reason: '' })
  })

  it('calls removeMutation when trash icon clicked', () => {
    render(<BlacklistManager />)
    const removeButtons = screen.getAllByTitle('Remove from blacklist')
    fireEvent.click(removeButtons[0])
    expect(mockRemoveMutation.mutate).toHaveBeenCalledWith('spam.com')
  })
})
