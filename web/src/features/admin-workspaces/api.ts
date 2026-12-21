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
import { api } from '@/lib/api'
import { authRequestOptions, authResult } from '@/lib/secure-verification'

import type { AdminWorkspace, WorkspaceUpdate } from './types'

const base = '/api/admin/workspaces'

export function listAdminWorkspaces(params: {
  p: number
  page_size: number
  keyword?: string
  status?: string
}) {
  return authResult<{ items: AdminWorkspace[]; total: number }>(
    api.get(base, { ...authRequestOptions, params }),
    'Please try again later.'
  )
}

export function updateWorkspace(op: WorkspaceUpdate, proof: string) {
  return authResult<null>(
    api.put(`${base}/${op.workspace_id}`, op, {
      ...authRequestOptions,
      headers: { 'X-Security-Proof': proof },
      singleUseAuthorization: true,
    }),
    'Please try again later.'
  )
}
