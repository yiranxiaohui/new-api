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
import { useNavigate } from '@tanstack/react-router'
import { Building2, ChevronsUpDown, Plus, UserRound } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuTrigger,
  DropdownMenuItem,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
} from '@/components/ui/dropdown-menu'
import { useSidebar } from '@/components/ui/sidebar'

import { useWorkspaces } from './api'
import { useWorkspaceSearch } from './navigation'

export function WorkspaceSwitcher() {
  const { t } = useTranslation()
  const list = useWorkspaces()
  const navigate = useNavigate()
  const search = useWorkspaceSearch()
  const { isMobile, setOpenMobile } = useSidebar()
  const current = list.data?.find((w) => w.id === search?.space)
  const label = search?.space
    ? (current?.name ?? t('Workspace'))
    : t('Personal space')
  function select(id: number | 'personal' | 'create') {
    setOpenMobile(false)
    if (id === 'personal') void navigate({ to: '/dashboard' })
    else {
      void navigate({
        to: '/workspaces',
        search: id === 'create' ? {} : { space: id, section: search?.section },
      })
    }
  }
  return (
    <div className='px-2'>
      <DropdownMenu>
        <DropdownMenuTrigger
          render={
            <Button
              aria-label={t('Switch workspace')}
              title={label}
              aria-description={label}
              variant='outline'
              className='w-full justify-start group-data-[collapsible=icon]:size-8 group-data-[collapsible=icon]:p-0'
            />
          }
        >
          <Building2 className='shrink-0' />
          <span className='truncate group-data-[collapsible=icon]:hidden'>
            {label}
          </span>
          <ChevronsUpDown className='ms-auto shrink-0 group-data-[collapsible=icon]:hidden' />
        </DropdownMenuTrigger>
        <DropdownMenuContent
          align='start'
          positionerClassName={isMobile ? 'z-70' : undefined}
          className='max-h-80 w-60 overflow-y-auto'
        >
          <DropdownMenuRadioGroup
            value={search?.space ?? 'personal'}
            onValueChange={select}
          >
            <DropdownMenuRadioItem closeOnClick value='personal'>
              <UserRound />
              {t('Personal space')}
            </DropdownMenuRadioItem>
            {list.data?.map((w) => (
              <DropdownMenuRadioItem closeOnClick key={w.id} value={w.id}>
                <Building2 />
                <span className='truncate' title={w.name}>
                  {w.name}
                </span>
              </DropdownMenuRadioItem>
            ))}
          </DropdownMenuRadioGroup>
          <DropdownMenuSeparator />
          <DropdownMenuItem onClick={() => select('create')}>
            <Plus />
            {t('Create workspace')}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    </div>
  )
}
