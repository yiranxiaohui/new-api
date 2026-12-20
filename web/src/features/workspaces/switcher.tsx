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
import { useNavigate, useSearch } from '@tanstack/react-router'
import { Building2, Check, ChevronsUpDown, Plus, UserRound } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuTrigger,
  DropdownMenuItem,
  DropdownMenuSeparator,
} from '@/components/ui/dropdown-menu'
import { useSidebar } from '@/components/ui/sidebar'

import { useWorkspaces } from './api'

export function WorkspaceSwitcher() {
  const { t } = useTranslation()
  const list = useWorkspaces()
  const navigate = useNavigate()
  const search = useSearch({ strict: false })
  const { setOpenMobile } = useSidebar()
  const current = list.data?.find((w) => w.id === search.space)
  function select(id?: number) {
    setOpenMobile(false)
    if (id === undefined) void navigate({ to: '/dashboard' })
    else {
      void navigate({ to: '/workspaces', search: { space: id || undefined } })
    }
  }
  return (
    <div className='px-2'>
      <DropdownMenu>
        <DropdownMenuTrigger
          render={
            <Button
              aria-label={t('Switch workspace')}
              variant='outline'
              className='w-full justify-start group-data-[collapsible=icon]:size-8 group-data-[collapsible=icon]:p-0'
            />
          }
        >
          <Building2 className='shrink-0' />
          <span className='truncate group-data-[collapsible=icon]:hidden'>
            {current?.name ?? t('Personal space')}
          </span>
          <ChevronsUpDown className='ms-auto shrink-0 group-data-[collapsible=icon]:hidden' />
        </DropdownMenuTrigger>
        <DropdownMenuContent
          align='start'
          className='max-h-80 w-60 overflow-y-auto'
        >
          <DropdownMenuItem onClick={() => select()}>
            <UserRound />
            {t('Personal space')}
            {!current && <Check className='ms-auto' />}
          </DropdownMenuItem>
          {list.data?.map((w) => (
            <DropdownMenuItem key={w.id} onClick={() => select(w.id)}>
              <Building2 />
              <span className='truncate'>{w.name}</span>
              {current?.id === w.id && <Check className='ms-auto' />}
            </DropdownMenuItem>
          ))}
          <DropdownMenuSeparator />
          <DropdownMenuItem onClick={() => select(0)}>
            <Plus />
            {t('Create workspace')}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    </div>
  )
}
