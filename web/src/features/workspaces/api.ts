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
import { queryOptions, useQuery } from '@tanstack/react-query'

import { api } from '@/lib/api'
import { authResult, authRequestOptions } from '@/lib/secure-verification'
import { useAuthStore } from '@/stores/auth-store'

import type {
  Workspace,
  Operation,
  WorkspaceData,
  WalletEntry,
  WorkspaceResult,
  Usage,
} from './types'

const base = '/api/workspaces'
export function useWorkspaces() {
  const uid = useAuthStore((s) => s.auth.user?.id)
  return useQuery({
    queryKey: ['workspaces', uid],
    enabled: !!uid,
    staleTime: 30000,
    queryFn: () => authResult<Workspace[]>(api.get(base, authRequestOptions)),
  })
}
export function createWorkspace(name: string) {
  return authResult<Workspace>(api.post(base, { name }, authRequestOptions))
}
export function acceptInvite(code: string) {
  return authResult<{ id: number }>(
    api.post(`${base}/accept`, { code }, authRequestOptions)
  )
}
export function workspaceQueryOptions(uid: number | undefined, id: number) {
  return queryOptions({
    queryKey: ['workspace', uid, id],
    enabled: !!uid && !!id,
    queryFn: () =>
      authResult<WorkspaceData>(api.get(`${base}/${id}`, authRequestOptions)),
    refetchInterval: 30000,
    retry: false,
  })
}
export function getWalletEntries(id: number, before: number) {
  return authResult<WalletEntry[]>(
    api.get(`${base}/${id}/wallet`, {
      ...authRequestOptions,
      params: { before },
    })
  )
}
export function getHistory(id: number, before: number) {
  return authResult<Usage[]>(
    api.get(`${base}/${id}/usage`, {
      ...authRequestOptions,
      params: { before },
    })
  )
}
export function getWorkspaceKey(workspaceId: number, keyId: number) {
  return authResult<{ key: string }>(
    api.post(
      `${base}/${workspaceId}/keys/${keyId}/key`,
      {},
      authRequestOptions
    )
  )
}
export function manageWorkspace(op: Operation, proof?: string) {
  return authResult<WorkspaceResult>(
    api.post(`${base}/manage`, op, {
      ...authRequestOptions,
      headers: { 'X-Security-Proof': proof },
    })
  )
}
