import i18n from 'i18next'
import { initReactI18next } from 'react-i18next'
import zhCN from './locales/zh-CN.json'
import enUS from './locales/en-US.json'

export type SupportedLanguage = 'zh-CN' | 'en-US'

export const languageOptions: Array<{ label: string; value: SupportedLanguage }> = [
  { label: '中文', value: 'zh-CN' },
  { label: 'English', value: 'en-US' },
]

export function normalizeLanguage(value?: string | null): SupportedLanguage {
  return value?.toLowerCase().startsWith('en') ? 'en-US' : 'zh-CN'
}

function readLanguage(): SupportedLanguage {
  try {
    return normalizeLanguage(
      typeof window === 'undefined' ? null : window.localStorage.getItem('backupx-language'),
    )
  } catch {
    return 'zh-CN'
  }
}

const savedLanguage = readLanguage()

if (typeof document !== 'undefined') {
  document.documentElement.lang = savedLanguage
}

i18n.use(initReactI18next).init({
  resources: {
    'zh-CN': { translation: zhCN },
    'en-US': { translation: enUS },
  },
  lng: savedLanguage,
  fallbackLng: 'zh-CN',
  interpolation: {
    escapeValue: false,
  },
})

export async function setApplicationLanguage(language: SupportedLanguage) {
  await i18n.changeLanguage(language)
  if (typeof document !== 'undefined') {
    document.documentElement.lang = language
  }
  if (typeof window !== 'undefined') {
    try {
      window.localStorage.setItem('backupx-language', language)
    } catch {
      // 隐私模式下仍允许本页切换语言。
    }
  }
}

export default i18n
