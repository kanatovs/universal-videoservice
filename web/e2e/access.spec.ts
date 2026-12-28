import { expect, test, type APIRequestContext } from '@playwright/test';
import { openMeeting } from './meeting';

// A modified client can call the API directly, so these rules are checked without the UI.

interface Credential {
  session_token: string;
  participant: { id: string };
}

async function exchange(request: APIRequestContext, url: string, data: object): Promise<Credential> {
  const response = await request.post(url, { data });
  expect(response.status()).toBe(201);
  return (await response.json()) as Credential;
}

test('a waiting guest cannot use organizer rights or enter the call', async ({ request }) => {
  const links = openMeeting('Role checks');
  const other = openMeeting('Another meeting');
  const { origin, hash } = new URL(links.guest_link);
  const secret = (fragment: string) => fragment.slice(fragment.indexOf('=') + 1);

  const guest = await exchange(request, `${origin}/v1/access/guest/exchange`, {
    invitation_token: secret(hash),
    display_name: 'Mallory',
  });
  const organizer = await exchange(request, `${origin}/v1/access/organizer/exchange`, {
    ticket: secret(new URL(links.organizer_link).hash),
  });
  const stranger = await exchange(request, `${origin}/v1/access/organizer/exchange`, {
    ticket: secret(new URL(other.organizer_link).hash),
  });
  const call = async (method: string, path: string, token: string, data?: object) => {
    const response = await request.fetch(origin + path, {
      method,
      headers: { Authorization: `Bearer ${token}` },
      data,
    });
    const body = (await response.json()) as { code?: string };
    return `${response.status()} ${body.code}`;
  };
  const meeting = `/v1/meetings/${links.meeting_id}`;
  const admit = `${meeting}/participants/${guest.participant.id}/admit`;

  await test.step('the guest', async () => {
    const token = guest.session_token;
    const attempt = { connection_attempt_id: 'a'.repeat(32) };
    expect(await call('POST', '/v1/session/media-access', token, attempt)).toMatch(/^403 /);
    expect(await call('GET', `${meeting}/waiting-participants`, token)).toMatch(/^403 /);
    expect(await call('POST', admit, token)).toMatch(/^403 /);
    expect(await call('POST', `${meeting}/end`, token)).toMatch(/^403 /);
  });

  await test.step('the organizer of another meeting', async () => {
    expect(await call('GET', `${meeting}/waiting-participants`, stranger.session_token)).toMatch(/^40[34] /);
    expect(await call('POST', admit, stranger.session_token)).toMatch(/^40[34] /);
    expect(await call('POST', `${meeting}/end`, stranger.session_token)).toMatch(/^40[34] /);
  });

  await test.step('the organizer outside the call', async () => {
    expect(await call('POST', admit, organizer.session_token)).toBe('409 organizer_absent');
  });
});
