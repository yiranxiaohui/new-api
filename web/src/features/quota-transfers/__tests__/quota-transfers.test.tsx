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
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { afterEach, expect, it, vi } from 'vitest'

import { SettingsPageProvider } from '@/features/system-settings/components/settings-page-context'
import { api } from '@/lib/api'

import { QuotaTransferCard } from '../transfer-card'
import { QuotaTransferSettings } from '../transfer-settings'

const me = { id: 7, username: 'alice', quota: 5_000_000 }
const history = [
  {
    id: 'qt_out',
    from_user_id: 7,
    from_username: 'alice',
    to_user_id: 9,
    to_username: 'bob',
    quota: 1_000_000,
    created_at: 1_798_000_000,
  },
  {
    id: 'qt_in',
    from_user_id: 12,
    from_username: 'carol',
    to_user_id: 7,
    to_username: 'alice',
    quota: 500_000,
    created_at: 1_797_000_000,
  },
]

afterEach(() => vi.restoreAllMocks())

function mockTransferApi(options: { enabled?: boolean; failures?: number }) {
  let failures = options.failures ?? 0
  vi.spyOn(api, 'get').mockImplementation(async (url) => ({
    data: {
      success: true,
      data:
        url === '/api/verify/methods'
          ? {
              scope: 'quota.transfer',
              methods: [{ method: '2fa', available: true }],
              oauth_providers: [],
              password_encryption_enabled: false,
            }
          : {
              enabled: options.enabled ?? true,
              min_quota: 500_000,
              items: history,
              total: 2,
            },
    },
  }))
  return vi.spyOn(api, 'post').mockImplementation(async (url) => {
    if (url === '/api/verify') {
      return {
        data: {
          success: true,
          data: {
            proof_token: 'test-proof',
            method: '2fa',
            scope: 'quota.transfer',
            expires_at: Math.floor(Date.now() / 1000) + 300,
          },
        },
      }
    }
    if (failures > 0) {
      failures--
      throw new Error('Network error')
    }
    return { data: { success: true, data: history[0] } }
  })
}

function renderCard(onUpdate = vi.fn()) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <QuotaTransferCard user={me} onUpdate={onUpdate} />
    </QueryClientProvider>
  )
  return onUpdate
}

it('shows sent and received transfers with their direction', async () => {
  mockTransferApi({})
  renderCard()
  const rows = await screen.findAllByRole('listitem')
  expect(within(rows[0]).getByText('Sent to bob (ID: 9)')).toBeVisible()
  expect(rows[0]).toHaveTextContent(/-\$2/)
  expect(
    within(rows[1]).getByText('Received from carol (ID: 12)')
  ).toBeVisible()
  expect(rows[1]).toHaveTextContent(/\+\$1/)
})

it('stays hidden while transfers are disabled', async () => {
  mockTransferApi({ enabled: false })
  renderCard()
  await waitFor(() => expect(api.get).toHaveBeenCalled())
  expect(screen.queryByText('Transfer quota')).toBeNull()
})

it('explains invalid recipients and amounts without asking for verification', async () => {
  const post = mockTransferApi({})
  const user = userEvent.setup()
  renderCard()
  await user.click(
    await screen.findByRole('button', { name: 'Transfer quota' })
  )
  const dialog = await screen.findByRole('dialog')
  const submit = within(dialog).getByRole('button', { name: 'Transfer quota' })
  await user.type(within(dialog).getByLabelText('Recipient user ID'), 'bob')
  await user.click(submit)
  expect(await within(dialog).findByText('Enter a valid user ID')).toBeVisible()
  expect(within(dialog).getByText('Enter the recipient username')).toBeVisible()
  expect(within(dialog).getByText('Enter a valid amount')).toBeVisible()
  const amount = within(dialog).getByLabelText('Transfer amount (USD)')
  for (const [value, message] of [
    ['0.5', 'The amount is below the minimum'],
    ['10.01', 'Insufficient balance'],
    ['-3', 'Enter a valid amount'],
  ]) {
    await user.clear(amount)
    await user.type(amount, value)
    expect(await within(dialog).findByText(message)).toBeVisible()
    expect(amount).toHaveAttribute('aria-invalid', 'true')
  }
  expect(post).not.toHaveBeenCalled()
})

it('retries a failed transfer with the same ID and a new verification', async () => {
  const post = mockTransferApi({ failures: 1 })
  const user = userEvent.setup()
  const onUpdate = renderCard()
  await user.click(
    await screen.findByRole('button', { name: 'Transfer quota' })
  )
  await user.type(await screen.findByLabelText('Recipient user ID'), '9')
  await user.type(screen.getByLabelText('Recipient username'), ' bob ')
  await user.type(screen.getByLabelText('Transfer amount (USD)'), '2.5')
  for (let attempt = 1; attempt <= 2; attempt++) {
    const form = screen.getByLabelText('Recipient username').closest('form')
    await user.click(
      within(form as HTMLElement).getByRole('button', {
        name: 'Transfer quota',
      })
    )
    expect(
      await screen.findByText(
        'Transfer $2.5 to bob (ID: 9). This cannot be undone.'
      )
    ).toBeVisible()
    await user.type(
      screen.getByLabelText('Authenticator code or backup code'),
      '123456'
    )
    await user.click(screen.getByRole('button', { name: 'Verify' }))
    const calls = () =>
      post.mock.calls.filter(([url]) => url === '/api/user/quota_transfers')
    await waitFor(() => expect(calls()).toHaveLength(attempt))
    if (attempt === 1) {
      expect(onUpdate).not.toHaveBeenCalled()
      await waitFor(() =>
        expect(screen.getByLabelText('Recipient username')).toBeEnabled()
      )
    }
  }
  const [first, second] = post.mock.calls.filter(
    ([url]) => url === '/api/user/quota_transfers'
  )
  expect(first[1]).toEqual(second[1])
  expect(second[1]).toMatchObject({
    to_user_id: 9,
    to_username: 'bob',
    quota: 1_250_000,
  })
  await waitFor(() => expect(onUpdate).toHaveBeenCalledOnce())
  await waitFor(() =>
    expect(screen.queryByLabelText('Recipient username')).toBeNull()
  )
})

function SettingsFixture() {
  const [container, setContainer] = useState<HTMLDivElement | null>(null)
  return (
    <>
      <div ref={setContainer} />
      <SettingsPageProvider actionsContainer={container}>
        <QuotaTransferSettings
          defaultValues={{
            quota_transfer_setting: { enabled: false, min_quota: 500_000 },
          }}
          complianceConfirmed={false}
        />
      </SettingsPageProvider>
    </>
  )
}

it('saves the switch and a valid minimum from the settings page', async () => {
  const put = vi
    .spyOn(api, 'put')
    .mockResolvedValue({ data: { success: true } })
  const user = userEvent.setup()
  const router = createRouter({
    routeTree: createRootRoute({ component: SettingsFixture }),
    history: createMemoryHistory({ initialEntries: ['/'] }),
  })
  render(
    <QueryClientProvider client={new QueryClient()}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
  expect(await screen.findByRole('alert')).toHaveTextContent(
    'compliance terms are confirmed'
  )
  await user.click(
    screen.getByRole('switch', { name: 'Enable quota transfers' })
  )
  const minimum = screen.getByLabelText('Minimum transfer quota')
  await user.clear(minimum)
  await user.type(minimum, '0')
  await user.click(screen.getByRole('button', { name: 'Save Changes' }))
  expect(
    await screen.findByText('Enter a whole number greater than 0')
  ).toBeVisible()
  expect(put).not.toHaveBeenCalled()
  await user.clear(minimum)
  await user.type(minimum, '250000')
  await user.click(screen.getByRole('button', { name: 'Save Changes' }))
  await waitFor(() => expect(put).toHaveBeenCalledTimes(2))
  expect(put.mock.calls.map(([, body]) => body)).toEqual([
    { key: 'quota_transfer_setting.enabled', value: true },
    { key: 'quota_transfer_setting.min_quota', value: 250000 },
  ])
})
