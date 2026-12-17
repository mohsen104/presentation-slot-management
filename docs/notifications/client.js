// Browser ES module. Use a single instance per tab; call stop() on logout/unmount.
// onSync must refetch the authoritative inbox AND unread count. Events are hints,
// may repeat or arrive out of order, and cannot be replayed via Last-Event-ID.
export function connectNotifications({
  baseURL = "http://localhost:8000/api/v1",
  getAccessToken, // async () => current access token; refresh through your auth layer
  refreshAccessToken, // optional async () => refreshed token (single-flight in your auth layer)
  onSync, // async () => refetch list + count; must honor application logout state
  onError = console.error,
}) {
  const controller = new AbortController();
  const { signal } = controller;
  let retryMs = 3000;
  let syncing = false;
  let pending = false;
  // Coalesce bursts while preserving changes received during an in-flight refetch.
  async function sync() {
    pending = true;
    if (syncing) return;
    syncing = true;
    try {
      while (pending && !signal.aborted) {
        pending = false;
        await onSync();
      }
    } catch (error) {
      if (!signal.aborted) onError(error);
    } finally { syncing = false; }
  }
  function wait(ms) {
    return new Promise((resolve) => {
      if (signal.aborted) return resolve();
      const finish = () => { clearTimeout(timer); signal.removeEventListener("abort", finish); resolve(); };
      const timer = setTimeout(finish, ms);
      signal.addEventListener("abort", finish, { once: true });
    });
  }
  async function run() {
    let tokenOverride;
    while (!signal.aborted) {
      let reader;
      try {
        const token = tokenOverride || await getAccessToken();
        tokenOverride = undefined;
        if (!token || signal.aborted) return;
        const res = await fetch(`${baseURL}/notifications/stream`, {
          headers: { Authorization: `Bearer ${token}`, Accept: "text/event-stream" },
          cache: "no-store", signal,
        });
        if (res.status === 401) {
          if (!refreshAccessToken) { onError(new Error("Authentication required")); return; }
          tokenOverride = await refreshAccessToken();
          if (!tokenOverride) return;
          await wait(retryMs + Math.random() * 500); // bounds repeated invalid refresh responses
          continue;
        }
        if (res.status === 403 || res.status === 404) {
          onError(new Error(`Notification stream unavailable (${res.status})`)); return;
        }
        if (!res.ok || !res.body) throw new Error(`Notification stream failed (${res.status})`);
        reader = res.body.getReader();
        const decoder = new TextDecoder();
        let buffer = "";
        let event = "message";
        let data = [];
        const line = (value) => {
          if (value === "") {
            if (data.length && (event === "connected" || event.startsWith("notification."))) void sync();
            event = "message"; data = []; return;
          }
          if (value.startsWith(":")) return;
          const colon = value.indexOf(":");
          const field = colon < 0 ? value : value.slice(0, colon);
          let content = colon < 0 ? "" : value.slice(colon + 1);
          if (content.startsWith(" ")) content = content.slice(1);
          if (field === "event") event = content;
          if (field === "data") data.push(content);
          if (field === "retry" && /^\d+$/.test(content)) retryMs = Math.max(1000, Math.min(Number(content), 30000));
        };
        for (;;) {
          const { value, done } = await reader.read();
          if (done) break;
          buffer += decoder.decode(value, { stream: true });
          if (buffer.length > 65536) throw new Error("SSE frame exceeds limit");
          let boundary;
          while ((boundary = buffer.indexOf("\n")) >= 0) {
            line(buffer.slice(0, boundary).replace(/\r$/, ""));
            buffer = buffer.slice(boundary + 1);
          }
        }
      } catch (error) {
        if (!signal.aborted) onError(error);
      } finally {
        if (reader) {
          await reader.cancel().catch(() => {});
          reader.releaseLock();
        }
      }
      if (!signal.aborted) {
        // Refresh snapshots even while Redis/SSE is reconnecting.
        void sync();
        await wait(retryMs + Math.random() * 500);
      }
    }
  }
  const done = run();
  return { stop: () => controller.abort(), done };
}
