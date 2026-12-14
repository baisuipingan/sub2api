import { beforeEach, describe, expect, it, vi } from 'vitest'
import { useOAuthPendingFlow } from '../useOAuthPendingFlow'

const authMocks = vi.hoisted(() => ({
  exchangePendingOAuthCompletion: vi.fn(),
  login2FA: vi.fn(),
  persistOAuthTokenContext: vi.fn(),
  apiPost: vi.fn(),
}))

vi.mock('@/api/client', () => ({
  apiClient: {
    post: (...args: unknown[]) => authMocks.apiPost(...args),
  },
}))

vi.mock('@/api/auth', async () => {
  const actual = await vi.importActual<typeof import('@/api/auth')>('@/api/auth')
  return {
    ...actual,
    exchangePendingOAuthCompletion: (...args: unknown[]) =>
      authMocks.exchangePendingOAuthCompletion(...args),
    login2FA: (...args: unknown[]) => authMocks.login2FA(...args),
    persistOAuthTokenContext: (...args: unknown[]) =>
      authMocks.persistOAuthTokenContext(...args),
  }
})

function createFlow(overrides: Partial<Parameters<typeof useOAuthPendingFlow>[0]> = {}) {
  const setToken = vi.fn().mockResolvedValue(undefined)
  const setPendingAuthSession = vi.fn()
  const clearPendingAuthSession = vi.fn()
  const showSuccess = vi.fn()
  const showError = vi.fn()
  const replace = vi.fn().mockResolvedValue(undefined)
  const completeInvitation = vi.fn()

  const flow = useOAuthPendingFlow({
    provider: 'linuxdo',
    authStore: { setToken, setPendingAuthSession, clearPendingAuthSession },
    appStore: { showSuccess, showError },
    route: { query: {} },
    router: { replace },
    t: (key: string) => key,
    getMissingTokenMessage: () => 'missing-token',
    getCompleteRegistrationFailedMessage: () => 'invite-failed',
    completeInvitation,
    ...overrides,
  })

  return {
    flow,
    spies: {
      setToken,
      setPendingAuthSession,
      clearPendingAuthSession,
      showSuccess,
      showError,
      replace,
      completeInvitation,
    },
  }
}

describe('useOAuthPendingFlow', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    window.location.hash = ''
  })

  it('处理邀请码补填并完成登录跳转', async () => {
    authMocks.exchangePendingOAuthCompletion.mockResolvedValueOnce({
      error: 'invitation_required',
      redirect: '/workspace',
    })
    const { flow, spies } = createFlow()
    spies.completeInvitation.mockResolvedValueOnce({
      access_token: 'tok-123',
      redirect: '/workspace',
    })

    await flow.processMount()
    expect(flow.needsInvitation.value).toBe(true)
    expect(spies.setPendingAuthSession).toHaveBeenCalledWith(
      expect.objectContaining({ provider: 'linuxdo', redirect: '/workspace' }),
    )

    flow.invitationCode.value = 'INV-888'
    await flow.handleSubmitInvitation()

    expect(spies.completeInvitation).toHaveBeenCalledWith(
      expect.objectContaining({ invitationCode: 'INV-888' }),
    )
    expect(spies.setToken).toHaveBeenCalledWith('tok-123')
    expect(spies.replace).toHaveBeenCalledWith('/workspace')
  })

  it('处理档案采纳确认并在点击继续后完成登录', async () => {
    authMocks.exchangePendingOAuthCompletion
      .mockResolvedValueOnce({
        adoption_required: true,
        suggested_display_name: 'Alice',
        redirect: '/dashboard',
      })
      .mockResolvedValueOnce({
        access_token: 'tok-adopt',
        redirect: '/dashboard',
      })
    const { flow, spies } = createFlow()

    await flow.processMount()
    expect(flow.needsAdoptionConfirmation.value).toBe(true)

    flow.adoptDisplayName.value = false
    await flow.handleContinueLogin()

    expect(authMocks.exchangePendingOAuthCompletion).toHaveBeenLastCalledWith({
      adoptDisplayName: false,
      adoptAvatar: false,
    })
    expect(spies.setToken).toHaveBeenCalledWith('tok-adopt')
    expect(spies.replace).toHaveBeenCalledWith('/dashboard')
  })

  it('处理 chooser -> create_account 冲突自动切回 bind_login，并支持 TOTP 2FA 验证', async () => {
    authMocks.exchangePendingOAuthCompletion.mockResolvedValueOnce({
      step: 'choose_account_action',
      pending_email: 'user@example.com',
      redirect: '/dashboard',
    })
    authMocks.apiPost.mockRejectedValueOnce({
      response: { data: { reason: 'email_exists' } },
    })
    authMocks.apiPost.mockResolvedValueOnce({
      data: {
        requires_2fa: true,
        temp_token: 'totp-temp',
        user_email_masked: 'u***@example.com',
      },
    })
    authMocks.login2FA.mockResolvedValueOnce({
      access_token: 'tok-2fa',
    })

    const { flow, spies } = createFlow({ persistTokenOnTotp: true })
    await flow.processMount()
    expect(flow.needsChooser.value).toBe(true)

    flow.switchToCreateAccountMode()
    expect(flow.needsCreateAccount.value).toBe(true)

    await flow.handleCreateAccount({ email: 'user@example.com', password: 'Password1!' })
    expect(flow.needsBindLogin.value).toBe(true)
    expect(flow.bindLoginEmail.value).toBe('user@example.com')

    flow.bindLoginPassword.value = 'Password1!'
    await flow.handleBindLogin()
    expect(flow.needsTotpChallenge.value).toBe(true)
    expect(flow.totpUserEmailMasked.value).toBe('u***@example.com')

    flow.totpCode.value = '123456'
    await flow.handleSubmitTotpChallenge()
    expect(authMocks.persistOAuthTokenContext).toHaveBeenCalled()
    expect(spies.setToken).toHaveBeenCalledWith('tok-2fa')
    expect(spies.replace).toHaveBeenCalledWith('/dashboard')
  })

  it('处理账号绑定完成（bind 模式）并清理 pending 会话', async () => {
    authMocks.exchangePendingOAuthCompletion.mockResolvedValueOnce({
      kind: 'bind',
      auth_result: 'bound',
      redirect: '/profile',
    })
    const { flow, spies } = createFlow()

    await flow.processMount()

    expect(spies.clearPendingAuthSession).toHaveBeenCalled()
    expect(spies.showSuccess).toHaveBeenCalledWith('profile.authBindings.bindSuccess')
    expect(spies.replace).toHaveBeenCalledWith('/profile')
  })
})
