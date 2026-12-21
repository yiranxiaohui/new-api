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
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import {
  SideDrawerSection,
  sideDrawerContentClassName,
  sideDrawerFooterClassName,
  sideDrawerFormClassName,
  sideDrawerHeaderClassName,
} from '@/components/drawer-layout'
import { JsonEditor } from '@/components/json-editor'
import { Button } from '@/components/ui/button'
import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import {
  Sheet,
  SheetClose,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import {
  SecureVerificationDialog,
  useSecureVerification,
} from '@/features/auth/secure-verification'
import { getGroups } from '@/features/users/api'
import { handleServerError } from '@/lib/handle-server-error'
import { AuthOperationError } from '@/lib/secure-verification'
import { requireServerSuccess } from '@/lib/server-error-message'

import { updateWorkspace } from './api'
import { workspaceFormSchema, type WorkspaceForm } from './lib/workspace-form'
import type { AdminWorkspace, WorkspaceUpdate } from './types'

export function EditWorkspaceDrawer(props: {
  workspace: AdminWorkspace
  uid: number
  onClose: () => void
}) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const verification = useSecureVerification()
  const workspace = props.workspace
  const groups = useQuery({
    queryKey: ['groups'],
    queryFn: async () => requireServerSuccess(await getGroups()),
    select: (response) =>
      (response.data ?? []).filter((group) => group !== 'auto'),
  })
  const form = useForm<WorkspaceForm>({
    resolver: zodResolver(workspaceFormSchema),
    defaultValues: {
      name: workspace.name,
      group_ratios: workspace.group_ratios
        ? JSON.stringify(workspace.group_ratios, null, 2)
        : '',
    },
  })
  const save = useMutation({
    mutationKey: ['admin-workspaces', props.uid, workspace.id],
    mutationFn: async (op: WorkspaceUpdate) => {
      const proof = await verification.requestVerification({
        scope: 'workspace.manage',
        context: op,
        title: t('Edit workspace'),
        description: [
          `#${workspace.id}`,
          op.name,
          op.group_ratios || t('Inherited'),
        ].join(' · '),
      })
      if (!proof) return false
      await updateWorkspace(op, proof.proof_token)
      return true
    },
    retry: false,
    gcTime: 0,
    onSuccess: async (saved) => {
      if (!saved) return
      toast.success(t('Success'))
      await Promise.all([
        client.invalidateQueries({ queryKey: ['admin-workspaces', props.uid] }),
        client.invalidateQueries({ queryKey: ['workspaces', props.uid] }),
        client.invalidateQueries({
          queryKey: ['workspace', props.uid, workspace.id],
        }),
      ])
      props.onClose()
    },
    onError: (error) => {
      handleServerError(AuthOperationError.from(error))
      void client.invalidateQueries({
        queryKey: ['admin-workspaces', props.uid],
      })
    },
  })
  const submit = (values: WorkspaceForm) => {
    if (!groups.data || save.isPending) return
    const keys = Object.keys(JSON.parse(values.group_ratios || '{}'))
    if (keys.some((key) => !groups.data.includes(key))) {
      form.setError('group_ratios', {
        message: t('Select an existing token group'),
      })
      return
    }
    save.mutate({
      ...values,
      workspace_id: workspace.id,
      revision: workspace.revision,
      action: 'admin_update',
    })
  }
  return (
    <>
      <Sheet
        open
        onOpenChange={(open) => {
          if (!open && !save.isPending) props.onClose()
        }}
      >
        <SheetContent
          className={sideDrawerContentClassName('sm:max-w-[600px]')}
        >
          <SheetHeader className={sideDrawerHeaderClassName()}>
            <SheetTitle>{t('Edit workspace')}</SheetTitle>
            <SheetDescription className='break-words'>
              #{workspace.id} · {t('Owner')}{' '}
              {workspace.owner_name || `#${workspace.owner_id}`} ·{' '}
              {t('Billing group')} {workspace.billing_group}
            </SheetDescription>
          </SheetHeader>
          <Form {...form}>
            <form
              id='edit-workspace'
              onSubmit={form.handleSubmit(submit)}
              className={sideDrawerFormClassName()}
            >
              <SideDrawerSection>
                <FormField
                  control={form.control}
                  name='name'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Workspace name')}</FormLabel>
                      <FormControl>
                        <Input {...field} disabled={save.isPending} />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              </SideDrawerSection>
              <SideDrawerSection>
                <FormField
                  control={form.control}
                  name='group_ratios'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Workspace group ratios')}</FormLabel>
                      <FormDescription>
                        {t(
                          'Each ratio applies only to this workspace. Set 0 for free usage or remove a row to restore normal pricing.'
                        )}
                      </FormDescription>
                      <FormControl>
                        <div
                          role='group'
                          aria-label={t('Workspace group ratios')}
                        >
                          <JsonEditor
                            value={field.value}
                            onChange={field.onChange}
                            valueType='number'
                            keyOptions={groups.data ?? []}
                            keyLabel={t('Group')}
                            valueLabel={t('Ratio')}
                            keyPlaceholder={t('Select a group')}
                            valuePlaceholder='0.8'
                            disabled={!groups.data || save.isPending}
                          />
                        </div>
                      </FormControl>
                      <FormMessage />
                      {groups.isError && (
                        <Button
                          type='button'
                          variant='outline'
                          onClick={() => void groups.refetch()}
                        >
                          {t('Retry')}
                        </Button>
                      )}
                    </FormItem>
                  )}
                />
              </SideDrawerSection>
            </form>
          </Form>
          <SheetFooter className={sideDrawerFooterClassName()}>
            <SheetClose
              render={<Button variant='outline' disabled={save.isPending} />}
            >
              {t('Cancel')}
            </SheetClose>
            <Button
              form='edit-workspace'
              type='submit'
              disabled={
                !groups.data || save.isPending || !form.formState.isDirty
              }
            >
              {save.isPending ? t('Saving...') : t('Save changes')}
            </Button>
          </SheetFooter>
        </SheetContent>
      </Sheet>
      <SecureVerificationDialog {...verification.dialogProps} />
    </>
  )
}
