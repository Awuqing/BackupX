import axios from 'axios'
import i18n from '../i18n'

export function resolveErrorMessage(
  error: unknown,
  fallback: string = i18n.t('auth.requestFailed'),
) {
  if (axios.isAxiosError(error)) {
    return error.response?.data?.message ?? fallback
  }
  if (error instanceof Error && error.message) {
    return error.message
  }
  return fallback
}
