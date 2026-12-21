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

import type {
  RedemptionRequest,
  PaymentRequest,
  AmountRequest,
  AffiliateTransferRequest,
  ApiResponse,
  TopupInfoResponse,
  RedemptionResponse,
  AmountResponse,
  PaymentResponse,
  StripePaymentResponse,
  AffiliateCodeResponse,
  AffiliateTransferResponse,
  BillingHistoryResponse,
  CompleteOrderRequest,
  CreemPaymentRequest,
  CreemPaymentResponse,
  WaffoPaymentRequest,
  WaffoPaymentResponse,
  WaffoPancakePaymentRequest,
  WaffoPancakePaymentResponse,
  InvoiceableOrdersResponse,
  InvoiceListResponse,
  CreateInvoiceResponse,
  CreateInvoiceRequest,
} from './types'

// ============================================================================
// Wallet API Functions
// ============================================================================

/**
 * Check if API response is successful
 */
export function isApiSuccess(response: ApiResponse): boolean {
  return response.success === true || response.message === 'success'
}

/**
 * Get topup configuration info
 */
export async function getTopupInfo(): Promise<TopupInfoResponse> {
  const res = await api.get('/api/user/topup/info')
  return res.data
}

export type WorkspaceCheckout = { id: number; proof: string }

function topUpPath(
  provider: string,
  action: 'pay' | 'amount',
  workspaceId?: number
) {
  if (workspaceId !== undefined) {
    return `/api/workspaces/${workspaceId}/topup/${provider}/${action}`
  }
  return provider === 'epay'
    ? `/api/user/${action}`
    : `/api/user/${provider}/${action}`
}

function paymentOptions(checkout?: WorkspaceCheckout) {
  return {
    skipBusinessError: true,
    ...(checkout ? { headers: { 'X-Security-Proof': checkout.proof } } : {}),
  }
}

/**
 * Redeem a topup code
 */
export async function redeemTopupCode(
  request: RedemptionRequest,
  checkout?: WorkspaceCheckout
): Promise<RedemptionResponse> {
  const res = await api.post(
    checkout ? `/api/workspaces/${checkout.id}/redeem` : '/api/user/topup',
    request,
    checkout ? paymentOptions(checkout) : undefined
  )
  return res.data
}

/**
 * Calculate payment amount for regular payment
 */
export async function calculateAmount(
  request: AmountRequest,
  workspaceId?: number
): Promise<AmountResponse> {
  const res = await api.post(
    topUpPath('epay', 'amount', workspaceId),
    request,
    paymentOptions()
  )
  return res.data
}

/**
 * Calculate payment amount for Stripe payment
 */
export async function calculateStripeAmount(
  request: AmountRequest,
  workspaceId?: number
): Promise<AmountResponse> {
  const res = await api.post(
    topUpPath('stripe', 'amount', workspaceId),
    request,
    paymentOptions()
  )
  return res.data
}

/**
 * Calculate payment amount for Waffo payment
 */
export async function calculateWaffoAmount(
  request: AmountRequest,
  workspaceId?: number
): Promise<AmountResponse> {
  const res = await api.post(
    topUpPath('waffo', 'amount', workspaceId),
    request,
    paymentOptions()
  )
  return res.data
}

/**
 * Request regular payment
 */
export async function requestPayment(
  request: PaymentRequest,
  checkout?: WorkspaceCheckout
): Promise<PaymentResponse> {
  const res = await api.post(
    topUpPath('epay', 'pay', checkout?.id),
    request,
    paymentOptions(checkout)
  )
  return {
    ...res.data,
    url: res.data.url || (res as unknown as { url?: string }).url,
  }
}

/**
 * Request Stripe payment
 */
export async function requestStripePayment(
  request: PaymentRequest,
  checkout?: WorkspaceCheckout
): Promise<StripePaymentResponse> {
  const res = await api.post(
    topUpPath('stripe', 'pay', checkout?.id),
    request,
    paymentOptions(checkout)
  )
  return res.data
}

/**
 * Request Creem payment
 */
export async function requestCreemPayment(
  request: CreemPaymentRequest,
  checkout?: WorkspaceCheckout
): Promise<CreemPaymentResponse> {
  const res = await api.post(
    topUpPath('creem', 'pay', checkout?.id),
    request,
    paymentOptions(checkout)
  )
  return res.data
}

/**
 * Request Waffo payment
 */
export async function requestWaffoPayment(
  request: WaffoPaymentRequest,
  checkout?: WorkspaceCheckout
): Promise<WaffoPaymentResponse> {
  const res = await api.post(
    topUpPath('waffo', 'pay', checkout?.id),
    request,
    paymentOptions(checkout)
  )
  return res.data
}

/**
 * Calculate payment amount for Waffo Pancake payment
 */
export async function calculateWaffoPancakeAmount(
  request: AmountRequest,
  workspaceId?: number
): Promise<AmountResponse> {
  const res = await api.post(
    topUpPath('waffo-pancake', 'amount', workspaceId),
    request,
    paymentOptions()
  )
  return res.data
}

/**
 * Request Waffo Pancake payment
 */
export async function requestWaffoPancakePayment(
  request: WaffoPancakePaymentRequest,
  checkout?: WorkspaceCheckout
): Promise<WaffoPancakePaymentResponse> {
  const res = await api.post(
    topUpPath('waffo-pancake', 'pay', checkout?.id),
    request,
    paymentOptions(checkout)
  )
  return res.data
}

/**
 * Get affiliate code
 */
export async function getAffiliateCode(): Promise<AffiliateCodeResponse> {
  const res = await api.get('/api/user/aff')
  return res.data
}

/**
 * Transfer affiliate quota to balance
 */
export async function transferAffiliateQuota(
  request: AffiliateTransferRequest
): Promise<AffiliateTransferResponse> {
  const res = await api.post('/api/user/aff_transfer', request)
  return res.data
}

/**
 * Get billing history for current user
 */
export async function getUserBillingHistory(
  page: number,
  pageSize: number,
  keyword?: string
): Promise<ApiResponse<BillingHistoryResponse>> {
  const params = new URLSearchParams({
    p: page.toString(),
    page_size: pageSize.toString(),
  })
  if (keyword) {
    params.append('keyword', keyword)
  }
  const res = await api.get(`/api/user/topup/self?${params.toString()}`)
  return res.data
}

/**
 * Get billing history for all users (admin only)
 */
export async function getAllBillingHistory(
  page: number,
  pageSize: number,
  keyword?: string
): Promise<ApiResponse<BillingHistoryResponse>> {
  const params = new URLSearchParams({
    p: page.toString(),
    page_size: pageSize.toString(),
  })
  if (keyword) {
    params.append('keyword', keyword)
  }
  const res = await api.get(`/api/user/topup?${params.toString()}`)
  return res.data
}

/**
 * Complete a pending order (admin only)
 */
export async function completeOrder(
  request: CompleteOrderRequest
): Promise<ApiResponse> {
  const res = await api.post('/api/user/topup/complete', request)
  return res.data
}

// ============================================================================
// Invoice API Functions
// ============================================================================

/**
 * Get invoiceable orders and default title for the current user
 */
export async function getInvoiceableOrders(): Promise<InvoiceableOrdersResponse> {
  const res = await api.get('/api/user/invoice/orders')
  return res.data
}

/**
 * Get invoice records for the current user (paginated)
 */
export async function getMyInvoices(
  p: number,
  pageSize: number
): Promise<InvoiceListResponse> {
  const params = new URLSearchParams({
    p: p.toString(),
    page_size: pageSize.toString(),
  })
  const res = await api.get(`/api/user/invoice/self?${params.toString()}`)
  return res.data
}

/**
 * Create a new invoice application
 */
export async function createInvoice(
  payload: CreateInvoiceRequest
): Promise<CreateInvoiceResponse> {
  const res = await api.post('/api/user/invoice', payload)
  return res.data
}

/**
 * Cancel (delete) a pending invoice application
 */
export async function cancelInvoice(id: number): Promise<ApiResponse> {
  const res = await api.delete(`/api/user/invoice/${id}`)
  return res.data
}

/**
 * Download the invoice file for a completed invoice
 */
export async function downloadInvoiceFile(
  id: number,
  invoiceNo: string
): Promise<void> {
  const res = await api.get(`/api/user/invoice/${id}/file`, {
    responseType: 'blob',
  })
  const mime = (res.headers['content-type'] as string | undefined) || ''
  let ext = '.pdf'
  if (mime.includes('png')) ext = '.png'
  else if (mime.includes('jpeg')) ext = '.jpg'
  const url = URL.createObjectURL(res.data as Blob)
  const a = document.createElement('a')
  a.href = url
  a.download = `invoice-${invoiceNo}${ext}`
  document.body.appendChild(a)
  a.click()
  document.body.removeChild(a)
  URL.revokeObjectURL(url)
}
