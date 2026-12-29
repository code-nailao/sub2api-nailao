// The new Main tab owns all authorizations. Only a random, single-use ID is
// written to its session storage. The actual choices stay in memory.
const ticket = "sources:canvas:launch";
const channelFor = id => new BroadcastChannel(ticket + ":" + id);

export function launchCanvasTab(url, userId, choices) {
  let tab, channel, timer;
  function cancel() {
    clearTimeout(timer);
    channel?.close();
    channel = null;
  }
  try {
    const id = crypto.randomUUID();
    channel = channelFor(id);
    // Reserve the tab synchronously during the trusted button click.
    tab = window.open("about:blank", "_blank");
    if (!tab) { cancel(); return null; }
    tab.opener = null;
    tab.sessionStorage.setItem(ticket, id);
    channel.onmessage = ({ origin, data }) => {
      if (!channel || origin !== location.origin || data?.userId !== userId || !data.claim) return;
      try {
        if (!tab.closed && tab.location.href === url) {
          // Address exactly one receiver, even if the user duplicated the tab.
          channel.postMessage({ claim: data.claim, choices });
        }
      } catch {
        // The destination navigated away before claiming this selection.
      } finally {
        cancel();
      }
    };
    timer = setTimeout(cancel, 60000);
    tab.location.replace(url);
    return { tab, cancel };
  } catch {
    cancel();
    tab?.close();
    return null;
  }
}

// Consume the ticket once. A disconnected opener or a stale catalog sends
// the user back to the picker, never to an automatic key-creation retry.
export async function takeCanvasLaunch(userId) {
  let id, channel;
  try {
    if (window.parent === window || window.parent.location?.search !== "?studio_view=standalone") return null;
    id = sessionStorage.getItem(ticket);
    if (!id) return null;
    sessionStorage.removeItem(ticket);
    if (!/^[0-9a-f-]{36}$/.test(id)) return [];
    channel = channelFor(id);
    const claim = crypto.randomUUID();
    return await new Promise(resolve => {
      const timer = setTimeout(() => resolve([]), 3500);
      channel.onmessage = ({ origin, data }) => {
        if (origin !== location.origin || data?.claim !== claim || !Array.isArray(data.choices)) return;
        clearTimeout(timer);
        resolve(data.choices);
      };
      channel.postMessage({ userId, claim });
    });
  } catch {
    return id ? [] : null;
  } finally {
    channel?.close();
  }
}
