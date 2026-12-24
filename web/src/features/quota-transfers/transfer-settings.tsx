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
import type { Resolver } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'

import { Alert, AlertDescription } from '@/components/ui/alert'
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
import { Switch } from '@/components/ui/switch'
import { FormNavigationGuard } from '@/features/system-settings/components/form-navigation-guard'
import {
  SettingsForm,
  SettingsSwitchContent,
  SettingsSwitchItem,
} from '@/features/system-settings/components/settings-form-layout'
import { SettingsPageFormActions } from '@/features/system-settings/components/settings-page-context'
import { SettingsSection } from '@/features/system-settings/components/settings-section'
import { useSettingsForm } from '@/features/system-settings/hooks/use-settings-form'
import { useUpdateOption } from '@/features/system-settings/hooks/use-update-option'
import { formatQuota } from '@/lib/format'

const schema = z.object({
  quota_transfer_setting: z.object({
    enabled: z.boolean(),
    min_quota: z.coerce
      .number()
      .int('Enter a whole number greater than 0')
      .min(1, 'Enter a whole number greater than 0')
      .max(Number.MAX_SAFE_INTEGER, 'Enter a whole number greater than 0'),
  }),
})

type Values = z.infer<typeof schema>

export function QuotaTransferSettings(props: {
  defaultValues: Values
  complianceConfirmed: boolean
}) {
  const { t } = useTranslation()
  const updateOption = useUpdateOption()
  const { form, handleSubmit, isDirty, isSubmitting } = useSettingsForm<Values>(
    {
      resolver: zodResolver(schema) as Resolver<Values, unknown, Values>,
      defaultValues: props.defaultValues,
      onSubmit: async (_data, changedFields) => {
        for (const [key, value] of Object.entries(changedFields)) {
          await updateOption.mutateAsync({
            key,
            value: value as number | boolean,
          })
        }
      },
    }
  )

  return (
    <SettingsSection title={t('Quota transfers')}>
      <FormNavigationGuard when={isDirty} />
      {!props.complianceConfirmed && (
        <Alert variant='destructive'>
          <AlertDescription>
            {t(
              'Quota transfers stay off until compliance terms are confirmed in Payment Gateway settings.'
            )}
          </AlertDescription>
        </Alert>
      )}
      <Form {...form}>
        <SettingsForm onSubmit={handleSubmit}>
          <SettingsPageFormActions
            onSave={handleSubmit}
            isSaving={updateOption.isPending || isSubmitting}
            isSaveDisabled={!isDirty}
          />
          <FormField
            control={form.control}
            name='quota_transfer_setting.enabled'
            render={({ field }) => (
              <SettingsSwitchItem>
                <SettingsSwitchContent>
                  <FormLabel>{t('Enable quota transfers')}</FormLabel>
                  <FormDescription>
                    {t(
                      'Let users send wallet balance to each other. While enabled, wallet requests always reserve quota in advance, even above the pre-consume bypass threshold.'
                    )}
                  </FormDescription>
                </SettingsSwitchContent>
                <FormControl>
                  <Switch
                    checked={field.value}
                    onCheckedChange={field.onChange}
                    disabled={updateOption.isPending || isSubmitting}
                  />
                </FormControl>
              </SettingsSwitchItem>
            )}
          />
          <FormField
            control={form.control}
            name='quota_transfer_setting.min_quota'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('Minimum transfer quota')}</FormLabel>
                <FormControl>
                  <Input {...field} type='number' min={1} step={1} />
                </FormControl>
                <FormDescription>
                  {t('Smallest amount of one transfer ({{formattedQuota}})', {
                    formattedQuota: formatQuota(Number(field.value) || 0),
                  })}
                </FormDescription>
                <FormMessage />
              </FormItem>
            )}
          />
        </SettingsForm>
      </Form>
    </SettingsSection>
  )
}
