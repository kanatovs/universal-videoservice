import '@livekit/components-styles';
import { createRoot } from 'react-dom/client';
import { App } from './App';
import { newAttemptId, openSession, takeTicket } from './session';
import './styles.css';

// Started once per page load, outside React: a ticket can be exchanged only once.
const opening = openSession(takeTicket());

createRoot(document.getElementById('root')!).render(
  <App opening={opening} attemptId={newAttemptId()} />,
);
