import { act, cleanup, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { ConnectionError, ConnectionState, DisconnectReason } from 'livekit-client';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import {
  ApiError,
  decideAdmission,
  endMeeting,
  exchangeInvitation,
  listWaiting,
  readSession,
  requestMediaAccess,
  type Participant,
  type SessionState,
} from './api';
import { App } from './App';
import type { OpenResult } from './session';

const room = vi.hoisted(() => ({ props: null as null | Record<string, unknown>, state: 'connected' }));

vi.mock('./api', async (original) => ({
  ...(await original<typeof import('./api')>()),
  requestMediaAccess: vi.fn(),
  exchangeInvitation: vi.fn(),
  readSession: vi.fn(),
  listWaiting: vi.fn(),
  decideAdmission: vi.fn(),
  endMeeting: vi.fn(),
}));

// jsdom has no media devices or WebRTC; real media is checked in a browser.
vi.mock('@livekit/components-react', () => ({
  PreJoin: (props: { joinLabel: string; onSubmit: (choices: object) => void }) => (
    <button onClick={() => props.onSubmit({ audioEnabled: true, audioDeviceId: 'mic', videoEnabled: false })}>
      {props.joinLabel}
    </button>
  ),
  LiveKitRoom: (props: Record<string, unknown> & { children: React.ReactNode }) => {
    room.props = props;
    return <div>{props.children}</div>;
  },
  VideoConference: () => <p>In call</p>,
  useConnectionState: () => room.state,
}));

const media = vi.mocked(requestMediaAccess);
const read = vi.mocked(readSession);
const waitingList = vi.mocked(listWaiting);
const decide = vi.mocked(decideAdmission);
const end = vi.mocked(endMeeting);
const access = { server_url: 'ws://media', token: 'join-token' };
const open: OpenResult = {
  status: 'open',
  session: {
    token: 'ses_1',
    state: {
      participant: { id: 'par_1', display_name: 'Ann', role: 'organizer', admission: 'admitted' },
      meeting: { id: 'mtg_1', title: 'Planning', state: 'created' },
    },
  },
};

function guest(admission: Participant['admission'], name = 'Bob', id = 'par_2'): Participant {
  return { id, display_name: name, role: 'participant', admission };
}

function guestState(admission: Participant['admission']): SessionState {
  return { participant: guest(admission), meeting: { id: 'mtg_1', title: 'Planning', state: 'active' } };
}

beforeEach(() => {
  for (const mock of [media, read, waitingList, decide, end, vi.mocked(exchangeInvitation)]) mock.mockReset();
  waitingList.mockResolvedValue({ participants: [] });
  room.props = null;
  room.state = ConnectionState.Connected;
});

afterEach(() => {
  cleanup();
  vi.useRealTimers();
  sessionStorage.clear();
});

async function join() {
  render(<App opening={Promise.resolve(open)} attemptId="attempt-1" />);
  await userEvent.click(await screen.findByRole('button', { name: 'Join meeting' }));
}

test('explains a closed link', async () => {
  render(<App opening={Promise.resolve({ status: 'closed', reason: 'expired-link' })} attemptId="attempt-1" />);
  expect(await screen.findByText(/already used/)).toBeTruthy();
});

test('joins with the selected devices and leaves', async () => {
  media.mockResolvedValue(access);
  await join();
  expect(await screen.findByText('In call')).toBeTruthy();
  expect(media).toHaveBeenCalledWith('ses_1', 'attempt-1', expect.any(AbortSignal));
  expect(room.props).toMatchObject({ serverUrl: 'ws://media', token: 'join-token', audio: { deviceId: 'mic' }, video: false });

  act(() => (room.props?.onDisconnected as (r: DisconnectReason) => void)(DisconnectReason.CLIENT_INITIATED));
  expect(screen.getByText('You left the meeting.')).toBeTruthy();
  sessionStorage.setItem('meeting-session', 'ses_1');
  await userEvent.click(screen.getByRole('button', { name: 'Finish' }));
  expect(sessionStorage).toHaveLength(0);
});

test('waits for the previous connection, then joins', async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  media.mockRejectedValueOnce(new ApiError(409, 'device_active', 7)).mockResolvedValueOnce(access);
  await join();
  expect(await screen.findByText(/Trying again automatically/)).toBeTruthy();
  await act(() => vi.advanceTimersByTimeAsync(5000));
  expect(media).toHaveBeenCalledTimes(1);
  await act(() => vi.advanceTimersByTimeAsync(3000));
  expect(await screen.findByText('In call')).toBeTruthy();
});

test('stops retrying while another device stays active', async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  media.mockRejectedValue(new ApiError(409, 'device_active', 1));
  await join();
  for (let i = 0; i < 6; i++) await act(() => vi.advanceTimersByTimeAsync(1100));
  expect((await screen.findByRole('alert')).textContent).toMatch(/another tab/);
  expect(media).toHaveBeenCalledTimes(4);
});

test('an expired session closes the page', async () => {
  media.mockRejectedValue(new ApiError(401, 'unauthorized'));
  await join();
  expect(await screen.findByText(/session has expired/)).toBeTruthy();
});

test('a device failure keeps the call open; a connection failure does not', async () => {
  media.mockResolvedValue(access);
  await join();
  await screen.findByText('In call');
  const report = (error: Error) => act(() => (room.props?.onError as (e: Error) => void)(error));
  report(new DOMException('denied', 'NotAllowedError'));
  expect(screen.getByRole('alert').textContent).toMatch(/blocked/);
  expect(screen.getByText('In call')).toBeTruthy();
  report(ConnectionError.serverUnreachable('offline'));
  expect(screen.getByRole('alert').textContent).toMatch(/Could not connect/);
});

const waiting: OpenResult = { status: 'open', session: { token: 'ses_2', state: guestState('waiting') } };

test('a guest gives a name, waits, and may join after admission', async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  vi.mocked(exchangeInvitation).mockResolvedValue({ session_token: 'ses_2' });
  read.mockResolvedValue(guestState('waiting'));
  render(<App opening={Promise.resolve({ status: 'invited', invitation: 'inv' })} attemptId="attempt-1" />);
  const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
  await user.type(await screen.findByLabelText('Your name'), 'Bob');
  await user.click(screen.getByRole('button', { name: 'Ask to join' }));
  expect(await screen.findByText(/Waiting for the organizer/)).toBeTruthy();
  expect(exchangeInvitation).toHaveBeenCalledWith('inv', 'Bob');
  expect(media).not.toHaveBeenCalled();

  read.mockResolvedValue(guestState('admitted'));
  await act(() => vi.advanceTimersByTimeAsync(2100));
  expect(await screen.findByText(/let you in/)).toBeTruthy();
  const reads = read.mock.calls.length;
  await act(() => vi.advanceTimersByTimeAsync(10_000));
  expect(read).toHaveBeenCalledTimes(reads);
});

test('a guest can correct a failed request', async () => {
  vi.mocked(exchangeInvitation).mockRejectedValue(new ApiError(409, 'lobby_full'));
  render(<App opening={Promise.resolve({ status: 'invited', invitation: 'inv' })} attemptId="attempt-1" />);
  await userEvent.type(await screen.findByLabelText('Your name'), 'Bob');
  await userEvent.click(screen.getByRole('button', { name: 'Ask to join' }));
  expect((await screen.findByRole('alert')).textContent).toMatch(/Too many guests/);
  expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Ask to join' }).disabled).toBe(false);
});

test('waiting survives an outage with growing delays and ends on rejection', async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  read.mockRejectedValue(new ApiError(0, 'network'));
  render(<App opening={Promise.resolve(waiting)} attemptId="attempt-1" />);
  expect(await screen.findByText(/No connection/)).toBeTruthy();
  // Requests at 0, 4, 12, 28 and 58 seconds instead of every two.
  await act(() => vi.advanceTimersByTimeAsync(57_000));
  expect(read).toHaveBeenCalledTimes(4);
  read.mockResolvedValue(guestState('rejected'));
  await act(() => vi.advanceTimersByTimeAsync(2_000));
  expect(await screen.findByText(/did not let you in/)).toBeTruthy();
});

test('leaving the waiting room stops polling', async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  read.mockResolvedValue(guestState('waiting'));
  render(<App opening={Promise.resolve(waiting)} attemptId="attempt-1" />);
  await userEvent
    .setup({ advanceTimers: vi.advanceTimersByTime })
    .click(await screen.findByRole('button', { name: 'Leave' }));
  const reads = read.mock.calls.length;
  await act(() => vi.advanceTimersByTimeAsync(10_000));
  expect(read).toHaveBeenCalledTimes(reads);
  expect(screen.getByText('You can close this tab.')).toBeTruthy();
});

test('the organizer admits and rejects waiting guests during the call', async () => {
  media.mockResolvedValue(access);
  waitingList.mockResolvedValue({ participants: [guest('waiting'), guest('waiting', 'Eve', 'par_3')] });
  await join();
  expect(await screen.findByText('Waiting to join: 2')).toBeTruthy();

  decide.mockRejectedValueOnce(new ApiError(409, 'organizer_absent'));
  await userEvent.click(screen.getByRole('button', { name: 'Admit Bob' }));
  expect((await screen.findByRole('alert')).textContent).toMatch(/not connected/);
  expect(screen.getByText('Bob')).toBeTruthy();

  decide.mockResolvedValue(guest('admitted'));
  await userEvent.click(screen.getByRole('button', { name: 'Admit Bob' }));
  expect(decide).toHaveBeenLastCalledWith('ses_1', 'mtg_1', 'par_2', 'admit');
  expect(await screen.findByText('Waiting to join: 1')).toBeTruthy();

  decide.mockRejectedValueOnce(new ApiError(409, 'admission_conflict'));
  await userEvent.click(screen.getByRole('button', { name: 'Reject Eve' }));
  expect(decide).toHaveBeenLastCalledWith('ses_1', 'mtg_1', 'par_3', 'reject');
  expect(screen.queryByText('Eve')).toBeNull();
});

test.each([
  [ConnectionState.Connecting, false],
  [ConnectionState.Reconnecting, true],
])('while the organizer is %s, waiting guests are shown: %s', async (state, shown) => {
  room.state = state;
  media.mockResolvedValue(access);
  waitingList.mockResolvedValue({ participants: [guest('waiting')] });
  await join();
  await screen.findByText('In call');
  await act(async () => {});
  expect(screen.queryByRole('button', { name: 'Admit Bob' }) !== null).toBe(shown);
});

test('a guest in the call does not ask for the waiting list', async () => {
  media.mockResolvedValue(access);
  render(
    <App
      opening={Promise.resolve({ status: 'open', session: { token: 'ses_2', state: guestState('admitted') } })}
      attemptId="attempt-1"
    />,
  );
  await userEvent.click(await screen.findByRole('button', { name: 'Join meeting' }));
  await screen.findByText('In call');
  expect(waitingList).not.toHaveBeenCalled();
});

test('the organizer confirms before ending the meeting and can repeat a failed request', async () => {
  media.mockResolvedValue(access);
  await join();
  await userEvent.click(await screen.findByRole('button', { name: 'End meeting' }));
  await userEvent.click(screen.getByRole('button', { name: 'Cancel' }));
  expect(end).not.toHaveBeenCalled();

  sessionStorage.setItem('meeting-session', 'ses_1');
  end.mockRejectedValueOnce(new ApiError(0, 'network'));
  await userEvent.click(screen.getByRole('button', { name: 'End meeting' }));
  await userEvent.click(screen.getByRole('button', { name: 'End for everyone' }));
  expect(await screen.findByText(/Could not end/)).toBeTruthy();
  expect(screen.getByText('In call')).toBeTruthy();

  end.mockResolvedValueOnce({ id: 'mtg_1', title: 'Planning', state: 'ending' });
  await userEvent.click(screen.getByRole('button', { name: 'Try again' }));
  expect(await screen.findByText(/You ended the meeting/)).toBeTruthy();
  expect(end).toHaveBeenLastCalledWith('ses_1', 'mtg_1');
  expect(sessionStorage).toHaveLength(0);
});

test.each([
  ['ending', /This meeting has ended/],
  ['active', /The call was closed/],
] as const)('a guest whose call closed learns that the meeting is %s', async (state, message) => {
  media.mockResolvedValue(access);
  const admitted = guestState('admitted');
  read.mockResolvedValue({ ...admitted, meeting: { ...admitted.meeting, state } });
  render(
    <App
      opening={Promise.resolve({ status: 'open', session: { token: 'ses_2', state: admitted } })}
      attemptId="attempt-1"
    />,
  );
  await userEvent.click(await screen.findByRole('button', { name: 'Join meeting' }));
  await screen.findByText('In call');
  expect(screen.queryByRole('button', { name: 'End meeting' })).toBeNull();
  act(() => (room.props?.onDisconnected as (r: DisconnectReason) => void)(DisconnectReason.ROOM_DELETED));
  expect(await screen.findByText(message)).toBeTruthy();
  expect(read).toHaveBeenCalledTimes(1);
});
