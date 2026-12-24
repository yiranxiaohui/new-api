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
export type QuotaTransfer = {
  id: string
  from_user_id: number
  from_username: string
  to_user_id: number
  to_username: string
  quota: number
  created_at: number
}

export type QuotaTransferPage = {
  enabled: boolean
  min_quota: number
  items: QuotaTransfer[]
  total: number
}

/** The verification proof is bound to exactly these fields. */
export type QuotaTransferInput = {
  id: string
  to_user_id: number
  to_username: string
  quota: number
}
