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
        el('button', { class: 'danger', disabled: busy, onClick: runLogout }, '忘掉 Vault 登录'),
        el('button', { disabled: busy, onClick: load }, state.busy === 'load' ? '刷新中…' : '刷新')
      )
    ),
    state.notice ? el('div', { class: 'notice ' + state.notice.kind, role: 'status' }, state.notice.text) : null,
    state.errors.length ? el('div', { class: 'notice warn' }, '部分文件读取失败：' + state.errors.join('；')) : null,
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
      el('form', { onSubmit: e => onSubmit(e, selected) },
        el('div', { class: 'field' },
          el('label', { for: 'token' }, '新 Token（不会回显，写入前自动备份）'),
          el('input', {
            id: 'token', class: 'input mono', type: 'password', autocomplete: 'off',
            placeholder: '粘贴新的 Kubernetes bearer token',
            value: state.token, disabled: busy,
            onInput: e => { state.token = e.target.value }
          })
        ),
        el('div', { class: 'row' },
          el('label', { class: 'check' },
            el('input', { type: 'checkbox', checked: state.noVerify, disabled: busy, onChange: e => { state.noVerify = e.target.checked } }),
            '跳过集群连通性验证'
          )
        ),
        el('div', { class: 'actions' },
          el('button', { type: 'submit', class: 'primary', disabled: busy }, state.busy === 'set' ? '写入中…' : '替换并验证'),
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
  } catch (e) {
    setNotice('err', '扫描 kubeconfig 失败：' + (e?.message || e))
    return
  } finally {
    state.busy = ''
    render()
  }
}

async function onSubmit(e, entry) {
  e.preventDefault()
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
  if (!window.confirm('确定忘掉本机保存的 Vault 登录会话？kubeconfig 不会受影响。')) return
  state.busy = 'logout'
  render()
  try {
    await window.desk.invoke('logout')
    setNotice('ok', '已清除本机保存的 Vault 登录会话')
  } catch (err) {
    setNotice('err', '清除失败：' + (err?.message || err))
  } finally {
    state.busy = ''
    render()
  }
}

load()
