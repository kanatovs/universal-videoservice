import { PreJoin, type LocalUserChoices } from '@livekit/components-react';
import { useCallback, useEffect, useState } from 'react';
import { ApiError, requestMediaAccess, type MediaAccess } from './api';
import { MeetingRoom } from './MeetingRoom';
import { closedMessages, deviceErrorMessage, disconnectMessage, joinErrorMessage } from './messages';
import { forgetSession, type OpenResult, type Session } from './session';

// After a reload the server may still hold this participant's previous connection.
const maxAutomaticRetries = 3;

type View =
  | { step: 'loading' }
  | { step: 'closed'; message: string }
  | { step: 'prepare'; notice?: string }
  | { step: 'joining'; choices: LocalUserChoices }
  | { step: 'call'; choices: LocalUserChoices; access: MediaAccess }
  | { step: 'left'; message: string };

interface Props {
  opening: Promise<OpenResult>;
  attemptId: string;
}

export function App({ opening, attemptId }: Props) {
  const [session, setSession] = useState<Session | null>(null);
  const [view, setView] = useState<View>({ step: 'loading' });

  useEffect(() => {
    let current = true;
    void opening.then((result) => {
      if (!current) return;
      if (result.status === 'open') {
        setSession(result.session);
        setView({ step: 'prepare' });
      } else {
        setView({ step: 'closed', message: closedMessages[result.reason] });
      }
    });
    return () => {
      current = false;
    };
  }, [opening]);

  if (view.step === 'loading') return <Message title="Opening the meeting…" />;
  if (view.step === 'closed' || session === null) {
    return <Message title="Meeting unavailable" text={view.step === 'closed' ? view.message : ''} />;
  }

  const { participant, meeting } = session.state;
  switch (view.step) {
    case 'prepare':
      return (
        <Prepare
          title={meeting.title}
          name={participant.display_name}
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
          onConnectionFailed={() =>
            setView({ step: 'prepare', notice: 'Could not connect to the call. Try again in a moment.' })
          }
          onDisconnected={(reason) =>
            // A failed first connection has already returned to the previous step.
            setView((now) => (now.step === 'call' ? { step: 'left', message: disconnectMessage(reason) } : now))
          }
        />
      );
    case 'left':
      return (
        <Message title={view.message} text={meeting.title}>
          <button className="primary" onClick={() => setView({ step: 'prepare' })}>
            Join again
          </button>
          <button
            onClick={() => {
              forgetSession();
              setSession(null);
              setView({ step: 'closed', message: 'You can close this tab.' });
            }}
          >
            Finish
          </button>
        </Message>
      );
  }
}

function Prepare(props: {
  title: string;
  name: string;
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
      <p>You are joining as {props.name}.</p>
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

function Message(props: { title: string; text?: string; children?: React.ReactNode }) {
  return (
    <main className="card" aria-live="polite">
      <h1>{props.title}</h1>
      {props.text && <p>{props.text}</p>}
      {props.children && <div className="actions">{props.children}</div>}
    </main>
  );
}
