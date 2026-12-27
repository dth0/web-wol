"use strict";

const REFRESH_MS = 30_000;
const WAKE_POLL_MS = 3_000;
const WAKE_TIMEOUT_MS = 180_000;
const REQUEST_TIMEOUT_MS = 15_000;

const $ = (selector) => document.querySelector(selector);
const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
const rows = [...document.querySelectorAll("#machines li")];
const waking = new Set();

async function api(method, path, body) {
  let res, text;
  try {
    // An absolute URL, because fetch rejects relative ones when the page was
    // opened with a login in its address (https://user:pass@host).
    res = await fetch(`${location.origin}/api/machines${path}`, {
      method,
      headers: body ? { "Content-Type": "application/json" } : {},
      body: body && JSON.stringify(body),
      signal: AbortSignal.timeout(REQUEST_TIMEOUT_MS),
    });
    text = await res.text();
  } catch (err) {
    throw new Error(err.name === "TimeoutError" ? "The server did not respond in time" : "Could not reach the server");
  }
  if (res.status === 401) {
    location.assign("/login");
    throw new Error("Your session has ended. Log in again.");
  }
  if (!res.ok) {
    let message = text;
    try { message = JSON.parse(text).error; } catch { /* not JSON */ }
    throw new Error(message || `Request failed (${res.status})`);
  }
  return text ? JSON.parse(text) : null;
}

function show(element, text, isError = false) {
  element.textContent = text;
  element.classList.toggle("error", isError);
  element.hidden = !text;
}

// Status

function setStatus(row, text, state = "") {
  const element = row.querySelector(".status");
  if (element.textContent !== text) element.textContent = text;
  element.className = `status ${state}`;
}

async function getStatus(row) {
  return (await api("GET", `/${row.dataset.id}/status`)).status;
}

const labels = { online: "Online", offline: "Offline", unknown: "Host name not found" };

async function refresh(row) {
  if (!row.dataset.host || waking.has(row)) return;
  let status;
  try { status = await getStatus(row); } catch { /* shown below */ }
  if (waking.has(row)) return; // a wake started while this was in flight
  setStatus(row, labels[status] ?? "Status check failed", status);
}

function refreshAll() {
  if (!document.hidden) rows.forEach(refresh);
}

// Wake

async function wake(row) {
  const button = row.querySelector(".wake");
  button.disabled = true;
  waking.add(row);
  try {
    setStatus(row, "Sending…");
    await api("POST", `/${row.dataset.id}/wake`);
    if (!row.dataset.host) {
      setStatus(row, "Packet sent. Add an online check to see when it is up.");
      return;
    }
    setStatus(row, "Packet sent, waiting for a response…");
    const deadline = Date.now() + WAKE_TIMEOUT_MS;
    while (Date.now() < deadline) {
      const status = await getStatus(row).catch(() => null);
      if (status === "online") {
        setStatus(row, "Online", "online");
        return;
      }
      await sleep(WAKE_POLL_MS);
    }
    setStatus(row, "Packet sent, but no response after 3 minutes", "error");
  } catch (err) {
    setStatus(row, err.message, "error");
  } finally {
    waking.delete(row);
    button.disabled = false;
  }
}

// Add, edit, delete

const dialog = $("#dialog");
const form = $("#form");
let editing = null;

function openForm(row) {
  editing = row;
  form.reset();
  show($("#form-error"), "");
  $("#dialog-title").textContent = row ? "Edit machine" : "Add machine";
  if (row) {
    for (const input of form.querySelectorAll("input")) input.value = row.dataset[input.name];
  }
  dialog.showModal();
}

form.addEventListener("submit", async (event) => {
  event.preventDefault();
  const machine = Object.fromEntries(new FormData(form));
  machine.port = Number(machine.port);
  machine.check_port = Number(machine.check_port);
  const save = form.querySelector(".primary");
  save.disabled = true;
  try {
    await (editing ? api("PUT", `/${editing.dataset.id}`, machine) : api("POST", "", machine));
    location.reload();
  } catch (err) {
    show($("#form-error"), err.message, true);
    save.disabled = false;
  }
});

async function remove(row) {
  if (!confirm(`Delete ${row.dataset.name}?`)) return;
  try {
    await api("DELETE", `/${row.dataset.id}`);
    location.reload();
  } catch (err) {
    show($("#message"), err.message, true);
  }
}

$("#add").addEventListener("click", () => openForm(null));
$("#cancel").addEventListener("click", () => dialog.close());
for (const row of rows) {
  row.querySelector(".wake").addEventListener("click", () => wake(row));
  row.querySelector(".edit").addEventListener("click", () => openForm(row));
  row.querySelector(".delete").addEventListener("click", () => remove(row));
}

refreshAll();
setInterval(refreshAll, REFRESH_MS);
document.addEventListener("visibilitychange", refreshAll);
