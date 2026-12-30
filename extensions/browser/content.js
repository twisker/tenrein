// TenRein MV3 Content Script — observes ChatGPT / Claude / Gemini / DeepSeek
// web tabs and executes remote send / approve / interrupt commands.
(() => {
  function detectSite() {
    const h = location.hostname;
    if (h.includes("chatgpt.com")) return "chatgpt-web";
    if (h.includes("claude.ai")) return "claude-web";
    if (h.includes("gemini.google.com")) return "gemini-web";
    if (h.includes("deepseek.com")) return "deepseek-web";
    return "browser-ai";
  }

  function findStopButton() {
    return (
      document.querySelector('button[data-testid="stop-button"]') ||
      document.querySelector('button[aria-label*="Stop"]') ||
      document.querySelector('button[aria-label*="停止"]')
    );
  }

  function findInputBox() {
    return (
      document.querySelector("#prompt-textarea") ||
      document.querySelector('div[contenteditable="true"][role="textbox"]') ||
      document.querySelector('div[contenteditable="true"].ProseMirror') ||
      document.querySelector("textarea")
    );
  }

  function findSendButton() {
    return (
      document.querySelector('button[data-testid="send-button"]') ||
      document.querySelector('button[aria-label*="Send"]') ||
      document.querySelector('button[aria-label*="发送"]') ||
      document.querySelector('button[type="submit"]')
    );
  }

  function extractSnippet() {
    const msgs = document.querySelectorAll(
      '[data-message-author-role="assistant"], .font-claude-message, model-response, .ds-markdown'
    );
    if (msgs.length > 0) {
      const last = msgs[msgs.length - 1];
      return (last.innerText || "").trim().slice(-1800);
    }
    return (document.body.innerText || "").trim().slice(-1200);
  }

  function inspectState() {
    const site = detectSite();
    const snippet = extractSnippet();
    const lower = snippet.toLowerCase();
    let status = "IDLE_DONE";
    let summary = "";

    if (findStopButton()) {
      status = "RUNNING";
      summary = "Generating response…";
    } else if (
      lower.includes("usage limit") ||
      lower.includes("reached your message limit") ||
      lower.includes("quota exceeded") ||
      lower.includes("too many requests")
    ) {
      status = "BLOCKED_QUOTA";
      summary = "Usage/quota limit reached in browser";
    } else if (
      document.querySelector('button[aria-label*="Allow"]') ||
      lower.includes("allow this tool") ||
      lower.includes("confirm execution")
    ) {
      status = "WAITING_APPROVAL";
      summary = "Browser tab waiting for approval";
    } else if (findInputBox()) {
      status = "IDLE_DONE";
      const lines = snippet.split("\n").map((s) => s.trim()).filter(Boolean);
      summary = lines.length ? lines[lines.length - 1].slice(0, 120) : "Ready in browser";
    }

    return {
      site,
      title: document.title.replace(/\s*[-|·]\s*(ChatGPT|Claude|Gemini|DeepSeek).*$/i, "").trim() || site,
      url: location.href,
      status,
      summary,
      snippet,
      capabilities: ["read", "input", "approve", "interrupt"],
    };
  }

  function executeCommand(cmd) {
    if (cmd.verb === "interrupt") {
      const stop = findStopButton();
      if (stop) stop.click();
      return { ok: true };
    }
    if (cmd.verb === "approve") {
      const btn =
        document.querySelector('button[aria-label*="Allow"]') ||
        Array.from(document.querySelectorAll("button")).find((b) =>
          /^(allow|approve|confirm|continue|允许|批准|继续)$/i.test((b.innerText || "").trim())
        );
      if (btn) btn.click();
      return { ok: !!btn };
    }
    if (cmd.verb === "send" || cmd.verb === "continue") {
      const text = cmd.verb === "continue" ? "continue" : (cmd.text || "");
      const box = findInputBox();
      if (!box || !text) return { ok: false, error: "input box not found" };
      box.focus();
      if (box.tagName === "TEXTAREA" || box.tagName === "INPUT") {
        const setter = Object.getOwnPropertyDescriptor(window.HTMLTextAreaElement.prototype, "value")?.set;
        if (setter) setter.call(box, text);
        else box.value = text;
        box.dispatchEvent(new Event("input", { bubbles: true }));
      } else {
        box.innerText = text;
        box.dispatchEvent(new InputEvent("input", { bubbles: true, data: text }));
      }
      setTimeout(() => {
        const send = findSendButton();
        if (send && !send.disabled) send.click();
        else box.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", code: "Enter", bubbles: true }));
      }, 150);
      return { ok: true };
    }
    return { ok: false, error: "unsupported verb" };
  }

  chrome.runtime.onMessage.addListener((msg, _sender, sendResponse) => {
    if (msg && msg.type === "tenrein:inspect") {
      sendResponse(inspectState());
      return true;
    }
    if (msg && msg.type === "tenrein:exec") {
      sendResponse(executeCommand(msg.command || {}));
      return true;
    }
  });
})();
