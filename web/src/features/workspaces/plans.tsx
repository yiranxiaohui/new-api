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
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { EmptyState } from '@/components/empty-state'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { Button } from '@/components/ui/button'
import {
  SecureVerificationDialog,
  useSecureVerification,
} from '@/features/auth/secure-verification'
import { getPublicPlans } from '@/features/subscriptions/api'
import { SubscriptionPurchaseDialog } from '@/features/subscriptions/components/dialogs/subscription-purchase-dialog'
import {
  formatDuration,
  formatResetPeriod,
  formatUsageWindow,
} from '@/features/subscriptions/lib'
import type { PlanRecord } from '@/features/subscriptions/types'
import { useTopupInfo } from '@/features/wallet/hooks/use-topup-info'
import { getSelf } from '@/lib/api'
import { formatBillingCurrencyFromUSD } from '@/lib/currency'
import { formatNumber, formatQuota, formatTimestamp } from '@/lib/format'
import { requireServerSuccess } from '@/lib/server-error-message'

import type { WorkspaceData } from './types'

export function WorkspacePlans({ data: w }: { data: WorkspaceData }) {
  const { t } = useTranslation()
  return (
    <div className='grid gap-4'>
      {w.subscriptions.map((s) => (
        <div className='grid gap-1 rounded-xl border p-4 text-sm' key={s.id}>
          <strong>
            {s.title} · {s.user_group}
          </strong>
          <span>
            {formatTimestamp(s.start_time)} – {formatTimestamp(s.end_time)}
          </span>
        </div>
      ))}
      {w.me.role !== 'member' ? (
        <Purchase data={w} />
      ) : (
        <p>{t('Only owners and administrators can purchase team plans.')}</p>
      )}
    </div>
  )
}

function Purchase({ data: w }: { data: WorkspaceData }) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const plans = useQuery({
    queryKey: ['team-plans', w.me.user_id],
    queryFn: async () =>
      requireServerSuccess(await getPublicPlans(true)).data ?? [],
  })
  const payer = useQuery({
    queryKey: ['team-payer', w.me.user_id],
    queryFn: async () =>
      requireServerSuccess(await getSelf()).data as { quota: number },
  })
  const { topupInfo } = useTopupInfo()
  const methods = useMemo(
    () =>
      topupInfo?.pay_methods?.filter(
        (m) => m.type && m.type !== 'stripe' && m.type !== 'creem'
      ),
    [topupInfo]
  )
  const [selected, setSelected] = useState<PlanRecord | null>(null)
  const verification = useSecureVerification()
  const methodLabels: Record<string, string> = {
    workspace_balance: t('Workspace balance'),
    balance: t('Personal balance'),
  }
  if (plans.isPending) return <LoadingState />
  if (plans.isError) return <ErrorState onRetry={() => void plans.refetch()} />
  if (!plans.data.length) {
    return <EmptyState title={t('No team plans available')} />
  }
  return (
    <>
      <p className='text-muted-foreground text-sm'>
        {t(
          'Renewals start at the end of the current term. The owner counts as one seat.'
        )}
      </p>
      <div className='grid gap-4 md:grid-cols-2 xl:grid-cols-3'>
        {plans.data.map((record) => {
          const p = record.plan
          return (
            <div
              className='grid content-between gap-4 rounded-xl border p-5'
              key={p.id}
            >
              <div className='grid gap-2'>
                <h3 className='font-semibold break-all'>{p.title}</h3>
                <div className='text-xl font-semibold'>
                  {formatBillingCurrencyFromUSD(p.price_amount)} /{' '}
                  {formatDuration(p, t)}
                </div>
                <p className='text-sm'>
                  {t('Workspace seats')} · {formatNumber(p.workspace_seats)}
                </p>
                <p className='text-sm'>
                  {t('Shared quota')} ·{' '}
                  {p.total_amount
                    ? formatQuota(p.total_amount)
                    : t('Unlimited')}{' '}
                  · {formatResetPeriod(p, t)}
                </p>
                <p className='text-muted-foreground text-sm'>
                  {formatUsageWindow(p, t)}
                </p>
                <p className='text-muted-foreground text-sm'>{p.subtitle}</p>
              </div>
              <Button
                disabled={(p.workspace_seats ?? 0) < w.members.length}
                onClick={() => setSelected(record)}
              >
                {t('Purchase')}
              </Button>
            </div>
          )
        })}
      </div>
      <SubscriptionPurchaseDialog
        open={!!selected}
        plan={selected}
        onOpenChange={(open) => {
          if (!open) setSelected(null)
        }}
        workspace={{
          balance: w.wallet_quota - w.wallet_reserved,
          id: w.id,
          name: w.name,
          authorize: async (method, plan) =>
            (
              await verification.requestVerification({
                scope: 'workspace.manage',
                context: {
                  workspace_id: w.id,
                  action: 'pay',
                  price: selected?.plan.price_amount,
                  target: plan,
                  name: method,
                },
                description: [
                  w.name,
                  selected?.plan.title,
                  formatBillingCurrencyFromUSD(selected?.plan.price_amount),
                  methodLabels[method] ?? method,
                ].join(' · '),
              })
            )?.proof_token,
        }}
        enableStripe={!!topupInfo?.enable_stripe_topup}
        enableCreem={!!topupInfo?.enable_creem_topup}
        enableWaffoPancake={!!topupInfo?.enable_waffo_pancake_topup}
        enableOnlineTopUp={!!topupInfo?.enable_online_topup}
        epayMethods={methods}
        userQuota={payer.data?.quota}
        onPurchaseSuccess={async () => {
          await Promise.all([
            payer.refetch(),
            client.invalidateQueries({
              queryKey: ['workspace', w.me.user_id, w.id],
            }),
          ])
        }}
      />
      <SecureVerificationDialog {...verification.dialogProps} />
    </>
  )
}
