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
import {
  keepPreviousData,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { ArrowDownLeft, ArrowUpRight } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { CopyButton } from '@/components/copy-button'
import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import {
  Item,
  ItemActions,
  ItemContent,
  ItemDescription,
  ItemGroup,
  ItemMedia,
  ItemTitle,
} from '@/components/ui/item'
import {
  Pagination,
  PaginationContent,
  PaginationItem,
} from '@/components/ui/pagination'
import { formatQuota, formatTimestamp } from '@/lib/format'

import { getQuotaTransfers } from './api'
import { TransferForm } from './transfer-form'

const PAGE_SIZE = 5

export function QuotaTransferCard(props: {
  user: { id: number; username: string; quota: number }
  onUpdate: () => void
}) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const [page, setPage] = useState(1)
  const [open, setOpen] = useState(false)
  const [busy, setBusy] = useState(false)
  const query = useQuery({
    queryKey: ['quota-transfers', props.user.id, page],
    queryFn: () => getQuotaTransfers(page, PAGE_SIZE),
    placeholderData: keepPreviousData,
  })
  if (!query.data?.enabled) return null

  const { items, total } = query.data
  const receivingDetails = `${t('User ID')}: ${props.user.id}\n${t('Username')}: ${props.user.username}`
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('Transfer quota')}</CardTitle>
        <CardDescription>
          {t(
            'Send part of your balance to another user. Transfers arrive immediately and cannot be undone.'
          )}
        </CardDescription>
      </CardHeader>
      <CardContent className='space-y-4'>
        <div className='flex flex-wrap items-center justify-between gap-3'>
          <div className='flex min-w-0 items-center gap-1 text-sm'>
            <span className='min-w-0 break-all'>
              {t(
                'To receive quota, share your user ID {{id}} and username {{username}}.',
                {
                  id: props.user.id,
                  username: props.user.username,
                }
              )}
            </span>
            <CopyButton
              value={receivingDetails}
              tooltip={t('Copy receiving details')}
            />
          </div>
          <Button onClick={() => setOpen(true)}>{t('Transfer quota')}</Button>
        </div>
        {items.length > 0 && (
          <ItemGroup aria-label={t('Quota transfer history')}>
            {items.map((item) => {
              const sent = item.from_user_id === props.user.id
              const Icon = sent ? ArrowUpRight : ArrowDownLeft
              return (
                <Item key={item.id} role='listitem' variant='outline' size='sm'>
                  <ItemMedia variant='icon'>
                    <Icon aria-hidden='true' />
                  </ItemMedia>
                  <ItemContent>
                    <ItemTitle className='break-all'>
                      {sent
                        ? t('Sent to {{username}} (ID: {{id}})', {
                            username: item.to_username,
                            id: item.to_user_id,
                          })
                        : t('Received from {{username}} (ID: {{id}})', {
                            username: item.from_username,
                            id: item.from_user_id,
                          })}
                    </ItemTitle>
                    <ItemDescription>
                      {formatTimestamp(item.created_at)}
                    </ItemDescription>
                  </ItemContent>
                  <ItemActions className='font-mono font-semibold tabular-nums'>
                    {sent ? '-' : '+'}
                    {formatQuota(item.quota)}
                  </ItemActions>
                </Item>
              )
            })}
          </ItemGroup>
        )}
        {total > PAGE_SIZE && (
          <Pagination aria-label={t('Quota transfer history')}>
            <PaginationContent>
              <PaginationItem>
                <Button
                  variant='outline'
                  size='sm'
                  disabled={page === 1 || query.isFetching}
                  onClick={() => setPage((value) => value - 1)}
                >
                  {t('Previous page')}
                </Button>
              </PaginationItem>
              <PaginationItem>
                <span className='px-3 text-sm'>{page}</span>
              </PaginationItem>
              <PaginationItem>
                <Button
                  variant='outline'
                  size='sm'
                  disabled={page * PAGE_SIZE >= total || query.isFetching}
                  onClick={() => setPage((value) => value + 1)}
                >
                  {t('Next page')}
                </Button>
              </PaginationItem>
            </PaginationContent>
          </Pagination>
        )}
      </CardContent>
      <Dialog
        open={open}
        onOpenChange={(value) => {
          if (!busy) setOpen(value)
        }}
        showCloseButton={!busy}
        title={t('Transfer quota')}
        contentHeight='auto'
        contentClassName='sm:max-w-md'
      >
        {open && (
          <TransferForm
            availableQuota={props.user.quota}
            minQuota={query.data.min_quota}
            onBusyChange={setBusy}
            onSuccess={() => {
              setOpen(false)
              setPage(1)
              props.onUpdate()
              void client.invalidateQueries({ queryKey: ['quota-transfers'] })
            }}
          />
        )}
      </Dialog>
    </Card>
  )
}
