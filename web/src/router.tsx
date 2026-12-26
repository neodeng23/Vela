import { lazy, Suspense } from 'react'
import { createRootRoute, createRoute, createRouter } from '@tanstack/react-router'
import { Shell } from './components'
import HomePage from './pages/Home'
import LibraryPage from './pages/Library'
import SearchPage, { NotFound, WorkPage } from './pages/Work'
import { PersonPage, TagPage } from './pages/Entity'
import SettingsPlaybackPage from './pages/SettingsPlayback'
import { CategoryPage, SeriesPage } from './pages/Category'
import FoldersPage from './pages/Folders'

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
const categoryRoute = createRoute({ getParentRoute: () => rootRoute, path: '/category/$libraryId/$categoryPath', component: CategoryPage })
const seriesRoute = createRoute({ getParentRoute: () => rootRoute, path: '/series/$seriesId', component: SeriesPage })
const foldersRoute = createRoute({ getParentRoute: () => rootRoute, path: '/folders', component: FoldersPage })
const workRoute = createRoute({ getParentRoute: () => rootRoute, path: '/work/$workId', component: WorkPage })
const searchRoute = createRoute({ getParentRoute: () => rootRoute, path: '/search', component: SearchPage })
const adminRoute = createRoute({ getParentRoute: () => rootRoute, path: '/admin', component: AdminRoute })
const personRoute = createRoute({ getParentRoute: () => rootRoute, path: '/person/$id', component: PersonPage })
const tagRoute = createRoute({ getParentRoute: () => rootRoute, path: '/tag/$id', component: TagPage })
const playbackSettingsRoute = createRoute({ getParentRoute: () => rootRoute, path: '/settings/playback', component: SettingsPlaybackPage })

const routeTree = rootRoute.addChildren([indexRoute, libraryRoute, categoryRoute, seriesRoute, foldersRoute, workRoute, searchRoute, adminRoute, personRoute, tagRoute, playbackSettingsRoute])

export const router = createRouter({ routeTree, defaultPreload: 'intent' })

declare module '@tanstack/react-router' {
  interface Register {
    router: typeof router
  }
}
