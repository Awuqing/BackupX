import i18n from '../../i18n'

export function nodeNameError(raw: string) {
  const name = raw.trim()
  if (!name) return i18n.t('nodes.required')
  if (Array.from(name).length > 128) return i18n.t('deploy.nameLength')
  if (/[\p{Cc}\u2028\u2029]/u.test(name)) return i18n.t('deploy.nameControl')
  return ''
}

export function reviewNodeNames(input: string[]) {
  const names = input.map((name) => name.trim()).filter(Boolean)
  if (!names.length) return { names, error: i18n.t('nodes.required') }
  if (names.length > 50) return { names, error: i18n.t('deploy.maxNodes') }
  const seen = new Set<string>()
  for (const [index, name] of names.entries()) {
    const issue = nodeNameError(name)
    if (issue)
      return {
        names,
        error: names.length > 1 ? i18n.t('deploy.nameIssue', { index: index + 1, issue }) : issue,
      }
    if (seen.has(name)) return { names, error: i18n.t('deploy.duplicateName', { name }) }
    seen.add(name)
  }
  return { names, error: '' }
}
