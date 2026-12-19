import { Input, Message, Modal } from '@arco-design/web-react'
import axios from 'axios'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { changePassword } from '../../services/auth'
import { useAuthStore } from '../../stores/auth'
import { resolveErrorMessage } from '../../utils/error'
import { newPasswordError } from './validation'
import './account-security.css'

interface ChangePasswordModalProps {
  username?: string
  onClose: () => void
}

export function ChangePasswordModal({ username, onClose }: ChangePasswordModalProps) {
  const { t } = useTranslation()
  const [loading, setLoading] = useState(false)
  const [oldPassword, setOldPassword] = useState('')
  const [password, setPassword] = useState('')
  const [confirm, setConfirm] = useState('')
  const [error, setError] = useState('')

  async function save() {
    if (loading) return
    const session = useAuthStore.getState().token
    if (!oldPassword) return setError(t('securityCenter.required'))
    const problem = newPasswordError(password)
    if (problem) return setError(t(problem))
    if (password !== confirm) return setError(t('auth.mismatch'))
    setLoading(true)
    setError('')
    try {
      await changePassword({ oldPassword, newPassword: password })
      if (useAuthStore.getState().token !== session) return
      // 后端已清除可信设备 Cookie，并使既有登录会话全部失效。
      Message.success(t('auth.passwordRenewed'))
      onClose()
      useAuthStore.getState().logout()
    } catch (error) {
      if (useAuthStore.getState().token !== session) return
      const wrongPassword =
        axios.isAxiosError(error) && error.response?.data?.code === 'AUTH_WRONG_PASSWORD'
      setError(
        wrongPassword ? t('auth.oldWrong') : resolveErrorMessage(error, t('auth.changeFailed')),
      )
    } finally {
      setLoading(false)
    }
  }

  return (
    <Modal
      title={t('auth.changePassword')}
      visible
      style={{ width: 'min(460px, calc(100vw - 24px))' }}
      maskClosable={false}
      closable={!loading}
      escToExit={!loading}
      cancelButtonProps={{ disabled: loading }}
      onCancel={onClose}
      onOk={save}
      confirmLoading={loading}
      okText={t('auth.changePassword')}
      cancelText={t('common.cancel')}
      unmountOnExit
    >
      <form
        className="bx-security-section"
        onSubmit={(event) => {
          event.preventDefault()
          void save()
        }}
        onChange={() => setError('')}
      >
        <input hidden readOnly value={username ?? ''} autoComplete="username" name="username" />
        <div className="bx-muted">{t('auth.passwordRenewHint')}</div>
        <label className="bx-security-field">
          <span>{t('securityCenter.password')}</span>
          <Input.Password
            aria-label={t('securityCenter.password')}
            autoComplete="current-password"
            value={oldPassword}
            onChange={setOldPassword}
            disabled={loading}
          />
        </label>
        <label className="bx-security-field">
          <span>{t('auth.newPassword')}</span>
          <Input.Password
            aria-label={t('auth.newPassword')}
            autoComplete="new-password"
            value={password}
            onChange={setPassword}
            disabled={loading}
          />
          <span className="bx-muted">{t('access.passwordHint')}</span>
        </label>
        <label className="bx-security-field">
          <span>{t('auth.confirmNew')}</span>
          <Input.Password
            aria-label={t('auth.confirmNew')}
            autoComplete="new-password"
            value={confirm}
            onChange={setConfirm}
            disabled={loading}
          />
        </label>
        {error && (
          <div className="bx-form-error" role="alert">
            {error}
          </div>
        )}
        <button type="submit" hidden disabled={loading}>
          {t('common.save')}
        </button>
      </form>
    </Modal>
  )
}
