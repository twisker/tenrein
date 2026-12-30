async function init() {
  const data = await chrome.storage.local.get(["bridgeUrl", "token", "lastStatus", "lastCount"]);
  document.getElementById("url").value = data.bridgeUrl || "http://127.0.0.1:7437";
  document.getElementById("token").value = data.token || "";
  document.getElementById("status").textContent = data.lastStatus || "Enter token to connect";
  document.getElementById("tabCount").textContent = `${data.lastCount || 0} tabs`;
}

document.getElementById("save").addEventListener("click", async () => {
  const bridgeUrl = document.getElementById("url").value.trim() || "http://127.0.0.1:7437";
  const token = document.getElementById("token").value.trim();
  await chrome.storage.local.set({ bridgeUrl, token });
  await chrome.runtime.sendMessage({ type: "tenrein:poll" });
  setTimeout(init, 400);
});

init();
