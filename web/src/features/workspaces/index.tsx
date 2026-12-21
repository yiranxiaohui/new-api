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
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import {
  CreditCard,
  RefreshCw,
  Users,
  Wallet,
  KeyRound,
  Activity,
  Settings,
} from 'lucide-react'
import { useState, useRef } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { z } from 'zod'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { CopyButton } from '@/components/copy-button'
import { Dialog } from '@/components/dialog'
import { ErrorState } from '@/components/error-state'
import { SectionPageLayout } from '@/components/layout'
import { LoadingState } from '@/components/loading-state'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Progress } from '@/components/ui/progress'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import {
  SecureVerificationDialog,
  useSecureVerification,
} from '@/features/auth/secure-verification'
import { formatNumber, formatLogQuota, formatTimestamp } from '@/lib/format'
import { AuthOperationError } from '@/lib/secure-verification'
import { useAuthStore } from '@/stores/auth-store'

import { createWorkspace, getWorkspace, manageWorkspace } from './api'
import { Members } from './members'
import { WorkspacePlans } from './plans'
import type { Manage, Operation, WorkspaceData } from './types'
import { History, WorkspaceKeys } from './usage'
import { WorkspaceWallet } from './wallet'

const createSchema = z.object({ name: z.string().trim().min(1).max(80) })
function CreateWorkspace() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const client = useQueryClient()
  const form = useForm<z.infer<typeof createSchema>>({
    resolver: zodResolver(createSchema),
  })
  const create = useMutation({
    mutationFn: createWorkspace,
    onSuccess: async (w) => {
      await client.invalidateQueries({ queryKey: ['workspaces'] })
      await navigate({ to: '/workspaces', search: { space: w.id } })
    },
  })
  return (
    <Card className='mx-auto mt-8 w-full max-w-lg'>
      <CardHeader>
        <CardTitle>{t('Create workspace')}</CardTitle>
      </CardHeader>
      <CardContent>
        <form
          onSubmit={form.handleSubmit((values) => create.mutate(values.name))}
          className='grid gap-4'
        >
          <p className='text-muted-foreground text-sm'>
            {t(
              'Add funds or buy a team plan, then invite members and set spending limits.'
            )}
          </p>
          <Label htmlFor='ws-name'>{t('Workspace name')}</Label>
          <Input
            id='ws-name'
            {...form.register('name')}
            required
            maxLength={80}
            aria-invalid={!!form.formState.errors.name}
          />
          {form.formState.errors.name && (
            <p role='alert'>{t('Invalid parameters')}</p>
          )}
          <Button type='submit' disabled={create.isPending}>
            {t('Create workspace')}
          </Button>
        </form>
      </CardContent>
    </Card>
  )
}

export function Workspaces(props: { id?: number }) {
  const { t } = useTranslation()
  const uid = useAuthStore((s) => s.auth.user?.id)
  const id = props.id ?? 0
  const query = useQuery({
    queryKey: ['workspace', uid, id],
    enabled: !!id,
    queryFn: () => getWorkspace(id),
    refetchInterval: 30000,
    retry: false,
  })
  const client = useQueryClient()
  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>
        <span className='truncate'>{query.data?.name ?? t('Workspaces')}</span>
      </SectionPageLayout.Title>
      <SectionPageLayout.Actions>
        {!!id && (
          <Button
            variant='outline'
            size='sm'
            disabled={query.isFetching}
            onClick={() =>
              void client.invalidateQueries({
                queryKey: ['workspace', uid, id],
              })
            }
          >
            <RefreshCw />
            {t('Refresh')}
          </Button>
        )}
      </SectionPageLayout.Actions>
      <SectionPageLayout.Content>
        {!id && <CreateWorkspace />}
        {!!id && query.isPending && <LoadingState />}
        {query.isError && <ErrorState onRetry={() => void query.refetch()} />}
        {query.isSuccess && <Space key={`${uid}-${id}`} data={query.data} />}
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}

function Space({ data: w }: { data: WorkspaceData }) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const verification = useSecureVerification()
  const [secret, setSecret] = useState<{ value: string; label: string } | null>(
    null
  )
  const [closing, setClosing] = useState(false)
  const [busy, setBusy] = useState(false)
  const submitting = useRef(false)
  const client = useQueryClient()
  const action = useMutation({
    mutationFn: ({ op, proof }: { op: Operation; proof?: string }) =>
      manageWorkspace(op, proof),
    gcTime: 0,
    retry: false,
    onError: () => {},
  })
  const manage: Manage = async (input, description) => {
    if (submitting.current) return false
    submitting.current = true
    setBusy(true)
    const op = { ...input, workspace_id: w.id }
    try {
      const proof = (
        await verification.requestVerification({
          scope: 'workspace.manage',
          context: op,
          description: [w.name, description].join(' · '),
        })
      )?.proof_token
      if (!proof) return false
      const result = await action.mutateAsync({ op, proof })
      if (result?.key) setSecret({ value: result.key, label: t('API Key') })
      else if (result?.code) {
        setSecret({
          value: `${window.location.origin}/join-workspace#${result.code}`,
          label: t('Invitation link'),
        })
      } else toast.success(t('Success'))
      if (op.action === 'close') {
        await navigate({ to: '/dashboard' })
        await client.invalidateQueries({ queryKey: ['workspaces'] })
      } else {
        await client.invalidateQueries({
          queryKey: ['workspace', w.me.user_id, w.id],
        })
      }
      return true
    } catch (e) {
      toast.error(t(AuthOperationError.from(e).message))
      return false
    } finally {
      submitting.current = false
      setBusy(false)
      action.reset()
    }
  }
  const active = w.subscriptions[0]
  const canManage = w.me.role !== 'member'
  const memberLabel = active ? t('Workspace seats') : t('Members')
  const owner = w.me.role === 'owner'
  const remaining = active
    ? Math.max(0, active.amount_total - active.amount_used)
    : 0
  return (
    <div className='grid min-w-0 gap-5'>
      <Card>
        <CardContent className='grid gap-4 pt-2 md:grid-cols-[2fr_1fr_1fr]'>
          <div className='grid min-w-0 gap-2'>
            <p className='text-muted-foreground text-sm'>
              {t('Shared quota')} ·{' '}
              {active?.title ?? t('No active subscription')}
            </p>
            {active && (
              <>
                <div className='flex flex-wrap items-baseline justify-between gap-2'>
                  <span className='text-2xl font-semibold tabular-nums'>
                    {active.amount_total
                      ? formatLogQuota(remaining)
                      : t('Unlimited')}
                  </span>
                  <span className='text-muted-foreground text-xs'>
                    {t('Used')} {formatLogQuota(active.amount_used)} /{' '}
                    {active.amount_total
                      ? formatLogQuota(active.amount_total)
                      : t('Unlimited')}
                  </span>
                </div>
                {active.amount_total > 0 && (
                  <Progress
                    aria-label={t('Shared quota')}
                    value={(100 * active.amount_used) / active.amount_total}
                  />
                )}
                <p className='text-muted-foreground text-xs'>
                  {t('Expires at')} {formatTimestamp(active.end_time)}{' '}
                  {active.next_reset_time > 0 && (
                    <>
                      {' '}
                      · {t('Next reset')}{' '}
                      {formatTimestamp(active.next_reset_time)}
                    </>
                  )}
                </p>
                {active.window_start && (
                  <p className='text-xs'>
                    {active.window_start} – {active.window_end} (
                    {active.window_timezone})
                  </p>
                )}
              </>
            )}
          </div>
          <div className='grid content-center gap-1 md:border-s md:ps-6'>
            <p className='text-muted-foreground text-sm'>
              {t('Workspace balance')}
            </p>
            <span className='text-xl font-semibold tabular-nums'>
              {formatLogQuota(w.wallet_quota - w.wallet_reserved)}
            </span>
            {w.wallet_reserved > 0 && (
              <span className='text-muted-foreground text-xs'>
                {t('Reserved')} · {formatLogQuota(w.wallet_reserved)}
              </span>
            )}
          </div>
          <div className='grid content-center gap-1 md:border-s md:ps-6'>
            <span className='text-muted-foreground text-sm'>
              {canManage ? memberLabel : t('My usage')}
            </span>
            <span className='text-xl font-semibold'>
              {canManage && !active && formatNumber(w.members.length)}
              {canManage &&
                active &&
                `${formatNumber(w.members.length)} / ${formatNumber(
                  active?.seats
                )}`}
              {!canManage && formatLogQuota(w.me.used[2])}
            </span>
          </div>
        </CardContent>
      </Card>
      <Tabs
        defaultValue={
          canManage && !active && !w.wallet_quota ? 'wallet' : 'keys'
        }
        className='min-w-0 gap-4'
      >
        <div className='overflow-x-auto'>
          <TabsList className='max-w-full flex-wrap justify-start gap-y-1 group-data-horizontal/tabs:h-auto [&>[role=tab]]:min-h-8'>
            <TabsTrigger value='keys'>
              <KeyRound />
              {t('API Keys')}
            </TabsTrigger>
            <TabsTrigger value='members'>
              <Users />
              {canManage ? t('Members') : t('My limits')}
            </TabsTrigger>
            {canManage && (
              <TabsTrigger value='wallet'>
                <Wallet />
                {t('Wallet')}
              </TabsTrigger>
            )}
            <TabsTrigger value='plans'>
              <CreditCard />
              {t('Subscriptions')}
            </TabsTrigger>
            <TabsTrigger value='usage'>
              <Activity />
              {t('Usage logs')}
            </TabsTrigger>
            {owner && (
              <TabsTrigger value='settings'>
                <Settings />
                {t('Settings')}
              </TabsTrigger>
            )}
          </TabsList>
        </div>
        <TabsContent value='keys'>
          <WorkspaceKeys data={w} manage={manage} busy={busy} />
        </TabsContent>
        <TabsContent value='members'>
          <Members data={w} manage={manage} busy={busy} />
        </TabsContent>
        {canManage && (
          <TabsContent value='wallet'>
            <WorkspaceWallet data={w} manage={manage} busy={busy} />
          </TabsContent>
        )}
        <TabsContent value='plans'>
          <WorkspacePlans data={w} />
        </TabsContent>
        <TabsContent value='usage'>
          <History data={w} />
        </TabsContent>
        {owner && (
          <TabsContent value='settings'>
            <Button
              variant='destructive'
              disabled={busy || w.wallet_quota > 0}
              onClick={() => setClosing(true)}
            >
              {t('Dissolve workspace')}
            </Button>
            {w.wallet_quota > 0 && (
              <p className='mt-2 text-sm'>
                {t('Spend the workspace balance before closing it')}
              </p>
            )}
          </TabsContent>
        )}
      </Tabs>
      <ConfirmDialog
        open={closing}
        onOpenChange={setClosing}
        title={t('Dissolve workspace')}
        desc={t(
          'All workspace keys and invitations will stop working. Unused quota will be lost.'
        )}
        destructive
        isLoading={busy}
        handleConfirm={() => {
          setClosing(false)
          void manage({ action: 'close' }, t('Dissolve workspace'))
        }}
      />
      <Dialog
        open={!!secret}
        onOpenChange={(open) => {
          if (!open) setSecret(null)
        }}
        title={secret?.label}
        description={t('Copy now. This value is only shown once.')}
      >
        {secret && (
          <div className='flex items-center gap-2'>
            <code className='bg-muted min-w-0 flex-1 rounded-md p-3 text-sm break-all'>
              {secret.value}
            </code>
            <CopyButton value={secret.value} />
          </div>
        )}
      </Dialog>
      <SecureVerificationDialog {...verification.dialogProps} />
    </div>
  )
}
