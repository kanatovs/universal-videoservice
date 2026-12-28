import { expect, test } from '@playwright/test';
import { askToJoin, expectRemoteVideo, joinCall, openAs, openMeeting, sendChat } from './meeting';

const waiting = 'Waiting for the organizer to let you in.';

test('organizer and guests hold a meeting from the first link to the end', async ({ browser }) => {
  const links = openMeeting('Acceptance call');
  const organizer = await openAs(browser, links.organizer_link);
  const guest = await openAs(browser, links.guest_link);

  await test.step('a guest waits while the organizer is not in the call', async () => {
    await askToJoin(guest, 'Alice');
    await expect(guest.getByText(waiting)).toBeVisible();
    await expect(guest.getByRole('button', { name: 'Join meeting' })).toHaveCount(0);
  });

  await test.step('the organizer joins and admits the guest', async () => {
    await joinCall(organizer);
    await organizer.getByRole('button', { name: 'Admit Alice' }).click();
    await expect(guest.getByText('The organizer let you in.')).toBeVisible();
    await joinCall(guest);
    await expectRemoteVideo(guest);
    await expectRemoteVideo(organizer);
  });

  await test.step('they exchange chat messages, and HTML stays text', async () => {
    for (const page of [organizer, guest]) await page.getByRole('button', { name: 'Chat' }).click();
    await sendChat(organizer, 'Hello, Alice');
    await expect(guest.getByText('Hello, Alice')).toBeVisible();
    const markup = '<img src="x" alt="injected">';
    await sendChat(guest, markup);
    await expect(organizer.getByText(markup)).toBeVisible();
    await expect(organizer.getByAltText('injected')).toHaveCount(0);
  });

  await test.step('an admitted guest returns after a reload without a new admission', async () => {
    await guest.reload();
    await joinCall(guest);
    await expectRemoteVideo(guest);
  });

  const lateGuest = await openAs(browser, links.guest_link);
  await test.step('the call goes on without the organizer, and a new guest waits', async () => {
    await organizer.getByRole('button', { name: 'Leave', exact: true }).click();
    await expect(organizer.getByRole('heading', { name: 'You left the meeting.' })).toBeVisible();
    await askToJoin(lateGuest, 'Bob');
    await expect(lateGuest.getByText(waiting)).toBeVisible();
    await expect(guest.getByRole('button', { name: 'Leave', exact: true })).toBeVisible();
  });

  await test.step('the organizer returns to the same meeting and rejects the new guest', async () => {
    await organizer.getByRole('button', { name: 'Join again' }).click();
    await joinCall(organizer);
    await expectRemoteVideo(organizer);
    await expectRemoteVideo(guest);
    await organizer.getByRole('button', { name: 'Reject Bob' }).click();
    await expect(lateGuest.getByText('The organizer did not let you in.')).toBeVisible();
  });

  await test.step('ending the meeting disconnects the guest and closes the invitation', async () => {
    await organizer.getByRole('button', { name: 'End meeting' }).click();
    await organizer.getByRole('button', { name: 'End for everyone' }).click();
    await expect(organizer.getByRole('heading', { name: 'Meeting ended' })).toBeVisible();
    await expect(guest.getByText('This meeting has ended.')).toBeVisible();
    const tooLate = await openAs(browser, links.guest_link);
    await askToJoin(tooLate, 'Carol');
    await expect(tooLate.getByText('This invitation is no longer valid.')).toBeVisible();
  });
});

test('an organizer link works only once', async ({ browser }) => {
  const links = openMeeting('Single use');
  const organizer = await openAs(browser, links.organizer_link);
  await expect(organizer.getByRole('button', { name: 'Join meeting' })).toBeVisible();
  expect(organizer.url()).not.toContain('ticket');
  const copy = await openAs(browser, links.organizer_link);
  await expect(copy.getByText('This link has expired or was already used.')).toBeVisible();
});
