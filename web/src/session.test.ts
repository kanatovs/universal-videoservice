import { beforeEach, expect, test, vi } from 'vitest';
import { newAttemptId, openSession, takeTicket } from './session';

function reply(status: number, body: unknown, headers?: HeadersInit) {
  return new Response(JSON.stringify(body), { status, headers });
}

const state = {
  participant: { id: 'par_1', display_name: 'Ann', role: 'organizer' },
  meeting: { id: 'mtg_1', title: 'Planning', state: 'created' },
};

let fetchMock: ReturnType<typeof vi.fn<typeof fetch>>;

beforeEach(() => {
  sessionStorage.clear();
  localStorage.clear();
  fetchMock = vi.fn<typeof fetch>();
  vi.stubGlobal('fetch', fetchMock);
});

test('takes the ticket and removes it from the address', () => {
  window.history.replaceState(null, '', '/#ticket=secret.value');
  expect(takeTicket()).toBe('secret.value');
  expect(window.location.href).not.toContain('secret');
  expect(takeTicket()).toBeNull();
});

test('exchanges a ticket and keeps the session for this tab only', async () => {
  fetchMock
    .mockResolvedValueOnce(reply(201, { session_token: 'ses_new' }))
    .mockResolvedValueOnce(reply(200, state));
  expect(await openSession('ticket')).toEqual({ status: 'open', session: { token: 'ses_new', state } });
  expect(fetchMock.mock.calls[0]?.[0]).toBe('/v1/access/organizer/exchange');
  expect(fetchMock.mock.calls[0]?.[1]?.body).toBe('{"ticket":"ticket"}');
  expect(sessionStorage.getItem('meeting-session')).toBe('ses_new');
  expect(localStorage).toHaveLength(0);

  fetchMock.mockResolvedValueOnce(reply(200, state));
  expect((await openSession(null)).status).toBe('open');
});

test('a rejected ticket never falls back to an older session', async () => {
  sessionStorage.setItem('meeting-session', 'ses_old');
  fetchMock.mockResolvedValueOnce(reply(401, { code: 'unauthorized' }));
  expect(await openSession('used')).toEqual({ status: 'closed', reason: 'expired-link' });
  expect(sessionStorage).toHaveLength(0);
});

test('removes an expired session but keeps it during an outage', async () => {
  sessionStorage.setItem('meeting-session', 'ses_1');
  fetchMock.mockRejectedValueOnce(new TypeError('offline'));
  expect(await openSession(null)).toEqual({ status: 'closed', reason: 'unavailable' });
  expect(sessionStorage.getItem('meeting-session')).toBe('ses_1');
  fetchMock.mockResolvedValueOnce(reply(401, { code: 'unauthorized' }));
  expect(await openSession(null)).toEqual({ status: 'closed', reason: 'expired-session' });
  expect(sessionStorage).toHaveLength(0);
});

test('does not open an ended meeting', async () => {
  sessionStorage.setItem('meeting-session', 'ses_1');
  fetchMock.mockResolvedValueOnce(reply(200, { ...state, meeting: { ...state.meeting, state: 'ended' } }));
  expect(await openSession(null)).toEqual({ status: 'closed', reason: 'ended' });
});

test('attempt identifiers match the server format and are not stored', () => {
  const first = newAttemptId();
  expect(first).toMatch(/^[0-9a-f]{32}$/);
  expect(newAttemptId()).not.toBe(first);
  expect(sessionStorage).toHaveLength(0);
});
