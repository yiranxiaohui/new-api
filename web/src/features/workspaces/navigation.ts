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
import { useQuery } from '@tanstack/react-query'
import { useSearch } from '@tanstack/react-router'
import type { TFunction } from 'i18next'
import {
  CreditCard,
  FileText,
  Key,
  Settings,
  Users,
  Wallet,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'

import type { NavGroup } from '@/components/layout/types'
import { useAuthStore } from '@/stores/auth-store'

import { workspaceQueryOptions } from './api'
import type { Member } from './types'

export const WORKSPACE_SECTIONS = [
  'keys',
  'members',
  'wallet',
  'plans',
  'usage',
  'settings',
] as const
export type WorkspaceSection = (typeof WORKSPACE_SECTIONS)[number]

export function useWorkspaceSearch() {
  return useSearch({
    from: '/_authenticated/workspaces/',
    shouldThrow: false,
  })
}

// The sidebar, command menu and page all use the workspace membership role.
export function getWorkspaceSections(t: TFunction, role: Member['role']) {
  const canManage = role === 'owner' || role === 'admin'
  const sections = {
    keys: { title: t('API Keys'), icon: Key },
    members: { title: canManage ? t('Members') : t('My limits'), icon: Users },
    wallet: { title: t('Wallet'), icon: Wallet },
    plans: { title: t('Subscriptions'), icon: CreditCard },
    usage: { title: t('Usage Logs'), icon: FileText },
    settings: { title: t('Settings'), icon: Settings },
  }

  return WORKSPACE_SECTIONS.filter((id) => {
    if (id === 'wallet') return canManage
    if (id === 'settings') return role === 'owner'
    return true
  }).map((id) => ({ id, ...sections[id] }))
}

export function useWorkspaceNavGroup(): NavGroup | null {
  const { t } = useTranslation()
  const search = useWorkspaceSearch()
  const uid = useAuthStore((s) => s.auth.user?.id)
  // The page owns fetching and polling. Both menus observe the same role.
  const role = useQuery({
    ...workspaceQueryOptions(uid, search?.space ?? 0),
    enabled: false,
    select: (workspace) => workspace.me.role,
  })
  const space = search?.space
  if (!space) return null

  // Never show personal links while the selected workspace is loading or unavailable.
  const sections = role.isSuccess ? getWorkspaceSections(t, role.data) : []
  return {
    id: 'workspace',
    title: t('Workspace'),
    items: sections.map(({ id, title, icon }) => ({
      title,
      icon,
      url: '/workspaces',
      search: { space, section: id },
      isActive: id === search.section,
    })),
  }
}
