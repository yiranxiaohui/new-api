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
import { useFormContext, useWatch } from 'react-hook-form'
import { useTranslation } from 'react-i18next'

import {
  SideDrawerSection,
  SideDrawerSectionHeader,
} from '@/components/drawer-layout'
import { MultiSelect } from '@/components/multi-select'
import {
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { Switch } from '@/components/ui/switch'
import { toIntlLocale } from '@/i18n/languages'
import { formatNumber } from '@/lib/format'

import type { ModelFormValues } from '../lib/model-form'
import type { Model } from '../types'

const levels = ['none', 'minimal', 'low', 'medium', 'high', 'xhigh', 'max'].map(
  (value) => ({ label: value, value })
)

export function ModelCapabilityFields(props: { model?: Model | null }) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const form = useFormContext<ModelFormValues>()
  const [name, rule, reasoning] = useWatch({
    control: form.control,
    name: [
      'model_name',
      'name_rule',
      'capability_overrides.supports_reasoning',
    ],
  })
  const automatic =
    rule === 0 && name === props.model?.model_name
      ? props.model.automatic_capabilities
      : undefined
  const tokenFields = [
    { key: 'context_length', label: t('Context window (tokens)') },
    { key: 'max_output_tokens', label: t('Max output (tokens)') },
  ] as const
  const flags = [
    { key: 'supports_image', label: t('Image input') },
    { key: 'supports_reasoning', label: t('Reasoning') },
  ] as const

  return (
    <SideDrawerSection>
      <SideDrawerSectionHeader
        title={t('Model capabilities')}
        description={t(
          'Automatic values come from models.dev. Clear a limit or select Auto to remove an override.'
        )}
      />
      <div className='grid gap-4 sm:grid-cols-2'>
        {tokenFields.map(({ key, label }) => {
          const limit = automatic?.[key]
          return (
            <FormField
              key={key}
              control={form.control}
              name={`capability_overrides.${key}`}
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{label}</FormLabel>
                  <FormControl>
                    <Input
                      {...field}
                      type='number'
                      value={field.value ?? ''}
                      placeholder={t('Auto ({{value}})', {
                        value:
                          limit == null
                            ? t('Unknown')
                            : formatNumber(limit, locale),
                      })}
                      onChange={(event) =>
                        field.onChange(
                          event.target.value === ''
                            ? null
                            : event.target.valueAsNumber
                        )
                      }
                    />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
          )
        })}
        {flags.map(({ key, label }) => {
          const value = automatic?.[key]
          let hint = t('Unknown')
          if (value != null) hint = value ? t('Yes') : t('No')
          return (
            <FormField
              key={key}
              control={form.control}
              name={`capability_overrides.${key}`}
              render={({ field }) => {
                let selected = 'auto'
                if (field.value != null) selected = field.value ? 'yes' : 'no'
                return (
                  <FormItem>
                    <FormLabel>{label}</FormLabel>
                    <FormControl>
                      <NativeSelect
                        className='w-full'
                        name={field.name}
                        ref={field.ref}
                        onBlur={field.onBlur}
                        value={selected}
                        onChange={(event) => {
                          const next = event.target.value
                          field.onChange(
                            next === 'auto' ? null : next === 'yes'
                          )
                          if (key === 'supports_reasoning' && next === 'no') {
                            form.setValue(
                              'capability_overrides.reasoning_efforts',
                              null,
                              { shouldDirty: true }
                            )
                          }
                        }}
                      >
                        <NativeSelectOption value='auto'>
                          {t('Auto ({{value}})', { value: hint })}
                        </NativeSelectOption>
                        <NativeSelectOption value='yes'>
                          {t('Yes')}
                        </NativeSelectOption>
                        <NativeSelectOption value='no'>
                          {t('No')}
                        </NativeSelectOption>
                      </NativeSelect>
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )
              }}
            />
          )
        })}
      </div>
      <FormField
        control={form.control}
        name='capability_overrides.reasoning_efforts'
        render={({ field }) => {
          const custom = field.value !== null
          const inherited = automatic?.reasoning_efforts
          const disabled = reasoning === false
          const selected = disabled ? [] : (field.value ?? inherited ?? [])
          return (
            <FormItem>
              <div className='flex flex-wrap items-center justify-between gap-2'>
                <FormLabel>{t('Reasoning levels')}</FormLabel>
                <div className='flex items-center gap-2 text-xs'>
                  {t('Custom')}
                  <Switch
                    size='sm'
                    aria-label={t('Custom reasoning levels')}
                    checked={custom}
                    disabled={disabled}
                    onCheckedChange={(checked) =>
                      field.onChange(checked ? (inherited ?? []) : null)
                    }
                  />
                </div>
              </div>
              <FormControl>
                <MultiSelect
                  options={levels}
                  selected={selected}
                  onChange={field.onChange}
                  disabled={disabled || !custom}
                  allowCreate
                  placeholder={t('Reasoning levels')}
                />
              </FormControl>
              {custom && !disabled && (
                <FormDescription>
                  {t(
                    'Leave the list empty if reasoning has no selectable levels.'
                  )}
                </FormDescription>
              )}
              <FormMessage />
            </FormItem>
          )
        }}
      />
    </SideDrawerSection>
  )
}
