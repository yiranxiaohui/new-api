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
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { TooltipProvider } from '@/components/ui/tooltip'
import { api } from '@/lib/api'
import { Route } from '@/routes/_authenticated/workspaces/admin'
import { useAuthStore } from '@/stores/auth-store'

import { AdminWorkspaces } from '..'
import type { AdminWorkspace } from '../types'

const workspace: AdminWorkspace = {
  id: 42,
  owner_id: 7,
  owner_name: 'owner7',
  name: 'Design team',
  wallet_quota: 3000000,
  wallet_reserved: 500000,
  created_at: 1735732800,
  member_count: 3,
  plan: 'Studio',
  seats: 4,
  billing_group: 'default',
  group_ratios: { vip: 0.8 },
  closed: false,
  can_edit: true,
  revision: 'revision-1',
}

let client: QueryClient
beforeEach(() => {
  vi.spyOn(window, 'scrollTo').mockImplementation(() => {})
  localStorage.clear()
  useAuthStore.getState().auth.setUser({ id: 1, username: 'admin', role: 100 })
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
})
afterEach(() => {
  client.clear()
  useAuthStore.getState().auth.reset()
  vi.restoreAllMocks()
  localStorage.clear()
})

async function renderPage(rows: AdminWorkspace[] = [workspace], search = '') {
  const get = vi.spyOn(api, 'get').mockImplementation(async (url) => {
    if (url === '/api/group/') {
      return { data: { success: true, data: ['default', 'vip'] } }
    }
    if (url === '/api/verify/methods') {
      return {
        data: {
          success: true,
          data: {
            scope: 'workspace.manage',
            methods: [{ method: '2fa', available: true }],
            oauth_providers: [],
            password_encryption_enabled: false,
          },
        },
      }
    }
    if (url !== '/api/admin/workspaces') throw new Error(url)
    return {
      data: { success: true, data: { items: rows, total: rows.length } },
    }
  })
  const post = vi.spyOn(api, 'post').mockResolvedValue({
    data: {
      success: true,
      data: {
        proof_token: 'verification',
        method: '2fa',
        scope: 'workspace.manage',
        expires_at: Math.floor(Date.now() / 1000) + 60,
      },
    },
  })
  const put = vi
    .spyOn(api, 'put')
    .mockResolvedValue({ data: { success: true, data: null } })
  const root = createRootRoute()
  const auth = createRoute({ getParentRoute: () => root, id: '_authenticated' })
  const page = createRoute({
    getParentRoute: () => auth,
    path: 'workspaces/admin',
    validateSearch: Route.options.validateSearch,
    beforeLoad: Route.options.beforeLoad as () => void,
    component: () => (
      <TooltipProvider>
        <AdminWorkspaces />
      </TooltipProvider>
    ),
  })
  const forbidden = createRoute({
    getParentRoute: () => root,
    path: '/403',
    component: () => <p>Forbidden</p>,
  })
  const router = createRouter({
    routeTree: root.addChildren([auth.addChildren([page]), forbidden]),
    history: createMemoryHistory({
      initialEntries: [`/workspaces/admin${search}`],
    }),
  })
  await router.load()
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
  return { get, put, post, user: userEvent.setup() }
}

it('redirects non-admin users without loading the workspace list', async () => {
  useAuthStore.getState().auth.setUser({ id: 7, username: 'owner7', role: 1 })
  const { get } = await renderPage()
  expect(await screen.findByText('Forbidden')).toBeVisible()
  expect(get).not.toHaveBeenCalled()
})

it('sends search and status to the server and shows an empty result', async () => {
  const { get } = await renderPage(
    [],
    '?filter=absent&status=%5B%22closed%22%5D'
  )
  expect(await screen.findByText('No workspaces found')).toBeVisible()
  expect(get).toHaveBeenCalledWith(
    '/api/admin/workspaces',
    expect.objectContaining({
      params: { keyword: 'absent', status: 'closed', p: 1, page_size: 20 },
    })
  )
})

it('shows workspace prices and seats and prevents edits to dissolved workspaces', async () => {
  const longName = 'Studio'.repeat(12)
  await renderPage([
    workspace,
    {
      ...workspace,
      id: 44,
      name: longName,
      closed: true,
      can_edit: false,
      group_ratios: null,
    },
  ])
  const row = await screen.findByRole('row', { name: /Design team/ })
  expect(within(row).getByText('3 / 4')).toBeVisible()
  expect(within(row).getByText('0.8x')).toBeVisible()
  const closed = screen.getByRole('row', { name: /Dissolved/ })
  expect(within(closed).getByText(longName)).toBeInTheDocument()
  expect(within(closed).getByRole('button', { name: 'Edit' })).toBeDisabled()
})

it('shows group prices on mobile cards and opens the matching editor', async () => {
  const matchMedia = window.matchMedia
  vi.spyOn(window, 'matchMedia').mockImplementation((query) => ({
    ...matchMedia(query),
    matches: query.includes('max-width'),
  }))
  const { user } = await renderPage([
    { ...workspace, group_ratios: { vip: 0, default: 0.6 } },
  ])
  expect(await screen.findByText('0x')).toBeVisible()
  expect(screen.queryByRole('table')).not.toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Show all tags' }))
  expect(await screen.findByText('0.6x')).toBeVisible()
  await user.keyboard('{Escape}')
  await user.click(screen.getByRole('button', { name: 'Edit' }))
  expect(screen.getByLabelText('Workspace name')).toHaveValue(workspace.name)
  expect(
    screen
      .getAllByRole('textbox', { name: 'Ratio' })
      .map((el) => el.getAttribute('value'))
  ).toEqual(['0', '0.6'])
})

it('validates ratios and saves a zero override only with a proof bound to the edited workspace', async () => {
  const { user, post, put } = await renderPage()
  await user.click(await screen.findByRole('button', { name: 'Edit' }))
  const name = screen.getByRole('textbox', { name: 'Workspace name' })
  const ratio = screen.getByRole('textbox', { name: 'Ratio' })
  const submit = screen.getByRole('button', { name: 'Save changes' })
  expect(submit).toBeDisabled()
  await user.clear(name)
  await user.type(name, '  Studio  ')
  await user.clear(ratio)
  await user.type(ratio, '101')
  await user.click(submit)
  expect(
    await screen.findByText(
      'Each group ratio must be a number between 0 and 100'
    )
  ).toBeVisible()
  expect(put).not.toHaveBeenCalled()
  await user.clear(ratio)
  await user.type(ratio, '0')
  await user.click(submit)
  const code = await screen.findByLabelText('Authenticator code or backup code')
  expect(put).not.toHaveBeenCalled()
  await user.type(code, '123456')
  await user.click(screen.getByRole('button', { name: 'Verify' }))
  await waitFor(() => expect(put).toHaveBeenCalledTimes(1))
  const [, op, options] = put.mock.calls[0]
  expect(put.mock.calls[0][0]).toBe('/api/admin/workspaces/42')
  expect(op).toMatchObject({
    workspace_id: 42,
    action: 'admin_update',
    revision: 'revision-1',
    name: 'Studio',
  })
  expect(JSON.parse((op as { group_ratios: string }).group_ratios)).toEqual({
    vip: 0,
  })
  expect(options).toMatchObject({
    headers: { 'X-Security-Proof': 'verification' },
    singleUseAuthorization: true,
  })
  expect(post).toHaveBeenCalledWith(
    '/api/verify',
    expect.objectContaining({ scope: 'workspace.manage', context: op }),
    expect.anything()
  )
  await waitFor(() => expect(name).not.toBeInTheDocument())
})

it('keeps edits after cancelling verification and after a failed save', async () => {
  const { user, put } = await renderPage()
  put.mockResolvedValue({ data: { success: false, message: 'Access denied' } })
  await user.click(await screen.findByRole('button', { name: 'Edit' }))
  await user.click(screen.getByRole('button', { name: 'Delete row' }))
  await user.click(screen.getByRole('button', { name: 'Save changes' }))
  await screen.findByLabelText('Authenticator code or backup code')
  await user.keyboard('{Escape}')
  expect(put).not.toHaveBeenCalled()
  await user.click(await screen.findByRole('button', { name: 'Save changes' }))
  await user.type(
    await screen.findByLabelText('Authenticator code or backup code'),
    '123456'
  )
  await user.click(screen.getByRole('button', { name: 'Verify' }))
  await waitFor(() =>
    expect(put).toHaveBeenCalledWith(
      '/api/admin/workspaces/42',
      expect.objectContaining({ group_ratios: '' }),
      expect.anything()
    )
  )
  expect(
    await screen.findByRole('button', { name: 'Save changes' })
  ).toBeEnabled()
  expect(
    screen.queryByRole('textbox', { name: 'Ratio' })
  ).not.toBeInTheDocument()
})
