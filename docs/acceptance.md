# Acceptance checklist

## Automated in the browser

The tests are in `web/e2e` and use Playwright. They run against the packaged application, so
start it first. The second command is needed once.

```powershell
docker compose --profile app up -d --build --wait
cd web
npm ci
npx playwright install --only-shell chromium
npm run test:e2e
```

Every test creates its own meeting with `admin meeting open`. The meetings stay in the local
database. CI runs the same tests on every pull request. After a failure, open the saved
trace: `npx playwright show-trace test-results/<test>/trace.zip`. It contains meeting links
and session tokens, so do not share a trace of a real meeting.

| Rule | Test |
| --- | --- |
| A guest waits until the organizer is in the call and admits them | `lifecycle.spec.ts` |
| The organizer and an admitted guest see each other's moving video | `lifecycle.spec.ts` |
| Chat works in both directions, and HTML is shown as text | `lifecycle.spec.ts` |
| An admitted guest returns after a reload without a new admission | `lifecycle.spec.ts` |
| The call goes on without the organizer, and new guests keep waiting | `lifecycle.spec.ts` |
| The organizer returns to the same meeting and can reject a guest | `lifecycle.spec.ts` |
| Ending the meeting disconnects guests and closes the invitation | `lifecycle.spec.ts` |
| An organizer link works once and leaves the address bar | `lifecycle.spec.ts` |
| A waiting guest gets no media access, guest list, admission or end rights | `access.spec.ts` |
| The organizer of another meeting has no rights here | `access.spec.ts` |
| An organizer outside the call cannot admit anyone | `access.spec.ts` |

## Limits of the automated tests

- One browser engine: headless Chromium on Linux in CI, and on Windows for local runs.
- The camera and microphone are synthetic. Sound is not checked, only video.
- All participants are on one computer, connected through loopback.

## Check by hand

Before a release, in current stable Chrome and Edge:

- [ ] A real camera and microphone: both people see and hear each other.
- [ ] Blocked permissions and a missing camera: the message is clear, and joining still works.
- [ ] Changing the camera and microphone before and during the call.
- [ ] Screen sharing: start, cancel in the browser dialog, and stop.
- [ ] A lost network connection during the call, then its return.
- [ ] Two computers in different networks. This needs the HTTPS deployment from V30.
