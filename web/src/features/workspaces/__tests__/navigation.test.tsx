/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  Outlet,
  RouterProvider,
} from '@tanstack/react-router'
import { act, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'

import { CommandMenu } from '@/components/command-menu'
import { AppSidebar } from '@/components/layout'
import { Search } from '@/components/search'
import { SidebarProvider, SidebarTrigger } from '@/components/ui/sidebar'
import { LayoutProvider } from '@/context/layout-provider'
import { SearchProvider } from '@/context/search-provider'
import { api } from '@/lib/api'
import { ROLE } from '@/lib/roles'
import { Route as WorkspaceRoute } from '@/routes/_authenticated/workspaces'
import { useAuthStore } from '@/stores/auth-store'

import type { Member } from '../types'

afterEach(() => {
  vi.unstubAllGlobals()
  useAuthStore.setState(useAuthStore.getInitialState(), true)
  window.localStorage.clear()
})

function workspace(id: number, name: string, role: Member['role']) {
  const me = { user_id: 1, username: 'sam', role, used: [0, 0, 0] }
  return {
    id,
    name,
    me,
    members: [me],
    invites: [],
    keys: [],
    subscriptions: [],
    groups: ['default'],
    wallet_quota: 500000,
    wallet_reserved: 0,
    billing_preference: 'subscription_first',
  }
}

async function renderConsole(path: string) {
  vi.spyOn(window, 'scrollTo').mockImplementation(() => {})
  const studio = workspace(12, 'Studio', 'owner')
  const lab = workspace(25, 'Lab', 'member')
  const team = workspace(36, 'Team', 'admin')
  team.wallet_quota = 0
  const spaces = [studio, lab, team]
  useAuthStore
    .getState()
    .auth.setUser({ id: 1, username: 'sam', role: ROLE.ADMIN })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  client.setQueryData(['status'], {})
  const get = vi.spyOn(api, 'get').mockImplementation(async (url) => {
    if (url === '/api/workspaces') {
      return { data: { success: true, data: spaces } }
    }
    if (url === '/api/workspaces/99') throw new Error('No access')
    const space = spaces.find((w) => url === `/api/workspaces/${w.id}`)
    return { data: { success: true, data: space ?? [] } }
  })
  const root = createRootRoute({
    component: () => (
      <LayoutProvider>
        <SearchProvider>
          <SidebarProvider>
            <SidebarTrigger />
            <AppSidebar />
            <Search />
            <Outlet />
          </SidebarProvider>
          <CommandMenu />
        </SearchProvider>
      </LayoutProvider>
    ),
  })
  const auth = createRoute({ getParentRoute: () => root, id: '_authenticated' })
  const dashboard = createRoute({
    getParentRoute: () => auth,
    path: 'dashboard',
  })
  const space = createRoute({
    getParentRoute: () => auth,
    path: 'workspaces/',
    validateSearch: WorkspaceRoute.options.validateSearch,
    component: WorkspaceRoute.options.component,
  })
  const router = createRouter({
    routeTree: root.addChildren([auth.addChildren([dashboard, space])]),
    history: createMemoryHistory({ initialEntries: [path] }),
  })
  await router.load()
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
  return { router, get }
}

it('switches the existing sidebar to workspace links and restores personal navigation on exit', async () => {
  const user = userEvent.setup()
  await renderConsole('/dashboard?space=25')
  const switcher = await screen.findByRole('button', {
    name: 'Switch workspace',
  })
  expect(switcher).toHaveTextContent('Personal space')
  expect(screen.getByRole('link', { name: 'API Keys' })).toHaveAttribute(
    'href',
    '/keys'
  )
  await user.click(switcher)
  await user.click(await screen.findByRole('menuitemradio', { name: 'Studio' }))
  await screen.findByRole('button', { name: 'Create API Key' })
  expect(switcher).toHaveAccessibleDescription('Studio')
  expect(screen.queryByRole('tablist')).not.toBeInTheDocument()
  expect(
    screen.queryByRole('link', { name: 'Channels' })
  ).not.toBeInTheDocument()
  expect(screen.getByRole('link', { current: 'page' })).toHaveAccessibleName(
    'API Keys'
  )
  expect(screen.getByRole('link', { name: 'Settings' })).toBeVisible()

  await user.click(switcher)
  await user.click(
    await screen.findByRole('menuitemradio', { name: 'Personal space' })
  )
  expect(await screen.findByRole('link', { name: 'Channels' })).toBeVisible()
  expect(screen.getByRole('link', { name: 'Wallet' })).toHaveAttribute(
    'href',
    '/wallet'
  )
})

it('follows keyboard navigation and browser history inside the same workspace', async () => {
  const user = userEvent.setup()
  const { router } = await renderConsole('/workspaces?space=12')
  await screen.findByRole('button', { name: 'Create API Key' })
  const logs = screen.getByRole('link', { name: 'Usage Logs' })
  logs.focus()
  await user.keyboard('{Enter}')
  expect(await screen.findByText('No usage records')).toBeVisible()
  expect(router.state.location.search).toEqual({ space: 12, section: 'usage' })
  expect(screen.getByRole('link', { current: 'page' })).toBe(logs)
  expect(logs).toHaveAttribute('data-active')
  expect(
    screen.getByRole('heading', { name: /Usage Logs.*Studio/ })
  ).toBeVisible()
  await act(() => router.history.back())
  expect(
    await screen.findByRole('button', { name: 'Create API Key' })
  ).toBeVisible()
})

it('keeps the selected section between teams and applies the new workspace role', async () => {
  const user = userEvent.setup()
  const { router } = await renderConsole('/workspaces?section=members&space=12')
  await screen.findByRole('button', { name: 'Create invitation link' })
  await user.click(screen.getByRole('button', { name: 'Switch workspace' }))
  await user.click(await screen.findByRole('menuitemradio', { name: 'Lab' }))
  expect(
    await screen.findByRole('link', { name: 'My limits', current: 'page' })
  ).toBeVisible()
  expect(router.state.location.search).toEqual({
    space: 25,
    section: 'members',
  })
  expect(
    screen.queryByRole('button', { name: 'Create invitation link' })
  ).not.toBeInTheDocument()
  expect(
    screen.queryByRole('link', { name: /Wallet|Settings|Profile/ })
  ).not.toBeInTheDocument()
})

it.each(['wallet', 'settings', 'unknown'])(
  'falls back to workspace keys for member links to %s',
  async (section) => {
    const { get } = await renderConsole(
      `/workspaces?space=25&section=${section}`
    )
    await screen.findByRole('button', { name: 'Create API Key' })
    expect(screen.getByRole('link', { current: 'page' })).toHaveAccessibleName(
      'API Keys'
    )
    expect(
      screen.queryByRole('button', { name: 'Dissolve workspace' })
    ).not.toBeInTheDocument()
    expect(get).not.toHaveBeenCalledWith(
      '/api/workspaces/25/wallet',
      expect.anything()
    )
  }
)

it('opens the workspace wallet for an unfunded team administrator without owner settings', async () => {
  await renderConsole('/workspaces?space=36')
  await screen.findByText('Workspace transactions')
  expect(screen.getByRole('link', { current: 'page' })).toHaveAccessibleName(
    'Wallet'
  )
  expect(
    screen.queryByRole('link', { name: 'Settings' })
  ).not.toBeInTheDocument()
})

it('keeps the switcher available without personal links when a workspace cannot load', async () => {
  await renderConsole('/workspaces?space=99')
  await screen.findByRole('button', { name: 'Retry' })
  expect(
    screen.getByRole('button', { name: 'Switch workspace' })
  ).not.toHaveTextContent('Personal space')
  expect(
    screen.queryByRole('link', { name: 'API Keys' })
  ).not.toBeInTheDocument()
})

it('keeps workspace choices above the mobile drawer and closes it after selection', async () => {
  vi.stubGlobal('innerWidth', 390)
  const user = userEvent.setup()
  await renderConsole('/workspaces?space=12&section=usage')
  await screen.findByText('No usage records')
  await user.click(screen.getByRole('button', { name: 'Toggle Sidebar' }))
  await user.click(
    await screen.findByRole('button', { name: 'Switch workspace' })
  )
  const menu = await screen.findByRole('menu')
  // The mobile sheet uses z-60. The popup's positioner creates its own stacking context.
  expect(menu.closest('[data-slot=dropdown-menu-positioner]')).toHaveClass(
    'z-70'
  )
  expect(
    screen.getByRole('menuitemradio', { name: 'Studio', checked: true })
  ).toBeVisible()
  await user.click(screen.getByRole('menuitemradio', { name: 'Lab' }))
  expect(
    await screen.findByRole('heading', { name: /Usage Logs.*Lab/ })
  ).toBeVisible()
  expect(
    screen.queryByRole('dialog', { name: 'Sidebar' })
  ).not.toBeInTheDocument()
})

it('search only offers permitted workspace links and opens the selected section in that workspace', async ({
  onTestFinished,
}) => {
  // jsdom lacks the Web Animations API used by the command menu scroll area.
  if (!HTMLElement.prototype.getAnimations) {
    HTMLElement.prototype.getAnimations = () => []
    onTestFinished(() => {
      Reflect.deleteProperty(HTMLElement.prototype, 'getAnimations')
    })
  }
  const user = userEvent.setup()
  const { router } = await renderConsole('/workspaces?space=25&section=members')
  await screen.findByRole('link', { name: 'My limits' })
  await user.click(screen.getByRole('button', { name: 'Search' }))
  const logs = await screen.findByRole('option', { name: 'Usage Logs' })
  expect(
    screen.queryByRole('option', { name: /Profile|Wallet|Settings|Channels/ })
  ).not.toBeInTheDocument()
  await user.click(logs)
  expect(await screen.findByText('No usage records')).toBeVisible()
  expect(router.state.location.search).toEqual({ space: 25, section: 'usage' })
})

it('leaves owner settings when refreshing reveals a membership downgrade', async () => {
  const user = userEvent.setup()
  const { get } = await renderConsole('/workspaces?space=12&section=settings')
  expect(
    await screen.findByRole('button', { name: 'Dissolve workspace' })
  ).toBeDisabled()
  get.mockResolvedValueOnce({
    data: { success: true, data: workspace(12, 'Studio', 'member') },
  })
  await user.click(screen.getByRole('button', { name: 'Refresh' }))
  expect(
    await screen.findByRole('link', { name: 'API Keys', current: 'page' })
  ).toBeVisible()
  expect(
    screen.queryByRole('link', { name: /Wallet|Settings/ })
  ).not.toBeInTheDocument()
  expect(
    screen.queryByRole('button', { name: 'Dissolve workspace' })
  ).not.toBeInTheDocument()
})
