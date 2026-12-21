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
export type Workspace = { id: number; name: string; owner_id: number }
export type Limits = {
  daily: number
  weekly: number
  monthly: number
  rpm: number
  concurrency: number
  models: string
  groups: string
}
export type Member = Limits & {
  user_id: number
  username: string
  role: 'owner' | 'admin' | 'member'
  disabled: boolean
  used: [number, number, number]
}
export type Operation = {
  workspace_id: number
  action:
    | 'invite'
    | 'key'
    | 'update'
    | 'remove'
    | 'revoke'
    | 'delete_key'
    | 'close'
    | 'pay'
    | 'billing'
    | 'topup'
    | 'redeem'
  price?: number
  target?: number
  name?: string
  role?: Member['role']
  disabled?: boolean
  limits?: Limits
  group?: string
}
export type WorkspaceData = Workspace & {
  wallet_quota: number
  wallet_reserved: number
  billing_preference:
    | 'subscription_first'
    | 'wallet_first'
    | 'subscription_only'
    | 'wallet_only'

  me: Member
  members: Member[]
  subscriptions: {
    id: number
    title: string
    amount_total: number
    amount_used: number
    start_time: number
    end_time: number
    next_reset_time: number
    seats: number
    user_group: string
    window_start: string
    window_end: string
    window_timezone: string
  }[]
  invites: { id: number; email: string; expires_at: number }[]
  keys: WorkspaceKey[]
  groups: string[] | null
}
export type WorkspaceKey = {
  id: number
  name: string
  group: string
  created_time: number
}
export type WalletEntry = {
  id: number
  user_id: number
  kind: 'topup' | 'purchase' | 'usage' | 'refund'
  reference: string
  method: string
  delta: number
  balance_after: number
  created_at: number
}
export type Usage = {
  subscription_id: number
  id: number
  user_id: number
  model: string
  status: 'reserved' | 'settled' | 'refunded'
  quota: number
  actual: number
  created_at: number
  request_id: string
}
export type WorkspaceResult = { code?: string; key?: string } | null
export type Manage = (
  op: Omit<Operation, 'workspace_id'>,
  description: string
) => Promise<boolean>
