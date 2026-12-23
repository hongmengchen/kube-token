'use strict'

const root = document.querySelector('#app')
const state = {
  version: '',
  entries: [],
  errors: [],
  selectedKey: '',
  token: '',
  noVerify: false,
  busy: '',
  notice: null,
  vault: null,
  vaultNotice: null,
  showVaultCfg: false,
  vaultForm: {
    addr: '', method: 'ldap', path: '', username: '',
    secretPath: '', secretParams: '', namespace: '',
    targetFile: '', targetUser: '', insecure: false, autoUpdate: false
  },
  vaultPassword: '',
  lastAutoAttempt: 0,
}

const keyOf = e => e.file + '::' + e.user

function el(tag, attrs, ...children) {
  const node = document.createElement(tag)
  if (attrs) {
    for (const [k, v] of Object.entries(attrs)) {
      if (v === undefined || v === null || v === false) continue
      if (k === 'class') node.className = v
      else if (k.startsWith('on')) node.addEventListener(k.slice(2).toLowerCase(), v)
      else if (k === 'checked' || k === 'disabled') node[k] = !!v
      else node.setAttribute(k, v === true ? '' : String(v))
    }
  }
  for (const child of children.flat()) {
    if (child === null || child === undefined || child === false) continue
    node.append(typeof child === 'string' ? document.createTextNode(child) : child)
  }
  return node
}

function render() {
  const busy = !!state.busy
  const selected = state.entries.find(e => keyOf(e) === state.selectedKey) || null
  const expiredCount = state.entries.filter(e => e.expired).length
  const v = state.vault
  const loggedIn = !!v?.session?.loggedIn

  const view = el('div', null,
    el('header', { class: 'head' },
      el('div', { class: 'head-title' },
        el('h1', null, 'Kube Token'),
        state.version ? el('span', { class: 'version' }, 'v' + state.version) : null,
        el('span', { class: 'badge ' + (expiredCount ? 'err' : state.entries.length ? 'ok' : '') },
          el('span', { class: 'dot' }),
          expiredCount ? `${expiredCount} 个已过期` : `${state.entries.length} 个用户条目`
        )
      ),
      el('div', { class: 'actions' },
        el('button', { disabled: busy, onClick: runDoctor }, state.busy === 'doctor' ? '检查中…' : 'Vault 检查'),
        el('button', { class: 'danger', disabled: busy, onClick: runLogout }, '退出 Vault'),
        el('button', { disabled: busy, onClick: load }, state.busy === 'load' ? '刷新中…' : '刷新')
      )
    ),
    state.notice ? el('div', { class: 'notice ' + state.notice.kind, role: 'status' }, state.notice.text) : null,
    state.errors.length ? el('div', { class: 'notice warn' }, '部分文件读取失败：' + state.errors.join('；')) : null,

    el('section', { class: 'card' },
      el('div', { class: 'head', style: 'margin-bottom:8px' },
        el('div', { class: 'head-title' },
          el('h2', { style: 'margin:0' }, 'Vault 登录与续期'),
          v?.cliFound
            ? el('span', { class: 'badge ok' }, '官方 vault CLI')
            : el('span', { class: 'badge warn' }, '未检测到 vault CLI'),
          loggedIn
            ? el('span', { class: 'badge ok' }, '已登录' + (v.session.displayName ? ' · ' + v.session.displayName : ''))
            : el('span', { class: 'badge warn' }, '未登录')
        ),
        el('div', { class: 'actions' },
          el('button', { type: 'button', disabled: busy, onClick: () => runVaultRefresh(selected) },
            state.busy === 'vrefresh' ? '刷新中…' : '从 Vault 刷新 Token'
          ),
          el('button', { type: 'button', disabled: busy, onClick: () => { state.showVaultCfg = !state.showVaultCfg; render() } },
            state.showVaultCfg ? '收起配置' : '配置 Vault'
          )
        )
      ),
      v?.health?.message ? el('div', { class: 'muted', style: 'margin-bottom:8px' },
        v.health.message + (v.session?.expireTime ? ' · 到期 ' + v.session.expireTime : '')
      ) : null,
      el('div', { class: 'row', style: 'margin:0 0 10px' },
        el('label', { class: 'check' },
          el('input', {
            type: 'checkbox',
            checked: !!state.vaultForm.autoUpdate,
            disabled: busy,
            onChange: e => onToggleAutoUpdate(e.target.checked)
          }),
          `过期前自动刷新（提前 ${v?.autoWindowMinutes || 10} 分钟或已过期时自动从 Vault 替换选中条目）`
        )
      ),
      state.showVaultCfg ? el('div', { style: 'margin-bottom:12px' },
        el('div', { class: 'field' },
          el('label', { for: 'v-addr' }, 'Vault 地址'),
          el('input', {
            id: 'v-addr', class: 'input mono', type: 'url', placeholder: 'https://vault.example.com',
            value: state.vaultForm.addr, disabled: busy,
            onInput: e => { state.vaultForm.addr = e.target.value }
          })
        ),
        el('div', { class: 'field' },
          el('label', { for: 'v-method' }, '认证方式'),
          el('select', {
            id: 'v-method', class: 'input mono', disabled: busy,
            onChange: e => { state.vaultForm.method = e.target.value; render() }
          },
            ['ldap', 'userpass', 'token'].map(m => el('option', { value: m, selected: state.vaultForm.method === m }, m))
          )
        ),
        state.vaultForm.method !== 'token' ? el('div', { class: 'field' },
          el('label', { for: 'v-user' }, '用户名'),
          el('input', {
            id: 'v-user', class: 'input mono', type: 'text', placeholder: 'your-username',
            value: state.vaultForm.username, disabled: busy,
            onInput: e => { state.vaultForm.username = e.target.value }
          })
        ) : null,
        el('div', { class: 'field' },
          el('label', { for: 'v-secret' }, '密钥路径'),
          el('input', {
            id: 'v-secret', class: 'input mono', type: 'text', placeholder: '<mount>/creds/<role>',
            value: state.vaultForm.secretPath, disabled: busy,
            onInput: e => { state.vaultForm.secretPath = e.target.value }
          })
        ),
        el('div', { class: 'field' },
          el('label', { for: 'v-params' }, '请求参数（k=v，多个用逗号分隔，留空使用默认）'),
          el('input', {
            id: 'v-params', class: 'input mono', type: 'text', placeholder: 'kubernetes_namespace=default',
            value: state.vaultForm.secretParams, disabled: busy,
            onInput: e => { state.vaultForm.secretParams = e.target.value }
          })
        ),
        el('details', { style: 'margin:8px 0 12px' },
          el('summary', { class: 'muted', style: 'cursor:pointer;margin-bottom:8px' }, '高级选项（留空按 Vault / kubectl 官方默认）'),
          el('div', { class: 'field' },
            el('label', { for: 'v-path' }, '认证路径（留空=同认证方式）'),
            el('input', {
              id: 'v-path', class: 'input mono', type: 'text', placeholder: state.vaultForm.method || 'ldap',
              value: state.vaultForm.path, disabled: busy,
              onInput: e => { state.vaultForm.path = e.target.value }
            })
          ),
          el('div', { class: 'field' },
            el('label', { for: 'v-ns' }, 'Namespace（可选）'),
            el('input', {
              id: 'v-ns', class: 'input mono', type: 'text', placeholder: '留空使用默认',
              value: state.vaultForm.namespace, disabled: busy,
              onInput: e => { state.vaultForm.namespace = e.target.value }
            })
          ),
          el('div', { class: 'field' },
            el('label', { for: 'v-tfile' }, '目标文件（留空=当前扫描到的文件）'),
            el('input', {
              id: 'v-tfile', class: 'input mono', type: 'text', placeholder: '~/.kube/config',
              value: state.vaultForm.targetFile, disabled: busy,
              onInput: e => { state.vaultForm.targetFile = e.target.value }
            })
          ),
          el('div', { class: 'field' },
            el('label', { for: 'v-tuser' }, '目标 user（留空=当前 context 的 user）'),
            el('input', {
              id: 'v-tuser', class: 'input mono', type: 'text', placeholder: '留空跟随当前选中条目',
              value: state.vaultForm.targetUser, disabled: busy,
              onInput: e => { state.vaultForm.targetUser = e.target.value }
            })
          ),
          el('div', { class: 'row', style: 'margin:4px 0 0' },
            el('label', { class: 'check' },
              el('input', { type: 'checkbox', checked: state.vaultForm.insecure, disabled: busy, onChange: e => { state.vaultForm.insecure = e.target.checked } }),
              '跳过 TLS 证书校验（仅自签证书时勾选）'
            )
          )
        ),
        el('button', { type: 'button', class: 'primary', disabled: busy, onClick: onSaveVaultCfg }, state.busy === 'vcfg' ? '保存中…' : '保存配置')
      ) : null,
      !loggedIn ? el('div', { class: 'row', style: 'margin:0' },
        el('input', {
          class: 'input mono', style: 'flex:1;min-width:200px', type: 'password', autocomplete: 'off',
          placeholder: '输入 Vault 密码（仅通过 stdin 传给 vault CLI，不落盘）',
          value: state.vaultPassword, disabled: busy,
          onInput: e => { state.vaultPassword = e.target.value },
          onKeydown: e => { if (e.key === 'Enter') onVaultLogin(e) }
        }),
        el('button', { type: 'button', class: 'primary', disabled: busy, onClick: onVaultLogin }, state.busy === 'vlogin' ? '登录中…' : '登录 Vault')
      ) : null,
      state.vaultNotice ? el('div', { class: 'notice ' + state.vaultNotice.kind, role: 'status', style: 'margin:10px 0 0' }, state.vaultNotice.text) : null
    ),

    el('section', { class: 'card' },
      el('h2', null, 'kubeconfig 条目'),
      state.entries.length === 0
        ? el('p', { class: 'muted' }, state.busy === 'load' ? '正在扫描本机 kubeconfig…' : '未扫描到可用条目。')
        : el('div', { class: 'list' }, state.entries.map(e => {
            const badgeCls = e.expired ? 'err' : e.hasToken ? (e.soon ? 'warn' : 'ok') : ''
            return el('button', {
              type: 'button',
              class: 'item' + (keyOf(e) === state.selectedKey ? ' selected' : ''),
              onClick: () => { state.selectedKey = keyOf(e); render() }
            },
              el('div', { class: 'item-main' },
                el('div', { class: 'item-title' },
                  el('span', { class: 'mono' }, e.user),
                  e.isCurrent ? el('span', { class: 'badge ok' }, '当前') : null,
                  e.hasExec ? el('span', { class: 'badge' }, 'exec') : null
                ),
                el('div', { class: 'item-sub mono' }, [e.cluster || e.server || '', e.file].filter(Boolean).join(' · ')),
                e.tokenMasked ? el('div', { class: 'item-sub mono' }, 'Token: ' + e.tokenMasked) : null
              ),
              el('span', { class: 'badge ' + badgeCls }, e.expiryLabel || (e.hasToken ? '已设置' : '无 Token'))
            )
          }))
    ),
    selected ? el('section', { class: 'card' },
      el('h2', null, '替换 Token · ' + selected.user),
      el('div', null,
        el('div', { class: 'field' },
          el('label', { for: 'token' }, '手动粘贴新 Token（不会回显，写入前自动备份）'),
          el('input', {
            id: 'token', class: 'input mono', type: 'password', autocomplete: 'off',
            placeholder: '粘贴新的 Kubernetes bearer token',
            value: state.token, disabled: busy,
            onInput: e => { state.token = e.target.value },
            onKeydown: e => { if (e.key === 'Enter') onSubmit(e, selected) }
          })
        ),
        el('div', { class: 'row' },
          el('label', { class: 'check' },
            el('input', { type: 'checkbox', checked: state.noVerify, disabled: busy, onChange: e => { state.noVerify = e.target.checked } }),
            '跳过集群连通性验证'
          )
        ),
        el('div', { class: 'actions' },
          el('button', { type: 'button', class: (loggedIn && v?.config?.secretPath) ? 'primary' : '', disabled: busy, onClick: () => runVaultRefresh(selected) },
            state.busy === 'vrefresh' ? '刷新中…' : '从 Vault 刷新 Token'
          ),
          el('button', { type: 'button', class: (loggedIn && v?.config?.secretPath) ? '' : 'primary', disabled: busy, onClick: e => onSubmit(e, selected) }, state.busy === 'set' ? '写入中…' : '手动替换并验证'),
          el('button', { type: 'button', disabled: busy, onClick: () => runVerify(selected) }, state.busy === 'verify' ? '验证中…' : '验证当前集群')
        )
      )
    ) : null
  )
  root.replaceChildren(view)
}

function setNotice(kind, text) {
  state.notice = { kind, text }
  render()
}

async function loadVault() {
  try {
    const v = await window.desk.invoke('vaultStatus')
    state.vault = v
    if (v?.config) {
      state.vaultForm = {
        addr: v.config.addr || '',
        method: v.config.method || 'ldap',
        path: v.config.path || '',
        username: v.config.username || '',
        secretPath: v.config.secretPath || '',
        secretParams: v.config.secretParams || '',
        namespace: v.config.namespace || '',
        targetFile: v.config.targetFile || '',
        targetUser: v.config.targetUser || '',
        insecure: !!v.config.insecure,
        autoUpdate: !!v.config.autoUpdate,
      }
      if (!v.config.addr) state.showVaultCfg = true
    }
  } catch (e) {
    // Keep kubeconfig list usable even if Vault check fails.
  }
}

async function load() {
  state.busy = 'load'
  render()
  try {
    const r = await window.desk.invoke('list')
    state.version = r.version || ''
    state.entries = r.entries || []
    state.errors = r.errors || []
    if (!state.selectedKey || !state.entries.some(e => keyOf(e) === state.selectedKey)) {
      const cur = state.entries.find(e => e.isCurrent) || state.entries[0]
      state.selectedKey = cur ? keyOf(cur) : ''
    }
    await loadVault()
  } catch (e) {
    setNotice('err', '扫描 kubeconfig 失败：' + (e?.message || e))
    return
  } finally {
    state.busy = ''
    render()
  }
}

async function onSaveVaultCfg(e) {
  e?.preventDefault?.()
  if (!state.vaultForm.addr.trim()) return setVaultNotice('warn', '请填写 Vault 地址')
  state.busy = 'vcfg'
  state.vaultNotice = { kind: 'warn', text: '正在保存配置并检查 Vault 连接…' }
  render()
  try {
    await window.desk.invoke('vaultConfig', state.vaultForm)
    await loadVault()
    state.showVaultCfg = false
    const ok = !!state.vault?.health?.ok
    const msg = state.vault?.health?.message || '已保存 Vault 配置'
    setVaultNotice(ok ? 'ok' : 'warn', ok ? '已保存并连接成功：' + msg : '已保存配置：' + msg)
  } catch (err) {
    setVaultNotice('err', '保存失败：' + (err?.message || err))
  } finally {
    state.busy = ''
    render()
  }
}

function setVaultNotice(kind, text) {
  state.vaultNotice = { kind, text }
  state.notice = { kind, text }
  render()
}

async function onVaultLogin(e) {
  e?.preventDefault?.()
  const addr = state.vaultForm.addr.trim()
  if (!addr) {
    state.showVaultCfg = true
    return setVaultNotice('warn', '请先填写 Vault 地址')
  }
  if (!state.vaultPassword) return setVaultNotice('warn', '请输入 Vault 密码')
  state.busy = 'vlogin'
  state.vaultNotice = { kind: 'warn', text: '正在登录 ' + addr + ' …' }
  render()
  try {
    // Auto-save form changes so users don't accidentally log in against a stale address.
    const f = state.vaultForm
    const cfg = state.vault?.config
    if (!cfg
      || cfg.addr !== addr
      || (cfg.method || 'ldap') !== (f.method || 'ldap')
      || (cfg.path || '') !== f.path.trim()
      || (cfg.username || '') !== f.username.trim()
      || (cfg.namespace || '') !== f.namespace.trim()
      || (cfg.secretPath || '') !== f.secretPath.trim()
      || (cfg.secretParams || '') !== f.secretParams.trim()
      || (cfg.targetFile || '') !== f.targetFile.trim()
      || (cfg.targetUser || '') !== f.targetUser.trim()
      || !!cfg.insecure !== !!f.insecure) {
      await window.desk.invoke('vaultConfig', f)
    }
    await window.desk.invoke('vaultLogin', { password: state.vaultPassword })
    state.vaultPassword = ''
    state.showVaultCfg = false
    await loadVault()
    setVaultNotice('ok', 'Vault 登录成功' + (state.vault?.session?.displayName ? ' · ' + state.vault.session.displayName : '（已通过官方 vault CLI 保存会话）'))
  } catch (err) {
    setVaultNotice('err', 'Vault 登录失败：' + (err?.message || err))
  } finally {
    state.busy = ''
    render()
  }
}

async function onToggleAutoUpdate(enabled) {
  state.vaultForm.autoUpdate = enabled
  state.busy = 'auto'
  render()
  try {
    await window.desk.invoke('vaultConfig', { autoUpdate: enabled })
    await loadVault()
    setVaultNotice('ok', enabled ? `已开启过期前自动刷新（提前 ${state.vault?.autoWindowMinutes || 10} 分钟）` : '已关闭自动刷新')
    if (enabled) maybeAutoRefresh()
  } catch (err) {
    state.vaultForm.autoUpdate = !enabled
    setVaultNotice('err', '保存自动刷新开关失败：' + (err?.message || err))
  } finally {
    state.busy = ''
    render()
  }
}

async function runVaultRefresh(entry, isAuto = false) {
  if (!entry) {
    entry = state.entries.find(e => keyOf(e) === state.selectedKey) || state.entries.find(e => e.isCurrent) || state.entries[0]
  }
  if (!entry) return setVaultNotice('warn', '请先在下方选择一个 kubeconfig 条目')
  if (!state.vault?.session?.loggedIn) {
    state.showVaultCfg = true
    return setVaultNotice('warn', '请先登录 Vault，再执行刷新')
  }
  if (!state.vault?.config?.secretPath) {
    state.showVaultCfg = true
    return setVaultNotice('warn', '请先在「配置 Vault」中填写密钥路径（secretPath），例如 kubernetes/creds/xxx')
  }
  state.busy = 'vrefresh'
  state.vaultNotice = { kind: 'warn', text: (isAuto ? '自动刷新中：' : '正在从 Vault 刷新 ') + entry.user + ' …' }
  render()
  try {
    const r = await window.desk.invoke('vaultRefresh', {
      file: entry.file,
      user: entry.user,
      noVerify: state.noVerify,
    })
    await load()
    const time = new Date().toLocaleTimeString('zh-CN', { hour12: false })
    setVaultNotice('ok', `${isAuto ? '已自动刷新' : '已刷新'} ${entry.user}（${time}）` + (r.verified ? ' · ' + r.verified : ' · 未联网验证'))
  } catch (err) {
    setVaultNotice('err', (isAuto ? '自动刷新失败：' : 'Vault 刷新失败：') + (err?.message || err))
  } finally {
    state.busy = ''
    render()
  }
}

function maybeAutoRefresh() {
  if (state.busy || !state.vault?.config?.autoUpdate) return
  if (!state.vault?.session?.loggedIn || !state.vault?.config?.secretPath) return
  const target = state.entries.find(e => keyOf(e) === state.selectedKey) || state.entries.find(e => e.isCurrent) || state.entries[0]
  if (!target) return
  if (!target.expired && !target.soon && target.hasToken) return
  // Throttle auto attempts to once every 2 minutes to avoid hammering Vault on errors.
  if (Date.now() - state.lastAutoAttempt < 120000) return
  state.lastAutoAttempt = Date.now()
  void runVaultRefresh(target, true)
}

async function onSubmit(e, entry) {
  e?.preventDefault?.()
  if (!state.token.trim()) return setNotice('warn', '请粘贴新的 token')
  state.busy = 'set'
  state.notice = null
  render()
  try {
    const r = await window.desk.invoke('setToken', {
      file: entry.file,
      user: entry.user,
      token: state.token,
      noVerify: state.noVerify,
    })
    state.token = ''
    await load()
    setNotice('ok', '已更新 ' + entry.user + (r.verified ? '（' + r.verified + '）' : '（未联网验证）'))
  } catch (err) {
    setNotice('err', '替换失败：' + (err?.message || err))
  } finally {
    state.busy = ''
    render()
  }
}

async function runVerify(entry) {
  state.busy = 'verify'
  state.notice = null
  render()
  try {
    const r = await window.desk.invoke('verify', { file: entry.file, user: entry.user })
    setNotice('ok', '集群验证通过：' + (r.message || entry.user))
  } catch (err) {
    setNotice('err', '集群验证失败：' + (err?.message || err))
  } finally {
    state.busy = ''
    render()
  }
}

async function runDoctor() {
  state.busy = 'doctor'
  state.notice = null
  render()
  try {
    const r = await window.desk.invoke('doctor')
    setNotice(r.ok ? 'ok' : 'warn', r.message || (r.ok ? 'Vault 可达' : 'Vault 检查未通过'))
  } catch (err) {
    setNotice('err', 'Vault 检查失败：' + (err?.message || err))
  } finally {
    state.busy = ''
    render()
  }
}

async function runLogout() {
  if (!window.confirm('确定退出 Vault 登录并清除 ~/.vault-token？kubeconfig 不会受影响。')) return
  state.busy = 'logout'
  render()
  try {
    await window.desk.invoke('logout')
    await loadVault()
    setNotice('ok', '已退出 Vault 登录')
  } catch (err) {
    setNotice('err', '退出失败：' + (err?.message || err))
  } finally {
    state.busy = ''
    render()
  }
}

load().then(() => maybeAutoRefresh())
setInterval(() => maybeAutoRefresh(), 60000)
