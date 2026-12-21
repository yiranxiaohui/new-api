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
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import {
  ArrowRight,
  Building2,
  CheckCircle2,
  CircleAlert,
  Loader2,
  LogIn,
  Sparkles,
} from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { LanguageSwitcher } from '@/components/language-switcher'
import { HeaderLogo } from '@/components/layout'
import { ThemeSwitch } from '@/components/theme-switch'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { acceptInvite } from '@/features/workspaces/api'
import { useSystemConfig } from '@/hooks/use-system-config'
import { AuthOperationError } from '@/lib/secure-verification'
import { useAuthStore } from '@/stores/auth-store'

export const Route = createFileRoute('/join-workspace')({
  component: JoinWorkspace,
})
function JoinWorkspace() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const client = useQueryClient()
  const user = useAuthStore((s) => s.auth.user)
  const { systemName, logo, loading, logoLoaded } = useSystemConfig()
  // Keep the one-time credential out of redirect query strings and server logs.
  const [code] = useState(() => window.location.hash.slice(1))
  const join = useMutation({
    mutationFn: () => acceptInvite(code),
    retry: false,
    gcTime: 0,
    onSuccess: async (result) => {
      await client.invalidateQueries({ queryKey: ['workspaces'] })
      await navigate({
        to: '/workspaces',
        search: { space: result.id },
        replace: true,
      })
    },
  })
  const validCode = /^[a-f0-9]{64}$/.test(code)
  const displayName = user?.display_name || user?.username
  const userInitial = displayName?.trim().charAt(0).toUpperCase() || '?'
  return (
    <main className='bg-muted/30 relative isolate flex min-h-svh items-center justify-center overflow-hidden px-4 py-24 sm:px-6'>
      <div
        aria-hidden='true'
        className='pointer-events-none absolute inset-0 -z-10 bg-[radial-gradient(circle_at_top_left,color-mix(in_oklab,var(--primary)_16%,transparent),transparent_34%),radial-gradient(circle_at_bottom_right,color-mix(in_oklab,var(--chart-2)_12%,transparent),transparent_30%)]'
      />
      <div
        aria-hidden='true'
        className='pointer-events-none absolute inset-0 -z-10 [background-image:linear-gradient(to_right,color-mix(in_oklab,var(--border)_45%,transparent)_1px,transparent_1px),linear-gradient(to_bottom,color-mix(in_oklab,var(--border)_45%,transparent)_1px,transparent_1px)] [mask-image:linear-gradient(to_bottom,transparent,black_20%,black_80%,transparent)] [background-size:48px_48px] opacity-50'
      />

      <header className='absolute inset-x-0 top-0 z-10 mx-auto flex max-w-6xl items-center justify-between px-4 py-5 sm:px-8 sm:py-7'>
        <Link
          to='/'
          className='group focus-visible:ring-ring/50 inline-flex min-w-0 items-center gap-2.5 rounded-lg transition-opacity outline-none hover:opacity-80 focus-visible:ring-2'
          aria-label={systemName}
        >
          <span className='bg-background/80 ring-border/60 flex size-9 shrink-0 items-center justify-center rounded-xl shadow-sm ring-1 backdrop-blur'>
            {loading ? (
              <Skeleton className='size-7 rounded-lg' />
            ) : (
              <HeaderLogo
                src={logo}
                alt=''
                loading={loading}
                logoLoaded={logoLoaded}
                className='size-7 rounded-lg object-contain'
              />
            )}
          </span>
          <span className='max-w-40 truncate text-sm font-semibold tracking-tight sm:max-w-56'>
            {loading ? <Skeleton className='h-4 w-20' /> : systemName}
          </span>
        </Link>
        <div className='bg-background/75 ring-border/60 flex items-center gap-0.5 rounded-xl p-1 shadow-sm ring-1 backdrop-blur'>
          <LanguageSwitcher />
          <ThemeSwitch />
        </div>
      </header>

      <Card className='border-border/60 bg-card/95 w-full max-w-[31rem] shadow-[0_24px_80px_-30px_color-mix(in_oklab,var(--foreground)_35%,transparent)] backdrop-blur-xl'>
        <CardHeader className='items-center gap-5 px-6 pt-8 text-center sm:px-10 sm:pt-10'>
          <div className='bg-primary text-primary-foreground shadow-primary/20 relative flex size-16 items-center justify-center rounded-2xl shadow-lg'>
            <Building2
              className='size-8'
              strokeWidth={1.8}
              aria-hidden='true'
            />
            <span className='bg-background text-primary ring-border/70 absolute -top-1.5 -right-1.5 flex size-6 items-center justify-center rounded-full shadow-sm ring-1'>
              <Sparkles className='size-3.5' aria-hidden='true' />
            </span>
          </div>
          <div className='grid gap-2'>
            <p className='text-primary text-xs font-semibold tracking-[0.18em] uppercase'>
              {t('Workspace invitation')}
            </p>
            <CardTitle
              className='text-2xl tracking-tight sm:text-3xl'
              role='heading'
              aria-level={1}
            >
              {t('Accept invitation')}
            </CardTitle>
            <CardDescription className='mx-auto max-w-sm leading-6 text-balance'>
              {t('You have been invited to join a workspace.')}
            </CardDescription>
          </div>
        </CardHeader>
        <CardContent className='grid gap-4 px-6 pb-8 sm:px-10 sm:pb-10'>
          {!validCode && (
            <div
              role='alert'
              className='border-destructive/20 bg-destructive/10 text-destructive flex items-start gap-3 rounded-xl border p-4'
            >
              <CircleAlert
                className='mt-0.5 size-5 shrink-0'
                aria-hidden='true'
              />
              <div className='grid gap-1'>
                <p className='text-sm font-medium'>
                  {t('This invitation is invalid or expired')}
                </p>
                <p className='text-destructive/80 text-xs leading-5'>
                  {t('Please ask the workspace owner for a new invitation.')}
                </p>
              </div>
            </div>
          )}

          {validCode && user && (
            <>
              <div className='border-border/70 bg-muted/45 flex items-center gap-3 rounded-xl border p-4'>
                <div
                  aria-hidden='true'
                  className='bg-primary/12 text-primary ring-primary/20 flex size-11 shrink-0 items-center justify-center rounded-full text-base font-semibold ring-1'
                >
                  {userInitial}
                </div>
                <div className='min-w-0 flex-1'>
                  <p className='text-muted-foreground text-xs'>
                    {t('Signed in as {{name}}', { name: displayName })}
                  </p>
                  <p className='truncate text-sm font-medium'>
                    {user.username}
                  </p>
                </div>
                <CheckCircle2
                  className='size-5 shrink-0 text-emerald-500'
                  aria-label={t('Signed in')}
                />
              </div>
              {join.error && (
                <div
                  role='alert'
                  className='border-destructive/20 bg-destructive/10 text-destructive flex items-start gap-3 rounded-xl border p-4 text-sm'
                >
                  <CircleAlert
                    className='mt-0.5 size-4 shrink-0'
                    aria-hidden='true'
                  />
                  <span>{t(AuthOperationError.from(join.error).message)}</span>
                </div>
              )}
              <Button
                className='h-11 w-full gap-2 rounded-xl text-sm shadow-sm'
                disabled={join.isPending}
                onClick={() => join.mutate()}
              >
                {join.isPending ? (
                  <Loader2 className='animate-spin' aria-hidden='true' />
                ) : (
                  <ArrowRight aria-hidden='true' />
                )}
                {t('Accept invitation')} · {user.username}
              </Button>
            </>
          )}

          {validCode && !user && (
            <>
              <div className='border-border/70 bg-muted/45 flex items-start gap-3 rounded-xl border p-4'>
                <LogIn
                  className='text-primary mt-0.5 size-5 shrink-0'
                  aria-hidden='true'
                />
                <p className='text-muted-foreground text-sm leading-6'>
                  {t('Sign in in a new tab, then reopen the invitation link.')}
                </p>
              </div>
              <Button
                className='h-11 w-full rounded-xl text-sm shadow-sm'
                render={<Link to='/sign-in' target='_blank' rel='noreferrer' />}
              >
                <LogIn aria-hidden='true' />
                {t('Sign in')}
              </Button>
            </>
          )}

          {!validCode && (
            <Button
              variant='outline'
              className='h-11 w-full rounded-xl'
              render={<Link to='/' />}
            >
              {t('Back to Home')}
            </Button>
          )}
        </CardContent>
      </Card>
    </main>
  )
}
