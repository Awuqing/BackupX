import '@testing-library/jest-dom/vitest'
import { afterEach, expect } from 'vitest'

// 全局消息挂载在测试组件树之外。等待退场动画卸载，避免消息串到下个用例或在 jsdom 关闭后更新。
afterEach(async () => {
  const selector = '.arco-message-wrapper .arco-message'
  if (!document.querySelector(selector)) return

  const { Message } = await import('@arco-design/web-react')
  const { act, waitFor } = await import('@testing-library/react/pure')
  act(() => Message.clear())
  await waitFor(() => expect(document.querySelector(selector)).toBeNull())
})

const storage = (() => {
  const store = new Map<string, string>()
  return {
    getItem: (key: string) => store.get(key) ?? null,
    setItem: (key: string, value: string) => {
      store.set(key, value)
    },
    removeItem: (key: string) => {
      store.delete(key)
    },
    clear: () => {
      store.clear()
    },
    key: (index: number) => Array.from(store.keys())[index] ?? null,
    get length() {
      return store.size
    },
  }
})()

Object.defineProperty(window, 'localStorage', {
  value: storage,
  configurable: true,
})

Object.defineProperty(window, 'matchMedia', {
  configurable: true,
  value: (query: string) => ({
    matches: false,
    media: query,
    onchange: null,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
    addListener: () => undefined,
    removeListener: () => undefined,
    dispatchEvent: () => false,
  }),
})
