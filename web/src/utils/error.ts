import axios from 'axios'
import i18n from '../i18n'

export function resolveErrorMessage(
  error: unknown,
  fallback: string = i18n.t('auth.requestFailed'),
) {
  if (axios.isAxiosError(error)) {
    const data = error.response?.data
    // 中文接口可能为同一个错误码提供更具体的原因，保留这些诊断信息。
    if (i18n.resolvedLanguage === 'zh-CN' && data?.message) return data.message
    if (typeof data?.code === 'string' && /^[A-Z][A-Z0-9_]+$/.test(data.code)) {
      const key = 'apiErrors.' + data.code
      if (i18n.exists(key)) return i18n.t(key)
    }
    return data?.message ?? fallback
  }
  if (error instanceof Error && error.message) {
    return error.message
  }
  return fallback
}
