export type AuthInfo = {
  state: 'setup' | 'locked' | 'unlocked'
  unlockDurationSeconds: number
  expiresAt?: string
  databasePath?: string
}

// The session token stays in this page's memory. It is never stored, so a
// reload or a new tab has to unlock again, and unlocking there ends this session.
let token = ''

// apiFetch sends the session token. Use it for every /api request.
export function apiFetch(path: string, init: RequestInit = {}): Promise<Response> {
  const headers = new Headers(init.headers)
  if (token) {
    headers.set('Authorization', `Bearer ${token}`)
  }
  return fetch(path, { ...init, headers, credentials: 'omit' })
}

// sendRequest is apiFetch for callers that only look at the response. If the
// server cannot be reached, they get an error response instead of an exception.
export async function sendRequest(path: string, init: RequestInit = {}): Promise<Response> {
  try {
    return await apiFetch(path, init)
  } catch {
    return Response.json({ error: 'Could not reach GateKeep.' }, { status: 503 })
  }
}

// openSession sets up or unlocks GateKeep and keeps the new token.
export async function openSession(path: '/api/setup' | '/api/unlock', body: unknown): Promise<Response> {
  const response = await postJSON(path, body)
  if (response.ok) {
    token = ((await response.clone().json()) as { token: string }).token
  }
  return response
}

export async function getAuth(): Promise<AuthInfo> {
  const response = await apiFetch('/api/auth')
  if (!response.ok) {
    throw new Error('Could not reach GateKeep')
  }
  const auth = (await response.json()) as AuthInfo
  if (auth.state !== 'unlocked') {
    token = ''
  }
  return auth
}

export async function postJSON(path: string, body: unknown): Promise<Response> {
  return sendRequest(path, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
}

export async function errorMessage(response: Response): Promise<string> {
  try {
    const body = (await response.json()) as { error?: string }
    if (body.error) {
      return body.error
    }
  } catch {
    // The body was empty or not JSON.
  }
  return 'Request failed'
}
