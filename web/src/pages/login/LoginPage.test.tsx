import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { setApplicationLanguage } from '../../i18n'
import { LoginPage } from './LoginPage'

const mocks = vi.hoisted(() => ({
  fetchSetupStatus: vi.fn(),
  login: vi.fn(),
  setup: vi.fn(),
  begin: vi.fn(),
  sign: vi.fn(),
  send: vi.fn(),
}))

vi.mock('../../services/auth', () => ({
  beginWebAuthnLogin: mocks.begin,
  fetchSetupStatus: mocks.fetchSetupStatus,
  sendLoginOtp: mocks.send,
}))

vi.mock('../../stores/auth', () => ({
  useAuthStore: (selector: (state: unknown) => unknown) =>
    selector({
      status: 'anonymous',
      login: mocks.login,
      setup: mocks.setup,
    }),
}))

vi.mock('../../utils/webauthn', () => ({
  getWebAuthnAssertion: mocks.sign,
}))

describe('LoginPage initialization', () => {
  beforeEach(async () => {
    mocks.fetchSetupStatus.mockReset()
    mocks.login.mockReset()
    mocks.setup.mockReset()
    mocks.begin.mockReset()
    mocks.sign.mockReset()
    mocks.send.mockReset()
    await act(() => setApplicationLanguage('en-US'))
  })

  afterEach(async () => {
    cleanup()
    await act(() => setApplicationLanguage('zh-CN'))
  })

  it('shows the first-administrator form in English', async () => {
    mocks.fetchSetupStatus.mockResolvedValue({ initialized: false })

    render(
      <MemoryRouter>
        <LoginPage />
      </MemoryRouter>,
    )

    expect(await screen.findByText('System setup')).toBeInTheDocument()
    expect(screen.getByText('Create the first administrator account.')).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'Create administrator and sign in' }),
    ).toBeInTheDocument()
  })

  it('does not mistake an unreachable fresh install for an initialized system', async () => {
    mocks.fetchSetupStatus.mockRejectedValue(new Error('connection refused'))

    render(
      <MemoryRouter>
        <LoginPage />
      </MemoryRouter>,
    )

    expect(await screen.findByText('Unable to check initialization status')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Retry' })).toBeInTheDocument()
    expect(screen.queryByText('Welcome back')).not.toBeInTheDocument()
  })

  it('validates new credentials before setup and switches to a clean login when another admin finished first', async () => {
    mocks.fetchSetupStatus.mockResolvedValue({ initialized: false })
    mocks.setup.mockRejectedValue({
      isAxiosError: true,
      response: { data: { code: 'AUTH_SETUP_DISABLED' } },
    })
    const { container } = render(
      <MemoryRouter>
        <LoginPage />
      </MemoryRouter>,
    )
    const submit = await screen.findByRole('button', { name: 'Create administrator and sign in' })
    const inputs = container.querySelectorAll('form input')
    const enter = (n: number, value: string) => fireEvent.change(inputs[n], { target: { value } })
    enter(0, '  Admin  ')
    enter(1, ' user ')
    enter(2, '字'.repeat(25))
    fireEvent.click(submit)
    expect(
      await screen.findByText('The password cannot exceed 72 UTF-8 bytes.'),
    ).toBeInTheDocument()
    expect(mocks.setup).not.toHaveBeenCalled()
    enter(2, ' local pass ')
    fireEvent.click(submit)
    await screen.findByText('Welcome back')
    expect(mocks.setup).toHaveBeenCalledWith({
      displayName: 'Admin',
      username: 'user',
      password: ' local pass ',
    })
    expect(container.querySelector('input[type=password]')).toHaveValue('')
    expect(mocks.login).not.toHaveBeenCalled()
  })

  async function prompt(methods?: Record<string, boolean>) {
    mocks.fetchSetupStatus.mockResolvedValue({ initialized: true })
    mocks.login.mockRejectedValueOnce({
      isAxiosError: true,
      response: { data: { code: 'AUTH_2FA_REQUIRED', data: methods } },
    })
    render(
      <MemoryRouter>
        <LoginPage />
      </MemoryRouter>,
    )
    const button = await screen.findByRole('button', { name: 'Login' })
    fireEvent.change(screen.getByPlaceholderText('Username'), { target: { value: 'operator' } })
    fireEvent.change(screen.getByPlaceholderText('Password'), { target: { value: 'test phrase' } })
    fireEvent.click(button)
    await waitFor(() => expect(mocks.login).toHaveBeenCalledOnce())
  }

  it('only offers assigned delivery channels and clears the challenge if credentials change', async () => {
    await prompt({ sms: true })
    const send = await screen.findByRole('button', { name: 'Send SMS code' })
    expect(screen.queryByText('Use passkey')).toBeNull()
    expect(screen.queryByText('Send email code')).toBeNull()
    expect(mocks.send).not.toHaveBeenCalled()
    fireEvent.click(send)
    await waitFor(() =>
      expect(mocks.send).toHaveBeenCalledWith({
        username: 'operator',
        password: 'test phrase',
        channel: 'sms',
      }),
    )
    const name = screen.getByPlaceholderText('Username')
    await waitFor(() => expect(name).toBeEnabled())
    fireEvent.change(name, { target: { value: 'other' } })
    expect(screen.queryByText('Send SMS code')).toBeNull()
  })

  it('lets a passkey-only user verify without an unrelated code input', async () => {
    mocks.sign.mockResolvedValue({ id: 'fixture' })
    await prompt({ passkey: true })
    fireEvent.click(await screen.findByRole('button', { name: 'Use passkey' }))
    await waitFor(() => expect(mocks.login).toHaveBeenCalledTimes(2))
    expect(mocks.login).toHaveBeenLastCalledWith(
      expect.objectContaining({ webAuthnAssertion: { id: 'fixture' } }),
    )
    expect(screen.queryByLabelText('Sign-in code')).toBeNull()
  })

  it('shows a delivery warning when the configured route is missing', async () => {
    await prompt({ deliveryUnavailable: true })
    expect(await screen.findByText(/Some delivery channels/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Retry' })).toBeEnabled()
    expect(screen.queryByText('Send SMS code')).toBeNull()
  })

  it('keeps the older sign-in options when the server supplies no method list', async () => {
    await prompt()
    expect(await screen.findByRole('button', { name: 'Use passkey' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Send SMS code' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Send email code' })).toBeInTheDocument()
  })
})
