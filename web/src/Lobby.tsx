import { useEffect, useRef, useState } from 'react';
import { ApiError, decideAdmission, listWaiting, type Participant } from './api';
import { admissionErrorMessage } from './messages';
import { poll } from './poll';

/** The organizer's list of waiting guests. Renders nothing while nobody waits. */
export function Lobby({ token, meetingId }: { token: string; meetingId: string }) {
  const [guests, setGuests] = useState<Participant[]>([]);
  const [pending, setPending] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  // A list requested before a decision may arrive after it.
  const decided = useRef(new Set<string>());

  useEffect(() => {
    let current = true;
    const stop = poll(async (signal) => {
      try {
        const { participants } = await listWaiting(token, meetingId, signal);
        if (current) setGuests(participants.filter((guest) => !decided.current.has(guest.id)));
        return true;
      } catch (error) {
        // An expired session or a closed meeting cannot recover; outages can.
        if (!(error instanceof ApiError) || ![401, 403, 404, 409].includes(error.status)) throw error;
        if (current) setGuests([]);
        return false;
      }
    });
    return () => {
      current = false;
      stop();
    };
  }, [token, meetingId]);

  async function decide(guest: Participant, decision: 'admit' | 'reject') {
    setPending(guest.id);
    setNotice(null);
    try {
      await decideAdmission(token, meetingId, guest.id, decision);
    } catch (error) {
      // Already decided elsewhere, or the guest's session has expired.
      const gone = error instanceof ApiError && (error.code === 'admission_conflict' || error.status === 404);
      if (!gone) {
        setNotice(admissionErrorMessage(error));
        setPending(null);
        return;
      }
    }
    decided.current.add(guest.id);
    setGuests((now) => now.filter(({ id }) => id !== guest.id));
    setPending(null);
  }

  if (guests.length === 0) return null;
  return (
    <section className="lobby" aria-label="Waiting guests">
      <h2 role="status">Waiting to join: {guests.length}</h2>
      {notice && (
        <p className="notice" role="alert">
          {notice}
        </p>
      )}
      <ul>
        {guests.map((guest) => (
          <li key={guest.id}>
            <span>{guest.display_name}</span>
            <button
              className="primary"
              aria-label={`Admit ${guest.display_name}`}
              disabled={pending !== null}
              onClick={() => decide(guest, 'admit')}
            >
              Admit
            </button>
            <button
              aria-label={`Reject ${guest.display_name}`}
              disabled={pending !== null}
              onClick={() => decide(guest, 'reject')}
            >
              Reject
            </button>
          </li>
        ))}
      </ul>
    </section>
  );
}
