<template>
  <div class="mx-auto max-w-4xl space-y-6">
    <!-- Page header -->
    <div class="flex items-start gap-3">
      <img :src="usdtIcon" alt="" class="h-10 w-10 shrink-0" />
      <div class="min-w-0">
        <h1 class="text-2xl font-bold text-gray-900 dark:text-white" data-testid="usdt-recharge-title">
          {{ t('usdtRecharge.title') }}
        </h1>
        <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">{{ t('usdtRecharge.subtitle') }}</p>
      </div>
    </div>

    <!-- Loading -->
    <div v-if="loading" class="flex items-center justify-center py-20">
      <div class="h-8 w-8 animate-spin rounded-full border-4 border-primary-500 border-t-transparent"></div>
    </div>

    <!-- Payment in progress -->
    <template v-else-if="paymentPhase === 'paying'">
      <PaymentStatusPanel
        :order-id="paymentState.orderId"
        :amount="paymentState.amount"
        :pay-amount="paymentState.payAmount"
        :qr-code="paymentState.qrCode"
        :expires-at="paymentState.expiresAt"
        :payment-type="paymentState.paymentType"
        :pay-url="paymentState.payUrl"
        :order-type="paymentState.orderType"
        :currency="paymentState.currency || 'CNY'"
        :out-trade-no="paymentState.outTradeNo"
        @done="onPaymentDone"
        @success="onPaymentSuccess"
        @settled="onPaymentSettled"
      />
    </template>

    <!-- Unavailable state -->
    <div
      v-else-if="unavailableReason"
      class="card space-y-4 py-16 text-center"
      data-testid="usdt-recharge-unavailable"
    >
      <img :src="usdtIcon" alt="" class="mx-auto h-14 w-14 opacity-70" />
      <div class="space-y-1">
        <p class="text-lg font-semibold text-gray-900 dark:text-white">
          {{ t('usdtRecharge.unavailable.title') }}
        </p>
        <p class="mx-auto max-w-lg text-sm text-gray-500 dark:text-gray-400" data-testid="usdt-recharge-unavailable-reason">
          {{ unavailableDescription }}
        </p>
      </div>
      <div class="flex flex-wrap items-center justify-center gap-3">
        <button
          v-if="unavailableReason === 'load_failed'"
          type="button"
          class="btn btn-primary"
          data-testid="usdt-recharge-retry"
          @click="retryLoadConfig"
        >
          {{ t('usdtRecharge.unavailable.retry') }}
        </button>
        <RouterLink to="/dashboard" class="btn btn-secondary" data-testid="usdt-recharge-back">
          {{ t('usdtRecharge.unavailable.backToDashboard') }}
        </RouterLink>
      </div>
    </div>

    <!-- Recharge form -->
    <template v-else>
      <div class="card p-5">
        <p class="text-xs font-medium text-gray-400 dark:text-gray-500">{{ t('payment.rechargeAccount') }}</p>
        <p class="mt-1 text-base font-semibold text-gray-900 dark:text-white">{{ user?.username || '' }}</p>
        <p class="mt-0.5 text-sm font-medium text-green-600 dark:text-green-400">
          {{ t('payment.currentBalance') }}: {{ user?.balance?.toFixed(2) || '0.00' }}
        </p>
      </div>

      <div class="card p-6">
        <!-- 充值赠送活动文案（后台 Markdown 配置，空则不渲染） -->
        <div
          v-if="renderedBonusNotice"
          class="mb-5 rounded-xl border border-amber-200 bg-amber-50 px-4 py-3 text-sm leading-relaxed text-amber-900 dark:border-amber-500/30 dark:bg-amber-500/10 dark:text-amber-100 [&_a]:font-medium [&_a]:underline [&_h1]:text-base [&_h1]:font-semibold [&_h2]:text-base [&_h2]:font-semibold [&_h3]:text-sm [&_h3]:font-semibold [&_ol]:my-1 [&_ol]:ml-5 [&_ol]:list-decimal [&_p]:my-1 [&_strong]:font-semibold [&_ul]:my-1 [&_ul]:ml-5 [&_ul]:list-disc"
          data-testid="recharge-bonus-notice"
          v-html="renderedBonusNotice"
        ></div>
        <AmountInput
          v-model="amount"
          :amounts="QUICK_AMOUNTS"
          :min="minAmount"
          :max="maxAmount"
          :bonus-tiers="rechargeBonusTiers"
          :bonus-mode="rechargeBonusMode"
          :multiplier="balanceRechargeMultiplier"
          :currency="selectedCurrency"
        />
        <p v-if="amountError" class="mt-2 text-xs text-amber-600 dark:text-amber-300" data-testid="usdt-recharge-amount-error">
          {{ amountError }}
        </p>
      </div>

      <!-- Standalone USDT payment method notice -->
      <div class="card p-6" data-testid="usdt-recharge-method">
        <div class="flex items-start gap-3">
          <img :src="usdtIcon" alt="" class="h-10 w-10 shrink-0" />
          <div class="min-w-0 space-y-1">
            <p class="text-sm font-semibold text-gray-900 dark:text-white">{{ t('usdtRecharge.methodTitle') }}</p>
            <p class="text-sm text-gray-500 dark:text-gray-400">{{ t('usdtRecharge.methodHint') }}</p>
            <p class="text-xs leading-relaxed text-gray-500 dark:text-gray-400">{{ t('usdtRecharge.cashierAmountNotice') }}</p>
          </div>
        </div>
      </div>

      <!-- Quote summary (mirrors PaymentView recharge quote logic) -->
      <div v-if="validAmount > 0" class="card p-6">
        <div class="space-y-2 text-sm">
          <div class="flex justify-between">
            <span class="text-gray-500 dark:text-gray-400">{{ t('payment.paymentAmount') }}</span>
            <span :class="discountAmount > 0 ? 'text-gray-400 line-through dark:text-gray-500' : 'text-gray-900 dark:text-white'">{{ formatSelectedPaymentAmount(validAmount) }}</span>
          </div>
          <div v-if="discountAmount > 0" class="flex justify-between" data-testid="usdt-recharge-discount-row">
            <span class="text-gray-500 dark:text-gray-400">{{ t('payment.rechargeBonus.discountLabelWithPercent', { percent: formatRechargeBonusNumber(bonusQuote.percent) }) }}</span>
            <span class="font-medium text-red-600 dark:text-red-400">-{{ formatSelectedPaymentAmount(discountAmount) }}</span>
          </div>
          <div v-if="feeRate > 0" class="flex justify-between" data-testid="usdt-recharge-fee-row">
            <span class="text-gray-500 dark:text-gray-400">{{ t('payment.fee') }} ({{ feeRate }}%)</span>
            <span class="text-gray-900 dark:text-white">{{ formatSelectedPaymentAmount(feeAmount) }}</span>
          </div>
          <div v-if="showActualPay" class="flex justify-between border-t border-gray-200 pt-2 dark:border-dark-600" data-testid="usdt-recharge-actual-pay-row">
            <span class="font-medium text-gray-700 dark:text-gray-300">{{ t('payment.actualPay') }}</span>
            <span class="text-lg font-bold text-primary-600 dark:text-primary-400">{{ formatSelectedPaymentAmount(totalAmount) }}</span>
          </div>
          <div v-if="showBonusRow" class="flex justify-between" :class="{ 'border-t border-gray-200 pt-2 dark:border-dark-600': !showActualPay }" data-testid="usdt-recharge-bonus-row">
            <span class="text-gray-500 dark:text-gray-400">{{ t('payment.rechargeBonus.amountLabelWithPercent', { percent: formatRechargeBonusNumber(bonusQuote.percent) }) }}</span>
            <span class="font-medium text-red-600 dark:text-red-400">+${{ bonusQuote.bonus.toFixed(2) }}</span>
          </div>
          <div v-if="showCreditedBalance" class="flex justify-between" :class="{ 'border-t border-gray-200 pt-2 dark:border-dark-600': !showActualPay && !showBonusRow }" data-testid="usdt-recharge-credited-row">
            <span class="text-gray-500 dark:text-gray-400">{{ t('payment.creditedBalance') }}</span>
            <span :class="bonusQuote.percent > 0 ? 'font-semibold text-gray-900 dark:text-white' : 'text-gray-900 dark:text-white'">${{ creditedAmount.toFixed(2) }}</span>
          </div>
          <p v-if="balanceRechargeMultiplier !== 1" class="border-t border-gray-200 pt-2 text-xs text-gray-500 dark:border-dark-600 dark:text-gray-400">
            {{ t('payment.rechargeRatePreview', { currency: selectedCurrency, usd: formatBalanceRechargeMultiplier(balanceRechargeMultiplier) }) }}
          </p>
        </div>
      </div>

      <p
        v-if="errorMessage"
        class="rounded-lg border border-red-200 bg-red-50 px-3 py-2 text-sm text-red-700 dark:border-red-800/60 dark:bg-red-900/20 dark:text-red-300"
        data-testid="usdt-recharge-error"
      >
        {{ errorMessage }}
      </p>

      <button
        type="button"
        :class="['btn btn-usdt w-full py-3 text-base font-medium']"
        :disabled="!canSubmit || submitting"
        data-testid="usdt-recharge-submit"
        @click="handleSubmit"
      >
        <span v-if="submitting" class="flex items-center justify-center gap-2">
          <span class="h-4 w-4 animate-spin rounded-full border-2 border-white border-t-transparent"></span>
          {{ t('common.processing') }}
        </span>
        <span v-else>{{ t('payment.createOrder') }} {{ formatSelectedPaymentAmount(totalAmount) }}</span>
      </button>
    </template>

    <!-- Help image + text -->
    <div
      v-if="paymentPhase === 'select' && config && (config.help_text || config.help_image_url)"
      class="card p-4"
      data-testid="usdt-recharge-help"
    >
      <div class="flex flex-col items-center gap-3">
        <img
          v-if="config.help_image_url"
          :src="config.help_image_url"
          alt=""
          class="h-40 max-w-full cursor-pointer rounded-lg object-contain transition-opacity hover:opacity-80"
          @click="previewImage = config.help_image_url || ''"
        />
        <div v-if="config.help_text" class="markdown-body w-full overflow-x-auto break-words" v-html="renderedHelpText"></div>
      </div>
    </div>
  </div>

  <!-- Image Preview Overlay -->
  <Teleport to="body">
    <Transition name="modal">
      <div
        v-if="previewImage"
        class="fixed inset-0 z-[60] flex items-center justify-center bg-black/70 backdrop-blur-sm"
        @click="previewImage = ''"
      >
        <img :src="previewImage" alt="" class="max-h-[85vh] max-w-[90vw] rounded-xl object-contain shadow-2xl" />
      </div>
    </Transition>
  </Teleport>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import { marked } from 'marked'
import DOMPurify from 'dompurify'
import '@/styles/announcement-markdown.css'
import { useAuthStore } from '@/stores/auth'
import { useAppStore } from '@/stores'
import { paymentAPI } from '@/api/payment'
import { extractApiErrorMessage, extractI18nErrorMessage } from '@/utils/apiError'
import { isMobileDevice } from '@/utils/device'
import {
  formatBalanceRechargeMultiplier,
  formatRechargeBonusNumber,
  normalizeRechargeBonusMode,
  normalizeRechargeBonusTiers,
  quoteRechargeBonus,
} from '@/utils/rechargeBonus'
import {
  DEFAULT_PAYMENT_CURRENCY,
  calculateRechargePayAmount,
  formatPaymentAmount,
  normalizePaymentCurrency,
} from '@/components/payment/currency'
import {
  PAYMENT_RECOVERY_STORAGE_KEY,
  clearPaymentRecoverySnapshot,
  createPaymentRecoverySnapshot,
  openCashierPage,
  readPaymentRecoverySnapshot,
  writePaymentRecoverySnapshot,
  type PaymentRecoverySnapshot,
} from '@/components/payment/paymentFlow'
import AmountInput from '@/components/payment/AmountInput.vue'
import PaymentStatusPanel from '@/components/payment/PaymentStatusPanel.vue'
import usdtIcon from '@/assets/icons/usdt.svg'
import type { USDTRechargeConfig } from '@/types/payment'

const QUICK_AMOUNTS = [10, 20, 50, 100, 200, 500, 1000, 2000, 5000]

type UnavailableReason =
  | ''
  | 'feature_disabled'
  | 'provider_missing'
  | 'load_failed'

const i18n = useI18n()
const { t } = i18n
const authStore = useAuthStore()
const appStore = useAppStore()
const user = computed(() => authStore.user)

const loading = ref(true)
const submitting = ref(false)
const config = ref<USDTRechargeConfig | null>(null)
const unavailableReason = ref<UnavailableReason>('')
const amount = ref<number | null>(null)
const errorMessage = ref('')
const previewImage = ref('')
const paymentPhase = ref<'select' | 'paying'>('select')
const paymentState = ref<PaymentRecoverySnapshot>(emptyPaymentState())

const localeCode = computed(() => {
  const raw = i18n.locale as unknown
  if (typeof raw === 'string') return raw
  if (raw && typeof raw === 'object' && 'value' in raw) {
    return String((raw as { value?: string }).value || '')
  }
  return undefined
})

const selectedCurrency = computed(() => normalizePaymentCurrency(config.value?.currency || DEFAULT_PAYMENT_CURRENCY))
const validAmount = computed(() => amount.value ?? 0)
// Effective display range is used for quick amounts/placeholders.
const minAmount = computed(() => normalizeNonNegative(config.value?.min_amount))
const maxAmount = computed(() => normalizeNonNegative(config.value?.max_amount))
// Site input bounds validate the entered amount; channel bounds validate the
// final payable amount (after discount + fee), matching the backend checks.
const siteMinAmount = computed(() =>
  normalizeNonNegative(config.value?.site_min_amount ?? config.value?.min_amount),
)
const siteMaxAmount = computed(() =>
  normalizeNonNegative(config.value?.site_max_amount ?? config.value?.max_amount),
)
const channelMinAmount = computed(() => normalizeNonNegative(config.value?.channel_min_amount))
const channelMaxAmount = computed(() => normalizeNonNegative(config.value?.channel_max_amount))
const balanceRechargeMultiplier = computed(() => {
  const multiplier = Number(config.value?.balance_recharge_multiplier ?? 1)
  return Number.isFinite(multiplier) && multiplier > 0 ? multiplier : 1
})
const rechargeBonusTiers = computed(() => normalizeRechargeBonusTiers(config.value?.recharge_bonus_tiers))
const rechargeBonusMode = computed(() => normalizeRechargeBonusMode(config.value?.recharge_bonus_mode))
const feeRate = computed(() => {
  const rate = Number(config.value?.recharge_fee_rate ?? 0)
  return Number.isFinite(rate) && rate > 0 ? rate : 0
})

const renderedHelpText = computed(() => DOMPurify.sanitize(
  marked.parse(config.value?.help_text || '', { async: false, gfm: true, breaks: false }),
))

const renderedBonusNotice = computed(() => {
  const raw = (config.value?.recharge_bonus_notice || '').trim()
  if (!raw) return ''
  return DOMPurify.sanitize(marked.parse(raw, { async: false, gfm: true, breaks: true }))
})

// Same quote logic as PaymentView: tiers match the entered amount; bonus mode
// adds on top of the credited base, discount mode reduces the payable amount.
// Limits, fee, and actual pay use the discounted base (payBaseAmount).
const bonusQuote = computed(() => quoteRechargeBonus(rechargeBonusTiers.value, validAmount.value, {
  multiplier: balanceRechargeMultiplier.value,
  mode: rechargeBonusMode.value,
  currencyDigits: currencyFractionDigits(selectedCurrency.value),
}))
const payBaseAmount = computed(() => bonusQuote.value.payBase)
const discountAmount = computed(() => roundPaymentAmount(validAmount.value - payBaseAmount.value, selectedCurrency.value))
const creditedAmount = computed(() => bonusQuote.value.credited)
const showBonusRow = computed(() => bonusQuote.value.mode !== 'discount' && bonusQuote.value.bonus > 0)
const showCreditedBalance = computed(() => balanceRechargeMultiplier.value !== 1 || bonusQuote.value.percent > 0)
const payAmountQuote = computed(() =>
  calculateRechargePayAmount(payBaseAmount.value, feeRate.value, selectedCurrency.value),
)
const feeAmount = computed(() => payAmountQuote.value.feeAmount)
const totalAmount = computed(() => payAmountQuote.value.totalAmount)
const showActualPay = computed(() => feeRate.value > 0 || discountAmount.value > 0)

const amountError = computed(() => {
  if (validAmount.value <= 0) return ''
  if (payBaseAmount.value <= 0) return t('payment.amountNoMethod')
  // 1) Site input amount bounds (raw amount entered by the user).
  if (siteMinAmount.value > 0 && validAmount.value < siteMinAmount.value) {
    return t('payment.amountTooLow', { min: formatSelectedPaymentAmount(siteMinAmount.value) })
  }
  if (siteMaxAmount.value > 0 && validAmount.value > siteMaxAmount.value) {
    return t('payment.amountTooHigh', { max: formatSelectedPaymentAmount(siteMaxAmount.value) })
  }
  // 2) GM Pay channel limits apply to the final payable amount (after discount
  //    and fee), matching the backend load-balancer filter.
  if (channelMinAmount.value > 0 && totalAmount.value < channelMinAmount.value) {
    return t('usdtRecharge.channelAmountTooLow', {
      min: formatSelectedPaymentAmount(channelMinAmount.value),
    })
  }
  if (channelMaxAmount.value > 0 && totalAmount.value > channelMaxAmount.value) {
    return t('usdtRecharge.channelAmountTooHigh', {
      max: formatSelectedPaymentAmount(channelMaxAmount.value),
    })
  }
  return ''
})

const canSubmit = computed(() =>
  validAmount.value > 0
    && payBaseAmount.value > 0
    && !amountError.value
    && !unavailableReason.value
    && config.value?.enabled === true
    && config.value?.available === true,
)

const unavailableDescription = computed(() => {
  switch (unavailableReason.value) {
    case 'feature_disabled':
      return t('usdtRecharge.unavailable.featureDisabled')
    case 'provider_missing':
      return t('usdtRecharge.unavailable.providerMissing')
    case 'load_failed':
      return t('usdtRecharge.unavailable.loadFailed')
    default:
      return ''
  }
})

function normalizeNonNegative(value: unknown): number {
  const parsed = Number(value ?? 0)
  return Number.isFinite(parsed) && parsed > 0 ? parsed : 0
}

function currencyFractionDigits(currency: string): number {
  try {
    return new Intl.NumberFormat(undefined, {
      style: 'currency',
      currency,
    }).resolvedOptions().maximumFractionDigits ?? 2
  } catch {
    return 2
  }
}

function roundPaymentAmount(value: number, currency: string): number {
  if (!Number.isFinite(value)) return 0
  const factor = 10 ** currencyFractionDigits(currency)
  return Math.round(value * factor) / factor
}

function formatSelectedPaymentAmount(value: number): string {
  return formatPaymentAmount(value, selectedCurrency.value, localeCode.value)
}

function emptyPaymentState(): PaymentRecoverySnapshot {
  return {
    orderId: 0,
    amount: 0,
    qrCode: '',
    expiresAt: '',
    paymentType: '',
    payUrl: '',
    outTradeNo: '',
    clientSecret: '',
    intentId: '',
    currency: '',
    countryCode: '',
    paymentEnv: '',
    payAmount: 0,
    orderType: '',
    paymentMode: '',
    resumeToken: '',
    alipayMobilePrecreateDeepLink: false,
    createdAt: 0,
  }
}

function resolveConfigUnavailableReason(nextConfig: USDTRechargeConfig): UnavailableReason {
  if (!nextConfig.enabled) return 'feature_disabled'
  if (!nextConfig.available) return 'provider_missing'
  return ''
}

function isFeatureDisabledError(err: unknown): boolean {
  if (!err || typeof err !== 'object') return false
  const candidate = err as { reason?: unknown; code?: unknown }
  return candidate.reason === 'USDT_RECHARGE_DISABLED' || candidate.code === 'USDT_RECHARGE_DISABLED'
}

async function loadConfig(): Promise<void> {
  try {
    const res = await paymentAPI.getUSDTRechargeConfig()
    config.value = res.data
    if (paymentPhase.value !== 'paying') {
      unavailableReason.value = resolveConfigUnavailableReason(res.data)
    }
  } catch (err: unknown) {
    config.value = null
    if (isFeatureDisabledError(err)) {
      unavailableReason.value = 'feature_disabled'
    } else {
      unavailableReason.value = 'load_failed'
      appStore.showError(extractI18nErrorMessage(
        err,
        t,
        'payment.errors',
        extractApiErrorMessage(err, t('usdtRecharge.errors.loadFailed')),
      ))
    }
  }
}

async function retryLoadConfig(): Promise<void> {
  loading.value = true
  unavailableReason.value = ''
  try {
    await loadConfig()
  } finally {
    loading.value = false
  }
}

async function refreshConfigSilently(): Promise<void> {
  try {
    const res = await paymentAPI.getUSDTRechargeConfig()
    config.value = res.data
    if (paymentPhase.value !== 'paying') {
      unavailableReason.value = resolveConfigUnavailableReason(res.data)
    }
  } catch (err: unknown) {
    // Keep the last known configuration on transient failures, but surface a
    // feature switch that was turned off while the user was on the page.
    if (paymentPhase.value !== 'paying' && isFeatureDisabledError(err)) {
      config.value = null
      unavailableReason.value = 'feature_disabled'
    }
  }
}

function persistSnapshot(snapshot: PaymentRecoverySnapshot) {
  if (typeof window === 'undefined' || !snapshot.orderId) return
  writePaymentRecoverySnapshot(window.localStorage, snapshot, PAYMENT_RECOVERY_STORAGE_KEY)
}

function removeSnapshot() {
  if (typeof window === 'undefined') return
  clearPaymentRecoverySnapshot(window.localStorage, PAYMENT_RECOVERY_STORAGE_KEY)
}

function restorePaymentSnapshot(): boolean {
  if (typeof window === 'undefined') return false
  const restored = readPaymentRecoverySnapshot(window.localStorage.getItem(PAYMENT_RECOVERY_STORAGE_KEY))
  if (!restored || restored.paymentType !== 'usdt') return false
  paymentState.value = restored
  paymentPhase.value = 'paying'
  return true
}

function resetPayment() {
  paymentPhase.value = 'select'
  paymentState.value = emptyPaymentState()
  errorMessage.value = ''
  removeSnapshot()
}

async function refreshUserProfile(): Promise<void> {
  try {
    await authStore.refreshUser?.()
  } catch {
    // The order result remains authoritative even if refreshing profile data fails.
  }
}

function onPaymentSuccess() {
  void refreshUserProfile()
  void refreshConfigSilently()
}

function onPaymentSettled() {
  removeSnapshot()
}

function onPaymentDone() {
  resetPayment()
  amount.value = null
  void refreshConfigSilently()
}

function buildReturnUrl(): string | undefined {
  if (typeof window === 'undefined') return undefined
  const origin = String(window.location.origin || '').trim().replace(/\/+$/, '')
  return origin ? `${origin}/payment/result` : undefined
}

async function handleSubmit() {
  if (!canSubmit.value || submitting.value) return
  const orderAmount = validAmount.value
  const isMobile = isMobileDevice()
  const returnUrl = buildReturnUrl()
  submitting.value = true
  errorMessage.value = ''
  try {
    const response = await paymentAPI.createUSDTRechargeOrder({
      amount: orderAmount,
      ...(returnUrl ? { return_url: returnUrl } : {}),
      is_mobile: isMobile,
    })
    const order = response.data
    const snapshot = createPaymentRecoverySnapshot({
      orderId: order.order_id,
      amount: order.amount,
      // USDT pays through the GM Pay hosted cashier; there is no local QR code.
      qrCode: '',
      expiresAt: order.expires_at || '',
      paymentType: 'usdt',
      payUrl: order.pay_url || '',
      outTradeNo: order.out_trade_no || '',
      clientSecret: order.client_secret || '',
      intentId: order.intent_id || '',
      currency: normalizePaymentCurrency(order.currency || selectedCurrency.value),
      countryCode: order.country_code || '',
      paymentEnv: order.payment_env || '',
      payAmount: order.pay_amount,
      orderType: 'balance',
      paymentMode: order.payment_mode || '',
      resumeToken: order.resume_token || '',
      alipayMobilePrecreateDeepLink: false,
    })

    if (!snapshot.payUrl) {
      errorMessage.value = t('usdtRecharge.errors.missingPayUrl')
      appStore.showError(errorMessage.value)
      return
    }

    paymentState.value = snapshot
    paymentPhase.value = 'paying'
    persistSnapshot(snapshot)
    openCashierPage(snapshot.payUrl, { isMobile })
  } catch (err: unknown) {
    if (isFeatureDisabledError(err)) {
      config.value = null
      unavailableReason.value = 'feature_disabled'
    }
    errorMessage.value = extractI18nErrorMessage(
      err,
      t,
      'payment.errors',
      extractApiErrorMessage(err, t('usdtRecharge.errors.createFailed')),
    )
    appStore.showError(errorMessage.value)
  } finally {
    submitting.value = false
  }
}

onMounted(async () => {
  loading.value = true
  try {
    await loadConfig()
  } finally {
    restorePaymentSnapshot()
    loading.value = false
  }
})
</script>
