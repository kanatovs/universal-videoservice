import '@livekit/components-styles';
import { createRoot } from 'react-dom/client';
import { App } from './App';
import { hasLink, newAttemptId, openSession, takeLink } from './session';
import './styles.css';

// Started once per page load, outside React: a ticket can be exchanged only once.
const opening = openSession(takeLink());

// A link pasted into an open tab changes only the fragment, which loads nothing.
window.addEventListener('hashchange', () => {
  if (hasLink()) window.location.reload();
});

createRoot(document.getElementById('root')!).render(
  <App opening={opening} attemptId={newAttemptId()} />,
);
