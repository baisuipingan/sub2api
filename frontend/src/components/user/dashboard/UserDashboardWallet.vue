<template>
  <div class="wallet">
    <div class="rotor" :class="{ flipped }">
      <div class="face" :inert="flipped">
        <article class="card" @click="onFlip">
          <div class="gloss" aria-hidden="true" />
          <div class="summary" :class="{ away: detail }" :inert="detail">
            <div class="summary-main">
              <div class="kicker-row">
                <span>{{ t('dashboard.walletTitle') }}</span>
                <button type="button" class="eye" :aria-label="hidden ? t('dashboard.showWalletAmounts') : t('dashboard.hideWalletAmounts')" @click.stop="hidden = !hidden">
                  <Icon :name="hidden ? 'eyeOff' : 'eye'" size="sm" :stroke-width="1.8" />
                </button>
              </div>
              <div class="amount-row">
                <span class="amount">{{ hidden ? '********' : formatUSD(balance, 2) }}</span>
                <button ref="detailsButton" type="button" class="glass pill" @click.stop="setDetail(true)">{{ t('dashboard.details') }}</button>
              </div>
              <div class="glass spend">
                <span>{{ t('dashboard.todayCost') }}</span>
                <span>{{ hidden ? '********' : formatUSD(todayCost, 2) }}</span>
              </div>
              <p v-if="note" class="note">
                <Icon name="infoCircle" size="sm" :stroke-width="1.8" />
                <span>{{ note }}</span>
              </p>
            </div>
            <div class="actions">
              <button v-if="rechargeTarget" type="button" class="glass action" @click.stop="goToPurchase">{{ t('nav.recharge') }}</button>
              <button type="button" class="glass action" @click.stop="goToRedeem">{{ t('dashboard.walletRedeem') }}</button>
            </div>
          </div>
          <div class="detail" :class="{ on: detail }" :inert="!detail">
            <button ref="backButton" type="button" class="glass detail-back" @click.stop="setDetail(false)">
              <Icon name="arrowLeft" size="xs" :stroke-width="2" />
              {{ t('common.back') }}
            </button>
            <div class="detail-figures">
              <p><span>{{ t('dashboard.walletTitle') }}</span><strong>{{ hidden ? '********' : formatUSD(total, 2) }}</strong></p>
              <p><span>{{ t('dashboard.availableBalance') }}</span><strong>{{ hidden ? '********' : formatUSD(balance, 2) }}</strong></p>
              <p><span>{{ t('dashboard.frozenBalance') }}</span><strong>{{ hidden ? '********' : formatUSD(frozen, 2) }}</strong></p>
            </div>
          </div>
        </article>
        <button v-if="canUseWorkbench" type="button" class="dock" @click="goWorkbench">
          <span class="dock-shine">
            <Icon name="cube" size="lg" :stroke-width="1.7" />
            <span>{{ t('dashboard.enterWorkbench') }}</span>
          </span>
        </button>
      </div>

      <div class="face rear" :inert="!flipped">
        <article class="card" @click="onFlip">
          <div class="gloss" aria-hidden="true" />
          <div class="back-copy">
            <p>{{ t('dashboard.todayCost') }}</p>
            <p class="back-line">{{ hidden ? '********' : formatUSD(todayCost, 2) }}</p>
            <p>{{ t('dashboard.todayRequests') }} {{ todayRequests }}</p>
          </div>
        </article>
        <button v-if="canUseWorkbench" type="button" class="dock" @click="goWorkbench">
          <span class="dock-shine">
            <Icon name="cube" size="lg" :stroke-width="1.7" />
            <span>{{ t('dashboard.enterWorkbench') }}</span>
          </span>
        </button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, inject, nextTick, ref } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useAppStore, useAuthStore } from '@/stores'
import { personalWorkbenchAccessKey } from '@/components/layout/shell'
import { formatUSD } from '@/utils/format'
import { resolveRechargeTarget } from '@/utils/rechargeTarget'
import Icon from '@/components/icons/Icon.vue'

const props = withDefaults(defineProps<{
  todayCost?: number
  todayRequests?: number
  /** 首页预览模式：使用传入的演示金额展示，按钮保持真实跳转 */
  previewMode?: boolean
  previewBalance?: number
  previewFrozen?: number
}>(), {
  todayCost: 0,
  todayRequests: 0,
  previewMode: false,
})

const { t, locale } = useI18n()
const router = useRouter()
const appStore = useAppStore()
const authStore = useAuthStore()
function currentLocaleCode(): string {
  const raw = locale as unknown
  if (typeof raw === 'string') return raw
  if (raw && typeof raw === 'object' && 'value' in raw) {
    return String((raw as { value?: string }).value || '')
  }
  return ''
}
const rechargeTarget = computed(() => resolveRechargeTarget(appStore.cachedPublicSettings, currentLocaleCode()))
const canUseWorkbench = inject(personalWorkbenchAccessKey, ref(false))

const flipped = ref(false)
const detail = ref(false)
const hidden = ref(false)
const detailsButton = ref<HTMLButtonElement | null>(null)
const backButton = ref<HTMLButtonElement | null>(null)

const balance = computed(() =>
  props.previewBalance !== undefined ? Number(props.previewBalance) : Number(authStore.user?.balance || 0),
)
const frozen = computed(() =>
  props.previewFrozen !== undefined ? Number(props.previewFrozen) : Number(authStore.user?.frozen_balance || 0),
)
const total = computed(() => balance.value + frozen.value)
const note = computed(() => frozen.value > 0
  ? `${t('dashboard.frozenBalance')} ${hidden.value ? '********' : formatUSD(frozen.value, 2)}`
  : rechargeTarget.value ? t('dashboard.walletHint') : '')

async function setDetail(open: boolean) {
  detail.value = open
  await nextTick()
  const button = open ? backButton.value : detailsButton.value
  button?.focus()
}

const onFlip = (event: MouseEvent) => {
  const selection = window.getSelection()
  if (selection && selection.toString().length > 0) return
  if ((event.target as HTMLElement | null)?.closest('button')) return
  detail.value = false
  flipped.value = !flipped.value
}

const goToPurchase = () => {
  const target = rechargeTarget.value
  if (!target) return
  if ('url' in target) {
    window.open(target.url, '_blank', 'noopener,noreferrer')
    return
  }
  router?.push(target.path)
}

const goToRedeem = () => router?.push('/redeem')
const goWorkbench = () => router?.push('/workbench')
</script>

<style scoped>
.wallet {
  perspective: 1500px;
  color: #fff;
}

.rotor {
  position: relative;
  transform-style: preserve-3d;
  transition: transform 700ms cubic-bezier(0.4, 0, 0.2, 1);
}

.rotor.flipped {
  transform: rotateY(180deg);
}

.face {
  backface-visibility: hidden;
  -webkit-backface-visibility: hidden;
}

.rotor.flipped > .face:not(.rear),
.rotor.flipped > .face:not(.rear) * {
  pointer-events: none;
}

.rotor:not(.flipped) > .face.rear,
.rotor:not(.flipped) > .face.rear * {
  pointer-events: none;
}

.face.rear {
  position: absolute;
  inset: 0;
  display: block;
  transform: rotateY(180deg);
}

.card {
  position: relative;
  z-index: 2;
  min-height: 204px;
  overflow: hidden;
  border-radius: 14px;
  background: linear-gradient(40deg, rgba(255, 52, 113, 1) 28%, rgba(92, 149, 232, 1) 52%, rgba(86, 146, 225, 1) 60%, rgba(1, 107, 255, 1) 100%);
  box-shadow: 0 3px 6px rgba(17, 24, 39, 0.12);
  cursor: pointer;
}

.gloss {
  position: absolute;
  top: -10px;
  right: -2px;
  left: -2px;
  height: 78px;
  background:
    radial-gradient(62% 130% at 24% 0%, rgba(255, 255, 255, 0.9), rgba(255, 255, 255, 0) 64%),
    radial-gradient(36% 120% at 72% 0%, rgba(183, 230, 255, 0.55), rgba(183, 230, 255, 0) 70%);
  pointer-events: none;
}

.summary,
.detail,
.back-copy {
  position: relative;
  z-index: 1;
}

.summary {
  display: flex;
  min-height: 204px;
  flex-direction: column;
  justify-content: space-between;
  padding: 21px 22px 20px;
  transition: transform 350ms ease, opacity 350ms ease;
}

.summary.away {
  transform: translateX(36px);
  opacity: 0;
  pointer-events: none;
}

.kicker-row {
  display: flex;
  align-items: center;
  gap: 4px;
  font-size: 13px;
  font-weight: 400;
  line-height: 20px;
}

.eye {
  display: inline-flex;
  border: 0;
  background: transparent;
  padding: 0;
  color: inherit;
  cursor: pointer;
}

.amount-row {
  display: flex;
  align-items: center;
  margin-top: 2px;
}

.amount {
  margin-left: -8px;
  padding: 4px 8px;
  font-size: 27px;
  font-weight: 500;
  line-height: 1.95rem;
}

.glass {
  border: 0;
  background: rgba(255, 255, 255, 0.35);
  color: inherit;
  backdrop-filter: blur(64px);
  -webkit-backdrop-filter: blur(64px);
}

.glass:hover {
  background: rgba(255, 255, 255, 0.45);
}

.pill {
  border-radius: 10px;
  padding: 2px 10px;
  font-size: 10px;
  font-weight: 400;
  line-height: 16px;
  cursor: pointer;
}

.spend {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  width: fit-content;
  margin-top: 2px;
  border-radius: 4px;
  padding: 2px 6px;
  font-size: 10px;
  font-weight: 400;
  line-height: 14px;
}

.note {
  display: flex;
  align-items: center;
  gap: 6px;
  margin: 15px 0 0;
  font-size: 14px;
  font-weight: 400;
  line-height: 22px;
}

.note span {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.actions {
  display: flex;
  gap: 12px;
  margin-top: 12px;
}

.action {
  height: 36px;
  flex: 1;
  overflow: hidden;
  border-radius: 10px;
  font-size: 13px;
  font-weight: 400;
  line-height: 20px;
  cursor: pointer;
  transform: translateZ(0);
}

.detail {
  position: absolute;
  inset: 0;
  display: flex;
  gap: 12px;
  padding: 22px;
  transform: translateX(-36px);
  opacity: 0;
  pointer-events: none;
  transition: transform 350ms ease, opacity 350ms ease;
}

.detail.on {
  transform: none;
  opacity: 1;
  pointer-events: auto;
}

.detail-back {
  display: inline-flex;
  height: fit-content;
  align-items: center;
  gap: 2px;
  border-radius: 10px;
  padding: 2px 7px 2px 3px;
  font-size: 10px;
  line-height: 16px;
  cursor: pointer;
}

.detail-figures {
  display: flex;
  min-width: 0;
  flex: 1;
  flex-direction: column;
  justify-content: space-between;
}

.detail-figures p {
  margin: 0;
  display: flex;
  flex-direction: column;
}

.detail-figures span {
  font-size: 11px;
  font-weight: 400;
  line-height: 16px;
}

.detail-figures strong {
  font-size: 25px;
  font-weight: 500;
  line-height: 26px;
}

.back-copy {
  display: flex;
  min-height: 204px;
  flex-direction: column;
  padding: 40px 24px 28px 36px;
}

.back-copy p {
  margin: 0;
  font-size: 14px;
  font-weight: 400;
  line-height: 20px;
}

.back-copy .back-line {
  margin-top: auto;
  margin-bottom: 4px;
  font-size: 24px;
  font-weight: 500;
  line-height: 32px;
}

.dock {
  position: relative;
  z-index: 1;
  display: block;
  width: 100%;
  margin-top: -28px;
  overflow: hidden;
  border: 0;
  border-radius: 14px;
  background: linear-gradient(90deg, #437aee, #53a7f3);
  padding: 16px 0 0;
  color: #fff;
  cursor: pointer;
}

.dock-shine {
  display: flex;
  width: 100%;
  align-items: center;
  gap: 35px;
  padding: 24px 36px 12px;
  background-color: transparent;
  background-image: linear-gradient(-90deg, rgba(255, 255, 255, 0) 30%, rgba(255, 255, 255, 0.37) 45.52%, rgba(255, 255, 255, 0) 80%);
  background-repeat: no-repeat;
  font-size: 15px;
  font-weight: 500;
  line-height: 22px;
  animation: wallet-shine 4s linear infinite;
}

.dock-shine span {
  text-align: left;
}

@keyframes wallet-shine {
  0% { background-position: -400px 0; }
  100% { background-position: 700px 0; }
}

@media (prefers-reduced-motion: reduce) {
  .rotor,
  .summary,
  .detail {
    transition: none;
  }

  .dock-shine {
    animation: none;
  }
}
</style>
