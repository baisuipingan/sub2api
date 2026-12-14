import { computed, ref, watch } from 'vue'
import { apiClient } from '@/api/client'
import {
  exchangePendingOAuthCompletion,
  getOAuthCompletionKind,
  isOAuthLoginCompletion,
  login2FA,
  persistOAuthTokenContext,
  type OAuthAdoptionDecision,
  type OAuthTokenResponse,
  type PendingOAuthExchangeResponse,
} from '@/api/auth'
import {
  clearAllAffiliateReferralCodes,
  loadOAuthAffiliateCode,
  oauthAffiliatePayload,
} from '@/utils/oauthAffiliate'
import type { PendingOAuthCreateAccountPayload } from '@/components/auth/PendingOAuthCreateAccountForm.vue'

export type OAuthPendingAction = 'none' | 'choose_account_action' | 'create_account' | 'bind_login'

export type OAuthPendingActionResponse = PendingOAuthExchangeResponse & {
  step?: string
  status?: string
  state?: string
  intent?: string
  email?: string
  resolved_email?: string
  pending_email?: string
  existing_account_email?: string
  compat_email?: string
  suggested_email?: string
  requires_2fa?: boolean
  temp_token?: string
  user_email_masked?: string
}

export interface UseOAuthPendingFlowOptions<
  TCompletion extends OAuthPendingActionResponse = OAuthPendingActionResponse,
> {
  provider: 'linuxdo' | 'oidc' | 'dingtalk' | 'wechat'
  authStore: {
    setToken: (token: string) => Promise<unknown> | void
    setPendingAuthSession: (session: {
      token: string
      token_field: 'pending_oauth_token'
      provider: string
      redirect: string
    }) => void
    clearPendingAuthSession: () => void
  }
  appStore: {
    showSuccess: (message: string) => void
    showError: (message: string) => void
  }
  route: {
    query: Record<string, unknown>
  }
  router: {
    replace: (to: string) => Promise<unknown>
  }
  t: (key: string, params?: Record<string, unknown>) => string
  getMissingTokenMessage: () => string
  getCompleteRegistrationFailedMessage: () => string
  completeInvitation: (params: {
    invitationCode: string
    decision: OAuthAdoptionDecision
    affiliateCode: string | null
    legacyPendingOAuthToken: string
  }) => Promise<TCompletion>
  /** 从完成载荷或当前上下文中补充读取候选邮箱（如 compat_email 或路由恢复邮箱） */
  resolveExtraAccountEmail?: (completion: TCompletion) => string
  /** TOTP 二次验证成功后是否额外调用 persistOAuthTokenContext（微信流程启用） */
  persistTokenOnTotp?: boolean
  /** 解析 URL fragment error 时的自定义错误文案（如钉钉 i18n error key 映射） */
  resolveCallbackErrorMessage?: (error: string, errorDesc: string) => string
  /** 在 handleCreateAccount / handleBindLogin / handleSubmitInvitation 进入完成分支前拦截特殊步骤 */
  beforeFinalizePendingResponse?: (completion: TCompletion, redirect: string) => Promise<boolean>
  /** 在 onMounted 开始换取 pending 态前执行前置钩子，返回 true 表示已接管并结束初始化 */
  beforeMountExchange?: () => Promise<boolean>
  /** 在 onMounted 收到 completion 后执行定制步骤（如钉钉 email_completion / bind=1），返回 true 表示已接管 */
  onMountCompletion?: (completion: TCompletion, redirect: string) => Promise<boolean>
}

export function sanitizeOAuthRedirectPath(path: string | null | undefined): string {
  if (!path) return '/dashboard'
  if (!path.startsWith('/')) return '/dashboard'
  if (path.startsWith('//')) return '/dashboard'
  if (path.includes('://')) return '/dashboard'
  if (path.includes('\n') || path.includes('\r')) return '/dashboard'
  return path
}

export function parseOAuthFragmentParams(): URLSearchParams {
  const raw = typeof window !== 'undefined' ? window.location.hash : ''
  const hash = raw.startsWith('#') ? raw.slice(1) : raw
  return new URLSearchParams(hash)
}

export function readLegacyFragmentLogin(params: URLSearchParams): OAuthTokenResponse | null {
  const accessToken = params.get('access_token')?.trim() || ''
  if (!accessToken) {
    return null
  }

  const completion: OAuthTokenResponse = {
    access_token: accessToken,
  }
  const refreshToken = params.get('refresh_token')?.trim() || ''
  if (refreshToken) {
    completion.refresh_token = refreshToken
  }
  const expiresIn = Number.parseInt(params.get('expires_in')?.trim() || '', 10)
  if (Number.isFinite(expiresIn) && expiresIn > 0) {
    completion.expires_in = expiresIn
  }
  const tokenType = params.get('token_type')?.trim() || ''
  if (tokenType) {
    completion.token_type = tokenType
  }
  return completion
}

export function serializeOAuthAdoptionDecision(decision: OAuthAdoptionDecision): Record<string, boolean> {
  const payload: Record<string, boolean> = {}
  if (typeof decision.adoptDisplayName === 'boolean') {
    payload.adopt_display_name = decision.adoptDisplayName
  }
  if (typeof decision.adoptAvatar === 'boolean') {
    payload.adopt_avatar = decision.adoptAvatar
  }
  return payload
}

export function getOAuthRequestErrorMessage(error: unknown, fallback: string): string {
  const err = error as { message?: string; response?: { data?: { detail?: string; message?: string } } }
  return err.response?.data?.detail || err.response?.data?.message || err.message || fallback
}

export function isOAuthCreateAccountRecoveryError(error: unknown): boolean {
  const data = (error as {
    response?: {
      data?: {
        reason?: string
        error?: string
        code?: string
        step?: string
        intent?: string
      }
    }
  }).response?.data
  const states = [data?.reason, data?.error, data?.code, data?.step, data?.intent]
    .map((value) => value?.trim().toLowerCase())
    .filter((value): value is string => Boolean(value))

  return (
    states.includes('email_exists') ||
    states.includes('bind_login_required') ||
    states.includes('bind_login') ||
    states.includes('adopt_existing_user_by_email') ||
    states.includes('existing_account_required') ||
    states.includes('existing_account_binding_required')
  )
}

/**
 * 统一封装 OAuth 回调页（LinuxDo / OIDC / 钉钉 / 微信）的 pending 账号状态机：
 * 含邀请码补填、档案采纳确认、账户操作选择/新建/密码绑定、TOTP 2FA 验证及遗留 token 兜底。
 */
export function useOAuthPendingFlow<
  TCompletion extends OAuthPendingActionResponse = OAuthPendingActionResponse,
>(options: UseOAuthPendingFlowOptions<TCompletion>) {
  const { authStore, appStore, route, router, t } = options

  const isProcessing = ref(true)
  const errorMessage = ref('')
  const needsInvitation = ref(false)
  const invitationCode = ref('')
  const isSubmitting = ref(false)
  const invitationError = ref('')
  const redirectTo = ref('/dashboard')
  const adoptionRequired = ref(false)
  const suggestedDisplayName = ref('')
  const suggestedAvatarUrl = ref('')
  const adoptDisplayName = ref(true)
  const adoptAvatar = ref(true)
  const needsAdoptionConfirmation = ref(false)
  const pendingAccountAction = ref<OAuthPendingAction>('none')
  const pendingAccountEmail = ref('')
  const bindLoginEmail = ref('')
  const bindLoginPassword = ref('')
  const legacyPendingOAuthToken = ref('')
  const accountActionError = ref('')
  const canReturnToCreateAccount = ref(false)
  const needsTotpChallenge = ref(false)
  const totpTempToken = ref('')
  const totpCode = ref('')
  const totpError = ref('')
  const totpUserEmailMasked = ref('')
  const bindSuccessMessage = t('profile.authBindings.bindSuccess')

  const needsCreateAccount = computed(() => pendingAccountAction.value === 'create_account')
  const needsChooser = computed(() => pendingAccountAction.value === 'choose_account_action')
  const needsBindLogin = computed(() => pendingAccountAction.value === 'bind_login')
  const showBackToChooser = computed(
    () => pendingAccountAction.value === 'create_account' || pendingAccountAction.value === 'bind_login',
  )

  watch(invitationError, (value) => {
    if (value) appStore.showError(value)
  })
  watch(accountActionError, (value) => {
    if (value) appStore.showError(value)
  })
  watch(totpError, (value) => {
    if (value) appStore.showError(value)
  })
  watch(errorMessage, (value) => {
    if (value) appStore.showError(value)
  })

  function persistPendingAuthSession(redirect?: string): void {
    authStore.setPendingAuthSession({
      token: '',
      token_field: 'pending_oauth_token',
      provider: options.provider,
      redirect: sanitizeOAuthRedirectPath(redirect || redirectTo.value),
    })
  }

  function clearPendingAuthSession(): void {
    authStore.clearPendingAuthSession()
  }

  function currentAdoptionDecision(): OAuthAdoptionDecision {
    return {
      adoptDisplayName: adoptDisplayName.value,
      adoptAvatar: adoptAvatar.value,
    }
  }

  function applyAdoptionSuggestionState(completion: {
    adoption_required?: boolean
    suggested_display_name?: string
    suggested_avatar_url?: string
  }): void {
    adoptionRequired.value = completion.adoption_required === true
    suggestedDisplayName.value = completion.suggested_display_name || ''
    suggestedAvatarUrl.value = completion.suggested_avatar_url || ''

    if (!suggestedDisplayName.value) {
      adoptDisplayName.value = false
    }
    if (!suggestedAvatarUrl.value) {
      adoptAvatar.value = false
    }
  }

  function hasSuggestedProfile(completion: {
    suggested_display_name?: string
    suggested_avatar_url?: string
  }): boolean {
    return Boolean(completion.suggested_display_name || completion.suggested_avatar_url)
  }

  function extractPendingAccountEmail(completion: TCompletion): string {
    return (
      completion.pending_email ||
      completion.existing_account_email ||
      completion.compat_email ||
      completion.resolved_email ||
      completion.email ||
      completion.suggested_email ||
      options.resolveExtraAccountEmail?.(completion) ||
      ''
    ).trim()
  }

  function resolvePendingAccountAction(completion: TCompletion): OAuthPendingAction {
    const raw = (
      completion.step ||
      completion.status ||
      completion.state ||
      completion.error ||
      completion.intent ||
      ''
    )
      .trim()
      .toLowerCase()

    if (
      raw === 'choice' ||
      raw === 'choose_account_action_required' ||
      raw === 'choose_account_action' ||
      raw === 'choose_account' ||
      raw === 'choose'
    ) {
      return 'choose_account_action'
    }
    if (raw === 'email_required' || raw === 'create_account_required' || raw === 'create_account') {
      return 'create_account'
    }
    if (
      raw === 'bind_login_required' ||
      raw === 'bind_login' ||
      raw === 'existing_account' ||
      raw === 'existing_account_required' ||
      raw === 'existing_account_binding_required' ||
      raw === 'adopt_existing_user_by_email'
    ) {
      return 'bind_login'
    }
    return 'none'
  }

  function applyPendingAccountAction(completion: TCompletion): void {
    const action = resolvePendingAccountAction(completion)
    pendingAccountAction.value = action
    accountActionError.value = ''
    needsTotpChallenge.value = false
    totpTempToken.value = ''
    totpCode.value = ''
    totpError.value = ''
    totpUserEmailMasked.value = ''

    const email = extractPendingAccountEmail(completion)
    if (action === 'choose_account_action') {
      pendingAccountEmail.value = email
      bindLoginEmail.value = email
      bindLoginPassword.value = ''
      canReturnToCreateAccount.value = false
      return
    }

    if (action === 'create_account') {
      pendingAccountEmail.value = email
      canReturnToCreateAccount.value = true
      return
    }

    if (action === 'bind_login') {
      bindLoginEmail.value = email
      bindLoginPassword.value = ''
      canReturnToCreateAccount.value = false
      return
    }

    canReturnToCreateAccount.value = false
  }

  function applyTotpChallenge(completion: TCompletion): boolean {
    if (completion.requires_2fa !== true || !completion.temp_token) {
      return false
    }

    pendingAccountAction.value = 'none'
    needsInvitation.value = false
    needsAdoptionConfirmation.value = false
    needsTotpChallenge.value = true
    totpTempToken.value = completion.temp_token
    totpCode.value = ''
    totpError.value = ''
    totpUserEmailMasked.value = completion.user_email_masked || ''
    isProcessing.value = false
    return true
  }

  function switchToBindLoginMode(nextEmail?: string): void {
    pendingAccountAction.value = 'bind_login'
    bindLoginEmail.value =
      bindLoginEmail.value.trim() || nextEmail?.trim() || pendingAccountEmail.value.trim()
    bindLoginPassword.value = ''
    accountActionError.value = ''
    canReturnToCreateAccount.value = true
  }

  function switchToCreateAccountMode(): void {
    pendingAccountAction.value = 'create_account'
    pendingAccountEmail.value = pendingAccountEmail.value.trim() || bindLoginEmail.value.trim()
    accountActionError.value = ''
  }

  async function finalizeCompletion(completion: PendingOAuthExchangeResponse, redirect: string): Promise<void> {
    if (getOAuthCompletionKind(completion) === 'bind') {
      const bindRedirect = sanitizeOAuthRedirectPath(completion.redirect || '/profile')
      clearPendingAuthSession()
      clearAllAffiliateReferralCodes()
      appStore.showSuccess(bindSuccessMessage)
      await router.replace(bindRedirect)
      return
    }

    if (!isOAuthLoginCompletion(completion)) {
      throw new Error(options.getMissingTokenMessage())
    }

    persistOAuthTokenContext(completion)
    await authStore.setToken(completion.access_token)
    clearAllAffiliateReferralCodes()
    appStore.showSuccess(t('auth.loginSuccess'))
    await router.replace(redirect)
  }

  async function finalizePendingAccountResponse(completion: TCompletion): Promise<void> {
    applyAdoptionSuggestionState(completion)
    const redirect = sanitizeOAuthRedirectPath(completion.redirect || redirectTo.value)

    if (options.beforeFinalizePendingResponse && (await options.beforeFinalizePendingResponse(completion, redirect))) {
      return
    }

    if (completion.error === 'invitation_required') {
      pendingAccountAction.value = 'none'
      needsInvitation.value = true
      needsAdoptionConfirmation.value = false
      isProcessing.value = false
      persistPendingAuthSession(redirect)
      return
    }

    if (applyTotpChallenge(completion)) {
      persistPendingAuthSession(redirect)
      return
    }

    applyPendingAccountAction(completion)
    if (pendingAccountAction.value !== 'none') {
      needsInvitation.value = false
      needsAdoptionConfirmation.value = false
      isProcessing.value = false
      persistPendingAuthSession(redirect)
      return
    }

    if (completion.auth_result === 'pending_session') {
      needsInvitation.value = false
      needsAdoptionConfirmation.value = false
      isProcessing.value = false
      persistPendingAuthSession(redirect)
      return
    }

    await finalizeCompletion(completion, redirect)
  }

  async function handleSubmitInvitation(): Promise<void> {
    invitationError.value = ''
    if (!invitationCode.value.trim()) return

    isSubmitting.value = true
    try {
      const completion = await options.completeInvitation({
        invitationCode: invitationCode.value.trim(),
        decision: currentAdoptionDecision(),
        affiliateCode: loadOAuthAffiliateCode(),
        legacyPendingOAuthToken: legacyPendingOAuthToken.value,
      })
      await finalizePendingAccountResponse(completion)
    } catch (e: unknown) {
      const err = e as { message?: string; response?: { data?: { message?: string } } }
      invitationError.value =
        err.response?.data?.message || err.message || options.getCompleteRegistrationFailedMessage()
    } finally {
      isSubmitting.value = false
    }
  }

  async function handleContinueLogin(): Promise<void> {
    isSubmitting.value = true
    try {
      const completion = (await exchangePendingOAuthCompletion(
        currentAdoptionDecision(),
      )) as TCompletion
      await finalizePendingAccountResponse(completion)
    } catch (e: unknown) {
      errorMessage.value = getOAuthRequestErrorMessage(e, t('auth.loginFailed'))
      needsAdoptionConfirmation.value = false
    } finally {
      isSubmitting.value = false
    }
  }

  async function handleCreateAccount(payload: PendingOAuthCreateAccountPayload): Promise<void> {
    accountActionError.value = ''
    if (!payload.email || !payload.password) return

    isSubmitting.value = true
    try {
      const { data } = await apiClient.post<TCompletion>('/auth/oauth/pending/create-account', {
        email: payload.email,
        password: payload.password,
        verify_code: payload.verifyCode || undefined,
        ...(payload.turnstileToken ? { turnstile_token: payload.turnstileToken } : {}),
        ...(payload.tencentCaptchaTicket
          ? {
              tencent_captcha_ticket: payload.tencentCaptchaTicket,
              tencent_captcha_randstr: payload.tencentCaptchaRandstr,
            }
          : {}),
        invitation_code: payload.invitationCode || undefined,
        ...oauthAffiliatePayload(loadOAuthAffiliateCode()),
        ...serializeOAuthAdoptionDecision(currentAdoptionDecision()),
      })
      await finalizePendingAccountResponse(data)
    } catch (e: unknown) {
      if (isOAuthCreateAccountRecoveryError(e)) {
        switchToBindLoginMode(payload.email.trim())
        return
      }
      accountActionError.value = getOAuthRequestErrorMessage(e, t('auth.loginFailed'))
    } finally {
      isSubmitting.value = false
    }
  }

  async function handleBindLogin(): Promise<void> {
    accountActionError.value = ''
    const email = bindLoginEmail.value.trim()
    const password = bindLoginPassword.value
    if (!email || !password) return

    isSubmitting.value = true
    try {
      const { data } = await apiClient.post<TCompletion>('/auth/oauth/pending/bind-login', {
        email,
        password,
        ...serializeOAuthAdoptionDecision(currentAdoptionDecision()),
      })
      await finalizePendingAccountResponse(data)
    } catch (e: unknown) {
      accountActionError.value = getOAuthRequestErrorMessage(e, t('auth.loginFailed'))
    } finally {
      isSubmitting.value = false
    }
  }

  async function handleSubmitTotpChallenge(): Promise<void> {
    totpError.value = ''
    const code = totpCode.value.trim()
    if (!totpTempToken.value || code.length !== 6) return

    isSubmitting.value = true
    try {
      const completion = await login2FA({
        temp_token: totpTempToken.value,
        totp_code: code,
      })
      if (options.persistTokenOnTotp) {
        persistOAuthTokenContext(completion)
      }
      await authStore.setToken(completion.access_token)
      clearAllAffiliateReferralCodes()
      appStore.showSuccess(t('auth.loginSuccess'))
      await router.replace(redirectTo.value)
    } catch (e: unknown) {
      totpError.value = getOAuthRequestErrorMessage(e, t('auth.loginFailed'))
    } finally {
      isSubmitting.value = false
    }
  }

  async function processMount(): Promise<void> {
    if (options.beforeMountExchange && (await options.beforeMountExchange())) {
      return
    }

    const params = parseOAuthFragmentParams()
    const legacyLogin = readLegacyFragmentLogin(params)
    const legacyPendingToken = params.get('pending_oauth_token')?.trim() || ''
    const error = params.get('error')
    const errorDesc = params.get('error_description') || params.get('error_message') || ''
    const redirect = sanitizeOAuthRedirectPath(
      params.get('redirect') || (route.query.redirect as string | undefined) || '/dashboard',
    )

    try {
      if (legacyLogin) {
        persistOAuthTokenContext(legacyLogin)
        await authStore.setToken(legacyLogin.access_token)
        clearAllAffiliateReferralCodes()
        appStore.showSuccess(t('auth.loginSuccess'))
        await router.replace(redirect)
        return
      }

      if (error === 'invitation_required' && legacyPendingToken) {
        legacyPendingOAuthToken.value = legacyPendingToken
        redirectTo.value = redirect
        needsInvitation.value = true
        isProcessing.value = false
        return
      }

      if (error) {
        errorMessage.value = options.resolveCallbackErrorMessage
          ? options.resolveCallbackErrorMessage(error, errorDesc)
          : errorDesc || error
        isProcessing.value = false
        return
      }

      const completion = (await exchangePendingOAuthCompletion()) as TCompletion
      const completionRedirect = sanitizeOAuthRedirectPath(
        completion.redirect || (route.query.redirect as string | undefined) || '/dashboard',
      )
      applyAdoptionSuggestionState(completion)
      redirectTo.value = completionRedirect

      if (options.onMountCompletion && (await options.onMountCompletion(completion, completionRedirect))) {
        return
      }

      if (completion.error === 'invitation_required') {
        needsInvitation.value = true
        isProcessing.value = false
        persistPendingAuthSession(completionRedirect)
        return
      }

      if (applyTotpChallenge(completion)) {
        persistPendingAuthSession(completionRedirect)
        return
      }

      applyPendingAccountAction(completion)
      if (pendingAccountAction.value !== 'none') {
        isProcessing.value = false
        persistPendingAuthSession(completionRedirect)
        return
      }

      if (adoptionRequired.value && hasSuggestedProfile(completion)) {
        needsAdoptionConfirmation.value = true
        isProcessing.value = false
        persistPendingAuthSession(completionRedirect)
        return
      }

      await finalizeCompletion(completion, completionRedirect)
    } catch (e: unknown) {
      clearPendingAuthSession()
      errorMessage.value = getOAuthRequestErrorMessage(e, t('auth.loginFailed'))
      isProcessing.value = false
    }
  }

  return {
    isProcessing,
    errorMessage,
    needsInvitation,
    invitationCode,
    isSubmitting,
    invitationError,
    redirectTo,
    adoptionRequired,
    suggestedDisplayName,
    suggestedAvatarUrl,
    adoptDisplayName,
    adoptAvatar,
    needsAdoptionConfirmation,
    pendingAccountAction,
    pendingAccountEmail,
    bindLoginEmail,
    bindLoginPassword,
    legacyPendingOAuthToken,
    accountActionError,
    canReturnToCreateAccount,
    needsTotpChallenge,
    totpTempToken,
    totpCode,
    totpError,
    totpUserEmailMasked,
    needsCreateAccount,
    needsChooser,
    needsBindLogin,
    showBackToChooser,
    persistPendingAuthSession,
    clearPendingAuthSession,
    currentAdoptionDecision,
    applyAdoptionSuggestionState,
    applyPendingAccountAction,
    applyTotpChallenge,
    switchToBindLoginMode,
    switchToCreateAccountMode,
    finalizeCompletion,
    finalizePendingAccountResponse,
    handleSubmitInvitation,
    handleContinueLogin,
    handleCreateAccount,
    handleBindLogin,
    handleSubmitTotpChallenge,
    processMount,
  }
}
