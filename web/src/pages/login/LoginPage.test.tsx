import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { setApplicationLanguage } from '../../i18n'
import { LoginPage } from './LoginPage'

const mocks = vi.hoisted(() => ({
  fetchSetupStatus: vi.fn(),
  login: vi.fn(),
  setup: vi.fn(),
}))

vi.mock('../../services/auth', () => ({
  beginWebAuthnLogin: vi.fn(),
  fetchSetupStatus: mocks.fetchSetupStatus,
  sendLoginOtp: vi.fn(),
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
  getWebAuthnAssertion: vi.fn(),
}))

describe('LoginPage initialization', () => {
  beforeEach(async () => {
    mocks.fetchSetupStatus.mockReset()
    mocks.login.mockReset()
    mocks.setup.mockReset()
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
})
