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
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Receipt } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { EmptyState } from '@/components/empty-state'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectTrigger,
  SelectContent,
  SelectGroup,
  SelectValue,
  SelectItem,
} from '@/components/ui/select'
import { TitledCard } from '@/components/ui/titled-card'
import {
  SecureVerificationDialog,
  useSecureVerification,
} from '@/features/auth/secure-verification'
import { useTopupInfo } from '@/features/wallet/hooks/use-topup-info'
import { WalletRecharge } from '@/features/wallet/wallet-recharge'
import { formatLogQuota, formatTimestamp } from '@/lib/format'

import { getWalletEntries } from './api'
import type { Manage, WorkspaceData } from './types'

export function WorkspaceWallet(props: {
  data: WorkspaceData
  manage: Manage
  busy: boolean
}) {
  const w = props.data
  const { t } = useTranslation()
  const client = useQueryClient()
  const topup = useTopupInfo()
  const verification = useSecureVerification()
  const options = [
    { value: 'subscription_first', label: t('Subscription First') },
    { value: 'wallet_first', label: t('Wallet First') },
    { value: 'subscription_only', label: t('Subscription Only') },
    { value: 'wallet_only', label: t('Wallet Only') },
  ]
  const [ledgerVersion, setLedgerVersion] = useState(0)
  return (
    <div className='grid min-w-0 gap-4'>
      <div className='flex flex-wrap items-center justify-between gap-3 rounded-xl border p-4'>
        <div className='min-w-0 flex-1 space-y-1'>
          <Label htmlFor='space-pref'>{t('Billing preference')}</Label>
          <p className='text-muted-foreground text-xs'>
            {t(
              'Applies to all members. A request uses one funding source and never draws from a personal wallet.'
            )}
          </p>
        </div>
        <Select
          value={w.billing_preference}
          items={options}
          disabled={props.busy}
          onValueChange={(value: string | null) => {
            const selected = options.find((o) => o.value === value)
            if (selected && selected.value !== w.billing_preference) {
              void props.manage(
                { action: 'billing', name: selected.value },
                selected.label
              )
            }
          }}
        >
          <SelectTrigger id='space-pref' className='w-full sm:w-56'>
            <SelectValue />
          </SelectTrigger>
          <SelectContent alignItemWithTrigger={false}>
            <SelectGroup>
              {options.map((o) => (
                <SelectItem key={o.value} value={o.value}>
                  {o.label}
                </SelectItem>
              ))}
            </SelectGroup>
          </SelectContent>
        </Select>
      </div>
      <div className='grid min-w-0 gap-4 xl:grid-cols-2 xl:items-start'>
        <WalletRecharge
          topup={topup}
          workspace={{
            id: w.id,
            authorize: async (action, name, target, description) =>
              (
                await verification.requestVerification({
                  scope: 'workspace.manage',
                  context: { workspace_id: w.id, action, name, target },
                  description: [w.name, description].join(' · '),
                })
              )?.proof_token,
          }}
          onUpdate={async () => {
            setLedgerVersion((version) => version + 1)
            await client.invalidateQueries({
              queryKey: ['workspace', w.me.user_id, w.id],
            })
          }}
        />
        <Ledger data={w} key={ledgerVersion} />
      </div>
      <SecureVerificationDialog {...verification.dialogProps} />
    </div>
  )
}

function Ledger({ data: w }: { data: WorkspaceData }) {
  const { t } = useTranslation()
  const [pages, setPages] = useState([0])
  const cursor = pages.at(-1) ?? 0
  const query = useQuery({
    queryKey: ['workspace', w.me.user_id, w.id, 'wallet', cursor],
    queryFn: () => getWalletEntries(w.id, cursor),
    retry: false,
    refetchInterval: cursor ? false : 30000,
  })
  const labels = {
    topup: t('Top-up'),
    purchase: t('Subscription purchase'),
    usage: t('Usage'),
    refund: t('Refund'),
  }
  const names = new Map(w.members.map((m) => [m.user_id, m.username]))
  const rows = query.data?.slice(0, 50) ?? []
  const last = rows.at(-1)
  return (
    <TitledCard
      disableHoverEffect
      title={t('Workspace transactions')}
      icon={<Receipt className='size-4' />}
    >
      {query.isPending && <LoadingState />}
      {query.isError && <ErrorState onRetry={() => void query.refetch()} />}
      {query.isSuccess && !last && (
        <EmptyState title={t('No transactions yet')} />
      )}
      <ul className='divide-y'>
        {rows.map((row) => (
          <li
            key={row.id}
            className='grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-2 py-3 text-sm'
          >
            <div className='font-medium break-words'>
              {labels[row.kind]} · {names.get(row.user_id)} #{row.user_id}
            </div>
            <div className='text-end font-semibold tabular-nums'>
              {row.delta > 0 ? '+' : '−'}
              {formatLogQuota(Math.abs(row.delta))}
            </div>
            <span className='text-muted-foreground text-xs'>
              {formatTimestamp(row.created_at)}
            </span>
            <span className='text-muted-foreground text-end text-xs tabular-nums'>
              {t('Balance')} {formatLogQuota(row.balance_after)}
            </span>
            <div className='text-muted-foreground col-span-2 mt-1 text-xs break-all'>
              {row.method && row.kind === 'topup' && (
                <>
                  {row.method === 'redemption'
                    ? t('Redemption code')
                    : row.method}{' '}
                  ·{' '}
                </>
              )}
              {row.reference}
            </div>
          </li>
        ))}
      </ul>
      {(pages.length > 1 || (query.data?.length ?? 0) > 50) && (
        <div className='flex justify-end gap-2'>
          <Button
            size='sm'
            variant='outline'
            disabled={pages.length < 2}
            onClick={() => setPages(pages.slice(0, -1))}
          >
            {t('Previous')}
          </Button>
          <Button
            size='sm'
            variant='outline'
            disabled={(query.data?.length ?? 0) <= 50}
            onClick={() => {
              if (last) setPages([...pages, last.id])
            }}
          >
            {t('Next')}
          </Button>
        </div>
      )}
    </TitledCard>
  )
}
