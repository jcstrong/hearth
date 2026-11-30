import { test } from 'node:test'
import assert from 'node:assert/strict'
import { refreshDelayMs } from './refresh'

test('refreshDelayMs (batch plan §5 A6)', () => {
  const table: { name: string; refresh: number; want: number | null }[] = [
    { name: '0: never', refresh: 0, want: null },
    { name: '60s', refresh: 60, want: 60_000 },
    { name: '600s', refresh: 600, want: 600_000 },
    { name: '86400s', refresh: 86_400, want: 86_400_000 },
  ]
  for (const t of table) assert.equal(refreshDelayMs({ refresh: t.refresh }), t.want, t.name)
})
