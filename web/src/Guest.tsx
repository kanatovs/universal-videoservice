import { useEffect, useState, type FormEvent } from 'react';
import { Message } from './Message';
import { guestErrorMessage } from './messages';
import { poll } from './poll';
import { enterAsGuest, resumeSession, type OpenResult } from './session';

export function GuestEntry(props: { invitation: string; onResult: (result: OpenResult) => void }) {
  const [name, setName] = useState('');
  const [sending, setSending] = useState(false);
  const [notice, setNotice] = useState<string | null>(null);

  async function submit(event: FormEvent) {
    event.preventDefault();
    // Every accepted request adds another guest to the waiting list.
    if (sending) return;
    setSending(true);
    setNotice(null);
    try {
      props.onResult(await enterAsGuest(props.invitation, name));
    } catch (error) {
      setNotice(guestErrorMessage(error));
      setSending(false);
    }
  }

  return (
    <main className="card">
      <h1>Join the meeting</h1>
      <p>The organizer will see your name and decide whether to let you in.</p>
      {notice && (
        <p className="notice" role="alert">
          {notice}
        </p>
      )}
      <form className="guest-form" onSubmit={submit}>
        <label htmlFor="guest-name">Your name</label>
        <input
          id="guest-name"
          autoComplete="name"
          autoFocus
          maxLength={100}
          value={name}
          onChange={(event) => setName(event.target.value)}
        />
        <div className="actions">
          <button className="primary" disabled={sending || name.trim() === ''}>
            {sending ? 'Asking…' : 'Ask to join'}
          </button>
        </div>
      </form>
    </main>
  );
}

export function WaitingRoom(props: {
  token: string;
  title: string;
  onResult: (result: OpenResult) => void;
  onLeave: () => void;
}) {
  const { token, onResult } = props;
  const [offline, setOffline] = useState(false);

  useEffect(() => {
    let current = true;
    const stop = poll(async (signal) => {
      const result = await resumeSession(token, signal);
      if (!current) return false;
      if (result.status === 'closed' && result.reason === 'unavailable') {
        setOffline(true);
        throw new Error('meeting service unavailable');
      }
      setOffline(false);
      if (result.status === 'open' && result.session.state.participant.admission === 'waiting') return true;
      onResult(result);
      return false;
    });
    return () => {
      current = false;
      stop();
    };
  }, [token, onResult]);

  return (
    <Message
      title={props.title}
      text={
        offline
          ? 'No connection to the meeting service. Trying again automatically.'
          : 'Waiting for the organizer to let you in. Keep this tab open.'
      }
    >
      <button onClick={props.onLeave}>Leave</button>
    </Message>
  );
}
