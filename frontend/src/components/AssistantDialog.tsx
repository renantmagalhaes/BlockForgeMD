import { useEffect, useRef, useState } from 'react'
import { ArrowUp, Settings, Sparkles, X } from 'lucide-react'
import { pluginRequest } from './pluginRequest'

type Props = {
  workspace: string
  onOpenPage: (path: string) => void
  onClose: () => void
  onSettings: () => void
}
type Request = {
  question: string
  summarize: boolean
  includeRemote: boolean
  offset: number
}
type Answer = {
  answer: string
  tool: string
  mode: 'local' | 'ai'
  usage: { inputTokens: number, outputTokens: number }
  result: unknown
}
type Turn = { request: Request, response?: Answer, error?: string }
type Item = { path?: string, title: string, dueDate?: string, status?: string, tags?: string[] }
const chip = 'rounded-lg px-3 py-1.5 border border-slate-700 hover:border-violet-400 text-xs cursor-pointer disabled:opacity-50'

function Results({ turn, onOpenPage, ask, busy }: {
  turn: Turn
  onOpenPage: Props['onOpenPage']
  ask: (request: Request) => void
  busy: boolean
}) {
  const { request, response } = turn
  if (!response) return null
  const { result, tool, mode } = response
  if (['search_pages', 'list_appointments', 'list_tasks', 'get_backlinks'].includes(tool)) {
    const { items, total, offset } = result as { items: Item[], total: number, offset: number }
    const end = offset + items.length
    return <>
      <p className="text-xs text-slate-400">
        {tool === 'list_appointments' && 'Due-dated pages · '}
        {items.length ? `${offset + 1}–${end} of ${total}` : 'No matches'}
      </p>
      <ul className="divide-y divide-slate-800">
        {items.map(({ path, title, dueDate, status, tags }, index) => <li key={index} className="py-2">
          {path ? <button title={path} className="text-left text-violet-400 hover:underline cursor-pointer" onClick={() => onOpenPage(path)}>{title || path}</button> : title}
          <div className="text-xs text-slate-400">{[dueDate, status, tags?.join(', ')].filter(Boolean).join(' · ')}</div>
        </li>)}
      </ul>
      {mode === 'local' && items.length > 0 && end < total &&
        <button className={chip} disabled={busy} onClick={() => ask({ ...request, offset: end })}>Next page</button>}
    </>
  }
  if (tool === 'get_statistics' || tool === 'list_tags') {
    const counts = Object.entries(result as Record<string, number>)
    return counts.length ? <dl className="flex flex-wrap gap-2">
      {counts.map(([name, count]) => <div key={name} className="flex gap-2 rounded-md bg-slate-800 px-2 py-1 text-xs">
        <dt>{name}</dt><dd className="font-bold">{count}</dd>
      </div>)}
    </dl> : <p>No matches</p>
  }
  if (tool === 'get_page') {
    const { path, content } = result as { path: string, content: string }
    return <>
      <button className="text-violet-400 hover:underline text-left" onClick={() => onOpenPage(path)}>{path}</button>
      <pre className="whitespace-pre-wrap text-xs select-text">{content}</pre>
    </>
  }
  return <pre className="whitespace-pre-wrap text-xs select-text">{typeof result === 'string' ? result : JSON.stringify(result, null, 2)}</pre>
}

export default function AssistantDialog({ workspace, onClose, onOpenPage, onSettings }: Props) {
  const dialog = useRef<HTMLDialogElement>(null)
  const latest = useRef<HTMLDivElement>(null)
  const controller = useRef<AbortController | null>(null)
  const [turns, setTurns] = useState<Turn[]>([])
  const [question, setQuestion] = useState('')
  const [summarize, setSummarize] = useState(false)
  const [includeRemote, setIncludeRemote] = useState(false)
  const busy = turns.some(turn => !turn.response && !turn.error)
  useEffect(() => {
    const modal = dialog.current!
    modal.showModal()
    return () => { controller.current?.abort(); modal.close() }
  }, [])
  useEffect(() => { latest.current?.scrollIntoView({ block: 'start' }) }, [turns])

  async function ask(request: Request) {
    if (!request.question.trim() || busy) return
    const pending = { request }
    setTurns([...turns, pending])
    setQuestion('')
    controller.current = new AbortController()
    try {
      const response = await pluginRequest<Answer>('ai-assistant/ask', {
        ...request, workspace, timeZone: Intl.DateTimeFormat().resolvedOptions().timeZone,
      }, controller.current.signal)
      setTurns([...turns, { request, response }])
    } catch (e) {
      setTurns([...turns, { request, error: e instanceof Error && e.message || 'Request failed.' }])
    }
  }

  return <dialog ref={dialog} onCancel={onClose} aria-label="AI Assistant"
    className="bf-popover-card m-auto h-[min(90dvh,680px)] w-[min(96vw,640px)] bg-[#161b22] backdrop:bg-slate-950/75 text-sm text-slate-200 shadow-2xl rounded-2xl border border-slate-800">
    <div className="flex flex-col h-full">
      <header className="flex items-center gap-3 p-4 border-b border-slate-800">
        <Sparkles className="text-violet-400" size={18} />
        <h2 className="font-semibold shrink-0">AI Assistant</h2>
        <span className="text-slate-400 text-xs truncate flex-1">{workspace || 'All workspaces'}</span>
        <button title="Plugin settings" onClick={onSettings}><Settings size={16} /></button>
        <button title="Close" onClick={onClose}><X size={18} /></button>
      </header>
      <div className="flex-1 p-5 space-y-5 overflow-y-auto [overflow-wrap:anywhere]" aria-live="polite">
        {!turns.length && <div className="space-y-4">
          <h3 className="text-lg font-semibold">Ask about your workspace</h3>
          <p>Each question runs independently. Simple requests run locally. More complex questions go to your configured provider.</p>
          <div className="flex gap-2 flex-wrap">
            {['Appointments last month', 'Overdue tasks', 'Workspace statistics', 'List tags'].map(text =>
              <button key={text} className={chip} onClick={() => setQuestion(text)}>{text}</button>)}
          </div>
          <p className="text-xs text-slate-400">Appointments include all pages with a due date in this workspace.</p>
        </div>}
        {turns.map(({ request, response, error }, index) => <div key={index} ref={index === turns.length - 1 ? latest : null} className="space-y-3">
          <p className="ml-auto bg-violet-600/20 rounded-xl w-fit max-w-[90%] px-3 py-2">{request.question}</p>
          {error ? <p role="alert" className="text-red-400">{error} <button className={chip} onClick={() => setQuestion(request.question)}>Edit</button></p>
            : response ? <>
              <p className="whitespace-pre-wrap">{response.answer}</p>
              <Results turn={turns[index]} ask={ask} busy={busy} onOpenPage={onOpenPage} />
              <p className="text-xs text-slate-400">{response.mode === 'local' ? 'Local query · no AI tokens' :
                `AI · ${response.usage.inputTokens} input / ${response.usage.outputTokens} output tokens`}</p>
            </> : <p>Checking…</p>}
        </div>)}
      </div>
      <form className="p-4 space-y-3 border-t border-slate-800" onSubmit={e => {
        e.preventDefault()
        void ask({ question, summarize, includeRemote, offset: 0 })
      }}>
        <div className="flex flex-wrap gap-3 text-xs">
          <label><input type="checkbox" checked={includeRemote} onChange={e => setIncludeRemote(e.target.checked)} /> Allow MCP tools</label>
          <label><input type="checkbox" checked={summarize} onChange={e => setSummarize(e.target.checked)} /> AI summary</label>
        </div>
        {includeRemote && <p className="text-xs text-amber-400">The model can call an enabled remote tool. Allow only trusted read-only tools.</p>}
        {summarize && <p className="text-xs text-amber-400">Summaries send results to the provider and may cover only part of the list.</p>}
        <div className="flex gap-2">
          <input autoFocus aria-label="Question" className="flex-1 min-w-0 px-3 py-2 rounded-lg bg-slate-950 border border-slate-700 focus:border-violet-400" placeholder="Ask a question…" value={question} onChange={e => setQuestion(e.target.value)} />
          <button type="submit" disabled={!question.trim() || busy} className="rounded-lg px-3 bg-violet-600 text-white disabled:opacity-50" title="Ask"><ArrowUp size={18} /></button>
        </div>
      </form>
    </div>
  </dialog>
}
