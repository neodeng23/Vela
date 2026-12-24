import { lazy, Suspense } from 'react'
import { createRootRoute, createRoute, createRouter } from '@tanstack/react-router'
import { Shell } from './components'
import HomePage from './pages/Home'
import LibraryPage from './pages/Library'
import SearchPage, { NotFound, WorkPage } from './pages/Work'
import WatchPage from './pages/Watch'

const AdminPage = lazy(() => import('./pages/Admin'))

function AdminRoute() {
  return (
    <Suspense fallback={<div className="py-8 text-sm text-muted">加载管理区…</div>}>
      <AdminPage />
    </Suspense>
  )
}

const rootRoute = createRootRoute({
  component: Shell,
  notFoundComponent: NotFound,
})

const indexRoute = createRoute({ getParentRoute: () => rootRoute, path: '/', component: HomePage })
const libraryRoute = createRoute({ getParentRoute: () => rootRoute, path: '/library/$libraryId', component: LibraryPage })
const workRoute = createRoute({ getParentRoute: () => rootRoute, path: '/work/$workId', component: WorkPage })
const watchRoute = createRoute({ getParentRoute: () => rootRoute, path: '/watch/$workId', component: WatchPage })
const searchRoute = createRoute({ getParentRoute: () => rootRoute, path: '/search', component: SearchPage })
const adminRoute = createRoute({ getParentRoute: () => rootRoute, path: '/admin', component: AdminRoute })

const routeTree = rootRoute.addChildren([indexRoute, libraryRoute, workRoute, watchRoute, searchRoute, adminRoute])

export const router = createRouter({ routeTree, defaultPreload: 'intent' })

declare module '@tanstack/react-router' {
  interface Register {
    router: typeof router
  }
}
