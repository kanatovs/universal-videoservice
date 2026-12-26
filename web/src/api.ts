export type MeetingState = 'created' | 'active' | 'ending' | 'ended';

export interface Participant {
  id: string;
  display_name: string;
  role: 'organizer' | 'participant';
}

export interface SessionState {
  participant: Participant;
  meeting: { id: string; title: string; state: MeetingState };
}

export interface MediaAccess {
  server_url: string;
  token: string;
}

export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    readonly retryAfterSeconds = 0,
  ) {
    super(`API request failed: ${code}`);
    this.name = 'ApiError';
  }
}

async function request<T>(path: string, init: RequestInit): Promise<T> {
  let response: Response;
  try {
    response = await fetch(path, { ...init, cache: 'no-store', credentials: 'omit' });
  } catch (error) {
    if (init.signal?.aborted) throw error;
    throw new ApiError(0, 'network');
  }
  const body: unknown = await response.json().catch(() => null);
  if (!response.ok) {
    const code = (body as { code?: unknown } | null)?.code;
    const retryAfter = Number(response.headers.get('Retry-After'));
    throw new ApiError(
      response.status,
      typeof code === 'string' ? code : 'unknown',
      Number.isFinite(retryAfter) ? retryAfter : 0,
    );
  }
  if (body === null) throw new ApiError(response.status, 'unknown');
  return body as T;
}

function post(body: unknown, token?: string, signal?: AbortSignal): RequestInit {
  return {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      ...(token ? { Authorization: `Bearer ${token}` } : {}),
    },
    body: JSON.stringify(body),
    signal,
  };
}

export function exchangeTicket(ticket: string) {
  return request<{ session_token: string }>('/v1/access/organizer/exchange', post({ ticket }));
}

export function readSession(token: string) {
  return request<SessionState>('/v1/session', { headers: { Authorization: `Bearer ${token}` } });
}

export function requestMediaAccess(token: string, attemptId: string, signal?: AbortSignal) {
  return request<MediaAccess>(
    '/v1/session/media-access',
    post({ connection_attempt_id: attemptId }, token, signal),
  );
}
