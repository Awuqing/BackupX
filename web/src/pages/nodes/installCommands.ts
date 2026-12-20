const INSTALL_MAGIC_MARKER = 'BACKUPX_AGENT_INSTALL_V1'

export function shellQuote(value: string) {
  return `'${value.replace(/'/g, `'\\''`)}'`
}

function legacyInstallUrl(url: string) {
  return url.replace('/api/install/', '/install/')
}

function runScriptCommand(path: string) {
  return `if [ "$(id -u)" -eq 0 ]; then sh ${path}; else sudo sh ${path}; fi`
}

export interface InstallFetchOptions {
  proxyUrl?: string
  caCertFile?: string
}

function curlFetch(url: string, destination: string, options: InstallFetchOptions) {
  const args = ['curl', '-fsS']
  if (options.proxyUrl?.trim()) {
    args.push('--proxy', shellQuote(options.proxyUrl.trim()))
  }
  if (options.caCertFile?.trim()) {
    args.push('--cacert', shellQuote(options.caCertFile.trim()))
  }
  args.push(shellQuote(url), '-o', destination)
  return args.join(' ')
}

// 在子 Shell 内收紧文件权限，确保失败时也能清理脚本，不修改调用者的 umask 或变量。
function runTemporaryInstaller(steps: string[], template = '') {
  return (
    '( ' +
    [
      'umask 077',
      'tmp=$(mktemp' + template + ')',
      `trap 'rm -f "$tmp"' 0`,
      ...steps,
      runScriptCommand('"$tmp"'),
    ].join(' && ') +
    ' )'
  )
}

const validateInstaller = `[ "$(head -n 1 "$tmp")" = '#!/bin/sh' ] && grep -q '^# Magic: ${INSTALL_MAGIC_MARKER}' "$tmp"`

function remoteInstaller(
  url: string,
  fallbackUrl: string | undefined,
  options: InstallFetchOptions,
  template?: string,
) {
  const primary = url.trim()
  const fallback = fallbackUrl?.trim() || legacyInstallUrl(primary)
  const urls = fallback && fallback !== primary ? [primary, fallback] : [primary]
  const attempts = urls.map(
    (endpoint) => `( ${curlFetch(endpoint, '"$tmp"', options)} && ${validateInstaller} )`,
  )
  // 错误响应可能包含内部地址或令牌，不能将响应正文打印到终端。
  return runTemporaryInstaller(
    [
      `{ ${attempts.join(' || ')} || { echo 'BackupX install download failed or returned non-script content. Check /api/install and /install forwarding.' >&2; false; }; }`,
    ],
    template,
  )
}

export function buildAgentInstallCommand(
  url: string,
  fallbackUrl?: string,
  options: InstallFetchOptions = {},
) {
  return remoteInstaller(url, fallbackUrl, options)
}

export function buildAgentDownloadCommand(
  url: string,
  fallbackUrl?: string,
  options: InstallFetchOptions = {},
) {
  return remoteInstaller(url, fallbackUrl, options, ' /tmp/bx-agent-install.XXXXXX')
}

export function buildEmbeddedAgentInstallCommand(scriptBase64: string) {
  return runTemporaryInstaller([
    'enc=$(mktemp)',
    `trap 'rm -f "$tmp" "$enc"' 0`,
    `printf %s ${shellQuote(scriptBase64.trim())} > "$enc"`,
    '(base64 -d < "$enc" > "$tmp" 2>/dev/null || base64 -D < "$enc" > "$tmp")',
    `{ ${validateInstaller} || { echo 'BackupX embedded installer is invalid.' >&2; false; }; }`,
  ])
}
