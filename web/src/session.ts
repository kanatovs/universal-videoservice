import { ApiError, exchangeInvitation, exchangeTicket, readSession, type SessionState } from './api';

const sessionKey = 'meeting-session';
const invitationKey = 'meeting-invitation';

export interface Session {
  token: string;
  state: SessionState;
}

/** A one-time organizer ticket or a shared guest invitation. */
export interface Link {
  kind: 'ticket' | 'invitation';
  secret: string;
}

export type OpenResult =
  | { status: 'open'; session: Session }
  | { status: 'invited'; invitation: string }
  | {
      status: 'closed';
      reason:
        | 'no-link'
        | 'expired-link'
        | 'expired-invitation'
        | 'expired-session'
        | 'rejected'
        | 'ended'
        | 'unavailable';
    };

function readLink(): Link | null {
  const fragment = new URLSearchParams(window.location.hash.slice(1));
  for (const kind of ['ticket', 'invitation'] as const) {
    const secret = fragment.get(kind);
    if (secret !== null) return { kind, secret };
  }
  return null;
}

export function hasLink(): boolean {
  return readLink() !== null;
}

/** Reads the link's secret and removes it from the address bar and history entry. */
export function takeLink(): Link | null {
  const link = readLink();
  if (link !== null) {
    window.history.replaceState(null, '', window.location.pathname + window.location.search);
  }
  return link;
}

/** Opens a new link, or resumes what this tab was doing before a reload. */
export async function openSession(link: Link | null): Promise<OpenResult> {
  if (link !== null) forgetSession();
  if (link?.kind === 'invitation') {
    sessionStorage.setItem(invitationKey, link.secret);
  } else if (link?.kind === 'ticket') {
    try {
      const { session_token } = await exchangeTicket(link.secret);
      // Saved before the next request, because the ticket cannot be used again.
      sessionStorage.setItem(sessionKey, session_token);
    } catch (error) {
      const rejected = error instanceof ApiError && (error.status === 401 || error.status === 400);
      return { status: 'closed', reason: rejected ? 'expired-link' : 'unavailable' };
    }
  }
  const token = sessionStorage.getItem(sessionKey);
  if (token !== null) return resumeSession(token);
  const invitation = sessionStorage.getItem(invitationKey);
  if (invitation !== null) return { status: 'invited', invitation };
  return { status: 'closed', reason: 'no-link' };
}

/** Joins the waiting list. Throws when the guest may correct the name or try again. */
export async function enterAsGuest(invitation: string, displayName: string): Promise<OpenResult> {
  let token: string;
  try {
    token = (await exchangeInvitation(invitation, displayName)).session_token;
  } catch (error) {
    const code = error instanceof ApiError ? error.code : '';
    if (code !== 'unauthorized' && code !== 'meeting_closed') throw error;
    forgetSession();
    return { status: 'closed', reason: code === 'unauthorized' ? 'expired-invitation' : 'ended' };
  }
  // The session replaces the invitation, so a reload does not add a second guest.
  forgetSession();
  sessionStorage.setItem(sessionKey, token);
  return resumeSession(token);
}

/** Reads the current state and forgets a session that can no longer be used. */
export async function resumeSession(token: string, signal?: AbortSignal): Promise<OpenResult> {
  let state: SessionState;
  try {
    state = await readSession(token, signal);
  } catch (error) {
    if (error instanceof ApiError && error.status === 401) {
      forgetSession();
      return { status: 'closed', reason: 'expired-session' };
    }
    return { status: 'closed', reason: 'unavailable' };
  }
  const ended = state.meeting.state === 'ending' || state.meeting.state === 'ended';
  if (ended || state.participant.admission === 'rejected') {
    forgetSession();
    return { status: 'closed', reason: ended ? 'ended' : 'rejected' };
  }
  return { status: 'open', session: { token, state } };
}

export function forgetSession() {
  sessionStorage.removeItem(sessionKey);
  sessionStorage.removeItem(invitationKey);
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
