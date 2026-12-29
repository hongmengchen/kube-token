// Generated from OpenAPI by harness-core. Keep positional IPC callers type-safe.
import * as client from './client'
export const operations = {
  "list": () => client.callList(),
  "setToken": (input: Parameters<typeof client.callSetToken>[0]["input"]) => client.callSetToken({ input }),
  "verify": (input: Parameters<typeof client.callVerify>[0]["input"]) => client.callVerify({ input }),
  "doctor": () => client.callDoctor(),
  "logout": () => client.callLogout(),
  "vaultStatus": () => client.callVaultStatus(),
  "vaultConfig": (input: Parameters<typeof client.callVaultConfig>[0]["input"]) => client.callVaultConfig({ input }),
  "vaultLogin": (input: Parameters<typeof client.callVaultLogin>[0]["input"]) => client.callVaultLogin({ input }),
  "vaultRefresh": (input: Parameters<typeof client.callVaultRefresh>[0]["input"]) => client.callVaultRefresh({ input }),
  "vaultPresets": (input: Parameters<typeof client.callVaultPresets>[0]["input"]) => client.callVaultPresets({ input }),
  "autoRefreshStatus": () => client.callAutoRefreshStatus(),
  "refreshSchedule": (action: Parameters<typeof client.callRefreshSchedule>[0]["action"]) => client.callRefreshSchedule({ action })
} as const

export type Method = keyof typeof operations
export type Args<M extends Method> = Parameters<(typeof operations)[M]>
export type Result<M extends Method> = Awaited<ReturnType<(typeof operations)[M]>>
export function invoke<M extends Method>(method: M, ...args: Args<M>): Promise<Result<M>> {
  if (!Object.hasOwn(operations, method)) throw Error('Invalid plugin method')
  const call = operations[method] as (...args: Args<M>) => Promise<Result<M>>
  return call(...args)
}
