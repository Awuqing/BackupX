export function supportsVerification(type?: string, pitr = false) {
  return type !== 'sqlserver' && type !== 'mongodb' && !pitr
}

export function supportsDeepMode(type?: string) {
  return type === 'file' || type === 'sqlite'
}
