import { DisconnectReason } from 'livekit-client';
import { ApiError } from './api';
import type { OpenResult } from './session';

export const closedMessages: Record<Extract<OpenResult, { status: 'closed' }>['reason'], string> = {
  'no-link': 'Open the meeting from the link in your application.',
  'expired-link': 'This link has expired or was already used. Request a new one in your application.',
  'expired-invitation': 'This invitation is no longer valid. Ask the organizer for a new one.',
  'expired-session': 'Your session has expired. Open the meeting from a new link.',
  rejected: 'The organizer did not let you in.',
  ended: 'This meeting has ended.',
  unavailable: 'The meeting service is unavailable. Check your connection and reload the page.',
};

export function joinErrorMessage(error: unknown): string {
  if (error instanceof ApiError) {
    switch (error.code) {
      case 'device_active':
        return 'You are already in this meeting in another tab or on another device. Leave it there, then join here.';
      case 'meeting_closed':
        return closedMessages.ended;
      case 'network':
        return 'No connection to the meeting service. Check your network and try again.';
    }
  }
  return 'Could not join the meeting. Try again in a moment.';
}

export function guestErrorMessage(error: unknown): string {
  if (error instanceof ApiError) {
    switch (error.code) {
      case 'invalid_request':
        return 'Enter a name of up to 100 characters.';
      case 'lobby_full':
        return 'Too many guests are waiting for this meeting. Try again later.';
      case 'rate_limited':
        return 'Too many attempts from your network. Wait a minute, then try again.';
      case 'network':
        return 'No connection to the meeting service. Check your network and try again.';
    }
  }
  return 'Could not ask to join. Try again in a moment.';
}

export function admissionErrorMessage(error: unknown): string {
  if (error instanceof ApiError && error.code === 'organizer_absent') {
    return 'You are not connected to the call yet. Wait for the connection, then try again.';
  }
  return 'Could not save the decision. Try again in a moment.';
}

export const endedMessage =
  'You ended the meeting. Nobody can join any more, and people still in the call will be disconnected.';

export function deviceErrorMessage(error: Error): string {
  switch (error.name) {
    case 'NotAllowedError':
      return 'The browser blocked the camera or microphone. Allow access in the site settings, or turn them off and continue without them.';
    case 'NotFoundError':
    case 'OverconstrainedError':
      return 'Camera or microphone not found. Turn off the missing device to continue without it.';
    case 'NotReadableError':
      return 'Another application is using the camera or microphone. Close it, or turn the device off.';
    default:
      return 'Could not start the camera or microphone. You can turn them off and continue without them.';
  }
}

export function disconnectMessage(reason?: DisconnectReason): string {
  switch (reason) {
    case DisconnectReason.CLIENT_INITIATED:
      return 'You left the meeting.';
    case DisconnectReason.DUPLICATE_IDENTITY:
      return 'The meeting was opened on another device.';
    case DisconnectReason.PARTICIPANT_REMOVED:
      return 'You were removed from the meeting.';
    case DisconnectReason.ROOM_DELETED:
    case DisconnectReason.ROOM_CLOSED:
      return 'The call was closed.';
    default:
      return 'The connection was lost.';
  }
}
