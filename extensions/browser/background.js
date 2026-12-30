// TenRein MV3 Background Service Worker
// Polls matching AI tabs and heartbeats them to the local TenRein node bridge.

const MATCH_URLS = [
  "https://chatgpt.com/*",
  "https://claude.ai/*",
  "https://gemini.google.com/*",
  "https://chat.deepseek.com/*",
];

async function getConfig() {
  const cfg = await chrome.storage.local.get(["bridgeUrl", "token"]);
  return {
    bridgeUrl: (cfg.bridgeUrl || "http://127.0.0.1:7437").replace(/\/+$/, ""),
    token: (cfg.token || "").trim(),
  };
}

async function pollAndHeartbeat() {
  const { bridgeUrl, token } = await getConfig();
  if (!token) return;

  const tabs = await chrome.tabs.query({ url: MATCH_URLS });
  const reports = [];
  for (const tab of tabs) {
    if (!tab.id) continue;
    try {
      const rep = await chrome.tabs.sendMessage(tab.id, { type: "tenrein:inspect" });
      if (rep) {
        reports.push({ tab_id: String(tab.id), ...rep });
      }
    } catch (_) {
      // Content script not ready yet on this tab.
    }
  }

  try {
    const resp = await fetch(`${bridgeUrl}/v1/browser/heartbeat`, {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        Authorization: `Bearer ${token}`,
      },
      body: JSON.stringify({ tabs: reports }),
    });
    if (!resp.ok) {
      await chrome.storage.local.set({ lastStatus: `HTTP ${resp.status}`, lastCount: reports.length });
      return;
    }
    const data = await resp.json();
    await chrome.storage.local.set({
      lastStatus: `Connected (${data.node || "node"})`,
      lastCount: reports.length,
    });
    for (const cmd of data.commands || []) {
      const tid = Number(cmd.tab_id);
      if (!Number.isFinite(tid)) continue;
      try {
        await chrome.tabs.sendMessage(tid, { type: "tenrein:exec", command: cmd });
      } catch (_) {}
    }
  } catch (e) {
    await chrome.storage.local.set({ lastStatus: "Node bridge offline", lastCount: reports.length });
  }
}

chrome.alarms.create("tenrein-hb", { periodInMinutes: 0.05 });
chrome.alarms.onAlarm.addListener((alarm) => {
  if (alarm.name === "tenrein-hb") pollAndHeartbeat();
});
chrome.runtime.onInstalled.addListener(() => pollAndHeartbeat());
chrome.runtime.onMessage.addListener((msg, _sender, sendResponse) => {
  if (msg && msg.type === "tenrein:poll") {
    pollAndHeartbeat().then(() => sendResponse({ ok: true }));
    return true;
  }
});
