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
import { getRouteApi } from '@tanstack/react-router'
import { RefreshCw } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { DataTablePage, useDataTable } from '@/components/data-table'
import { ErrorState } from '@/components/error-state'
import { SectionPageLayout } from '@/components/layout'
import { Button } from '@/components/ui/button'
import { useMediaQuery } from '@/hooks'
import { useTableUrlState } from '@/hooks/use-table-url-state'
import { useAuthStore } from '@/stores/auth-store'

import { listAdminWorkspaces } from './api'
import { useWorkspaceColumns } from './columns'
import { EditWorkspaceDrawer } from './edit-workspace-drawer'
import type { AdminWorkspace } from './types'

const route = getRouteApi('/_authenticated/workspaces/admin')

export function AdminWorkspaces() {
  const { t } = useTranslation()
  const uid = useAuthStore((s) => s.auth.user?.id)
  const [editing, setEditing] = useState<AdminWorkspace | null>(null)
  const columns = useWorkspaceColumns(setEditing)
  const isMobile = useMediaQuery('(max-width: 640px)')
  const search = route.useSearch()
  const tableState = useTableUrlState({
    search,
    navigate: route.useNavigate(),
    pagination: { defaultPageSize: isMobile ? 10 : 20 },
    globalFilter: { enabled: true, key: 'filter' },
    columnFilters: [{ columnId: 'status', searchKey: 'status', type: 'array' }],
  })
  const params = {
    p: tableState.pagination.pageIndex + 1,
    page_size: tableState.pagination.pageSize,
    keyword: tableState.globalFilter,
    status: search.status?.[0],
  }
  const list = useQuery({
    queryKey: ['admin-workspaces', uid, params],
    queryFn: () => listAdminWorkspaces(params),
    enabled: !!uid,
    placeholderData: (prev, query) =>
      query?.queryKey[1] === uid ? prev : undefined,
  })
  const { table } = useDataTable({
    ...tableState,
    columns,
    data: list.data?.items ?? [],
    getRowId: (w) => String(w.id),
    enableRowSelection: false,
    enableSorting: false,
    manualPagination: true,
    manualFiltering: true,
    totalCount: list.data?.total ?? 0,
  })
  return (
    <>
      <SectionPageLayout fixedContent>
        <SectionPageLayout.Title>
          {t('Workspace Management')}
        </SectionPageLayout.Title>
        <SectionPageLayout.Actions>
          <Button
            size='sm'
            variant='outline'
            disabled={list.isFetching}
            onClick={() => void list.refetch()}
          >
            <RefreshCw aria-hidden='true' />
            {t('Refresh')}
          </Button>
        </SectionPageLayout.Actions>
        <SectionPageLayout.Content>
          {list.isError && !list.data ? (
            <ErrorState onRetry={() => void list.refetch()} />
          ) : (
            <DataTablePage
              table={table}
              columns={columns}
              isLoading={list.isLoading}
              isFetching={list.isFetching}
              emptyTitle={t('No workspaces found')}
              skeletonKeyPrefix='admin-workspaces'
              applyHeaderSize
              toolbarProps={{
                searchPlaceholder: t('Search by workspace ID, name or owner'),
                searchDebounceMs: 400,
                filters: [
                  {
                    columnId: 'status',
                    title: t('Status'),
                    singleSelect: true,
                    options: [
                      { label: t('Enabled'), value: 'active' },
                      { label: t('Dissolved'), value: 'closed' },
                    ],
                  },
                ],
              }}
            />
          )}
        </SectionPageLayout.Content>
      </SectionPageLayout>
      {editing && uid && (
        <EditWorkspaceDrawer
          key={editing.id}
          workspace={editing}
          uid={uid}
          onClose={() => setEditing(null)}
        />
      )}
    </>
  )
}
