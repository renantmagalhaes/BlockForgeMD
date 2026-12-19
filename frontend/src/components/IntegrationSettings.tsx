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
  return { config, edit, busy, status, save }
}

type Access = {
  enabled: boolean
  readOnly: boolean
  workspaces: string[]
  tools: string[]
  availableTools: string[]
  hasToken: boolean
}

function toggle(values: string[], name: string) {
  return values.includes(name) ? values.filter(v => v !== name) : [...values, name]
}

function AccessSettings() {
  const { config: c, edit, busy, status, save } = useConfig<Access>('mcp-access')
  const [workspaces, setWorkspaces] = useState<string[]>()
  const [failure, setFailure] = useState(false)
  const [token, setToken] = useState('')
  useEffect(() => {
    fetch('/api/workspaces').then(async r => {
      if (!r.ok) throw new Error()
      setWorkspaces((await r.json()).workspaces ?? [])
    }).catch(() => setFailure(true))
  }, [])
  if (!c) return status
  const writable = (tool: string) => tool === 'create_page' || tool === 'update_page'
  function submit(rotate: boolean) {
    if (!c) return
    const { enabled, readOnly, workspaces, tools } = c
    void save({ enabled, readOnly, workspaces, tools, rotate }, value => setToken(value || ''))
  }
  return <>
    <p>Streamable HTTP endpoint</p>
    <code className="select-all break-all">{location.origin}/api/mcp</code>
    <fieldset disabled={busy} className="space-y-3">
      <label className="block"><input type="checkbox" checked={c.enabled} onChange={e => edit({ ...c, enabled: e.target.checked })} /> Enable MCP access</label>
      {c.enabled ? <>
        <label className="block"><input type="checkbox" checked={c.readOnly} onChange={e => edit({ ...c, readOnly: e.target.checked, tools: (c.tools ?? []).filter(t => !e.target.checked || !writable(t)) })} /> Read only</label>
        <p>Choose at least one workspace and tool. Anyone with the bearer token can use these permissions.</p>
        <h5 className="font-semibold">Workspaces</h5>
        {failure && <p role="alert">Could not load workspaces.</p>}
        {workspaces?.map(name => <label key={name} className="block break-all">
          <input type="checkbox" checked={c.workspaces?.includes(name) ?? false} onChange={() => edit({ ...c, workspaces: toggle(c.workspaces ?? [], name) })} /> {name}
        </label>)}
        <h5 className="font-semibold">Tools</h5>
        <div className="grid sm:grid-cols-2 gap-2">
          {c.availableTools.filter(t => !c.readOnly || !writable(t)).map(t => <label key={t}>
            <input type="checkbox" checked={c.tools?.includes(t) ?? false} onChange={() => edit({ ...c, tools: toggle(c.tools ?? [], t) })} /> {t}
          </label>)}
        </div>
      </> : c.hasToken && <p>Saving will revoke the current token.</p>}
      <div className="flex flex-wrap gap-2">
        <button className={primary} onClick={() => submit(false)}>Save access</button>
        {c.enabled && c.hasToken && <button className={secondary} onClick={() => {
          if (confirm('Save changes and invalidate the existing token?')) submit(true)
        }}>Save and rotate token</button>}
      </div>
    </fieldset>
    {token && <div className="space-y-2">
      <p>Copy this bearer token now. It is shown only once.</p>
      <input aria-label="New bearer token" className={input} readOnly value={token} onFocus={e => e.target.select()} />
      <button className={secondary} onClick={() => setToken('')}>Hide token</button>
    </div>}
    {status}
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
