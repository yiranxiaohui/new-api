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
  RouterProvider,
} from '@tanstack/react-router'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'

import { ThemeProvider } from '@/context/theme-provider'
import { api } from '@/lib/api'
import { Route as JoinWorkspaceRoute } from '@/routes/join-workspace'
import { useAuthStore } from '@/stores/auth-store'

const invitationCode = 'a'.repeat(64)

afterEach(() => {
  window.location.hash = ''
  useAuthStore.setState(useAuthStore.getInitialState(), true)
  vi.restoreAllMocks()
})

async function renderJoinWorkspace(hash = invitationCode) {
  window.location.hash = hash ? `#${hash}` : ''
  const root = createRootRoute()
  const join = createRoute({
    getParentRoute: () => root,
    path: 'join-workspace',
    component: JoinWorkspaceRoute.options.component,
  })
  const router = createRouter({
    routeTree: root.addChildren([join]),
    history: createMemoryHistory({ initialEntries: ['/join-workspace'] }),
  })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })

  await router.load()
  render(
    <QueryClientProvider client={client}>
      <ThemeProvider>
        <RouterProvider router={router} />
      </ThemeProvider>
    </QueryClientProvider>
  )
}

it('shows the signed-in identity and a full-width accept action for a valid invite', async () => {
  useAuthStore.getState().auth.setUser({
    id: 7,
    username: 'test01',
    display_name: 'Test User',
    role: 1,
  })

  await renderJoinWorkspace()

  expect(
    screen.getByRole('heading', { name: 'Accept invitation' })
  ).toBeVisible()
  expect(screen.getByText('Signed in as Test User')).toBeVisible()
  expect(
    screen.getByRole('button', { name: 'Accept invitation · test01' })
  ).toHaveClass('w-full')
})

it('shows an actionable error state when accepting an invite fails', async () => {
  useAuthStore.getState().auth.setUser({
    id: 7,
    username: 'test01',
    role: 1,
  })
  vi.spyOn(api, 'post').mockRejectedValue(new Error('Invitation failed'))

  await renderJoinWorkspace()
  await userEvent
    .setup()
    .click(screen.getByRole('button', { name: 'Accept invitation · test01' }))

  expect(await screen.findByRole('alert')).toHaveTextContent(
    'Invitation failed'
  )
})

it('explains invalid invitations and offers a safe way home', async () => {
  await renderJoinWorkspace('invalid')

  expect(screen.getByRole('alert')).toHaveTextContent(
    'This invitation is invalid or expired'
  )
  expect(screen.getByRole('button', { name: 'Back to Home' })).toHaveAttribute(
    'href',
    '/'
  )
})
