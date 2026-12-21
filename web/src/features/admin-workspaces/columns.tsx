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
import type { ColumnDef } from '@tanstack/react-table'
import { Pencil } from 'lucide-react'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import { TimestampCell } from '@/components/activity-time-cell'
import { BadgeListCell } from '@/components/data-table'
import { GroupBadge } from '@/components/group-badge'
import { LongText } from '@/components/long-text'
import { StatusBadge } from '@/components/status-badge'
import { TableId } from '@/components/table-id'
import { Button } from '@/components/ui/button'
import { toIntlLocale } from '@/i18n/languages'
import { formatLogQuota, formatNumber } from '@/lib/format'
import { useSystemConfigStore } from '@/stores/system-config-store'

import type { AdminWorkspace } from './types'

export function useWorkspaceColumns(
  onEdit: (workspace: AdminWorkspace) => void
) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  return useMemo<ColumnDef<AdminWorkspace>[]>(
    () => [
      {
        accessorKey: 'id',
        header: t('ID'),
        cell: ({ row }) => <TableId value={row.original.id} />,
        size: 64,
        meta: { mobileOrder: 10 },
      },
      {
        accessorKey: 'name',
        header: t('Workspace name'),
        cell: ({ row }) => (
          <LongText className='max-w-40 font-medium'>
            {row.original.name}
          </LongText>
        ),
        enableHiding: false,
        size: 186,
        meta: { mobileTitle: true },
      },
      {
        id: 'status',
        accessorFn: (w) => (w.closed ? 'closed' : 'active'),
        header: t('Status'),
        cell: ({ row }) => (
          <StatusBadge
            label={row.original.closed ? t('Dissolved') : t('Enabled')}
            variant={row.original.closed ? 'neutral' : 'success'}
            copyable={false}
          />
        ),
        size: 98,
        meta: { mobileBadge: true },
      },
      {
        accessorKey: 'owner_name',
        header: t('Owner'),
        cell: ({ row }) => (
          <div className='flex min-w-0 items-center gap-1.5'>
            <LongText className='max-w-32'>
              {row.original.owner_name || '—'}
            </LongText>
            <TableId value={`#${row.original.owner_id}`} className='text-xs' />
          </div>
        ),
        size: 164,
        meta: { mobileOrder: 20 },
      },
      {
        accessorKey: 'billing_group',
        header: t('Billing group'),
        cell: ({ row }) => <GroupBadge group={row.original.billing_group} />,
        size: 120,
        meta: { mobileOrder: 25 },
      },
      {
        accessorKey: 'group_ratios',
        header: t('Workspace group ratios'),
        cell: ({ row }) => {
          const ratios = Object.entries(row.original.group_ratios ?? {})
          if (!ratios.length) {
            return (
              <span className='text-muted-foreground'>{t('Inherited')}</span>
            )
          }
          if (ratios.length === 1) {
            const [group, ratio] = ratios[0]
            return <GroupBadge group={group} ratio={ratio} />
          }
          return (
            <BadgeListCell
              max={1}
              expandable
              items={ratios.map(([group, ratio]) => (
                <GroupBadge key={group} group={group} ratio={ratio} />
              ))}
            />
          )
        },
        size: 208,
        meta: { mobileOrder: 26 },
      },
      {
        accessorKey: 'member_count',
        header: t('Workspace seats'),
        cell: ({ row }) => (
          <span className='tabular-nums'>
            {formatNumber(row.original.member_count, locale)}
            {row.original.seats > 0 &&
              ` / ${formatNumber(row.original.seats, locale)}`}
          </span>
        ),
        size: 130,
        meta: { mobileOrder: 30 },
      },
      {
        accessorKey: 'wallet_quota',
        header: t('Available Balance'),
        cell: function BalanceCell({ row }) {
          useSystemConfigStore((state) => state.config.currency)
          return (
            <span className='tabular-nums'>
              {formatLogQuota(
                row.original.wallet_quota - row.original.wallet_reserved
              )}
            </span>
          )
        },
        size: 124,
        meta: { mobileOrder: 40 },
      },
      {
        accessorKey: 'plan',
        header: t('Subscription'),
        cell: ({ row }) => (
          <LongText className='max-w-36'>{row.original.plan || '—'}</LongText>
        ),
        size: 140,
        meta: { mobileOrder: 50 },
      },
      {
        accessorKey: 'created_at',
        header: t('Created At'),
        cell: ({ row }) => (
          <TimestampCell
            timestamp={row.original.created_at}
            format='absolute'
            justNowLabel={t('Just now')}
          />
        ),
        size: 190,
        meta: { mobileOrder: 80 },
      },
      {
        id: 'actions',
        header: () => t('Actions'),
        cell: ({ row }) => (
          <Button
            variant='ghost'
            size='sm'
            onClick={() => onEdit(row.original)}
            disabled={!row.original.can_edit}
          >
            <Pencil aria-hidden='true' />
            {t('Edit')}
          </Button>
        ),
        enableHiding: false,
        size: 100,
        meta: { pinned: 'right' },
      },
    ],
    [t, locale, onEdit]
  )
}
