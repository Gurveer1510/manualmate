"use strict";

const $ = (selector) => document.querySelector(selector);
const icons = {
  grid: '<rect x="3" y="3" width="7" height="7" rx="1.5"/><rect x="14" y="3" width="7" height="7" rx="1.5"/><rect x="3" y="14" width="7" height="7" rx="1.5"/><rect x="14" y="14" width="7" height="7" rx="1.5"/>',
  home: '<path d="m3 10 9-7 9 7v10H3z"/><path d="M9 20v-7h6v7"/>',
  book: '<path d="M12 5c-3-2-6-2-10-1v15c4-1 7-1 10 1 3-2 6-2 10-1V4c-4-1-7-1-10 1zM12 5v15"/>',
  plus: '<path d="M12 5v14M5 12h14"/>',
  arrow: '<path d="M5 12h14m-6-6 6 6-6 6"/>',
  search: '<circle cx="10" cy="10" r="6.5"/><path d="m15 15 5 5"/>',
  shield:
    '<path d="m12 2 8 3v6c0 5-4 8-8 11-4-3-8-6-8-11V5z"/><path d="m8 12 3 3 5-6"/>',
  upload: '<path d="M12 16V3m-5 5 5-5 5 5M4 15v6h16v-6"/>',
  close: '<path d="m6 6 12 12M6 18 18 6"/>',
  trash: '<path d="M3 6h18M9 6V3h6v3M5 6l1 15h12l1-15M10 10v7m4-7v7"/>',
  logout: '<path d="M9 4H4v16h5m5-13 5 5-5 5M9 12h10"/>',
  menu: '<path d="M4 6h16M4 12h16M4 18h16"/>',
  spark: '<path d="m12 2 3 7 7 3-7 3-3 7-3-7-7-3 7-3z"/>',
  kitchen:
    '<path d="M5 4h12v14H5zM17 7h3v7h-3M3 21h17M8 4V2m5 2V2"/><path d="M8 10h6M8 14h3"/>',
  laundry:
    '<rect x="4" y="2" width="16" height="20" rx="2"/><path d="M4 7h16M7 4.5h1m3 0h1"/><circle cx="12" cy="14" r="4.5"/><path d="M8 15c3-3 4 2 8-1"/>',
  climate:
    '<rect x="2" y="4" width="20" height="9" rx="2"/><path d="M5 9h14M7 17v4m5-4v2m5-2v4M17 6.5h1"/>',
  cleaning:
    '<circle cx="12" cy="14" r="8"/><circle cx="12" cy="14" r="3"/><path d="M8 6V3h8v3M8 21v1m8-1v1"/>',
  other:
    '<rect x="5" y="2" width="14" height="20" rx="2"/><path d="M5 10h14M8 6v1m0 7v3"/>',
};
const icon = (name) =>
  `<svg viewBox="0 0 24 24" aria-hidden="true">${icons[name] || icons.other}</svg>`;
const escapeHTML = (value) =>
  String(value ?? "").replace(
    /[&<>"']/g,
    (c) =>
      ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[
        c
      ],
  );
function hydrateIcons(root = document) {
  root.querySelectorAll("[data-icon]").forEach((el) => {
    el.innerHTML = icon(el.dataset.icon);
  });
}

const state = {
  appliances: [],
  active: null,
  chats: [],
  chat: null,
  messages: [],
  busyChat: null,
  pendingQuestion: "",
  status: null,
  search: "",
  load: 0,
  polling: false,
  uploaded: null,
};
let toastTimer;
function toast(message) {
  $("#toast").textContent = message;
  $("#toast").hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => {
    $("#toast").hidden = true;
  }, 4500);
}

async function api(path, options = {}) {
  const headers = new Headers(options.headers || {});
  if (options.body && !(options.body instanceof FormData))
    headers.set("Content-Type", "application/json");
  if (state.status?.username) headers.set("X-ManualMate-User", state.status.username);
  const response = await fetch(`/api${path}`, {
    ...options,
    headers,
    credentials: "same-origin",
  });
  const data = await response
    .json()
    .catch(() => ({ error: "The server returned an unreadable response." }));
  if (!response.ok) {
    if (response.status === 401 && state.status) location.replace(location.pathname);
    throw new Error(data.error || "Could not complete this request.");
  }
  return data;
}

function showLogin() {
  $("#boot").hidden = true;
  $("#app").hidden = true;
  $("#login").hidden = false;
  state.status = null;
  document.querySelectorAll("dialog[open]").forEach((dialog) => dialog.close());
}

async function start() {
  try {
    state.status = await api("/status");
    $("#account-name").textContent = state.status.username;
    $("#logout .avatar").textContent = state.status.username[0].toUpperCase();
    $("#login").hidden = true;
    $("#boot").hidden = true;
    $("#app").hidden = false;
    const cloudEmbeddings = state.status.embedding_provider === "cloudflare";
    const local = state.status.local && !cloudEmbeddings;
    $("#provider-badge").innerHTML =
      `<span class="status-dot"></span>${local ? "Local intelligence" : "Hosted intelligence"}`;
    const embeddings = cloudEmbeddings
      ? "Cloudflare receives manual passages and search queries for indexing and retrieval."
      : "Embeddings are generated locally.";
    const chat = state.status.local
      ? `Chat runs locally with ${state.status.model}.`
      : `${state.status.provider} receives your question and retrieved passages to answer with ${state.status.model}.`;
    $("#privacy-note").textContent = cloudEmbeddings ? embeddings : chat;
    $("#help-provider").textContent = `${embeddings} ${chat}`;
    await refresh();
    const id = new URLSearchParams(location.hash.slice(1)).get("appliance");
    if (id && state.appliances.some((a) => a.id === id))
      await openAppliance(id);
    else showLibrary();
  } catch (error) {
    if (state.status) toast(error.message);
    else showLogin();
  }
}

async function refresh() {
  const items = await api("/appliances");
  const changed = JSON.stringify(items) !== JSON.stringify(state.appliances);
  state.appliances = items;
  if (changed) {
    renderLibrary();
    renderSidebar();
  }
  if (state.active) {
    const appliance = items.find((a) => a.id === state.active.id);
    if (!appliance) {
      showLibrary();
      return;
    }
    const previousStatus = state.active.status;
    state.active = appliance;
    if (appliance.status !== "ready") renderIngestion();
    if (appliance.status === "ready" && previousStatus !== "ready") {
      await openAppliance(appliance.id);
      toast("Manual ready. Your new chat is open.");
    }
  }
}

function renderLibrary() {
  $("#nav-count").textContent = state.appliances.length;
  $("#library-count").textContent = state.appliances.length;
  const q = state.search.toLowerCase();
  const items = state.appliances.filter((a) =>
    `${a.name} ${a.model} ${a.category}`.toLowerCase().includes(q),
  );
  $("#empty-library").hidden = state.appliances.length !== 0;
  $("#no-results").hidden = !state.appliances.length || !!items.length;
  const cards = items.map((a) => {
    const ready = a.status === "ready",
      failed = a.status === "failed";
    return `<button class="appliance-card" data-appliance="${a.id}"><span class="card-top"><span class="appliance-symbol ${escapeHTML(a.category)}">${icon(a.category)}</span><span class="ready-badge ${failed ? "failed" : ready ? "" : "processing"}">${ready ? '<span class="status-dot"></span> Ready to chat' : failed ? "Needs attention" : '<span class="spinner"></span> Indexing'}</span></span><span class="card-name">${escapeHTML(a.name)}</span><span class="card-model">${escapeHTML(a.model || "Your everyday appliance")}</span><span class="card-bottom"><span>${icon("book")}${ready ? `${a.pages} ${a.pages === 1 ? "page" : "pages"}` : failed ? "Import failed" : `${a.progress}% indexed`}</span><span class="card-link">${ready ? "Open chat" : "View status"} ${icon("arrow")}</span></span></button>`;
  });
  if (items.length && !state.search)
    cards.push(
      `<button class="appliance-card add-card add-trigger"><span class="add-circle">${icon("plus")}</span><strong>A new addition?</strong><small>Give its manual a home.</small></button>`,
    );
  $("#appliance-grid").innerHTML = cards.join("");
}

function renderSidebar() {
  $("#sidebar-list").innerHTML = state.appliances.length
    ? `<span class="nav-label">YOUR APPLIANCES</span>${state.appliances
        .slice(0, 12)
        .map(
          (a) =>
            `<button class="appliance-nav ${state.active?.id === a.id ? "selected" : ""}" data-appliance="${a.id}">${icon(a.category)}<span>${escapeHTML(a.name)}</span></button>`,
        )
        .join("")}`
    : "";
}

function showLibrary() {
  state.load++;
  state.active = null;
  state.chat = null;
  $("#library").hidden = false;
  $("#appliance-view").hidden = true;
  $("#breadcrumb-detail").textContent = "";
  $("#nav-library").classList.add("active");
  $("#sidebar").classList.remove("open");
  history.replaceState(null, "", location.pathname);
  document.title = "ManualMate — Your home, understood.";
  renderLibrary();
  renderSidebar();
}

async function openAppliance(id) {
  const a = state.appliances.find((item) => item.id === id);
  if (!a) return;
  const load = ++state.load;
  state.active = a;
  state.chat = null;
  state.messages = [];
  $("#library").hidden = true;
  $("#appliance-view").hidden = false;
  $("#sidebar").classList.remove("open");
  $("#nav-library").classList.remove("active");
  $("#breadcrumb-detail").textContent = `/ ${a.name}`;
  $("#breadcrumb-detail").className = "breadcrumb-detail";
  $("#detail-name").textContent = a.name;
  $("#detail-model").textContent = a.model || "Owner’s manual";
  $("#detail-icon").className = `appliance-symbol ${a.category}`;
  $("#detail-icon").innerHTML = icon(a.category);
  $("#view-manual").href = `/api/appliances/${a.id}/manual`;
  $("#new-chat").hidden = a.status !== "ready";
  $("#chat-error").hidden = true;
  $("#question").value = "";
  $("#question").style.height = "";
  history.replaceState(null, "", `#appliance=${id}`);
  document.title = `${a.name} · ManualMate`;
  renderSidebar();
  if (a.status !== "ready") {
    renderIngestion();
    return;
  }
  $("#ingestion").hidden = true;
  $("#chat-workspace").hidden = false;
  $("#manual-meta").textContent =
    `Manual ready · ${a.pages} ${a.pages === 1 ? "page" : "pages"}`;
  $("#messages").innerHTML =
    '<div class="thinking"><span class="spinner"></span> Opening conversation…</div>';
  $("#send").disabled = true;
  try {
    const chats = await api(`/appliances/${id}/chats`);
    if (load !== state.load) return;
    state.chats = chats;
    if (!state.chats.length)
      state.chats = [await api(`/appliances/${id}/chats`, { method: "POST" })];
    if (load !== state.load) return;
    renderChatSelect();
    await openChat(state.chats[0].id);
  } catch (error) {
    if (load === state.load) chatError(error.message);
  }
}

function renderIngestion() {
  const a = state.active;
  if (!a) return;
  $("#chat-workspace").hidden = true;
  $("#ingestion").hidden = false;
  const failed = a.status === "failed";
  $("#ingestion").innerHTML =
    `<div class="big-symbol">${icon(failed ? "book" : "spark")}</div><h2>${failed ? "This manual needs a second look." : "Getting to know your appliance."}</h2><p>${failed ? escapeHTML(a.error) : "We’re turning your manual into searchable passages. Your first conversation will open here as soon as it’s ready."}</p>${failed ? '<button class="button primary" id="retry-import">Try import again</button>' : `<progress value="${a.progress}" max="100" aria-label="Manual ingestion progress"></progress><div class="stage">${escapeHTML(a.stage)} · ${a.progress}%</div><div class="steps"><span>01 Read</span><span>02 Index</span><span>03 Start chatting</span></div>`}`;
}

function renderChatSelect() {
  $("#chat-select").innerHTML = state.chats
    .map((c) => `<option value="${c.id}">${escapeHTML(c.title)}</option>`)
    .join("");
  if (state.chat) $("#chat-select").value = state.chat;
}

async function openChat(id) {
  const load = ++state.load;
  state.chat = id;
  $("#chat-select").value = id;
  $("#chat-error").hidden = true;
  $("#send").disabled = true;
  try {
    const messages = await api(`/chats/${id}/messages`);
    if (load !== state.load) return;
    state.messages = messages;
    renderMessages();
  } catch (error) {
    if (load === state.load) chatError(error.message);
  }
}

function renderMessages() {
  const busy = state.busyChat === state.chat;
  if (!state.messages.length && !busy) {
    $("#messages").innerHTML =
      `<div class="chat-welcome"><span class="brand-mark">m.</span><span class="eyebrow">LET’S MAKE SENSE OF THE MANUAL</span><h2>Meet your ${escapeHTML(state.active.name.toLowerCase())}.</h2><p>From the first setup to that mysterious blinking light,<br>ask a question and we’ll look it up together.</p><div class="suggestions"><button data-question="How do I clean this appliance?">How do I clean it? ↗</button><button data-question="What should I check before first use?">Help me get started ↗</button><button data-question="What do the error codes mean?">Explain the error codes ↗</button></div></div>`;
  } else {
    $("#messages").innerHTML = state.messages
      .map((m) => messageHTML(m))
      .join("");
    if (busy)
      $("#messages").insertAdjacentHTML(
        "beforeend",
        messageHTML({ role: "user", content: state.pendingQuestion }) +
          '<div class="message"><div class="thinking"><span class="spinner"></span> Checking the manual…</div></div>',
      );
  }
  $("#send").disabled = !!state.busyChat;
  $("#question").disabled = busy;
  $("#messages").scrollTop = $("#messages").scrollHeight;
}

function messageHTML(m) {
  const user = m.role === "user";
  const sources = (m.sources || [])
    .map(
      (c, i) =>
        `<details class="source-card"><summary>Source ${i + 1} · Page ${c.page}</summary><blockquote>${escapeHTML(c.text)}</blockquote><a href="/api/appliances/${state.active.id}/manual#page=${c.page}" target="_blank" rel="noopener">Open original · Page ${c.page} ↗</a></details>`,
    )
    .join("");
  return `<article class="message ${user ? "user" : "assistant"}"><div class="message-label">${user ? "YOU" : icon("spark") + " MANUALMATE"}</div><div class="message-text">${escapeHTML(m.content)}</div>${sources ? `<div class="source-list">${sources}</div>` : ""}${!user && m.model ? `<div class="answer-note">${escapeHTML(m.model)} · Check the cited text for accuracy.</div>` : ""}</article>`;
}

function chatError(message) {
  $("#chat-error").textContent = message;
  $("#chat-error").hidden = false;
  $("#send").disabled = !state.chat || !!state.busyChat;
  $("#question").disabled = false;
}

async function ask(question) {
  question = question.trim();
  if (!question || !state.chat || state.busyChat) return;
  const chat = state.chat,
    appliance = state.active.id;
  state.busyChat = chat;
  state.pendingQuestion = question;
  $("#question").value = "";
  $("#question").style.height = "";
  $("#chat-error").hidden = true;
  renderMessages();
  try {
    const messages = await api(`/chats/${chat}/messages`, {
      method: "POST",
      body: JSON.stringify({ question }),
    });
    if (state.chat === chat) state.messages = messages;
    if (state.active?.id === appliance) {
      state.chats = await api(`/appliances/${appliance}/chats`);
      renderChatSelect();
    }
  } catch (error) {
    if (state.chat === chat) {
      $("#question").value = question;
      chatError(error.message);
    } else toast(error.message);
  } finally {
    state.busyChat = null;
    state.pendingQuestion = "";
    if (state.chat === chat) {
      renderMessages();
      $("#question").focus();
    } else if (state.chat) {
      $("#send").disabled = false;
    }
  }
}

function openAdd() {
  $("#add-form").reset();
  $("#upload-error").textContent = "";
  fileChanged();
  $("#add-dialog").showModal();
  $("#appliance-name").focus();
}
function fileChanged() {
  const file = $("#manual-file").files[0];
  $("#file-title").textContent = file
    ? file.name
    : "Choose a file or drop it here";
  $("#file-description").textContent = file
    ? `${(file.size / (1024 * 1024)).toFixed(2)} MB · Ready to upload`
    : "Text-based PDF (10 MB) or UTF-8 TXT (4 MB)";
}

document.addEventListener("click", async (event) => {
  const add = event.target.closest(".add-trigger");
  if (add) openAdd();
  const appliance = event.target.closest("[data-appliance]");
  if (appliance) await openAppliance(appliance.dataset.appliance);
  const close = event.target.closest(".close-dialog");
  if (close) close.closest("dialog").close();
  const suggestion = event.target.closest("[data-question]");
  if (suggestion) await ask(suggestion.dataset.question);
  if (event.target.closest("#retry-import") && state.active) {
    const id = state.active.id;
    event.target.closest("button").disabled = true;
    try {
      await api(`/appliances/${id}/retry`, { method: "POST" });
      await refresh();
    } catch (error) {
      toast(error.message);
      if (state.active?.id === id) renderIngestion();
    }
  }
});

let registering = true;
$("#switch-auth").addEventListener("click", () => {
  registering = !registering;
  $("#auth-title").textContent = registering ? "Create your account" : "Welcome back";
  $("#auth-copy").textContent = registering
    ? "Keep your manuals and chats in a private library."
    : "Sign in to open your manuals and pick up your chats.";
  $("#auth-submit").textContent = registering ? "Create account" : "Sign in";
  $("#auth-prompt").textContent = registering ? "Already have an account?" : "New to ManualMate?";
  $("#switch-auth").textContent = registering ? "Sign in" : "Create account";
  $("#username").placeholder = registering ? "Choose a username" : "Enter your username";
  $("#password").autocomplete = registering ? "new-password" : "current-password";
  $("#password").placeholder = registering ? "At least 12 characters" : "Enter your password";
  $("#password").minLength = registering ? 12 : 1;
  $("#password").value = "";
  $("#login-error").textContent = "";
  $("#username").focus();
});

// Clear stale library and chat data when another tab changes accounts.
const sessions = new BroadcastChannel("manualmate-accounts");
sessions.onmessage = () => location.replace(location.pathname);
window.addEventListener("pageshow", (event) => {
  if (event.persisted) location.reload();
});

$("#login-form").addEventListener("submit", async (event) => {
  event.preventDefault();
  const button = event.currentTarget.querySelector("button[type=submit]");
  button.disabled = true;
  $("#switch-auth").disabled = true;
  $("#login-error").textContent = "";
  try {
    await api(registering ? "/register" : "/login", {
      method: "POST",
      body: JSON.stringify({ username: $("#username").value, password: $("#password").value }),
    });
    $("#password").value = "";
    sessions.postMessage("signed-in");
    await start();
  } catch (error) {
    $("#login-error").textContent = error.message;
  } finally {
    $("#switch-auth").disabled = false;
    button.disabled = false;
  }
});
$("#logout").addEventListener("click", async () => {
  try {
    await api("/logout", { method: "POST" });
    sessions.postMessage("signed-out");
    location.replace(location.pathname);
  } catch (error) {
    toast(error.message);
  }
});
["#brand-home", "#nav-library", "#breadcrumb-home"].forEach((selector) =>
  $(selector).addEventListener("click", (event) => {
    event.preventDefault();
    showLibrary();
  }),
);
$("#nav-help").addEventListener("click", () => $("#help-dialog").showModal());
$("#mobile-menu").addEventListener("click", () =>
  $("#sidebar").classList.toggle("open"),
);
$(".main").addEventListener("click", (event) => {
  if (!event.target.closest("#mobile-menu"))
    $("#sidebar").classList.remove("open");
});
$("#search").addEventListener("input", (event) => {
  state.search = event.target.value;
  renderLibrary();
});
$("#manual-file").addEventListener("change", fileChanged);
["dragenter", "dragover"].forEach((type) =>
  $("#dropzone").addEventListener(type, (event) => {
    event.preventDefault();
    $("#dropzone").classList.add("dragging");
  }),
);
["dragleave", "drop"].forEach((type) =>
  $("#dropzone").addEventListener(type, (event) => {
    event.preventDefault();
    $("#dropzone").classList.remove("dragging");
  }),
);
$("#dropzone").addEventListener("drop", (event) => {
  if (event.dataTransfer.files.length) {
    $("#manual-file").files = event.dataTransfer.files;
    fileChanged();
  }
});

$("#add-form").addEventListener("submit", async (event) => {
  event.preventDefault();
  const file = $("#manual-file").files[0];
  if (
    !file ||
    !/\.(pdf|txt)$/i.test(file.name) ||
    file.size > (/\.txt$/i.test(file.name) ? 4 : 10) * 1024 * 1024
  ) {
    $("#upload-error").textContent =
      "Choose a PDF under 10 MB or a TXT file under 4 MB.";
    return;
  }
  const button = $("#upload-submit");
  button.disabled = true;
  button.textContent = "Uploading…";
  $("#upload-error").textContent = "";
  try {
    const appliance = await api("/appliances", {
      method: "POST",
      body: new FormData($("#add-form")),
    });
    $("#add-dialog").close();
    await refresh();
    await openAppliance(appliance.id);
  } catch (error) {
    $("#upload-error").textContent = error.message;
  } finally {
    button.disabled = false;
    button.innerHTML = "Add appliance " + icon("arrow");
  }
});
$("#new-chat").addEventListener("click", async () => {
  if (!state.active) return;
  const id = state.active.id;
  $("#new-chat").disabled = true;
  try {
    const chat = await api(`/appliances/${id}/chats`, { method: "POST" });
    if (state.active?.id !== id) return;
    state.chats.unshift(chat);
    renderChatSelect();
    await openChat(chat.id);
    $("#question").value = "";
  } catch (error) {
    toast(error.message);
  } finally {
    $("#new-chat").disabled = false;
  }
});
$("#chat-select").addEventListener("change", (event) =>
  openChat(event.target.value),
);
$("#chat-form").addEventListener("submit", (event) => {
  event.preventDefault();
  ask($("#question").value);
});
$("#question").addEventListener("keydown", (event) => {
  if (event.key === "Enter" && !event.shiftKey && !event.isComposing) {
    event.preventDefault();
    ask(event.target.value);
  }
});
$("#question").addEventListener("input", (event) => {
  event.target.style.height = "auto";
  event.target.style.height = Math.min(event.target.scrollHeight, 130) + "px";
});
$("#delete-appliance").addEventListener("click", () =>
  $("#delete-dialog").showModal(),
);
$("#confirm-delete").addEventListener("click", async () => {
  if (!state.active) return;
  const id = state.active.id;
  $("#confirm-delete").disabled = true;
  try {
    await api(`/appliances/${id}`, { method: "DELETE" });
    $("#delete-dialog").close();
    showLibrary();
    await refresh();
    toast("Appliance removed.");
  } catch (error) {
    toast(error.message);
  } finally {
    $("#confirm-delete").disabled = false;
  }
});
window.addEventListener("hashchange", () => {
  const id = new URLSearchParams(location.hash.slice(1)).get("appliance");
  if (id) openAppliance(id);
  else showLibrary();
});

// Poll only while visible; this also resumes an import after a page refresh.
setInterval(async () => {
  if (!state.status || document.hidden || state.polling) return;
  state.polling = true;
  try {
    await refresh();
  } catch (error) {
    if (state.status) toast(error.message);
  } finally {
    state.polling = false;
  }
}, 4000);

hydrateIcons();
start();
