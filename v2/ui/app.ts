import { watchRead } from '@hd/reads'
import type { Entry } from '../api/client'
import { invoke, type Result } from '../api'

const root = document.querySelector<HTMLElement>('#app')!
const state = {
  version: '',
  entries: [] as Entry[],
  errors: [] as string[],
  selectedKey: '',
  token: '',
  noVerify: false,
  busy: '',
  notice: null as NoticeValue | null,
  vault: null as Result<'vaultStatus'> | null,
  vaultNotice: null as NoticeValue | null,
  showVaultCfg: false,
  vaultForm: {
    addr: '',
    method: 'ldap',
    path: '',
    username: '',
    secretPath: '',
    secretParams: '',
    namespace: '',
    targetFile: '',
    targetUser: '',
    insecure: false,
    autoUpdate: false,
  },
  vaultPassword: '',
  schedule: null as Result<'refreshSchedule'> | null,
  autoRefresh: null as Result<'autoRefreshStatus'> | null,
  presetName: '',
  deletePreset: false,
  expiryBadges: new Map<string, HTMLElement>(),
}

const keyOf = (e: Entry) => JSON.stringify([e.file, e.user])
const minute = 60000

function updateCountdowns() {
  const now = Date.now()
  const warning = (state.vault?.autoWindowMinutes || 10) * minute
  let expired = 0
  for (const entry of state.entries) {
    const badge = state.expiryBadges.get(keyOf(entry))
    if (!badge) continue
    const left = (entry.expiresAt ?? 0) - now
    let tone = entry.hasToken ? 'ok' : ''
    let label = entry.expiryLabel || (entry.hasToken ? '已设置' : '无 Token')
    if (entry.expiresAt && left <= 0) {
      expired++
      tone = 'err'
      label = '已过期'
    } else if (entry.expiresAt) {
      tone = left <= warning ? 'warn' : 'ok'
      if (left >= 1440 * minute) label = Math.floor(left / (1440 * minute)) + ' 天后过期'
      else if (left >= 60 * minute) label = Math.floor(left / (60 * minute)) + ' 小时后过期'
      else label = Math.ceil(left / minute) + ' 分钟后过期'
    }
    badge.className = 'badge expiry ' + tone
    badge.textContent = label
    badge.title = entry.expiresAt ? new Date(entry.expiresAt).toLocaleString() : ''
  }
  const summary = root.querySelector('#entry-summary')
  if (summary) {
    summary.className = 'badge ' + (expired ? 'err' : state.entries.length ? 'ok' : '')
    summary.lastElementChild!.textContent = expired ? expired + ' 个已过期' : state.entries.length + ' 个用户条目'
  }
  const plan = root.querySelector('#schedule-info')
  if (plan) {
    const task = state.schedule
    if (!task) plan.textContent = 'Windows 定时任务状态不可用。'
    else if (!task.installed) plan.textContent = '安装 Windows 定时任务后，关闭 HD 也能自动刷新。'
    else if (task.legacy) plan.textContent = '旧版任务每分钟启动控制台。请升级任务以静默运行。'
    else if (task.enabled === false) plan.textContent = 'Windows 定时任务已禁用。'
    else if (task.nextRunAt) plan.textContent = '下次计划 ' + new Date(task.nextRunAt).toLocaleString() + ' · 当前用户登录时静默运行'
    else plan.textContent = '已安装无窗口任务。启用自动刷新且目标有到期时间后开始排期。'
  }
  const status = root.querySelector('#auto-refresh-result')
  if (status) {
    const result = state.autoRefresh
    const date = (time: string | number) => new Date(time).toLocaleString()
    status.textContent = result?.lastRunAt
      ? '上次尝试 ' + date(result.lastRunAt) + ' · ' + result.lastMessage
      : '暂无自动刷新记录'
    if (result?.lastSuccessAt && result.lastSuccessAt !== result.lastRunAt) {
      status.append(' · 上次成功 ' + date(result.lastSuccessAt))
    }
    status.classList.toggle('failed', result?.lastStatus === 'failed')
  }
}

const { el, badge, notice } = window.credentialUI

function render() {
  const busy = !!state.busy
  const selected = state.entries.find((e) => keyOf(e) === state.selectedKey) || null
  state.expiryBadges.clear()
  const v = state.vault
  const loggedIn = !!v?.session?.loggedIn

  const view = el(
    'div',
    null,
    el(
      'header',
      { class: 'head' },
      el(
        'div',
        { class: 'head-title' },
        el('h1', null, 'Kube Token'),
        state.version ? el('span', { class: 'version' }, 'v' + state.version) : null,
        el('span', { id: 'entry-summary', class: 'badge' }, el('span', { class: 'dot' }), el('span', null)),
      ),
      el(
        'div',
        { class: 'actions' },
        el('button', { disabled: busy, onClick: runDoctor }, state.busy === 'doctor' ? '检查中…' : 'Vault 检查'),
        el('button', { class: 'danger', disabled: busy, onClick: runLogout }, '退出 Vault'),
        el('button', { disabled: busy, onClick: load }, state.busy === 'load' ? '刷新中…' : '刷新'),
      ),
    ),
    notice(state.notice),
    state.errors.length
      ? el('div', { class: 'notice warn' }, '部分文件读取失败：' + state.errors.join('；'))
      : null,

    el(
      'section',
      { class: 'card' },
      el(
        'div',
        { class: 'head', style: 'margin-bottom:8px' },
        el(
          'div',
          { class: 'head-title' },
          el('h2', { style: 'margin:0' }, 'Vault 登录与续期'),
          v?.cliFound
            ? el('span', { class: 'badge ok' }, '官方 vault CLI')
            : el('span', { class: 'badge warn' }, '未检测到 vault CLI'),
          loggedIn
            ? el(
                'span',
                { class: 'badge ok' },
                '已登录' + (v?.session?.displayName ? ' · ' + v.session.displayName : ''),
              )
            : el('span', { class: 'badge warn' }, '未登录'),
        ),
        el(
          'div',
          { class: 'actions' },
          el(
            'button',
            { type: 'button', disabled: busy, onClick: () => runVaultRefresh(selected) },
            state.busy === 'vrefresh' ? '刷新中…' : '从 Vault 刷新 Token',
          ),
          el(
            'button',
            {
              type: 'button',
              disabled: busy,
              onClick: () => {
                state.showVaultCfg = !state.showVaultCfg
                render()
              },
            },
            state.showVaultCfg ? '收起配置' : '配置 Vault',
          ),
        ),
      ),
      v?.health?.message
        ? el(
            'div',
            { class: 'muted', style: 'margin-bottom:8px' },
            v.health.message + (v.session?.expireTime ? ' · 到期 ' + v.session.expireTime : ''),
          )
        : null,
      el(
        'div',
        { class: 'row', style: 'margin:0 0 10px' },
        el(
          'label',
          { class: 'check' },
          el('input', {
            type: 'checkbox',
            checked: !!state.vaultForm.autoUpdate,
            disabled: busy,
            onChange: (e) => onToggleAutoUpdate(e.target.checked),
          }),
          '启用过期前自动刷新',
        ),
        state.schedule?.legacy
          ? el('button', { type: 'button', disabled: busy, onClick: () => onSchedule('install') }, '升级为无窗口任务')
          : null,
        state.schedule !== null
          ? el(
              'button',
              {
                type: 'button',
                disabled: busy,
                onClick: () => onSchedule(state.schedule?.installed ? 'remove' : 'install'),
              },
              state.schedule?.installed ? '移除定时任务' : '安装定时任务',
            )
          : null,
      ),
      el(
        'p',
        { id: 'schedule-info', class: 'muted auto-status' },
      ),
      el('p', { id: 'auto-refresh-result', class: 'muted auto-status' }),
      state.showVaultCfg
        ? el(
            'div',
            {
              style: 'margin:12px 0',
              onKeydown: (e) => {
                if (
                  e.key === 'Enter' &&
                  !e.isComposing &&
                  e.target instanceof HTMLInputElement &&
                  e.target.type !== 'checkbox' &&
                  e.target.id !== 'v-preset-name'
                )
                  onSaveVaultCfg(e)
              },
            },
            renderPresets(v, busy),
            el(
              'div',
              { class: 'field' },
              el('label', { for: 'v-addr' }, 'Vault 地址'),
              el('input', {
                id: 'v-addr',
                class: 'input mono',
                type: 'url',
                placeholder: 'https://vault.example.com',
                value: state.vaultForm.addr,
                disabled: busy,
                onInput: (e) => {
                  state.vaultForm.addr = e.target.value
                },
              }),
            ),
            el(
              'div',
              { class: 'field' },
              el('label', { for: 'v-method' }, '认证方式'),
              el(
                'select',
                {
                  id: 'v-method',
                  class: 'input mono',
                  disabled: busy,
                  onChange: (e) => {
                    state.vaultForm.method = e.target.value
                    render()
                  },
                },
                ['ldap', 'userpass', 'token'].map((m) =>
                  el('option', { value: m, selected: state.vaultForm.method === m }, m),
                ),
              ),
            ),
            state.vaultForm.method !== 'token'
              ? el(
                  'div',
                  { class: 'field' },
                  el('label', { for: 'v-user' }, '用户名'),
                  el('input', {
                    id: 'v-user',
                    class: 'input mono',
                    type: 'text',
                    placeholder: 'your-username',
                    value: state.vaultForm.username,
                    disabled: busy,
                    onInput: (e) => {
                      state.vaultForm.username = e.target.value
                    },
                  }),
                )
              : null,
            el(
              'div',
              { class: 'field' },
              el('label', { for: 'v-secret' }, '密钥路径'),
              el('input', {
                id: 'v-secret',
                class: 'input mono',
                type: 'text',
                placeholder: '<mount>/creds/<role>',
                value: state.vaultForm.secretPath,
                disabled: busy,
                onInput: (e) => {
                  state.vaultForm.secretPath = e.target.value
                },
              }),
            ),
            el(
              'div',
              { class: 'field' },
              el('label', { for: 'v-params' }, '请求参数（k=v，多个用逗号分隔，留空使用默认）'),
              el('input', {
                id: 'v-params',
                class: 'input mono',
                type: 'text',
                placeholder: 'kubernetes_namespace=default',
                value: state.vaultForm.secretParams,
                disabled: busy,
                onInput: (e) => {
                  state.vaultForm.secretParams = e.target.value
                },
              }),
            ),
            el(
              'details',
              { style: 'margin:8px 0 12px' },
              el(
                'summary',
                { class: 'muted', style: 'cursor:pointer;margin-bottom:8px' },
                '高级选项（留空按 Vault / kubectl 官方默认）',
              ),
              el(
                'div',
                { class: 'field' },
                el('label', { for: 'v-path' }, '认证路径（留空=同认证方式）'),
                el('input', {
                  id: 'v-path',
                  class: 'input mono',
                  type: 'text',
                  placeholder: state.vaultForm.method || 'ldap',
                  value: state.vaultForm.path,
                  disabled: busy,
                  onInput: (e) => {
                    state.vaultForm.path = e.target.value
                  },
                }),
              ),
              el(
                'div',
                { class: 'field' },
                el('label', { for: 'v-ns' }, 'Namespace（可选）'),
                el('input', {
                  id: 'v-ns',
                  class: 'input mono',
                  type: 'text',
                  placeholder: '留空使用默认',
                  value: state.vaultForm.namespace,
                  disabled: busy,
                  onInput: (e) => {
                    state.vaultForm.namespace = e.target.value
                  },
                }),
              ),
              el(
                'div',
                { class: 'field' },
                el('label', { for: 'v-tfile' }, '目标文件（留空=当前扫描到的文件）'),
                el('input', {
                  id: 'v-tfile',
                  class: 'input mono',
                  type: 'text',
                  placeholder: '~/.kube/config',
                  value: state.vaultForm.targetFile,
                  disabled: busy,
                  onInput: (e) => {
                    state.vaultForm.targetFile = e.target.value
                  },
                }),
              ),
              el(
                'div',
                { class: 'field' },
                el('label', { for: 'v-tuser' }, '目标 user（留空=当前 context 的 user）'),
                el('input', {
                  id: 'v-tuser',
                  class: 'input mono',
                  type: 'text',
                  placeholder: '留空使用当前 context',
                  value: state.vaultForm.targetUser,
                  disabled: busy,
                  onInput: (e) => {
                    state.vaultForm.targetUser = e.target.value
                  },
                }),
              ),
              el(
                'div',
                { class: 'row', style: 'margin:4px 0 0' },
                el(
                  'label',
                  { class: 'check' },
                  el('input', {
                    type: 'checkbox',
                    checked: state.vaultForm.insecure,
                    disabled: busy,
                    onChange: (e) => {
                      state.vaultForm.insecure = e.target.checked
                    },
                  }),
                  '跳过 TLS 证书校验（仅自签证书时勾选）',
                ),
              ),
            ),
            el(
              'button',
              { type: 'button', class: 'primary', disabled: busy, onClick: onSaveVaultCfg },
              state.busy === 'vcfg' ? '保存中…' : '保存配置',
            ),
          )
        : null,
      !loggedIn
        ? el(
            'div',
            { class: 'row', style: 'margin:0' },
            el('input', {
              class: 'input mono',
              style: 'flex:1;min-width:200px',
              type: 'password',
              autocomplete: 'off',
              placeholder: '输入 Vault 密码（仅通过 stdin 传给 vault CLI，不落盘）',
              value: state.vaultPassword,
              disabled: busy,
              onInput: (e) => {
                state.vaultPassword = e.target.value
              },
              onKeydown: (e) => {
                if (e.key === 'Enter') onVaultLogin(e)
              },
            }),
            el(
              'button',
              { type: 'button', class: 'primary', disabled: busy, onClick: onVaultLogin },
              state.busy === 'vlogin' ? '登录中…' : '登录 Vault',
            ),
          )
        : null,
      notice(state.vaultNotice, 'margin:10px 0 0'),
    ),

    el(
      'section',
      { class: 'card' },
      el('h2', null, 'kubeconfig 条目'),
      state.entries.length === 0
        ? el('p', { class: 'muted' }, state.busy === 'load' ? '正在扫描本机 kubeconfig…' : '未扫描到可用条目。')
        : el(
            'div',
            { class: 'list' },
            state.entries.map((e) => {
              const expiryBadge = el('span', { class: 'badge expiry' })
              state.expiryBadges.set(keyOf(e), expiryBadge)
              return el(
                'button',
                {
                  type: 'button',
                  class: 'item' + (keyOf(e) === state.selectedKey ? ' selected' : ''),
                  onClick: () => {
                    state.selectedKey = keyOf(e)
                    render()
                  },
                },
                el(
                  'div',
                  { class: 'item-main' },
                  el(
                    'div',
                    { class: 'item-title' },
                    el('span', { class: 'mono' }, e.user),
                    e.isCurrent ? badge('ok', '当前') : null,
                    e.hasExec ? el('span', { class: 'badge' }, 'exec') : null,
                  ),
                  el(
                    'div',
                    { class: 'item-sub mono' },
                    [e.cluster || e.server || '', e.file].filter(Boolean).join(' · '),
                  ),
                  e.tokenMasked ? el('div', { class: 'item-sub mono' }, 'Token: ' + e.tokenMasked) : null,
                ),
                expiryBadge,
              )
            }),
          ),
    ),
    selected
      ? el(
          'section',
          { class: 'card' },
          el('h2', null, '替换 Token · ' + selected.user),
          el(
            'div',
            null,
            el(
              'div',
              { class: 'field' },
              el('label', { for: 'token' }, '手动粘贴新 Token（不会回显，写入前自动备份）'),
              el('input', {
                id: 'token',
                class: 'input mono',
                type: 'password',
                autocomplete: 'off',
                placeholder: '粘贴新的 Kubernetes bearer token',
                value: state.token,
                disabled: busy,
                onInput: (e) => {
                  state.token = e.target.value
                },
                onKeydown: (e) => {
                  if (e.key === 'Enter') onSubmit(e, selected)
                },
              }),
            ),
            el(
              'div',
              { class: 'row' },
              el(
                'label',
                { class: 'check' },
                el('input', {
                  type: 'checkbox',
                  checked: state.noVerify,
                  disabled: busy,
                  onChange: (e) => {
                    state.noVerify = e.target.checked
                  },
                }),
                '跳过集群连通性验证',
              ),
            ),
            el(
              'div',
              { class: 'actions' },
              el(
                'button',
                {
                  type: 'button',
                  class: loggedIn && v?.config?.secretPath ? 'primary' : '',
                  disabled: busy,
                  onClick: () => runVaultRefresh(selected),
                },
                state.busy === 'vrefresh' ? '刷新中…' : '从 Vault 刷新 Token',
              ),
              el(
                'button',
                {
                  type: 'button',
                  class: loggedIn && v?.config?.secretPath ? '' : 'primary',
                  disabled: busy,
                  onClick: (e) => onSubmit(e, selected),
                },
                state.busy === 'set' ? '写入中…' : '手动替换并验证',
              ),
              el(
                'button',
                { type: 'button', disabled: busy, onClick: () => runVerify(selected) },
                state.busy === 'verify' ? '验证中…' : '验证当前集群',
              ),
            ),
          ),
        )
      : null,
  )
  root.replaceChildren(view)
  updateCountdowns()
}

function renderPresets(vault: Result<'vaultStatus'> | null, busy: boolean) {
  const active = vault?.activePreset || ''
  return el(
    'div',
    { class: 'preset-controls' },
    el(
      'div',
      { class: 'field' },
      el('label', { for: 'v-preset' }, 'Vault 预设'),
      el(
        'select',
        { id: 'v-preset', class: 'input', disabled: busy, onChange: (e) => onPreset('apply', e.target.value) },
        el('option', { value: '', selected: !active, disabled: true }, '选择预设'),
        (vault?.presets || []).map((p) => el('option', { value: p.name, selected: p.name === active }, p.name)),
      ),
    ),
    el(
      'div',
      { class: 'field' },
      el('label', { for: 'v-preset-name' }, '预设名称'),
      el('input', {
        id: 'v-preset-name',
        class: 'input',
        type: 'text',
        maxlength: 40,
        disabled: busy,
        value: state.presetName,
        onInput: (e) => {
          state.presetName = e.target.value
        },
        onKeydown: (e) => {
          if (e.key === 'Enter' && !e.isComposing) onPreset('save')
        },
      }),
    ),
    el(
      'div',
      { class: 'actions' },
      el('button', { type: 'button', disabled: busy, onClick: () => onPreset('save') }, '保存为预设'),
      el(
        'button',
        { type: 'button', disabled: busy || !active, onClick: () => onPreset('rename', active) },
        '重命名预设',
      ),
      state.deletePreset
        ? [
            el(
              'button',
              { type: 'button', class: 'danger', disabled: busy, onClick: () => onPreset('delete', active) },
              '确认删除预设',
            ),
            el(
              'button',
              {
                type: 'button',
                disabled: busy,
                onClick: () => {
                  state.deletePreset = false
                  render()
                },
              },
              '取消',
            ),
          ]
        : el(
            'button',
            {
              type: 'button',
              disabled: busy || !active,
              onClick: () => {
                state.deletePreset = true
                render()
              },
            },
            '删除预设',
          ),
    ),
  )
}

function setNotice(kind: string, text: string) {
  state.notice = { kind, text }
  render()
}

async function loadVault() {
  try {
    const v = await invoke('vaultStatus')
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
      state.presetName = v.activePreset || ''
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
    const r = await invoke('list')
    state.version = r.version || ''
    state.entries = r.entries || []
    state.errors = r.errors || []
    if (!state.selectedKey || !state.entries.some((e) => keyOf(e) === state.selectedKey)) {
      const cur = state.entries.find((e) => e.isCurrent) || state.entries[0]
      state.selectedKey = cur ? keyOf(cur) : ''
    }
    await Promise.all([loadVault(), loadBackground(true)])
  } catch (e) {
    setNotice('err', '扫描 kubeconfig 失败：' + (e instanceof Error ? e.message : e))
    return
  } finally {
    state.busy = ''
    render()
  }
}

async function onSaveVaultCfg(e: Event) {
  e?.preventDefault?.()
  if (state.busy) return
  state.busy = 'vcfg'
  state.vaultNotice = { kind: 'warn', text: '正在保存配置并检查 Vault 连接…' }
  render()
  try {
    await invoke('vaultConfig', state.vaultForm)
    await Promise.all([loadVault(), loadBackground(true)])
    state.showVaultCfg = false
    const ok = !!state.vault?.health?.ok
    const msg = state.vault?.health?.message || '已保存 Vault 配置'
    setVaultNotice(ok ? 'ok' : 'warn', ok ? '已保存并连接成功：' + msg : '已保存配置：' + msg)
  } catch (err) {
    setVaultNotice('err', '保存失败：' + (err instanceof Error ? err.message : err))
  } finally {
    state.busy = ''
    render()
  }
}

function setVaultNotice(kind: string, text: string) {
  state.vaultNotice = { kind, text }
  state.notice = { kind, text }
  render()
}

async function onVaultLogin(e: Event) {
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
    if (
      !cfg ||
      cfg.addr !== addr ||
      (cfg.method || 'ldap') !== (f.method || 'ldap') ||
      (cfg.path || '') !== f.path.trim() ||
      (cfg.username || '') !== f.username.trim() ||
      (cfg.namespace || '') !== f.namespace.trim() ||
      (cfg.secretPath || '') !== f.secretPath.trim() ||
      (cfg.secretParams || '') !== f.secretParams.trim() ||
      (cfg.targetFile || '') !== f.targetFile.trim() ||
      (cfg.targetUser || '') !== f.targetUser.trim() ||
      !!cfg.insecure !== !!f.insecure
    ) {
      await invoke('vaultConfig', f)
    }
    await invoke('vaultLogin', { password: state.vaultPassword })
    state.vaultPassword = ''
    state.showVaultCfg = false
    await Promise.all([loadVault(), loadBackground(true)])
    setVaultNotice(
      'ok',
      'Vault 登录成功' + (state.vault?.session?.displayName ? ' · ' + state.vault.session.displayName : ''),
    )
  } catch (err) {
    setVaultNotice('err', 'Vault 登录失败：' + (err instanceof Error ? err.message : err))
  } finally {
    state.busy = ''
    render()
  }
}

async function onToggleAutoUpdate(enabled: boolean) {
  state.vaultForm.autoUpdate = enabled
  state.busy = 'auto'
  render()
  try {
    await invoke('vaultConfig', { autoUpdate: enabled })
    await Promise.all([loadVault(), loadBackground(true)])
    setVaultNotice(
      'ok',
      enabled ? `已开启过期前自动刷新（提前 ${state.vault?.autoWindowMinutes || 10} 分钟）` : '已关闭自动刷新',
    )
  } catch (err) {
    state.vaultForm.autoUpdate = !enabled
    setVaultNotice('err', '保存自动刷新开关失败：' + (err instanceof Error ? err.message : err))
  } finally {
    state.busy = ''
    render()
  }
}

async function runVaultRefresh(entry: Entry | null) {
  if (!entry) {
    entry =
      state.entries.find((e) => keyOf(e) === state.selectedKey) ||
      state.entries.find((e) => e.isCurrent) ||
      state.entries[0]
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
  state.vaultNotice = { kind: 'warn', text: '正在从 Vault 刷新 ' + entry.user + ' …' }
  render()
  try {
    const r = await invoke('vaultRefresh', {
      file: entry.file,
      user: entry.user,
      noVerify: state.noVerify,
    })
    await load()
    const time = new Date().toLocaleTimeString('zh-CN', { hour12: false })
    setVaultNotice('ok', `已刷新 ${entry.user}（${time}）` + (r.verified ? ' · ' + r.verified : ' · 未联网验证'))
  } catch (err) {
    setVaultNotice('err', 'Vault 刷新失败：' + (err instanceof Error ? err.message : err))
  } finally {
    state.busy = ''
    render()
  }
}

async function loadBackground(includeSchedule = false) {
  const [status, schedule] = await Promise.allSettled([
    invoke('autoRefreshStatus'),
    includeSchedule ? invoke('refreshSchedule', 'status') : Promise.resolve(null),
  ])
  if (schedule.status === 'fulfilled' && schedule.value) state.schedule = schedule.value
  if (status.status === 'fulfilled' && (includeSchedule || !state.busy)) {
    if (!includeSchedule && status.value.lastRunAt !== state.autoRefresh?.lastRunAt) {
      try {
        const [data, task] = await Promise.all([
          invoke('list'),
          invoke('refreshSchedule', 'status').catch(() => state.schedule),
        ])
        if (state.busy) return
        state.schedule = task
        const previous = state.entries.map(keyOf)
        state.entries = data.entries || []
        if (
          previous.length !== state.entries.length ||
          previous.some((key, index) => key !== keyOf(state.entries[index]))
        )
          render()
      } catch {
        // Keep the last scan and retry on the next tick.
        return
      }
    }
    state.autoRefresh = status.value
  }
  updateCountdowns()
}

async function onSchedule(action: 'install' | 'remove') {
  state.busy = 'schedule'
  render()
  try {
    const schedule = await invoke('refreshSchedule', action)
    state.schedule = schedule
    setVaultNotice('ok', schedule.installed ? '已安装 Windows 定时刷新' : '已移除 Windows 定时刷新')
  } catch (err) {
    setVaultNotice('err', '定时任务操作失败：' + (err instanceof Error ? err.message : err))
  } finally {
    state.busy = ''
    render()
  }
}

async function onPreset(action: 'apply' | 'save' | 'rename' | 'delete', name?: string) {
  if (state.busy || (action !== 'save' && !name)) return
  const newName = state.presetName.trim()
  if (['save', 'rename'].includes(action) && !newName) return setVaultNotice('warn', '请输入预设名称')
  state.busy = 'preset'
  state.deletePreset = false
  render()
  try {
    await invoke('vaultPresets', {
      action,
      name: action === 'save' ? newName : name,
      newName,
      preset: state.vaultForm,
    })
    if (action === 'apply' || action === 'save') state.vaultPassword = ''
    await Promise.all([loadVault(), loadBackground(true)])
    setVaultNotice(
      'ok',
      { apply: '已应用预设', save: '已保存预设', rename: '已重命名预设', delete: '已删除预设' }[action],
    )
  } catch (err) {
    setVaultNotice('err', '预设操作失败：' + (err instanceof Error ? err.message : err))
  } finally {
    state.busy = ''
    render()
  }
}

async function onSubmit(e: Event, entry: Entry) {
  e?.preventDefault?.()
  if (!state.token.trim()) return setNotice('warn', '请粘贴新的 token')
  state.busy = 'set'
  state.notice = null
  render()
  try {
    const r = await invoke('setToken', {
      file: entry.file,
      user: entry.user,
      token: state.token,
      noVerify: state.noVerify,
    })
    state.token = ''
    await load()
    setNotice('ok', '已更新 ' + entry.user + (r.verified ? '（' + r.verified + '）' : '（未联网验证）'))
  } catch (err) {
    setNotice('err', '替换失败：' + (err instanceof Error ? err.message : err))
  } finally {
    state.busy = ''
    render()
  }
}

async function runVerify(entry: Entry) {
  state.busy = 'verify'
  state.notice = null
  render()
  try {
    const r = await invoke('verify', { file: entry.file, user: entry.user })
    setNotice('ok', '集群验证通过：' + (r.message || entry.user))
  } catch (err) {
    setNotice('err', '集群验证失败：' + (err instanceof Error ? err.message : err))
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
    const r = await invoke('doctor')
    setNotice(r.ok ? 'ok' : 'warn', r.message || (r.ok ? 'Vault 可达' : 'Vault 检查未通过'))
  } catch (err) {
    setNotice('err', 'Vault 检查失败：' + (err instanceof Error ? err.message : err))
  } finally {
    state.busy = ''
    render()
  }
}

async function runLogout() {
  state.busy = 'logout'
  render()
  try {
    await invoke('logout')
    await Promise.all([loadVault(), loadBackground(true)])
    setNotice('ok', '已退出 Vault 登录')
  } catch (err) {
    setNotice('err', '退出失败：' + (err instanceof Error ? err.message : err))
  } finally {
    state.busy = ''
    render()
  }
}

void load()
// Cache only a completion marker. No tokens, configuration or login data.
const background = watchRead({
  key: ['kube-token', 'schedule-status'],
  interval: minute,
  initial: false,
  enabled: () => !state.busy,
  read: async () => {
    updateCountdowns()
    await loadBackground()
    return true
  },
  result: () => {},
  error: () => {},
})
window.addEventListener('pagehide', background.stop, { once: true })
