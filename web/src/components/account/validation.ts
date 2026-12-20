// 与服务端保持一致，按 Unicode 字符检查最短长度，按 UTF-8 字节检查密码上限。
// 只校验新密码，保留输入中的空格；已有密码按原值提交给登录与身份校验接口。
export function newPasswordError(password: string) {
  if (!password.trim() || Array.from(password).length < 8) return 'access.invalidPassword'
  if (new TextEncoder().encode(password).length > 72) return 'access.passwordBytes'
  return ''
}

export function accountError(username: string, displayName: string) {
  const length = Array.from(username.trim()).length
  if (length < 3 || length > 64) return 'access.invalidName'
  const display = Array.from(displayName.trim()).length
  if (!display || display > 128) return 'access.invalidDisplay'
  return ''
}
