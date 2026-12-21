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

import { SubscriptionPurchaseDialog } from '@/features/subscriptions/components/dialogs/subscription-purchase-dialog'
import { subscriptionPlanSchema } from '@/features/subscriptions/types'
import { WalletRecharge } from '@/features/wallet/wallet-recharge'
import { api } from '@/lib/api'

import { Workspaces } from '..'
import { Members } from '../members'
import type { Member, WorkspaceData, Manage } from '../types'
import { WorkspaceKeys } from '../usage'
import { WorkspaceWallet } from '../wallet'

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
  wallet_quota: 0,
  wallet_reserved: 0,
  billing_preference: 'subscription_first',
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

it('loads a workspace key once and allows repeated copies', async () => {
  const u = userEvent.setup()
  const post = vi
    .spyOn(api, 'post')
    .mockResolvedValue({
      data: { success: true, data: { key: 'sk-workspace-secret' } },
    })
  const writeText = vi
    .spyOn(navigator.clipboard, 'writeText')
    .mockResolvedValue()

  render(
    <WorkspaceKeys
      data={{
        ...data,
        keys: [
          { id: 55, name: 'CI', group: 'default', created_time: 1 },
        ],
      }}
      busy={false}
      manage={vi.fn()}
    />
  )

  const copy = screen.getByRole('button', { name: 'Copy API key: CI' })
  await u.click(copy)
  await waitFor(() =>
    expect(writeText).toHaveBeenCalledWith('sk-workspace-secret')
  )
  await u.click(copy)

  await waitFor(() => expect(writeText).toHaveBeenCalledTimes(2))
  expect(post).toHaveBeenCalledExactlyOnceWith(
    '/api/workspaces/12/keys/55/key',
    {},
    expect.any(Object)
  )
})

it('pays for a team plan only from the selected wallet after verification', async () => {
  const u = userEvent.setup()
  const post = vi
    .spyOn(api, 'post')
    .mockResolvedValue({ data: { success: true } })
  const authorize = vi
    .fn()
    .mockResolvedValueOnce(undefined)
    .mockResolvedValue('checkout-proof')
  const plan = subscriptionPlanSchema.parse({
    id: 17,
    title: 'Studio',
    price_amount: 1,
    duration_unit: 'month',
    duration_value: 1,
    quota_reset_period: 'never',
    enabled: true,
    sort_order: 1,
    workspace_seats: 3,
    max_purchase_per_user: 0,
    total_amount: 100,
  })
  const onPurchaseSuccess = vi.fn()
  render(
    <QueryClientProvider client={new QueryClient()}>
      <SubscriptionPurchaseDialog
        open
        onOpenChange={vi.fn()}
        plan={{ plan }}
        userQuota={0}
        workspace={{
          id: data.id,
          name: data.name,
          balance: 5000000,
          authorize,
        }}
        onPurchaseSuccess={onPurchaseSuccess}
      />
    </QueryClientProvider>
  )
  const workspace = await screen.findByRole('button', {
    name: 'Pay from workspace balance',
  })
  expect(
    screen.getByRole('button', { name: 'Pay from personal balance' })
  ).toBeDisabled()
  expect(workspace).toBeEnabled()
  await u.click(workspace)
  expect(authorize).toHaveBeenCalledWith('workspace_balance', 17)
  expect(post).not.toHaveBeenCalled()
  await u.click(workspace)
  expect(post).toHaveBeenCalledExactlyOnceWith(
    '/api/subscription/balance/pay',
    { plan_id: 17, workspace_id: data.id, source: 'workspace_balance' },
    { headers: { 'X-Security-Proof': 'checkout-proof' } }
  )
  expect(onPurchaseSuccess).toHaveBeenCalledOnce()
})

it('does not redeem to a personal wallet when workspace verification is canceled', async () => {
  const u = userEvent.setup()
  const post = vi
    .spyOn(api, 'post')
    .mockResolvedValue({ data: { success: true, data: 500000 } })
  vi.spyOn(api, 'get').mockResolvedValue({ data: { success: true, data: {} } })
  const authorize = vi
    .fn()
    .mockResolvedValueOnce(undefined)
    .mockResolvedValue('redeem-proof')
  const onUpdate = vi.fn().mockResolvedValue(undefined)
  render(
    <QueryClientProvider client={new QueryClient()}>
      <WalletRecharge
        workspace={{ id: data.id, authorize }}
        onUpdate={onUpdate}
        topup={{
          topupInfo: null,
          presetAmounts: [],
          loading: false,
          refetch: vi.fn(),
        }}
      />
    </QueryClientProvider>
  )
  const field = screen.getByPlaceholderText('Enter your redemption code')
  await u.type(field, ' abc ')
  const redeem = screen.getByRole('button', { name: 'Redeem' })
  await u.click(redeem)
  await waitFor(() =>
    expect(authorize).toHaveBeenCalledWith(
      'redeem',
      'ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad',
      0,
      'Redeem'
    )
  )
  expect(post).not.toHaveBeenCalled()
  expect(field).toHaveValue(' abc ')
  await u.click(redeem)
  await waitFor(() => expect(onUpdate).toHaveBeenCalledOnce())
  expect(post).toHaveBeenCalledExactlyOnceWith(
    '/api/workspaces/12/redeem',
    { key: 'abc' },
    expect.objectContaining({ headers: { 'X-Security-Proof': 'redeem-proof' } })
  )
  expect(field).toHaveValue('')
})

it('loads only the selected workspace ledger and submits a change to wallet-only billing', async () => {
  const u = userEvent.setup()
  const manage = vi.fn<Manage>().mockResolvedValue(true)
  const get = vi.spyOn(api, 'get').mockImplementation(async (url) => {
    if (url === '/api/workspaces/12/wallet') {
      return {
        data: {
          success: true,
          data: [
            {
              id: 37,
              user_id: 2,
              kind: 'refund',
              delta: 42,
              balance_after: 400,
              reference: 'job-123',
              created_at: 1700000000,
            },
          ],
        },
      }
    }
    return { data: { success: true, data: {} } }
  })
  render(
    <QueryClientProvider client={new QueryClient()}>
      <WorkspaceWallet data={data} manage={manage} busy={false} />
    </QueryClientProvider>
  )
  expect(await screen.findByText('job-123')).toBeInTheDocument()
  expect(screen.getByText(/Refund · alex #2/)).toBeInTheDocument()
  expect(get).toHaveBeenCalledWith(
    '/api/workspaces/12/wallet',
    expect.objectContaining({ params: { before: 0 } })
  )
  await u.click(screen.getByText('Subscription First'))
  await u.click(await screen.findByRole('option', { name: 'Wallet Only' }))
  expect(manage).toHaveBeenCalledWith(
    { action: 'billing', name: 'wallet_only' },
    'Wallet Only'
  )
})
