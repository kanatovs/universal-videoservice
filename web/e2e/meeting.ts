import { execFileSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import { expect, type Browser, type Page } from '@playwright/test';

export interface MeetingLinks {
  meeting_id: string;
  organizer_link: string;
  guest_link: string;
}

/** Creates a meeting in the running packaged application. */
export function openMeeting(title: string): MeetingLinks {
  const output = execFileSync(
    'docker',
    ['compose', '--profile', 'app', 'exec', '-T', 'server', 'admin', 'meeting', 'open', '--title', title],
    { cwd: fileURLToPath(new URL('../..', import.meta.url)), encoding: 'utf8' },
  );
  return JSON.parse(output) as MeetingLinks;
}

/** Opens a link as another person: a separate browser profile with its own storage. */
export async function openAs(browser: Browser, link: string): Promise<Page> {
  const context = await browser.newContext();
  const page = await context.newPage();
  await page.goto(link);
  return page;
}

export async function askToJoin(page: Page, name: string) {
  await page.getByLabel('Your name').fill(name);
  await page.getByRole('button', { name: 'Ask to join' }).click();
}

export async function joinCall(page: Page) {
  await page.getByRole('button', { name: 'Join meeting' }).click();
}

/** Passes only while video from another person keeps moving. */
export async function expectRemoteVideo(page: Page) {
  const video = page.locator('.lk-participant-tile[data-lk-local-participant="false"] video').first();
  await expect(video).toBeVisible();
  const position = () => video.evaluate((element: HTMLVideoElement) => element.currentTime);
  const before = await position();
  await expect.poll(position).toBeGreaterThan(before);
}

export async function sendChat(page: Page, text: string) {
  await page.getByPlaceholder('Enter a message...').fill(text);
  await page.getByRole('button', { name: 'Send' }).click();
}
