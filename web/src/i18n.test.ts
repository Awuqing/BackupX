import zh from './locales/zh-CN.json'
import en from './locales/en-US.json'
import i18n, { normalizeLanguage, setApplicationLanguage } from './i18n'

describe('application language', () => {
  afterEach(async () => {
    await setApplicationLanguage('zh-CN')
  })

  it('normalizes supported English variants', () => {
    expect(normalizeLanguage('en')).toBe('en-US')
    expect(normalizeLanguage('en-GB')).toBe('en-US')
    expect(normalizeLanguage('zh-CN')).toBe('zh-CN')
  })

  it('persists the language selected before login', async () => {
    await setApplicationLanguage('en-US')

    expect(localStorage.getItem('backupx-language')).toBe('en-US')
    expect(document.documentElement.lang).toBe('en-US')
    expect(i18n.t('auth.setupTitle')).toBe('System setup')
  })

  it('keeps the active page usable when language storage is blocked', async () => {
    const write = vi.spyOn(localStorage, 'setItem').mockImplementationOnce(() => {
      throw new DOMException('Storage unavailable', 'SecurityError')
    })
    try {
      await setApplicationLanguage('en-US')
      expect(document.documentElement.lang).toBe('en-US')
      expect(i18n.t('auth.setupTitle')).toBe('System setup')
    } finally {
      write.mockRestore()
    }
  })
})

function translationFields(source: unknown, prefix = '', fields: Record<string, string[]> = {}) {
  if (typeof source === 'string') {
    if (!source.trim()) throw new Error('Empty translation: ' + prefix)
    fields[prefix] = [...source.matchAll(/{{\s*([^{}]+?)\s*}}/g)].map((match) => match[1]).sort()
  } else if (source && typeof source === 'object') {
    for (const [key, value] of Object.entries(source)) {
      translationFields(value, prefix ? prefix + '.' + key : key, fields)
    }
  } else {
    throw new Error('Expected translated text at ' + prefix)
  }
  return fields
}

it('keeps Chinese and English keys and interpolation variables aligned', () => {
  expect(translationFields(en)).toEqual(translationFields(zh))
})

it('uses the correct singular and plural forms for file recovery', () => {
  const en = i18n.getFixedT('en-US')
  expect(en('recovery.folderSize', { count: 1, size: '8 KB' })).toBe('1 file · 8 KB')
  expect(en('recovery.fileCount', { count: 0 })).toBe('0 files')
  expect(en('restoreDialog.pathCount', { count: 2 })).toContain('2 paths')
  expect(i18n.getFixedT('zh-CN')('recovery.fileCount', { count: 1 })).toBe('1 个文件')
})
