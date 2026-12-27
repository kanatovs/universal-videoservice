import { beforeEach, expect, test, vi } from 'vitest';
import { enterAsGuest, newAttemptId, openSession, takeLink } from './session';

function reply(status: number, body: unknown, headers?: HeadersInit) {
  return new Response(JSON.stringify(body), { status, headers });
}

const state = {
  participant: { id: 'par_1', display_name: 'Ann', role: 'organizer', admission: 'admitted' },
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
  expect(takeLink()).toEqual({ kind: 'ticket', secret: 'secret.value' });
  expect(window.location.href).not.toContain('secret');
  expect(takeLink()).toBeNull();
});

test('exchanges a ticket and keeps the session for this tab only', async () => {
  fetchMock
    .mockResolvedValueOnce(reply(201, { session_token: 'ses_new' }))
    .mockResolvedValueOnce(reply(200, state));
  expect(await openSession({ kind: 'ticket', secret: 'ticket' })).toEqual({ status: 'open', session: { token: 'ses_new', state } });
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
  expect(await openSession({ kind: 'ticket', secret: 'used' })).toEqual({ status: 'closed', reason: 'expired-link' });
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

test('an invitation survives a reload until it becomes a session', async () => {
  window.history.replaceState(null, '', '/#invitation=inv.secret');
  sessionStorage.setItem('meeting-session', 'ses_old');
  const invited = { status: 'invited', invitation: 'inv.secret' };
  expect(await openSession(takeLink())).toEqual(invited);
  expect(window.location.href).not.toContain('secret');
  expect(await openSession(takeLink())).toEqual(invited);
  expect(fetchMock).not.toHaveBeenCalled();

  const waiting = { ...state, participant: { ...state.participant, role: 'participant', admission: 'waiting' } };
  fetchMock
    .mockResolvedValueOnce(reply(201, { session_token: 'ses_guest' }))
    .mockImplementation(async () => reply(200, waiting));
  const open = { status: 'open', session: { token: 'ses_guest', state: waiting } };
  expect(await enterAsGuest('inv.secret', 'Bob')).toEqual(open);
  expect(fetchMock.mock.calls[0]?.[0]).toBe('/v1/access/guest/exchange');
  expect(fetchMock.mock.calls[0]?.[1]?.body).toBe('{"invitation_token":"inv.secret","display_name":"Bob"}');
  expect(await openSession(null)).toEqual(open);
  expect(sessionStorage).toHaveLength(1);
});

test('keeps an invitation that can be tried again, forgets one that cannot', async () => {
  await openSession({ kind: 'invitation', secret: 'inv' });
  fetchMock.mockResolvedValueOnce(reply(409, { code: 'lobby_full' }));
  await expect(enterAsGuest('inv', 'Bob')).rejects.toMatchObject({ code: 'lobby_full' });
  expect((await openSession(null)).status).toBe('invited');
  fetchMock.mockResolvedValueOnce(reply(401, { code: 'unauthorized' }));
  expect(await enterAsGuest('inv', 'Bob')).toEqual({ status: 'closed', reason: 'expired-invitation' });
  expect(sessionStorage).toHaveLength(0);
});

test('forgets the session of a rejected guest', async () => {
  sessionStorage.setItem('meeting-session', 'ses_1');
  fetchMock.mockResolvedValueOnce(
    reply(200, { ...state, participant: { ...state.participant, admission: 'rejected' } }),
  );
  expect(await openSession(null)).toEqual({ status: 'closed', reason: 'rejected' });
  expect(sessionStorage).toHaveLength(0);
});

test('attempt identifiers match the server format and are not stored', () => {
  const first = newAttemptId();
  expect(first).toMatch(/^[0-9a-f]{32}$/);
  expect(newAttemptId()).not.toBe(first);
  expect(sessionStorage).toHaveLength(0);
});
