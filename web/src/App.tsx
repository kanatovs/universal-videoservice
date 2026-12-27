import { PreJoin, type LocalUserChoices } from '@livekit/components-react';
import { DisconnectReason } from 'livekit-client';
import { useCallback, useEffect, useState } from 'react';
import { ApiError, requestMediaAccess, type MediaAccess } from './api';
import { EndMeeting } from './EndMeeting';
import { GuestEntry, WaitingRoom } from './Guest';
import { Lobby } from './Lobby';
import { MeetingRoom } from './MeetingRoom';
import { Message } from './Message';
import { closedMessages, deviceErrorMessage, disconnectMessage, endedMessage, joinErrorMessage } from './messages';
import { forgetSession, resumeSession, type OpenResult, type Session } from './session';

// After a reload the server may still hold this participant's previous connection.
const maxAutomaticRetries = 3;

type View =
  | { step: 'loading' }
  | { step: 'closed'; title?: string; message: string }
  | { step: 'invited'; invitation: string }
  | { step: 'waiting' }
  | { step: 'prepare'; notice?: string }
  | { step: 'joining'; choices: LocalUserChoices }
  | { step: 'call'; choices: LocalUserChoices; access: MediaAccess }
  | { step: 'left'; message: string; byUser: boolean };

interface Props {
  opening: Promise<OpenResult>;
  attemptId: string;
}

export function App({ opening, attemptId }: Props) {
  const [session, setSession] = useState<Session | null>(null);
  const [view, setView] = useState<View>({ step: 'loading' });

  const show = useCallback((result: OpenResult) => {
    switch (result.status) {
      case 'open':
        setSession(result.session);
        setView({ step: result.session.state.participant.admission === 'waiting' ? 'waiting' : 'prepare' });
        break;
      case 'invited':
        setView({ step: 'invited', invitation: result.invitation });
        break;
      case 'closed':
        setView({ step: 'closed', message: closedMessages[result.reason] });
    }
  }, []);

  useEffect(() => {
    let current = true;
    void opening.then((result) => {
      if (current) show(result);
    });
    return () => {
      current = false;
    };
  }, [opening, show]);

  function close(title: string, message: string) {
    forgetSession();
    setSession(null);
    setView({ step: 'closed', title, message });
  }
  const finish = () => close('You left the meeting', 'You can close this tab.');

  const token = session?.token;
  const lostCall = view.step === 'left' && !view.byUser;
  useEffect(() => {
    if (!lostCall || token === undefined) return;
    // The call may have closed because the organizer ended the meeting.
    let current = true;
    void resumeSession(token).then((result) => {
      if (current && result.status === 'closed' && result.reason !== 'unavailable') show(result);
    });
    return () => {
      current = false;
    };
  }, [lostCall, token, show]);

  if (view.step === 'loading') return <Message title="Opening the meeting…" />;
  if (view.step === 'invited') return <GuestEntry invitation={view.invitation} onResult={show} />;
  if (view.step === 'closed' || session === null) {
    const closed = view.step === 'closed' ? view : { title: undefined, message: '' };
    return <Message title={closed.title ?? 'Meeting unavailable'} text={closed.message} />;
  }

  const { participant, meeting } = session.state;
  const isOrganizer = participant.role === 'organizer';
  const endControl = isOrganizer && (
    <EndMeeting
      token={session.token}
      meetingId={meeting.id}
      onEnded={() => close('Meeting ended', endedMessage)}
    />
  );
  switch (view.step) {
    case 'waiting':
      return <WaitingRoom token={session.token} title={meeting.title} onResult={show} onLeave={finish} />;
    case 'prepare':
      return (
        <Prepare
          title={meeting.title}
          name={participant.display_name}
          admitted={!isOrganizer}
          notice={view.notice}
          onJoin={(choices) => setView({ step: 'joining', choices })}
        />
      );
    case 'joining':
      return (
        <Joining
          token={session.token}
          attemptId={attemptId}
          onReady={(access) => setView({ step: 'call', choices: view.choices, access })}
          onCancel={() => setView({ step: 'prepare' })}
          onFailed={(error) => {
            if (error instanceof ApiError && error.status === 401) {
              forgetSession();
              setView({ step: 'closed', message: closedMessages['expired-session'] });
            } else {
              setView({ step: 'prepare', notice: joinErrorMessage(error) });
            }
          }}
        />
      );
    case 'call':
      return (
        <MeetingRoom
          access={view.access}
          choices={view.choices}
          lobby={isOrganizer && <Lobby token={session.token} meetingId={meeting.id} />}
          controls={
            isOrganizer && (
              <>
                <span className="room-title">{meeting.title}</span>
                {endControl}
              </>
            )
          }
          onConnectionFailed={() =>
            setView({ step: 'prepare', notice: 'Could not connect to the call. Try again in a moment.' })
          }
          onDisconnected={(reason) =>
            // A failed first connection has already returned to the previous step.
            setView((now) =>
              now.step === 'call'
                ? {
                    step: 'left',
                    message: disconnectMessage(reason),
                    byUser: reason === DisconnectReason.CLIENT_INITIATED,
                  }
                : now,
            )
          }
        />
      );
    case 'left':
      return (
        <Message title={view.message} text={meeting.title}>
          <button className="primary" onClick={() => setView({ step: 'prepare' })}>
            Join again
          </button>
          <button onClick={finish}>Finish</button>
          {endControl}
        </Message>
      );
  }
}

function Prepare(props: {
  title: string;
  name: string;
  admitted: boolean;
  notice?: string;
  onJoin: (choices: LocalUserChoices) => void;
}) {
  const [deviceError, setDeviceError] = useState<string | null>(null);
  // PreJoin restarts the preview when this callback changes.
  const onDeviceError = useCallback((error: Error) => setDeviceError(deviceErrorMessage(error)), []);
  const notice = props.notice ?? deviceError;
  return (
    <main className="card" data-lk-theme="default">
      <h1>{props.title}</h1>
      <p>
        {props.admitted && 'The organizer let you in. '}You are joining as {props.name}.
      </p>
      {notice && (
        <p className="notice" role="alert">
          {notice}
        </p>
      )}
      {/* The server chooses the display name, so the name field is hidden in CSS. */}
      <PreJoin
        joinLabel="Join meeting"
        defaults={{ username: props.name }}
        onValidate={() => true}
        onError={onDeviceError}
        onSubmit={props.onJoin}
      />
    </main>
  );
}

function Joining(props: {
  token: string;
  attemptId: string;
  onReady: (access: MediaAccess) => void;
  onFailed: (error: unknown) => void;
  onCancel: () => void;
}) {
  const { token, attemptId } = props;
  const [retry, setRetry] = useState({ count: 0, delaySeconds: 0 });

  useEffect(() => {
    const controller = new AbortController();
    const timer = window.setTimeout(async () => {
      try {
        const access = await requestMediaAccess(token, attemptId, controller.signal);
        if (!controller.signal.aborted) props.onReady(access);
      } catch (error) {
        if (controller.signal.aborted) return;
        const busy = error instanceof ApiError && error.code === 'device_active';
        if (busy && retry.count < maxAutomaticRetries) {
          setRetry({ count: retry.count + 1, delaySeconds: Math.max(1, error.retryAfterSeconds) });
        } else {
          props.onFailed(error);
        }
      }
    }, retry.delaySeconds * 1000);
    return () => {
      window.clearTimeout(timer);
      controller.abort();
    };
    // Callbacks are new on every render and must not restart the request.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [token, attemptId, retry]);

  return (
    <Message
      title="Joining…"
      text={
        retry.count > 0
          ? 'You are connected in another tab, or a previous connection is still closing. Trying again automatically.'
          : undefined
      }
    >
      <button onClick={props.onCancel}>Cancel</button>
    </Message>
  );
}
