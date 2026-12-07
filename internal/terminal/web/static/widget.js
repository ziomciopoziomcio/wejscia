(function () {
  const BASE = "http://127.0.0.1:18095";
  let recent = [];
  let drawerOpen = false;
  let audioCtx = null;

  function playTone(status, direction) {
    try {
      if (!audioCtx) audioCtx = new (window.AudioContext || window.webkitAudioContext)();
      if (audioCtx.state === "suspended") audioCtx.resume();
      const osc = audioCtx.createOscillator();
      const gain = audioCtx.createGain();
      osc.connect(gain);
      gain.connect(audioCtx.destination);
      if (status === "ALLOWED" && direction === "OUT") {
        osc.type = "sine";
        osc.frequency.setValueAtTime(880, audioCtx.currentTime);
        osc.frequency.setValueAtTime(523.25, audioCtx.currentTime + 0.09);
        gain.gain.setValueAtTime(0.15, audioCtx.currentTime);
        gain.gain.exponentialRampToValueAtTime(0.001, audioCtx.currentTime + 0.35);
        osc.start();
        osc.stop(audioCtx.currentTime + 0.35);
      } else if (status === "ALLOWED") {
        osc.type = "sine";
        osc.frequency.setValueAtTime(587.33, audioCtx.currentTime);
        osc.frequency.setValueAtTime(880, audioCtx.currentTime + 0.08);
        gain.gain.setValueAtTime(0.15, audioCtx.currentTime);
        gain.gain.exponentialRampToValueAtTime(0.001, audioCtx.currentTime + 0.35);
        osc.start();
        osc.stop(audioCtx.currentTime + 0.35);
      } else {
        osc.type = "sawtooth";
        osc.frequency.setValueAtTime(220, audioCtx.currentTime);
        osc.frequency.setValueAtTime(160, audioCtx.currentTime + 0.14);
        gain.gain.setValueAtTime(0.18, audioCtx.currentTime);
        gain.gain.exponentialRampToValueAtTime(0.001, audioCtx.currentTime + 0.45);
        osc.start();
        osc.stop(audioCtx.currentTime + 0.45);
      }
    } catch (e) {}
  }

  function esc(s) {
    return String(s || "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
  }

  function injectUI() {
    if (document.getElementById("wejscia-widget-root")) return;
    const root = document.createElement("div");
    root.id = "wejscia-widget-root";
    root.style.cssText = "position:fixed;bottom:16px;right:16px;z-index:99999;font-family:system-ui,-apple-system,sans-serif;";
    root.innerHTML = `
      <div id="wejscia-toasts" style="display:flex;flex-direction:column;gap:8px;margin-bottom:10px;max-width:340px;"></div>
      <div id="wejscia-drawer" style="display:none;background:#0f172a;color:#f8fafc;border:1px solid #334155;border-radius:12px;width:340px;max-height:360px;overflow:hidden;box-shadow:0 12px 32px rgba(0,0,0,0.35);margin-bottom:8px;">
        <div style="padding:10px 14px;border-bottom:1px solid #1e293b;display:flex;justify-content:space-between;align-items:center;font-size:13px;font-weight:700;">
          <span>Ostatnie wejścia i wyjścia (QR)</span>
          <span id="wejscia-sync-badge" style="font-size:11px;font-weight:600;color:#34d399;">Online</span>
        </div>
        <div id="wejscia-drawer-list" style="max-height:300px;overflow-y:auto;font-size:12px;"></div>
      </div>
      <button id="wejscia-pill" type="button" style="background:#0f172a;color:#fff;border:1px solid #334155;border-radius:9999px;padding:8px 14px;font-size:12px;font-weight:600;cursor:pointer;box-shadow:0 6px 18px rgba(0,0,0,0.25);display:flex;align-items:center;gap:8px;margin-left:auto;">
        <span id="wejscia-dot" style="width:8px;height:8px;border-radius:50%;background:#10b981;"></span>
        <span id="wejscia-pill-text">Skaner QR: gotowy</span>
      </button>
    `;
    document.body.appendChild(root);

    document.getElementById("wejscia-pill").addEventListener("click", () => {
      drawerOpen = !drawerOpen;
      document.getElementById("wejscia-drawer").style.display = drawerOpen ? "block" : "none";
    });
  }

  function renderDrawer() {
    const list = document.getElementById("wejscia-drawer-list");
    if (!list) return;
    if (recent.length === 0) {
      list.innerHTML = `<div style="padding:16px;text-align:center;color:#94a3b8;">Brak ostatnich skanów.</div>`;
      return;
    }
    list.innerHTML = recent.slice(0, 15).map((d) => {
      const ok = d.status === "ALLOWED";
      const isOut = ok && d.direction === "OUT";
      const bg = !ok ? "#881337" : (isOut ? "#1e3a8a" : "#065f46");
      const fg = !ok ? "#fecdd3" : (isOut ? "#93c5fd" : "#6ee7b7");
      const icon = !ok ? "⛔" : (isOut ? "⬅️" : "➡️");
      const timeStr = new Date(d.scanned_at).toLocaleTimeString("pl-PL");
      return `
        <div style="padding:8px 14px;border-bottom:1px solid #1e293b;display:flex;justify-content:space-between;align-items:center;">
          <div>
            <div style="font-weight:600;">${esc(d.person_name)}</div>
            <div style="color:#94a3b8;font-size:11px;">${esc(d.role_label)} ${d.class_name ? "• " + esc(d.class_name) : ""}</div>
            ${!ok && d.deny_reason ? `<div style="color:#fca5a5;font-size:11px;">${esc(d.deny_reason)}</div>` : ""}
          </div>
          <div style="text-align:right;">
            <span style="padding:2px 6px;border-radius:4px;font-size:10px;font-weight:700;background:${bg};color:${fg};">${icon} ${esc(d.message)}</span>
            <div style="color:#64748b;font-size:10px;margin-top:2px;">${timeStr}</div>
          </div>
        </div>
      `;
    }).join("");
  }

  function showToast(d) {
    const container = document.getElementById("wejscia-toasts");
    if (!container) return;
    const ok = d.status === "ALLOWED";
    const isOut = ok && d.direction === "OUT";
    const bg = !ok ? "#dc2626" : (isOut ? "#2563eb" : "#10b981");
    const border = !ok ? "#f87171" : (isOut ? "#60a5fa" : "#34d399");
    const icon = !ok ? "⛔" : (isOut ? "⬅️" : "➡️");
    const toast = document.createElement("div");
    toast.style.cssText = `background:${bg};color:#fff;padding:12px 14px;border-radius:12px;box-shadow:0 10px 25px rgba(0,0,0,0.3);border:1px solid ${border};`;
    toast.innerHTML = `
      <div style="font-size:11px;font-weight:800;letter-spacing:0.06em;opacity:0.95;">${icon} ${esc(d.message)}</div>
      <div style="font-size:15px;font-weight:700;margin-top:2px;">${esc(d.person_name)}</div>
      <div style="font-size:12px;opacity:0.95;">${esc(d.role_label)} ${d.class_name ? "• " + esc(d.class_name) : ""}</div>
      ${!ok && d.deny_reason ? `<div style="font-size:11px;margin-top:4px;background:rgba(0,0,0,0.25);padding:3px 6px;border-radius:6px;">${esc(d.deny_reason)}</div>` : ""}
    `;
    container.appendChild(toast);
    playTone(d.status, d.direction);
    setTimeout(() => toast.remove(), 5500);
  }

  function updateStatusUI(st) {
    const dot = document.getElementById("wejscia-dot");
    const txt = document.getElementById("wejscia-pill-text");
    const badge = document.getElementById("wejscia-sync-badge");
    if (!dot || !txt) return;
    if (st.online) {
      dot.style.background = "#10b981";
      txt.textContent = (st.terminal_name || "Skaner QR") + " • Online";
      if (badge) { badge.textContent = "Online"; badge.style.color = "#34d399"; }
    } else {
      dot.style.background = "#f97316";
      txt.textContent = "TRYB OFFLINE (kolejka: " + (st.pending_sync_count || 0) + ")";
      if (badge) { badge.textContent = "OFFLINE (" + (st.pending_sync_count || 0) + ")"; badge.style.color = "#fb923c"; }
    }
  }

  async function init() {
    try {
      const res = await fetch(BASE + "/api/local/status");
      if (!res.ok) return;
      const st = await res.json();
      if (st.service !== "wejscia-terminal") return;

      injectUI();
      recent = st.recent_scans || [];
      updateStatusUI(st);
      renderDrawer();

      const es = new EventSource(BASE + "/api/local/events");
      es.onmessage = (msg) => {
        try {
          const ev = JSON.parse(msg.data);
          if (ev.type === "scan_result" && ev.data && !ev.data.debounced) {
            recent.unshift(ev.data);
            if (recent.length > 25) recent.pop();
            renderDrawer();
            showToast(ev.data);
          } else if (ev.type === "sync_status" && ev.data) {
            updateStatusUI(ev.data);
          }
        } catch (e) {}
      };
    } catch (e) {
      // Terminal not running on this workstation — stay silent.
    }
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", init);
  } else {
    init();
  }
})();
