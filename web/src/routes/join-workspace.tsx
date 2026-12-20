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
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { acceptInvite } from '@/features/workspaces/api'
import { useAuthStore } from '@/stores/auth-store'

export const Route = createFileRoute('/join-workspace')({
  component: JoinWorkspace,
})
function JoinWorkspace() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const client = useQueryClient()
  const user = useAuthStore((s) => s.auth.user)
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
  return (
    <main className='grid min-h-svh place-content-center p-4'>
      <Card className='w-full max-w-md'>
        <CardHeader>
          <CardTitle>{t('Workspace invitation')}</CardTitle>
        </CardHeader>
        <CardContent className='grid gap-4'>
          {!/^[a-f0-9]{64}$/.test(code) ? (
            <p>{t('This invitation is invalid or expired')}</p>
          ) : null}
          {code.length === 64 && user && (
            <Button disabled={join.isPending} onClick={() => join.mutate()}>
              {t('Accept invitation')} · {user.username}
            </Button>
          )}
          {!user && (
            <>
              <p>
                {t('Sign in in a new tab, then reopen the invitation link.')}
              </p>
              <Button
                render={<Link to='/sign-in' target='_blank' rel='noreferrer' />}
              >
                {t('Sign in')}
              </Button>
            </>
          )}
        </CardContent>
      </Card>
    </main>
  )
}
