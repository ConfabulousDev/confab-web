import { useState, type ReactNode } from 'react';
import { QueryClientProvider } from '@tanstack/react-query';
import { createSeededQueryClient, type QuerySeed } from './seededQueryClient';

/** Provides a story with one {@link createSeededQueryClient} client for its lifetime. */
export function SeededQueryProvider({ seeds, children }: { seeds: readonly QuerySeed[]; children: ReactNode }) {
  const [client] = useState(() => createSeededQueryClient(seeds));
  return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
}
