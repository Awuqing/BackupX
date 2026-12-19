import { expect, it } from 'vitest'
import { hasDatabasePassword, sameDatabaseLogin } from './database-login'

const original = {
  type: 'mysql' as const,
  dbHost: 'db.invalid',
  dbPort: 3306,
  dbUser: 'backup',
  dbName: 'DEMO',
  nodeId: 0,
}

it('binds saved and typed passwords to the current server, login and execution location', () => {
  expect(
    sameDatabaseLogin(original, { ...original, dbHost: ' db.invalid ', nodePoolTag: '' }),
  ).toBe(true)
  for (const patch of [
    { dbHost: 'another.invalid' },
    { dbPort: 3307 },
    { dbUser: 'other' },
    { nodeId: 4 },
    { nodePoolTag: 'east' },
  ]) {
    expect(sameDatabaseLogin(original, { ...original, ...patch })).toBe(false)
  }
  const sql = { ...original, type: 'sqlserver' as const }
  expect(sameDatabaseLogin(sql, { ...sql, extraConfig: { trustServerCertificate: true } })).toBe(
    false,
  )
  expect(sameDatabaseLogin(sql, { ...sql, extraConfig: { instanceName: 'OTHER' } })).toBe(false)
  const hana = { ...original, type: 'saphana' as const }
  expect(sameDatabaseLogin(hana, { ...hana, extraConfig: { instanceNumber: '03' } })).toBe(false)
  expect(sameDatabaseLogin(hana, { ...hana, extraConfig: { backupChannels: 2 } })).toBe(true)
  expect(sameDatabaseLogin(hana, { ...hana, dbName: 'NEW' })).toBe(false)
  const system = { ...hana, extraConfig: { viaSystemDB: true } }
  expect(sameDatabaseLogin(hana, system)).toBe(false)
  expect(sameDatabaseLogin(system, { ...system, dbName: 'NEW' })).toBe(true)
  expect(hasDatabasePassword(' ******** ')).toBe(false)
  expect(hasDatabasePassword(' ')).toBe(false)
  expect(hasDatabasePassword(' demo ')).toBe(true)
})
