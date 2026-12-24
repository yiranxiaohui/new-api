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
import { useMutation } from '@tanstack/react-query'
import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { z } from 'zod'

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
  SecureVerificationDialog,
  useSecureVerification,
} from '@/features/auth/secure-verification'
import { getCurrencyLabel } from '@/lib/currency'
import { formatQuota, parseQuotaFromDollars } from '@/lib/format'
import { AuthOperationError } from '@/lib/secure-verification'

import { createQuotaTransfer } from './api'
import type { QuotaTransferInput } from './types'

function createSchema(minQuota: number, availableQuota: number) {
  return z.object({
    to_user_id: z
      .string()
      .trim()
      .regex(/^[1-9]\d{0,14}$/, 'Enter a valid user ID'),
    to_username: z
      .string()
      .trim()
      .min(1, 'Enter the recipient username')
      .max(255, 'Enter the recipient username'),
    amount: z.string().superRefine((value, context) => {
      const quota = parseQuotaFromDollars(Number(value))
      let message = ''
      if (value.trim() === '' || !Number.isSafeInteger(quota) || quota <= 0) {
        message = 'Enter a valid amount'
      } else if (quota < minQuota) {
        message = 'The amount is below the minimum'
      } else if (quota > availableQuota) {
        message = 'Insufficient balance'
      }
      if (message) context.addIssue({ code: 'custom', message })
    }),
  })
}

type Values = z.infer<ReturnType<typeof createSchema>>

export function TransferForm(props: {
  availableQuota: number
  minQuota: number
  onSuccess: () => void
  onBusyChange: (busy: boolean) => void
}) {
  const { t } = useTranslation()
  // One ID per form: retrying after a lost response cannot send funds twice.
  const [id] = useState(() => `qt_${crypto.randomUUID().replaceAll('-', '')}`)
  const verification = useSecureVerification()
  const mutation = useMutation({
    // The form shows the error itself.
    onError: () => {},
    mutationFn: (request: { input: QuotaTransferInput; proof: string }) =>
      createQuotaTransfer(request.input, request.proof),
  })
  const form = useForm<Values>({
    resolver: zodResolver(createSchema(props.minQuota, props.availableQuota)),
    defaultValues: { to_user_id: '', to_username: '', amount: '' },
  })
  const busy = form.formState.isSubmitting

  const submit = form.handleSubmit(async (values) => {
    const input = {
      id,
      to_user_id: Number(values.to_user_id),
      to_username: values.to_username,
      quota: parseQuotaFromDollars(Number(values.amount)),
    }
    props.onBusyChange(true)
    try {
      const proof = await verification.requestVerification({
        scope: 'quota.transfer',
        context: input,
        title: t('Transfer quota'),
        description: t(
          'Transfer {{quota}} to {{username}} (ID: {{id}}). This cannot be undone.',
          {
            quota: formatQuota(input.quota),
            username: input.to_username,
            id: input.to_user_id,
          }
        ),
      })
      if (!proof) return
      await mutation.mutateAsync({ input, proof: proof.proof_token })
      toast.success(t('Quota transferred'))
      props.onSuccess()
    } catch (error) {
      toast.error(t(AuthOperationError.from(error).message))
    } finally {
      props.onBusyChange(false)
    }
  })

  return (
    <>
      <Form {...form}>
        <form onSubmit={submit} noValidate>
          <fieldset disabled={busy} className='space-y-4'>
            <FormField
              control={form.control}
              name='to_user_id'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('Recipient user ID')}</FormLabel>
                  <FormControl>
                    <Input {...field} inputMode='numeric' autoComplete='off' />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name='to_username'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('Recipient username')}</FormLabel>
                  <FormControl>
                    <Input {...field} autoComplete='off' />
                  </FormControl>
                  <FormDescription>
                    {t('The user ID and username must belong to one account.')}
                  </FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name='amount'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>
                    {t('Transfer amount ({{currency}})', {
                      currency: getCurrencyLabel(),
                    })}
                  </FormLabel>
                  <FormControl>
                    <Input {...field} inputMode='decimal' autoComplete='off' />
                  </FormControl>
                  <FormDescription>
                    {t('Minimum: {{min}} · Available: {{available}}', {
                      min: formatQuota(props.minQuota),
                      available: formatQuota(props.availableQuota),
                    })}
                  </FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />
            <Button type='submit' className='w-full'>
              {t('Transfer quota')}
            </Button>
          </fieldset>
        </form>
      </Form>
      <SecureVerificationDialog {...verification.dialogProps} />
    </>
  )
}
