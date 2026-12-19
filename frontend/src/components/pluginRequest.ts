export async function pluginRequest<T>(path: string, body?: unknown, signal?: AbortSignal): Promise<T> {
  const response = await fetch('/api/plugins/' + path, {
    signal,
    ...(body === undefined ? {} : {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
    }),
  })
  const raw = await response.text()
  if (!response.ok) {
    let message = raw
    try { message = JSON.parse(raw).error ?? raw } catch { /* Plain text error */ }
    throw new Error(message || response.statusText)
  }
  return JSON.parse(raw)
}
