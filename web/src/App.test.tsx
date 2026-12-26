import { act, cleanup, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { ConnectionError, DisconnectReason } from 'livekit-client';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { ApiError, requestMediaAccess } from './api';
import { App } from './App';
import type { OpenResult } from './session';

const room = vi.hoisted(() => ({ props: null as null | Record<string, unknown> }));

vi.mock('./api', async (original) => ({
  ...(await original<typeof import('./api')>()),
  requestMediaAccess: vi.fn(),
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
}));

const media = vi.mocked(requestMediaAccess);
const access = { server_url: 'ws://media', token: 'join-token' };
const open: OpenResult = {
  status: 'open',
  session: {
    token: 'ses_1',
    state: {
      participant: { id: 'par_1', display_name: 'Ann', role: 'organizer' },
      meeting: { id: 'mtg_1', title: 'Planning', state: 'created' },
    },
  },
};

beforeEach(() => {
  media.mockReset();
  room.props = null;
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
