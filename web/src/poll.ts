const intervalMs = 2_000;
const maxDelayMs = 30_000;
const requestTimeoutMs = 10_000;

/**
 * Runs a request now and then about every two seconds, never two at once.
 * The task returns false to stop. When it throws, the delay doubles up to 30 seconds.
 * The returned function stops polling and aborts the current request.
 */
export function poll(task: (signal: AbortSignal) => Promise<boolean>): () => void {
  let stopped = false;
  let delay = intervalMs;
  let timer = 0;
  let controller: AbortController;

  async function run() {
    controller = new AbortController();
    const timeout = window.setTimeout(() => controller.abort(), requestTimeoutMs);
    try {
      if (!(await task(controller.signal))) stopped = true;
      delay = intervalMs;
    } catch {
      delay = Math.min(delay * 2, maxDelayMs);
    } finally {
      window.clearTimeout(timeout);
    }
    if (!stopped) timer = window.setTimeout(run, delay);
  }

  void run();
  return () => {
    stopped = true;
    window.clearTimeout(timer);
    controller.abort();
  };
}
