import { useState } from 'react';
import { endMeeting } from './api';

/** Ends the meeting for everyone. Asks once more, because this cannot be undone. */
export function EndMeeting(props: { token: string; meetingId: string; onEnded: () => void }) {
  const [step, setStep] = useState<'idle' | 'confirm' | 'sending' | 'failed'>('idle');

  async function end() {
    setStep('sending');
    try {
      await endMeeting(props.token, props.meetingId);
    } catch {
      // Repeating the request is safe, even if the first one was carried out.
      setStep('failed');
      return;
    }
    props.onEnded();
  }

  if (step === 'idle') {
    return (
      <div className="end-meeting">
        <button onClick={() => setStep('confirm')}>End meeting</button>
      </div>
    );
  }
  return (
    <div className="end-meeting" role="group" aria-label="End meeting">
      <span role="status">{step === 'failed' ? 'Could not end the meeting.' : 'This cannot be undone.'}</span>
      <button className="danger" disabled={step === 'sending'} onClick={end}>
        {step === 'failed' ? 'Try again' : 'End for everyone'}
      </button>
      <button disabled={step === 'sending'} onClick={() => setStep('idle')}>
        Cancel
      </button>
    </div>
  );
}
