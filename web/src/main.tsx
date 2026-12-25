import React from 'react'
import { createRoot } from 'react-dom/client'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { RouterProvider } from '@tanstack/react-router'
import './theme.css'
import './player.css'
import { router } from './router'
import { LibraryFilterProvider } from './libraryFilter'

const queryClient = new QueryClient({
  defaultOptions: {
    queries: { staleTime: 15_000, refetchOnWindowFocus: false, retry: 1 },
  },
})

createRoot(document.getElementById('root')!).render(
  <React.StrictMode>
    <QueryClientProvider client={queryClient}>
      <LibraryFilterProvider>
        <RouterProvider router={router} />
      </LibraryFilterProvider>
    </QueryClientProvider>
  </React.StrictMode>,
)
