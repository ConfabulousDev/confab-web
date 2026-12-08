import { useState, type ReactNode } from 'react'
import { QueryClientProvider } from '@tanstack/react-query'
import { createTestQueryClient } from '../src/test/queryClient'

/**
 * A fresh React Query client per story (no retries, no shared cache), so
 * components that fetch through useQuery render without a provider of their
 * own (897f). Stories that seed data wrap their own provider inside it.
 */
export function StoryQueryClient({ children }: { children: ReactNode }) {
  const [client] = useState(createTestQueryClient)
  return <QueryClientProvider client={client}>{children}</QueryClientProvider>
}
