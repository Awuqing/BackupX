import { afterEach, expect, it, vi } from 'vitest'
import { http, setAccessToken, setUnauthorizedHandler } from './http'

afterEach(() => {
  setAccessToken('')
  setUnauthorizedHandler(null)
})

it('expires only the session that sent the unauthorized request', async () => {
  const expire = vi.fn()
  setUnauthorizedHandler(expire)
  setAccessToken('original')
  const request = (next: string) =>
    http.get('/auth/profile', {
      adapter: async (config) => {
        setAccessToken(next)
        throw { config, response: { status: 401 } }
      },
    })
  await expect(request('replacement')).rejects.toMatchObject({ response: { status: 401 } })
  expect(expire).not.toHaveBeenCalled()
  await expect(request('replacement')).rejects.toMatchObject({ response: { status: 401 } })
  expect(expire).toHaveBeenCalledTimes(1)
})
