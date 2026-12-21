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
import { useCallback, useMemo, useRef, useState, useEffect } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { useStatus } from '@/hooks/use-status'
import { useSystemConfig } from '@/hooks/use-system-config'
import { handleServerError } from '@/lib/handle-server-error'

import type { WorkspaceCheckout } from './api'
import { CreemConfirmDialog } from './components/dialogs/creem-confirm-dialog'
import { PaymentConfirmDialog } from './components/dialogs/payment-confirm-dialog'
import { RechargeFormCard } from './components/recharge-form-card'
import { DEFAULT_DISCOUNT_RATE, PAYMENT_TYPES } from './constants'
import {
  type useTopupInfo,
  usePayment,
  useRedemption,
  useCreemPayment,
  useWaffoPayment,
  useWaffoPancakePayment,
} from './hooks'
import {
  getDefaultPaymentType,
  getMinTopupAmount,
  dispatchSelectedPayment,
} from './lib'
import type {
  PaymentMethod,
  PresetAmount,
  CreemProduct,
  WaffoPayMethod,
} from './types'

interface RechargeProps {
  topup: ReturnType<typeof useTopupInfo>
  onUpdate: () => Promise<void>
  onOpenBilling?: () => void
  workspace?: {
    id: number
    authorize: (
      action: 'topup' | 'redeem',
      name: string,
      amount: number,
      description: string
    ) => Promise<string | undefined>
  }
}

export function WalletRecharge(props: RechargeProps) {
  const { t } = useTranslation()
  const [topupAmount, setTopupAmount] = useState(0)
  const [selectedPreset, setSelectedPreset] = useState<number | null>(null)
  const [selectedPaymentMethod, setSelectedPaymentMethod] =
    useState<PaymentMethod>()
  const [selectedWaffoMethodIndex, setSelectedWaffoMethodIndex] = useState<
    number | null
  >(null)
  const [verifying, setVerifying] = useState(false)
  const [paymentLoading, setPaymentLoading] = useState<string | null>(null)
  const [confirmDialogOpen, setConfirmDialogOpen] = useState(false)
  const [redemptionCode, setRedemptionCode] = useState('')
  const [creemDialogOpen, setCreemDialogOpen] = useState(false)
  const [selectedCreemProduct, setSelectedCreemProduct] =
    useState<CreemProduct | null>(null)
  const { status } = useStatus()
  const { currency } = useSystemConfig()
  const { topupInfo, presetAmounts, loading: topupLoading } = props.topup

  // Calculate effective exchange rate - when display type is USD, use rate of 1
  const effectiveUsdExchangeRate = useMemo(() => {
    return currency?.quotaDisplayType === 'USD'
      ? 1
      : currency?.usdExchangeRate || 1
  }, [currency?.quotaDisplayType, currency?.usdExchangeRate])
  const {
    amount: paymentAmount,
    calculating,
    processing,
    calculatePaymentAmount,
    processPayment,
  } = usePayment(props.workspace?.id)
  const { redeeming, redeemCode } = useRedemption()
  const { processing: creemProcessing, processCreemPayment } = useCreemPayment()
  const { processing: waffoProcessing, processWaffoPayment } = useWaffoPayment()
  const { processing: pancakeProcessing, processWaffoPancakePayment } =
    useWaffoPancakePayment()

  // Initialize topup amount when topup info is loaded
  const topupAmountInitializedRef = useRef(false)
  useEffect(() => {
    if (topupInfo && !topupAmountInitializedRef.current) {
      topupAmountInitializedRef.current = true
      const minTopup = getMinTopupAmount(topupInfo)
      setTopupAmount(minTopup)

      if (
        topupInfo.enable_online_topup ||
        topupInfo.enable_stripe_topup ||
        topupInfo.enable_waffo_topup ||
        topupInfo.enable_waffo_pancake_topup
      ) {
        void calculatePaymentAmount(minTopup, getDefaultPaymentType(topupInfo))
      }
    }
  }, [topupInfo, calculatePaymentAmount])

  // Get current payment type (selected or default)
  const getCurrentPaymentType = useCallback(() => {
    return selectedPaymentMethod?.type || getDefaultPaymentType(topupInfo)
  }, [selectedPaymentMethod, topupInfo])

  // Handle preset selection
  const handleSelectPreset = (preset: PresetAmount) => {
    setTopupAmount(preset.value)
    setSelectedPreset(preset.value)
    calculatePaymentAmount(preset.value, getCurrentPaymentType())
  }

  // Handle topup amount change
  const handleTopupAmountChange = (amount: number) => {
    setTopupAmount(amount)
    setSelectedPreset(null)
    calculatePaymentAmount(amount, getCurrentPaymentType())
  }

  // Handle payment method selection
  const handlePaymentMethodSelect = async (method: PaymentMethod) => {
    setSelectedPaymentMethod(method)
    setSelectedWaffoMethodIndex(null)
    setPaymentLoading(method.type)

    try {
      // Validate minimum topup
      const minTopup = getMinTopupAmount(topupInfo)
      if (topupAmount < minTopup) {
        return
      }

      // Calculate payment amount and show confirmation dialog
      const quote = await calculatePaymentAmount(topupAmount, method.type)
      if (!quote) {
        toast.error(t('Payment request failed'))
        return
      }
      setConfirmDialogOpen(true)
    } finally {
      setPaymentLoading(null)
    }
  }

  async function authorize(
    action: 'topup' | 'redeem',
    name: string,
    amount: number,
    description: string
  ): Promise<WorkspaceCheckout | undefined> {
    if (!props.workspace || verifying) return
    setVerifying(true)
    try {
      let binding = name
      if (action === 'redeem') {
        // Bind the exact code without putting the code itself in a verification request.
        const forge = await import('node-forge')
        binding = forge.md.sha256.create().update(name, 'utf8').digest().toHex()
      }
      const proof = await props.workspace.authorize(
        action,
        binding,
        amount,
        description
      )
      if (proof) return { id: props.workspace.id, proof }
    } catch (error) {
      handleServerError(error)
    } finally {
      setVerifying(false)
    }
  }
  // Handle payment confirmation
  const handlePaymentConfirm = async () => {
    if (!selectedPaymentMethod) return

    const type = selectedPaymentMethod.type
    let method = `epay/${type}`
    if (type === PAYMENT_TYPES.STRIPE) method = 'stripe'
    if (type === PAYMENT_TYPES.WAFFO_PANCAKE) method = 'waffo-pancake'
    if (type === PAYMENT_TYPES.WAFFO) {
      method = `waffo/${selectedWaffoMethodIndex}`
    }
    const checkout = await authorize(
      'topup',
      method,
      topupAmount,
      [t('Add Funds'), selectedPaymentMethod.name, topupAmount].join(' · ')
    )
    if (props.workspace && !checkout) return
    const success = await dispatchSelectedPayment(
      selectedPaymentMethod,
      topupAmount,
      selectedWaffoMethodIndex,
      {
        regular: (amount, kind) => processPayment(amount, kind, checkout),
        waffo: (amount, index) => processWaffoPayment(amount, index, checkout),
        waffoPancake: (amount) => processWaffoPancakePayment(amount, checkout),
      }
    )

    if (success) {
      setConfirmDialogOpen(false)
      await props.onUpdate()
    }
  }

  // Handle redemption
  const handleRedeem = async () => {
    const code = redemptionCode.trim()
    if (!code || redeeming || verifying) return
    const checkout = await authorize('redeem', code, 0, t('Redeem'))
    if (props.workspace && !checkout) return
    const success = await redeemCode(code, checkout)
    if (success) {
      setRedemptionCode('')
      await props.onUpdate()
    }
  }

  // Handle Creem product selection
  const handleCreemProductSelect = (product: CreemProduct) => {
    setSelectedCreemProduct(product)
    setCreemDialogOpen(true)
  }

  // Handle Creem payment confirmation
  const handleCreemConfirm = async () => {
    if (!selectedCreemProduct) return

    const checkout = await authorize(
      'topup',
      `creem/${selectedCreemProduct.productId}`,
      0,
      selectedCreemProduct.name
    )
    if (props.workspace && !checkout) return
    const success = await processCreemPayment(
      selectedCreemProduct.productId,
      checkout
    )
    if (success) {
      setCreemDialogOpen(false)
      setSelectedCreemProduct(null)
      await props.onUpdate()
    }
  }

  const handleWaffoMethodSelect = async (
    method: WaffoPayMethod,
    index: number
  ) => {
    const loadingKey = `waffo-${index}`
    setSelectedPaymentMethod({
      name: method.name,
      type: PAYMENT_TYPES.WAFFO,
      icon: method.icon,
    })
    setSelectedWaffoMethodIndex(index)
    setPaymentLoading(loadingKey)

    try {
      const quote = await calculatePaymentAmount(
        topupAmount,
        PAYMENT_TYPES.WAFFO
      )
      if (!quote) {
        toast.error(t('Payment request failed'))
        return
      }
      setConfirmDialogOpen(true)
    } finally {
      setPaymentLoading(null)
    }
  }

  // Get discount rate for current topup amount
  const getDiscountRate = useCallback(() => {
    return topupInfo?.discount?.[topupAmount] || DEFAULT_DISCOUNT_RATE
  }, [topupInfo, topupAmount])

  return (
    <>
      <RechargeFormCard
        topupInfo={topupInfo}
        presetAmounts={presetAmounts}
        selectedPreset={selectedPreset}
        onSelectPreset={handleSelectPreset}
        topupAmount={topupAmount}
        onTopupAmountChange={handleTopupAmountChange}
        paymentAmount={paymentAmount}
        calculating={calculating}
        onPaymentMethodSelect={handlePaymentMethodSelect}
        paymentLoading={paymentLoading}
        redemptionCode={redemptionCode}
        onRedemptionCodeChange={setRedemptionCode}
        onRedeem={handleRedeem}
        redeeming={redeeming || verifying}
        topupLink={props.workspace ? undefined : topupInfo?.topup_link}
        loading={topupLoading}
        priceRatio={(status?.price as number) || 1}
        usdExchangeRate={effectiveUsdExchangeRate}
        onOpenBilling={props.onOpenBilling}
        creemProducts={topupInfo?.creem_products}
        enableCreemTopup={topupInfo?.enable_creem_topup}
        onCreemProductSelect={handleCreemProductSelect}
        enableWaffoTopup={topupInfo?.enable_waffo_topup}
        waffoPayMethods={topupInfo?.waffo_pay_methods}
        waffoMinTopup={topupInfo?.waffo_min_topup}
        onWaffoMethodSelect={handleWaffoMethodSelect}
        enableWaffoPancakeTopup={topupInfo?.enable_waffo_pancake_topup}
      />
      <PaymentConfirmDialog
        open={confirmDialogOpen}
        onOpenChange={setConfirmDialogOpen}
        onConfirm={handlePaymentConfirm}
        topupAmount={topupAmount}
        paymentAmount={paymentAmount}
        paymentMethod={selectedPaymentMethod}
        calculating={calculating}
        processing={
          verifying || processing || waffoProcessing || pancakeProcessing
        }
        discountRate={getDiscountRate()}
        usdExchangeRate={effectiveUsdExchangeRate}
      />

      <CreemConfirmDialog
        open={creemDialogOpen}
        onOpenChange={setCreemDialogOpen}
        onConfirm={handleCreemConfirm}
        product={selectedCreemProduct}
        processing={creemProcessing || verifying}
      />
    </>
  )
}
