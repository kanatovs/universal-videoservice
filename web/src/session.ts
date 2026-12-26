import { ApiError, exchangeTicket, readSession, type SessionState } from './api';

const storageKey = 'meeting-session';

export interface Session {
  token: string;
  state: SessionState;
}

export type OpenResult =
  | { status: 'open'; session: Session }
  | { status: 'closed'; reason: 'no-link' | 'expired-link' | 'expired-session' | 'ended' | 'unavailable' };

/** Reads the one-time ticket and removes it from the address bar and history entry. */
export function takeTicket(): string | null {
  const ticket = new URLSearchParams(window.location.hash.slice(1)).get('ticket');
  if (ticket !== null) {
    window.history.replaceState(null, '', window.location.pathname + window.location.search);
  }
  return ticket;
}

/** Opens a session from a new ticket, or resumes the one saved for this tab. */
export async function openSession(ticket: string | null): Promise<OpenResult> {
  if (ticket !== null) {
    forgetSession();
    try {
      const { session_token } = await exchangeTicket(ticket);
      // Saved before the next request, because the ticket cannot be used again.
      sessionStorage.setItem(storageKey, session_token);
    } catch (error) {
      const rejected = error instanceof ApiError && (error.status === 401 || error.status === 400);
      return { status: 'closed', reason: rejected ? 'expired-link' : 'unavailable' };
    }
  }
  const token = sessionStorage.getItem(storageKey);
  if (token === null) return { status: 'closed', reason: 'no-link' };
  try {
    const state = await readSession(token);
    if (state.meeting.state === 'ending' || state.meeting.state === 'ended') {
      forgetSession();
      return { status: 'closed', reason: 'ended' };
    }
    return { status: 'open', session: { token, state } };
  } catch (error) {
    if (error instanceof ApiError && error.status === 401) {
      forgetSession();
      return { status: 'closed', reason: 'expired-session' };
    }
    return { status: 'closed', reason: 'unavailable' };
  }
}

export function forgetSession() {
  sessionStorage.removeItem(storageKey);
}

/**
 * Identifies this page load to the server's one-device rule. It must stay in
 * memory: duplicated tabs copy sessionStorage and would look like the same tab.
 */
export function newAttemptId(): string {
  return Array.from(crypto.getRandomValues(new Uint8Array(16)), (byte) =>
    byte.toString(16).padStart(2, '0'),
  ).join('');
}
