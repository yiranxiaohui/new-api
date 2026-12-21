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
import { zodResolver } from '@hookform/resolvers/zod'
import { useState } from 'react'
import { Controller, useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { Dialog } from '@/components/dialog'
import { MultiSelect } from '@/components/multi-select'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { getCurrencyDisplay } from '@/lib/currency'
import {
  formatNumber,
  formatQuota,
  formatTimestamp,
  parseQuotaFromDollars,
  quotaUnitsToDollars,
} from '@/lib/format'

import type { Member, WorkspaceData, Manage } from './types'

type Props = { data: WorkspaceData; manage: Manage; busy: boolean }
const spend = z
  .number()
  .finite()
  .min(0)
  .refine((n) => n === 0 || parseQuotaFromDollars(n) > 0)
const count = z.number().int().min(0).max(100000)
const schema = z.object({
  daily: spend,
  weekly: spend,
  monthly: spend,
  rpm: count,
  concurrency: count,
  admin: z.boolean(),
  disabled: z.boolean(),
  models: z.array(z.string().trim().min(1)),
  groups: z.array(z.string()),
})
const periods = ['daily', 'weekly', 'monthly'] as const
function EditMember(props: Props & { member: Member; close: () => void }) {
  const { t } = useTranslation()
  const m = props.member
  const { meta } = getCurrencyDisplay()
  const unit = meta.kind === 'tokens' ? t('Tokens') : meta.symbol
  const form = useForm<z.infer<typeof schema>>({
    resolver: zodResolver(schema),
    defaultValues: {
      daily: quotaUnitsToDollars(m.daily),
      weekly: quotaUnitsToDollars(m.weekly),
      monthly: quotaUnitsToDollars(m.monthly),
      rpm: m.rpm,
      concurrency: m.concurrency,
      models: m.models ? m.models.split(',') : [],
      groups: m.groups ? m.groups.split(',') : [],
      admin: m.role === 'admin',
      disabled: m.disabled,
    },
  })
  const labels = {
    daily: t('Daily'),
    weekly: t('Weekly'),
    monthly: t('Monthly'),
    rpm: t('RPM'),
    concurrency: t('Concurrency'),
  }
  const submit = form.handleSubmit(async (v) => {
    let role: Member['role'] = v.admin ? 'admin' : 'member'
    if (m.role === 'owner') role = 'owner'
    const limits = {
      daily: parseQuotaFromDollars(v.daily),
      weekly: parseQuotaFromDollars(v.weekly),
      monthly: parseQuotaFromDollars(v.monthly),
      rpm: v.rpm,
      concurrency: v.concurrency,
      models: v.models.join(','),
      groups: v.groups.join(','),
    }
    const ok = await props.manage(
      {
        action: 'update',
        target: m.user_id,
        role,
        disabled: v.disabled,
        limits,
      },
      [
        t('Edit member'),
        m.username,
        { owner: t('Owner'), admin: t('Admin'), member: t('Member') }[role],
        v.disabled ? t('Disabled') : t('Enabled'),
      ].join(' · ')
    )
    if (ok) props.close()
  })
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !props.busy) props.close()
      }}
      title={`${t('Edit member')} · ${m.username}`}
      description={t(
        'Limits reset at midnight UTC+8. Weeks start on Monday. Zero means unlimited.'
      )}
    >
      <form onSubmit={submit} className='grid gap-4'>
        <div className='grid gap-3 sm:grid-cols-3'>
          {([...periods, 'rpm', 'concurrency'] as const).map((k, i) => (
            <div className='grid gap-2' key={k}>
              <Label htmlFor={`ws-${k}`}>
                {labels[k]} {i < 3 && unit}
              </Label>
              <Input
                id={`ws-${k}`}
                type='number'
                min={0}
                required
                step={i < 3 ? 'any' : 1}
                aria-invalid={!!form.formState.errors[k]}
                {...form.register(k, { valueAsNumber: true })}
              />
            </div>
          ))}
        </div>
        {(['models', 'groups'] as const).map((k) => (
          <div key={k} className='grid gap-2'>
            <Label htmlFor={k}>
              {k === 'models' ? t('Allowed models') : t('Allowed groups')}
            </Label>
            <Controller
              control={form.control}
              name={k}
              render={({ field }) => (
                <MultiSelect
                  id={k}
                  allowCreate={k === 'models'}
                  options={(k === 'groups'
                    ? (props.data.groups ?? [])
                    : field.value
                  ).map((value) => ({ value, label: value }))}
                  selected={field.value}
                  onChange={field.onChange}
                  placeholder={
                    k === 'models'
                      ? t('Enter model IDs or leave empty for all')
                      : t('All groups')
                  }
                />
              )}
            />
          </div>
        ))}
        {(['admin', 'disabled'] as const).map(
          (k) =>
            m.role !== 'owner' &&
            (k === 'disabled' || props.data.me.role === 'owner') && (
              <Controller
                key={k}
                control={form.control}
                name={k}
                render={({ field }) => (
                  <div className='flex justify-between'>
                    <Label htmlFor={k}>
                      {k === 'admin' ? t('Admin') : t('Suspend member')}
                    </Label>
                    <Switch
                      id={k}
                      checked={field.value}
                      onCheckedChange={field.onChange}
                    />
                  </div>
                )}
              />
            )
        )}
        {Object.keys(form.formState.errors).length > 0 && (
          <p role='alert'>{t('Invalid parameters')}</p>
        )}
        <Button disabled={props.busy} type='submit'>
          {t('Save')}
        </Button>
      </form>
    </Dialog>
  )
}

export function Members(props: Props) {
  const { t } = useTranslation()
  const w = props.data
  const [selected, setSelected] = useState<Member>()
  const [remove, setRemove] = useState<Member>()
  const [email, setEmail] = useState('')
  const labels = {
    daily: t('Daily'),
    weekly: t('Weekly'),
    monthly: t('Monthly'),
  }
  const roles = { owner: t('Owner'), admin: t('Admin'), member: t('Member') }
  const manager = w.me.role !== 'member'
  const inviteHint = w.subscriptions.length
    ? t('Check the workspace subscription and seat limit')
    : t(
        'Add funds or buy a team plan, then invite members and set spending limits.'
      )
  const full = w.subscriptions.length
    ? w.members.length >= Math.min(...w.subscriptions.map((s) => s.seats))
    : w.wallet_quota <= 0
  return (
    <div className='grid gap-4'>
      {manager && (
        <>
          <form
            className='flex flex-wrap items-center gap-2'
            onSubmit={async (e) => {
              e.preventDefault()
              if (
                await props.manage(
                  { action: 'invite', name: email },
                  email || t('Invitation link')
                )
              ) {
                setEmail('')
              }
            }}
          >
            <Input
              type='email'
              maxLength={254}
              aria-label={t('Email')}
              className='min-w-40 flex-1'
              placeholder={t('Email (optional)')}
              value={email}
              onChange={(e) => setEmail(e.target.value)}
            />
            <Button type='submit' disabled={props.busy || full}>
              {email ? t('Send invitation') : t('Create invitation link')}
            </Button>
          </form>
          <p className='text-muted-foreground text-xs'>
            {full
              ? inviteHint
              : t('Invitations are valid for 24 hours and can be used once.')}
          </p>
          {w.invites.map((inv) => (
            <div
              key={inv.id}
              className='flex flex-wrap items-center justify-between gap-2 text-sm'
            >
              <span className='break-all'>
                {inv.email || t('Invitation link')} ·{' '}
                {formatTimestamp(inv.expires_at)}
              </span>
              <Button
                variant='outline'
                size='sm'
                disabled={props.busy}
                onClick={() =>
                  void props.manage(
                    { action: 'revoke', target: inv.id },
                    t('Revoke')
                  )
                }
              >
                {t('Revoke')}
              </Button>
            </div>
          ))}
        </>
      )}
      {w.members.map((m) => {
        const editable =
          (m.role === 'member' && manager) || w.me.role === 'owner'
        return (
          <div key={m.user_id} className='grid gap-3 rounded-xl border p-4'>
            <div className='flex flex-wrap items-center gap-2'>
              <span className='font-medium break-all'>
                {m.username} #{m.user_id}
              </span>
              <Badge variant='secondary'>{roles[m.role]}</Badge>
              {m.disabled && (
                <Badge variant='destructive'>{t('Disabled')}</Badge>
              )}
              {editable && (
                <div className='ms-auto flex gap-2'>
                  <Button
                    variant='outline'
                    size='sm'
                    disabled={props.busy}
                    onClick={() => setSelected(m)}
                  >
                    {t('Edit')}
                  </Button>
                  {m.role !== 'owner' && (
                    <Button
                      variant='ghost'
                      size='sm'
                      disabled={props.busy}
                      onClick={() => setRemove(m)}
                    >
                      {t('Remove')}
                    </Button>
                  )}
                </div>
              )}
            </div>
            <div className='grid gap-2 sm:grid-cols-3'>
              {periods.map((p, i) => (
                <div key={p}>
                  <div className='text-muted-foreground text-xs'>
                    {labels[p]}
                  </div>
                  <div className='text-sm tabular-nums'>
                    {formatQuota(m.used[i])} /{' '}
                    {m[p] ? formatQuota(m[p]) : t('Unlimited')}
                  </div>
                </div>
              ))}
            </div>
            <p className='text-muted-foreground text-xs break-all'>
              {t('RPM')} {m.rpm ? formatNumber(m.rpm) : t('Unlimited')} ·{' '}
              {t('Concurrency')}{' '}
              {m.concurrency ? formatNumber(m.concurrency) : t('Unlimited')} ·{' '}
              {m.models || t('All models')} · {m.groups || t('All groups')}
            </p>
          </div>
        )
      })}
      {selected && (
        <EditMember
          {...props}
          member={selected}
          close={() => setSelected(undefined)}
        />
      )}
      <ConfirmDialog
        open={!!remove}
        onOpenChange={(open) => {
          if (!open) setRemove(undefined)
        }}
        destructive
        title={t('Remove member')}
        desc={remove?.username ?? ''}
        handleConfirm={() => {
          if (remove) {
            void props.manage(
              { action: 'remove', target: remove.user_id },
              `${t('Remove member')} · ${remove.username}`
            )
          }
          setRemove(undefined)
        }}
      />
    </div>
  )
}
