// Generated from OpenAPI by harness-core. Never send plugin requests over HTTP.
const order: Record<string, readonly string[]> = {
  "/kube-token/list": [],
  "/kube-token/setToken": ["input"],
  "/kube-token/verify": ["input"],
  "/kube-token/doctor": [],
  "/kube-token/logout": [],
  "/kube-token/vaultStatus": [],
  "/kube-token/vaultConfig": ["input"],
  "/kube-token/vaultLogin": ["input"],
  "/kube-token/vaultRefresh": ["input"],
  "/kube-token/vaultPresets": ["input"],
  "/kube-token/autoRefreshStatus": [],
  "/kube-token/refreshSchedule": ["action"]
}

export function invokeIPC<T>(url: string, options: RequestInit): Promise<T> {
  if (!Object.hasOwn(order, url) || options.method !== 'POST') throw Error('Invalid plugin operation')
  const params: Record<string, unknown> = typeof options.body === 'string' ? JSON.parse(options.body) : {}
  const names = order[url]
  let length = names.length
  while (length && !Object.hasOwn(params, names[length - 1])) length--
  const args = names.slice(0, length).map(name => params[name] ?? null)
  const { desk } = window as Window & { desk?: { invoke(method: string, ...args: unknown[]): Promise<unknown> } }
  if (!desk) throw Error('请从桌面端打开此工具')
  return desk.invoke(url.slice(url.lastIndexOf('/') + 1), ...args) as Promise<T>
}
