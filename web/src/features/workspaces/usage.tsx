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
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { CopyButton } from '@/components/copy-button'
import { EmptyState } from '@/components/empty-state'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { Button } from '@/components/ui/button'
import { Combobox } from '@/components/ui/combobox'
import { Input } from '@/components/ui/input'
import { formatLogQuota, formatTimestamp } from '@/lib/format'
import { handleServerError } from '@/lib/handle-server-error'

import { getHistory, getWorkspaceKey } from './api'
import type { Manage, WorkspaceData } from './types'

export function WorkspaceKeys(props: {
  data: WorkspaceData
  manage: Manage
  busy: boolean
}) {
  const { t } = useTranslation()
  const w = props.data
  const [name, setName] = useState('')
  const [group, setGroup] = useState<string | null>(null)
  const [remove, setRemove] = useState<WorkspaceData['keys'][number]>()
  const options = (w.groups ?? []).map((value) => ({ value, label: value }))
  const selected = group ?? options[0]?.value
  return (
    <div className='grid gap-4'>
      <p className='text-muted-foreground text-sm'>
        {t(
          'These keys only use this workspace. Personal funds are never charged.'
        )}
      </p>
      <form
        className='flex flex-wrap items-center gap-2'
        onSubmit={async (e) => {
          e.preventDefault()
          if (
            name.trim() &&
            selected &&
            (await props.manage(
              { action: 'key', name: name.trim(), group: selected },
              [t('Create API Key'), name, selected].join(' · ')
            ))
          ) {
            setName('')
          }
        }}
      >
        <Input
          className='min-w-40 flex-1'
          aria-label={t('Name')}
          placeholder={t('Name')}
          required
          maxLength={50}
          value={name}
          onChange={(e) => setName(e.target.value)}
        />
        <Combobox
          options={options}
          value={selected}
          onValueChange={setGroup}
          aria-label={t('Group')}
          placeholder={t('Group')}
          className='w-48'
        />
        <Button
          type='submit'
          disabled={props.busy || !name.trim() || !selected}
        >
          {t('Create API Key')}
        </Button>
      </form>
      {w.keys.length === 0 && <EmptyState title={t('No API keys yet')} />}
      {w.keys.map((k) => (
        <div
          key={k.id}
          className='flex flex-wrap items-center justify-between gap-2 rounded-xl border p-4'
        >
          <div>
            <p className='font-medium break-all'>{k.name}</p>
            <p className='text-muted-foreground text-sm'>
              {k.group} · {formatTimestamp(k.created_time)}
            </p>
          </div>
          <Button
            variant='outline'
            disabled={props.busy}
            size='sm'
            onClick={() => setRemove(k)}
          >
            {t('Revoke')}
          </Button>
          <CopyButton
            value=''
            resolveValue={async () => {
              try {
                return (await getWorkspaceKey(w.id, k.id)).key
              } catch (error) {
                handleServerError(error, t('Copy failed'))
                return null
              }
            }}
            tooltip={t('Copy API key')}
            aria-label={`${t('Copy API key')}: ${k.name}`}
            disabled={props.busy}
          />
        </div>
      ))}
      <ConfirmDialog
        open={!!remove}
        onOpenChange={(open) => {
          if (!open) setRemove(undefined)
        }}
        destructive
        title={t('Revoke API key')}
        desc={remove?.name ?? ''}
        handleConfirm={() => {
          if (remove) {
            void props.manage(
              { action: 'delete_key', target: remove.id },
              t('Revoke')
            )
          }
          setRemove(undefined)
        }}
      />
    </div>
  )
}

export function History({ data: w }: { data: WorkspaceData }) {
  const { t } = useTranslation()
  const [pages, setPages] = useState([0])
  const cursor = pages.at(-1) ?? 0
  const query = useQuery({
    queryKey: ['workspace', w.me.user_id, w.id, 'usage', w.me.role, cursor],
    queryFn: () => getHistory(w.id, cursor),
    retry: false,
  })
  const labels = {
    reserved: t('Reserved'),
    settled: t('Settled'),
    refunded: t('Refunded'),
  }
  if (query.isPending) return <LoadingState />
  if (query.isError) return <ErrorState onRetry={() => void query.refetch()} />
  const last = query.data.at(-1)
  const names = new Map(w.members.map((m) => [m.user_id, m.username]))
  return (
    <div className='grid gap-2'>
      {!last && <EmptyState title={t('No usage records')} />}
      {query.data.map((row) => (
        <div
          key={row.id}
          className='flex flex-wrap items-center justify-between gap-2 border-b py-3'
        >
          <div className='min-w-0 text-sm break-all'>
            <div>
              {names.get(row.user_id)} #{row.user_id} · {row.model}
            </div>
            <div className='text-muted-foreground text-xs'>
              {formatTimestamp(row.created_at)} · {row.request_id}
            </div>
          </div>
          <div className='text-sm tabular-nums'>
            {row.subscription_id ? t('Subscription') : t('Workspace balance')} ·{' '}
            {labels[row.status]} · {formatLogQuota(row.quota)}{' '}
            {row.actual > row.quota && (
              <>
                ({t('Actual cost')} {formatLogQuota(row.actual)})
              </>
            )}
          </div>
        </div>
      ))}
      <div className='flex justify-end gap-2'>
        <Button
          variant='outline'
          disabled={pages.length <= 1}
          onClick={() => setPages(pages.slice(0, -1))}
        >
          {t('Previous')}
        </Button>
        <Button
          variant='outline'
          disabled={query.data.length < 50}
          onClick={() => {
            if (last) setPages([...pages, last.id])
          }}
        >
          {t('Next')}
        </Button>
      </div>
    </div>
  )
}
