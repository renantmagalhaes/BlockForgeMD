import { useEffect, useState } from 'react'
import { ChevronLeft, type LucideIcon } from 'lucide-react'
import { pluginRequest } from './pluginRequest'

const input = 'mt-1 w-full bg-slate-950 border border-slate-700 rounded-md px-2 py-2 text-slate-100'
const primary = 'bg-violet-600 hover:bg-violet-500 rounded-lg px-3 py-2 text-white disabled:opacity-50 cursor-pointer'
const secondary = 'border border-slate-700 rounded-lg px-3 py-2 hover:bg-slate-800 disabled:opacity-50 cursor-pointer'

export function IntegrationSettings({ card, onBack, onAsk }: {
  card: { id: string, name: string, icon: LucideIcon, description: string }
  onBack: () => void
  onAsk: () => void
}) {
  return <div className="space-y-4 text-xs text-slate-300 min-w-0">
    <button onClick={onBack} className="flex items-center gap-1 text-slate-400 hover:text-slate-100"><ChevronLeft size={14} /> Plugins</button>
    <h4 className="flex gap-2 items-center text-sm font-bold text-slate-100"><card.icon size={16} className="text-violet-400" />{card.name}</h4>
    <p>{card.description}</p>
    {card.id === 'llm-providers' && <ProviderSettings />}
    {card.id === 'mcp-access' && <AccessSettings />}
    {card.id === 'mcp-servers' && <ServerSettings />}
    {card.id === 'ai-assistant' && <>
      <p>Use the sparkle icon below Search to open the assistant. Simple questions run locally. Configure LLM Providers for more complex questions or summaries.</p>
      <button className={primary} onClick={onAsk}>Open assistant</button>
    </>}
  </div>
}

function useConfig<T>(id: string) {
  const path = id + '/config'
  const [config, setConfig] = useState<T>()
  const [busy, setBusy] = useState(false)
  const [message, setMessage] = useState('')
  useEffect(() => {
    const controller = new AbortController()
    pluginRequest<T>(path, undefined, controller.signal).then(setConfig)
      .catch(e => { if (!controller.signal.aborted) setMessage(e.message) })
    return () => controller.abort()
  }, [path])
  async function refresh() {
    setBusy(true)
    setMessage('')
    try { setConfig(await pluginRequest<T>(path)) }
    catch (e) { setMessage(e instanceof Error ? e.message : 'Refresh failed.') }
    finally { setBusy(false) }
  }
  async function save(data: unknown, after?: (token?: string) => void) {
    setBusy(true)
    setMessage('')
    try {
      const result = await pluginRequest<{ token?: string }>(path, data)
      after?.(result.token)
      setConfig(await pluginRequest<T>(path))
      setMessage('Settings saved.')
    } catch (e) {
      setMessage(e instanceof Error ? e.message : 'Save failed.')
    } finally { setBusy(false) }
  }
  const status = <p role="status" className="break-words text-slate-400">{message || (!config && 'Loading…')}</p>
  function edit(next: T) { setConfig(next); setMessage('') }
  return { config, edit, busy, status, save, refresh }
}

type Grants = {
  id: string
  name: string
  readOnly: boolean
  workspaces: string[]
  tools: string[]
  expiresAt: number | null
}

type Access = {
  keys: (Grants & { lastUsed: number | null, createdAt: number })[]
  availableTools: string[]
  history: { keyId: string, name: string, event: string, outcome: string, at: number }[]
}

function toggle(values: string[], name: string) {
  return values.includes(name) ? values.filter(v => v !== name) : [...values, name]
}

function localTime(seconds: number) {
  return new Date(seconds * 1000).toLocaleString()
}

function dateValue(seconds: number | null) {
  if (!seconds) return ''
  const date = new Date(seconds * 1000)
  return new Date(date.getTime() - date.getTimezoneOffset() * 60000).toISOString().slice(0, 19)
}

function AccessSettings() {
  const { config, busy, status, save, refresh } = useConfig<Access>('mcp-access')
  const [workspaces, setWorkspaces] = useState<string[]>()
  const [failure, setFailure] = useState(false)
  const [draft, setDraft] = useState<Grants>()
  const [secret, setSecret] = useState<{ name: string, token: string }>()
  const [copyStatus, setCopyStatus] = useState('')
  useEffect(() => {
    fetch('/api/workspaces').then(async r => {
      if (!r.ok) throw new Error()
      setWorkspaces((await r.json()).workspaces ?? [])
    }).catch(() => setFailure(true))
  }, [])
  if (!config) return status
  const writable = (tool: string) => tool === 'create_page' || tool === 'update_page'
  function submit(action: 'create' | 'update' | 'rotate' | 'revoke', key: Grants) {
    if ((action === 'rotate' || action === 'revoke') &&
      !confirm(`${action === 'rotate' ? 'Rotate' : 'Revoke'} “${key.name}”? Its current token will stop working immediately.`)) return
    const { id, name, tools, workspaces, readOnly, expiresAt } = key
    void save(action === 'create' || action === 'update'
      ? { action, id, name, tools, workspaces, readOnly, expiresAt }
      : { action, id }, token => {
      setDraft(undefined)
      setCopyStatus('')
      if (token) setSecret({ name, token })
    })
  }
  if (secret) return <div className="space-y-3">
    <h5 className="font-bold break-words">New key for {secret.name}</h5>
    <p>Copy this token now. You cannot see it again after closing this view.</p>
    <input aria-label="New bearer token" className={input} readOnly value={secret.token} onFocus={e => e.target.select()} />
    <div className="flex gap-2">
      <button className={primary} onClick={async () => {
        try { await navigator.clipboard.writeText(secret.token); setCopyStatus('Copied.') }
        catch { setCopyStatus('Select the token and copy it manually.') }
      }}>Copy token</button>
      <button className={secondary} onClick={() => setSecret(undefined)}>Hide token</button>
    </div>
    <p role="status">{copyStatus}</p>
  </div>
  if (draft) return <fieldset disabled={busy} className="space-y-3">
    <h5 className="font-bold">{draft.id ? 'Edit access key' : 'Generate access key'}</h5>
    <label className="block">Key name
      <input className={input} placeholder="OpenCode" maxLength={100} value={draft.name} onChange={e => setDraft({ ...draft, name: e.target.value })} />
    </label>
    <label className="block">Expires at (local time, optional)
      <input className={input} type="datetime-local" step="1" value={dateValue(draft.expiresAt)}
        onChange={e => setDraft({ ...draft, expiresAt: e.target.value ? Math.floor(Date.parse(e.target.value) / 1000) : null })} />
    </label>
    <label className="block"><input type="checkbox" checked={draft.readOnly} onChange={e => setDraft({ ...draft, readOnly: e.target.checked, tools: draft.tools.filter(t => !e.target.checked || !writable(t)) })} /> Read only</label>
    {!draft.readOnly && <p className="text-amber-400">Write tools can create or replace Markdown files without further confirmation.</p>}
    <h5 className="font-semibold">Workspaces</h5>
    {failure && <p role="alert">Could not load workspaces.</p>}
    {workspaces?.length === 0 && <p>Create a workspace first.</p>}
    {[...new Set([...(workspaces ?? []), ...draft.workspaces])].map(name => <label key={name} className="block break-all">
      <input type="checkbox" checked={draft.workspaces.includes(name)} onChange={() => setDraft({ ...draft, workspaces: toggle(draft.workspaces, name) })} /> {name}
    </label>)}
    <h5 className="font-semibold">Tools</h5>
    <div className="grid sm:grid-cols-2 gap-2">
      {config.availableTools.filter(t => !draft.readOnly || !writable(t)).map(t => <label key={t}>
        <input type="checkbox" checked={draft.tools.includes(t)} onChange={() => setDraft({ ...draft, tools: toggle(draft.tools, t) })} /> {t}
      </label>)}
    </div>
    <div className="flex gap-2">
      <button className={primary} disabled={!draft.name.trim() || !draft.tools.length || !draft.workspaces.length}
        onClick={() => submit(draft.id ? 'update' : 'create', draft)}>{draft.id ? 'Save changes' : 'Generate key'}</button>
      <button className={secondary} onClick={() => setDraft(undefined)}>Cancel</button>
    </div>
    {status}
  </fieldset>
  return <>
    <p>Streamable HTTP requires a bearer token. Use a separate key for each client.</p>
    <code className="select-all break-all">{location.origin}/api/mcp</code>
    <fieldset disabled={busy} className="space-y-3">
      <div className="flex items-center justify-between gap-2">
        <h5 className="font-bold mr-auto">Access keys</h5>
        <button className={secondary} onClick={refresh}>Refresh</button>
        <button className={primary} onClick={() => setDraft({ id: '', name: '', tools: [], workspaces: [], readOnly: true, expiresAt: null })}>New key</button>
      </div>
      {!config.keys.length && <p>No keys yet. MCP access is disabled.</p>}
      {config.keys.map(key => {
        const expired = key.expiresAt !== null && key.expiresAt * 1000 <= Date.now()
        return <div key={key.id} className="rounded-xl border border-slate-700 p-3 space-y-2 break-words">
          <div className="flex items-center justify-between gap-2"><strong className="min-w-0">{key.name}</strong>
            <span className={expired ? 'text-amber-400' : 'text-slate-400'}>{expired ? 'Expired' : key.readOnly ? 'Read only' : 'Writes allowed'}</span>
          </div>
          <p>{key.workspaces.join(', ')} · {key.tools.join(', ')}</p>
          <p className="text-slate-400">Last used {key.lastUsed ? localTime(key.lastUsed) : '— never'}<br />
            {key.expiresAt ? 'Expires ' + localTime(key.expiresAt) : 'No expiration'}</p>
          <div className="flex gap-2 flex-wrap">
            {!expired && <>
              <button className={secondary} onClick={() => setDraft({ ...key, tools: key.tools.filter(t => !key.readOnly || !writable(t)) })}>Edit</button>
              <button className={secondary} onClick={() => submit('rotate', key)}>Rotate</button>
            </>}
            <button className="px-2 text-red-400" onClick={() => submit('revoke', key)}>Revoke</button>
          </div>
        </div>
      })}
    </fieldset>
    {status}
    <details>
      <summary className="cursor-pointer font-semibold">Access history ({config.history.length})</summary>
      <p className="my-2 text-slate-400">Latest 100 key changes and tool calls.</p>
      {config.history.map((item, index) => <p key={index} className="py-2 border-t border-slate-800 break-words">
        {item.name} · {item.event} · {item.outcome}<br /><span className="text-slate-400">{localTime(item.at)}</span>
      </p>)}
    </details>
  </>
}

const providers = {
  'opencode-go': ['OpenCode Go', 'deepseek-v4.1-flash'],
  opencode: ['OpenCode', 'deepseek-v4-pro'],
  deepseek: ['DeepSeek', 'deepseek-chat'],
  openai: ['OpenAI', 'gpt-4o-mini'],
  openrouter: ['OpenRouter', 'openai/gpt-4o-mini'],
  ollama: ['Ollama', 'llama3.2'],
}

type Provider = {
  provider: keyof typeof providers | ''
  model: string
  hasApiKey: boolean
  apiKey?: string
}

function ProviderSettings() {
  const { config: c, edit, busy, status, save } = useConfig<Provider>('llm-providers')
  if (!c) return status
  return <>
    <p>Saving a different provider replaces your current key. These settings are separate from AI Auto Tags.</p>
    <fieldset disabled={busy} className="space-y-3">
      <label className="block">Provider
        <select className={input} value={c.provider} onChange={e => {
          const provider = e.target.value as keyof typeof providers
          edit({ provider, model: providers[provider][1], hasApiKey: false })
        }}>
          <option value="" disabled>Choose a provider</option>
          {Object.entries(providers).map(([id, [label]]) => <option value={id} key={id}>{label}</option>)}
        </select>
      </label>
      {c.provider && <>
        <label className="block">Model ID
          <input className={input} value={c.model} placeholder={providers[c.provider][1]} onChange={e => edit({ ...c, model: e.target.value })} />
        </label>
        {c.provider === 'ollama' ? <p>Uses the instance’s OLLAMA_HOST setting.</p> :
          <label className="block">API key
            <input type="password" autoComplete="new-password" className={input} value={c.apiKey ?? ''} placeholder={c.hasApiKey ? 'Saved • leave blank to keep' : 'Enter key'} onChange={e => edit({ ...c, apiKey: e.target.value })} />
          </label>}
        <div className="flex flex-wrap gap-2">
          <button className={primary} onClick={() => save({ provider: c.provider, model: c.model, apiKey: c.apiKey })}>Save provider</button>
          {c.hasApiKey && <button className={secondary} onClick={() => save({ provider: c.provider, model: c.model, clearApiKey: true })}>Remove key</button>}
        </div>
      </>}
    </fieldset>
    {status}
  </>
}

type ServerConfig = {
  name: string
  url: string
  enabled: boolean
  hasToken?: boolean
  token?: string
  tools: string[]
}
type RemoteTool = { name: string, description?: string }

function ServerSettings() {
  const { config, edit, busy, status, save } = useConfig<{ servers: ServerConfig[] }>('mcp-servers')
  const [discovered, setDiscovered] = useState<Record<string, RemoteTool[]>>({})
  const [loading, setLoading] = useState('')
  const [dirty, setDirty] = useState(false)
  const [error, setError] = useState('')
  if (!config) return status
  const servers = config.servers ?? []
  function change(next: ServerConfig[]) {
    setDirty(true)
    setError('')
    edit({ servers: next })
  }
  async function discover(name: string) {
    setLoading(name)
    setError('')
    try {
      const result = await pluginRequest<{ tools: RemoteTool[] }>('mcp-servers/tools', { name })
      setDiscovered(prev => ({ ...prev, [name]: result.tools ?? [] }))
    } catch (e) { setError(e instanceof Error ? e.message : 'Discovery failed.') }
    finally { setLoading('') }
  }
  return <>
    <p>Save a server, discover tools, then select trusted read-only tools and enable the server. Remote tools can perform actions outside BlockForgeMD.</p>
    <fieldset disabled={busy || !!loading} className="space-y-4">
      {servers.map((server, index) => {
        function update(values: Partial<ServerConfig>) {
          change(servers.map((item, i) => i === index ? { ...item, ...values } : item))
        }
        const selected = server.tools ?? []
        const found = Object.hasOwn(discovered, server.name) ? discovered[server.name] : undefined
        const options = [...new Set([...selected, ...(found?.map(tool => tool.name) ?? [])])].sort()
        return <div key={index} className="space-y-3 border border-slate-700 rounded-xl p-3">
          <div className="flex justify-between">
            <label><input type="checkbox" checked={server.enabled} onChange={e => update({ enabled: e.target.checked })} /> Enabled</label>
            <button className="text-red-400" onClick={() => change(servers.filter((_, i) => index !== i))}>Remove</button>
          </div>
          <label className="block">Name
            <input className={input} maxLength={24} placeholder="calendar" value={server.name} onChange={e => update({ name: e.target.value, token: '', hasToken: false, tools: [], enabled: false })} />
          </label>
          <label className="block">Streamable HTTP URL
            <input type="url" className={input} placeholder="https://example.org/mcp" value={server.url} onChange={e => update({ url: e.target.value, token: '', hasToken: false, tools: [], enabled: false })} />
          </label>
          <label className="block">Bearer token (optional)
            <input type="password" autoComplete="new-password" className={input} value={server.token ?? ''} placeholder={server.hasToken ? 'Saved • leave blank to keep' : 'Enter token'} onChange={e => update({ token: e.target.value })} />
          </label>
          <button disabled={dirty} className={secondary} onClick={() => discover(server.name)}>
            {loading === server.name && loading ? 'Connecting…' : 'Discover tools'}
          </button>
          {found?.length === 0 && <p>No tools found.</p>}
          {options.map(tool => <label key={tool} className="block break-words">
            <input type="checkbox" checked={selected.includes(tool)} onChange={() => update({ tools: toggle(selected, tool) })} /> {tool}
            <span className="block text-slate-400 line-clamp-3">{found?.find(t => t.name === tool)?.description}</span>
          </label>)}
        </div>
      })}
      <div className="flex gap-2 flex-wrap">
        <button className={secondary} onClick={() => change([...servers, { name: '', url: '', enabled: false, tools: [] }])}>Add server</button>
        <button className={primary} disabled={!dirty} onClick={() => save({ servers: servers.map(({ name, url, token, enabled, tools }) => ({ name, url, token, enabled, tools: tools ?? [] })) }, () => {
          setDirty(false)
          setDiscovered({})
        })}>Save servers</button>
      </div>
    </fieldset>
    {error && <p role="alert" className="text-red-400 break-words">{error}</p>}
    {status}
  </>
}
