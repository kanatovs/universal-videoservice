import {
  LiveKitRoom,
  VideoConference,
  type LocalUserChoices,
} from '@livekit/components-react';
import { ConnectionError, type DisconnectReason } from 'livekit-client';
import { useCallback, useState } from 'react';
import type { MediaAccess } from './api';
import { deviceErrorMessage } from './messages';

interface Props {
  access: MediaAccess;
  choices: LocalUserChoices;
  onConnectionFailed: () => void;
  onDisconnected: (reason?: DisconnectReason) => void;
}

export function MeetingRoom({ access, choices, onConnectionFailed, onDisconnected }: Props) {
  const [deviceError, setDeviceError] = useState<string | null>(null);
  // Fixed for this connection: new objects would make LiveKit reconfigure devices.
  const [media] = useState(() => ({
    audio: choices.audioEnabled ? { deviceId: choices.audioDeviceId } : false,
    video: choices.videoEnabled ? { deviceId: choices.videoDeviceId } : false,
  }));
  // LiveKitRoom reconnects its effects when this callback changes.
  const onError = useCallback(
    (error: Error) => {
      // It reports connection and local device failures the same way.
      if (error instanceof ConnectionError) onConnectionFailed();
      else setDeviceError(deviceErrorMessage(error));
    },
    [onConnectionFailed],
  );
  return (
    <LiveKitRoom
      className="room"
      data-lk-theme="default"
      serverUrl={access.server_url}
      token={access.token}
      audio={media.audio}
      video={media.video}
      onDisconnected={onDisconnected}
      onError={onError}
    >
      {deviceError && (
        <div className="notice" role="alert">
          {deviceError} <button onClick={() => setDeviceError(null)}>Dismiss</button>
        </div>
      )}
      {/* Includes remote audio playback, chat and screen sharing. */}
      <VideoConference />
    </LiveKitRoom>
  );
}
