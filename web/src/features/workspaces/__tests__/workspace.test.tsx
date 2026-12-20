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
import { afterEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { Workspaces } from '..'
import { Members } from '../members'
import type { Member, WorkspaceData, Manage } from '../types'
import { WorkspaceKeys } from '../usage'

const member: Member = {
  username: 'alex',
  user_id: 2,
  role: 'member',
  disabled: false,
  used: [0, 0, 0],
  daily: 0,
  weekly: 0,
  monthly: 0,
  rpm: 0,
  concurrency: 0,
  groups: '',
  models: '',
}
const owner: Member = { ...member, role: 'owner', user_id: 1, username: 'sam' }
const data: WorkspaceData = {
  id: 12,
  name: 'Studio',
  owner_id: 1,
  me: owner,
  members: [owner, member],
  keys: [],
  groups: ['default'],
  invites: [],
  subscriptions: [
    {
      id: 3,
      title: 'Team',
      amount_total: 10000,
      amount_used: 0,
      start_time: 0,
      end_time: 2000000000,
      next_reset_time: 0,
      seats: 2,
      user_group: 'default',
      window_start: '',
      window_end: '',
      window_timezone: 'UTC',
    },
  ],
}
afterEach(() => {
  vi.restoreAllMocks()
})

it('submits the workspace name by clicking Create and opens the new workspace', async () => {
  const u = userEvent.setup()
  const post = vi
    .spyOn(api, 'post')
    .mockResolvedValue({ data: { success: true, data: { id: 12 } } })
  const root = createRootRoute()
  const create = createRoute({
    getParentRoute: () => root,
    path: '/create',
    component: () => <Workspaces />,
  })
  const target = createRoute({
    getParentRoute: () => root,
    path: '/workspaces',
    component: () => <div>Opened Studio</div>,
  })
  const router = createRouter({
    history: createMemoryHistory({ initialEntries: ['/create'] }),
    routeTree: root.addChildren([create, target]),
  })
  render(
    <QueryClientProvider client={new QueryClient()}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
  await u.type(await screen.findByLabelText('Workspace name'), ' Studio ')
  await u.click(screen.getByRole('button', { name: 'Create workspace' }))
  expect(await screen.findByText('Opened Studio')).toBeInTheDocument()
  expect(post).toHaveBeenCalledWith(
    '/api/workspaces',
    { name: 'Studio' },
    expect.any(Object)
  )
  expect(router.state.location.search).toMatchObject({ space: 12 })
})

it('keeps member settings editable after a failed save and sends the selected limits', async () => {
  const u = userEvent.setup()
  const manage = vi
    .fn<Manage>()
    .mockResolvedValueOnce(false)
    .mockResolvedValue(true)
  render(<Members data={data} busy={false} manage={manage} />)
  expect(
    screen.getByRole('button', { name: 'Create invitation link' })
  ).toBeDisabled()
  await u.click(screen.getAllByRole('button', { name: 'Edit' })[1])
  const dialog = within(await screen.findByRole('dialog'))
  const rpm = dialog.getByLabelText('RPM')
  await u.clear(rpm)
  await u.type(rpm, '12')
  await u.click(dialog.getByRole('switch', { name: 'Suspend member' }))
  await u.click(dialog.getByRole('button', { name: 'Save' }))
  await waitFor(() =>
    expect(manage).toHaveBeenCalledWith(
      expect.objectContaining({
        action: 'update',
        target: 2,
        disabled: true,
        limits: expect.objectContaining({ rpm: 12 }),
      }),
      expect.stringContaining('alex')
    )
  )
  expect(rpm).toHaveValue(12)
  await u.click(dialog.getByRole('button', { name: 'Save' }))
  await waitFor(() =>
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  )
})

it('allows a regular member to see their limits without management controls', () => {
  render(
    <Members
      data={{ ...data, me: member, members: [member] }}
      busy={false}
      manage={vi.fn()}
    />
  )
  expect(screen.getByText(/alex/)).toBeInTheDocument()
  expect(
    screen.queryByRole('button', { name: /Edit|Remove|invitation/i })
  ).not.toBeInTheDocument()
})

it('requires an available group and a nonblank name for a new key', async () => {
  const u = userEvent.setup()
  const manage = vi.fn<Manage>().mockResolvedValue(true)
  const view = render(
    <WorkspaceKeys
      data={{ ...data, groups: null }}
      busy={false}
      manage={manage}
    />
  )
  const create = screen.getByRole('button', { name: 'Create API Key' })
  const name = screen.getByRole('textbox', { name: 'Name' })
  await u.type(name, 'CI')
  expect(create).toBeDisabled()
  view.rerender(<WorkspaceKeys data={data} busy={false} manage={manage} />)
  await u.click(create)
  expect(manage).toHaveBeenCalledWith(
    { action: 'key', name: 'CI', group: 'default' },
    expect.stringContaining('CI')
  )
  await waitFor(() => expect(name).toHaveValue(''))
  expect(create).toBeDisabled()
})
