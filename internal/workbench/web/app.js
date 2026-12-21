"use strict";

const byID = (id) => document.getElementById(id);
const state = { report: null, revealing: false, busy: false, captures: [], selectedID: null, refresh: 0 };
const directory = byID("directory");
const endpoint = byID("endpoint");
const auditFeedback = byID("audit-feedback");
const hookFeedback = byID("hook-feedback");
const reveal = byID("reveal");
const generate = byID("sync");
const requestList = byID("request-list");
const inspector = byID("inspector-body");
const tabs = [byID("audit-tab"), byID("hook-tab")];
const localTime = new Intl.DateTimeFormat(undefined, { timeStyle: "medium" });
const fullTime = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "medium" });

byID("listener").textContent = location.host;
endpoint.value = location.origin + "/hook";

function element(tag, className, text) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text !== undefined) node.textContent = text;
  return node;
}

function feedback(node, message = "", error = false) {
  node.textContent = message;
  node.hidden = !message;
  node.classList.toggle("error", error);
}

async function api(path, input) {
  const options = input === undefined ? {} : {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(input),
  };
  const response = await fetch(path, options);
  const result = await response.json();
  if (!response.ok) throw new Error(result.error || ("HTTP " + response.status));
  return result;
}

function setTheme(carbon) {
  document.documentElement.dataset.theme = carbon ? "carbon" : "aluminum";
  byID("theme").setAttribute("aria-pressed", String(carbon));
  byID("theme-label").textContent = carbon ? "Aluminum light" : "Carbon dark";
}

try {
  setTheme(localStorage.getItem("envdesk-theme") === "carbon");
} catch {
  setTheme(false);
}

byID("theme").addEventListener("click", () => {
  const carbon = document.documentElement.dataset.theme !== "carbon";
  setTheme(carbon);
  try {
    localStorage.setItem("envdesk-theme", carbon ? "carbon" : "aluminum");
  } catch {
    // This session still uses the selected theme when browser storage is disabled.
  }
});

function selectTab(active, focus) {
  for (const tab of tabs) {
    const selected = tab === active;
    tab.setAttribute("aria-selected", String(selected));
    tab.tabIndex = selected ? 0 : -1;
    byID(tab.getAttribute("aria-controls")).hidden = !selected;
  }
  if (focus) active.focus();
  if (active.id === "hook-tab") refreshCaptures();
}

tabs.forEach((tab, index) => {
  tab.addEventListener("click", () => selectTab(tab, false));
  tab.addEventListener("keydown", (event) => {
    let next;
    switch (event.key) {
      case "ArrowLeft": next = (index + tabs.length - 1) % tabs.length; break;
      case "ArrowRight": next = (index + 1) % tabs.length; break;
      case "Home": next = 0; break;
      case "End": next = tabs.length - 1; break;
      default: return;
    }
    event.preventDefault();
    selectTab(tabs[next], true);
  });
});

function updateControls() {
  byID("scan").disabled = state.busy;
  reveal.disabled = state.busy || !state.report?.rows.some((row) => row.cells.some((cell) => cell.status === "PRESENT"));
  generate.disabled = state.busy || !state.report?.files.includes(".env");
  reveal.setAttribute("aria-pressed", String(state.revealing));
  reveal.textContent = state.revealing ? "Hide values" : "Show values";
}

function findingText(finding) {
  if (finding.code === "unignored-env") return finding.file + " is not covered by .gitignore";
  return finding.file + " / " + finding.key + " · " + finding.signals.join(", ");
}

function signalDot() {
  const node = element("span", "dot signal");
  node.setAttribute("aria-hidden", "true");
  return node;
}

function liveDot() {
  const node = element("span", "dot");
  node.setAttribute("aria-hidden", "true");
  return node;
}

function renderExposure(findings) {
  const target = byID("exposure");
  const expanded = target.querySelector("details")?.open;
  target.replaceChildren();
  target.hidden = false;
  if (!findings.length) {
    target.append(element("p", "exposure-heading neutral", "No exposure findings"));
    return;
  }

  const details = element("details");
  details.open = Boolean(expanded);
  const summary = element("summary", "exposure-heading");
  const critical = findings.find((finding) => finding.severity === "CRITICAL");
  if (critical) {
    summary.append(signalDot(), element("span", "", "CRITICAL · " + findingText(critical)));
  } else {
    summary.append(element("span", "", "Exposure warnings"));
  }
  const count = findings.length + (findings.length === 1 ? " finding" : " findings");
  summary.append(element("span", "exposure-count", count));

  const list = element("ul", "findings");
  for (const finding of findings) {
    const item = element("li");
    item.append(
      element("span", "finding-severity", finding.severity),
      element("span", "finding-message", findingText(finding)),
    );
    list.append(item);
  }
  details.append(summary, list);
  target.append(details);
}

function renderMatrix(report) {
  const target = byID("matrix");
  const reference = byID("reference");
  reference.hidden = !report.reference;
  if (report.reference) reference.replaceChildren("Reference ", element("code", "", report.reference));
  if (!report.rows.length) {
    const empty = report.files.length ? "The environment files contain no keys." : "No .env files found in this directory.";
    target.replaceChildren(element("p", "empty-state", empty));
    target.removeAttribute("tabindex");
    target.removeAttribute("aria-label");
    return;
  }

  const table = element("table", "matrix-table");
  table.setAttribute("aria-labelledby", "matrix-heading");
  const header = table.createTHead().insertRow();
  for (const file of ["Key", ...report.files]) {
    const column = element("th", "", file);
    column.scope = "col";
    header.append(column);
  }
  const body = table.createTBody();
  for (const row of report.rows) {
    const tr = body.insertRow();
    const label = element("th");
    label.scope = "row";
    label.append(element("code", "", row.key));
    tr.append(label);
    for (const cell of row.cells) {
      const td = tr.insertCell();
      const badge = element("span", "state " + cell.status.toLowerCase());
      if (cell.status === "MISSING") badge.append(signalDot());
      badge.append(cell.status);
      td.append(badge);
      if (state.revealing && cell.status === "PRESENT" && typeof cell.value === "string") {
        td.append(element("code", "cell-value", cell.value));
      }
    }
  }
  target.replaceChildren(table);
  target.tabIndex = 0;
  target.setAttribute("aria-label", "Scrollable drift matrix");
}

function showReport(report, visible) {
  state.report = report;
  state.revealing = visible;
  byID("file-count").textContent = report.files.length;
  byID("key-count").textContent = report.rows.length;
  byID("drift-count").textContent = report.drift.length;
  byID("findings-count").textContent = report.findings.length;
  renderExposure(report.findings);
  renderMatrix(report);
  updateControls();
}

function hideValues() {
  if (!state.revealing) return;
  for (const row of state.report.rows) {
    for (const cell of row.cells) delete cell.value;
  }
  state.revealing = false;
  renderMatrix(state.report);
  updateControls();
}

async function scan(path) {
  if (state.busy) return;
  state.busy = true;
  hideValues();
  updateControls();
  feedback(auditFeedback, "Scanning directory…");
  try {
    const report = await api("/api/audit", { directory: path });
    directory.value = report.directory;
    showReport(report, false);
    feedback(auditFeedback);
  } catch (error) {
    const context = state.report ? (" Showing the last scan of " + state.report.directory + ".") : "";
    feedback(auditFeedback, "Scan failed. " + error.message + context, true);
    if (!state.report) byID("matrix").replaceChildren(element("p", "empty-state", "Enter a readable local project directory to begin."));
  } finally {
    state.busy = false;
    updateControls();
  }
}

byID("directory-form").addEventListener("submit", (event) => {
  event.preventDefault();
  scan(directory.value);
});

reveal.addEventListener("click", async () => {
  if (state.revealing) {
    hideValues();
    return;
  }
  state.busy = true;
  updateControls();
  feedback(auditFeedback, "Reading values…");
  try {
    const report = await api("/api/audit", { directory: state.report.directory, includeValues: true });
    showReport(report, true);
    feedback(auditFeedback);
  } catch (error) {
    feedback(auditFeedback, "Could not show values. " + error.message, true);
  } finally {
    state.busy = false;
    updateControls();
  }
});

generate.addEventListener("click", async () => {
  state.busy = true;
  hideValues();
  updateControls();
  feedback(auditFeedback, "Generating .env.example…");
  let saved;
  try {
    const activeDirectory = state.report.directory;
    saved = await api("/api/sync", { directory: activeDirectory });
    const report = await api("/api/audit", { directory: activeDirectory });
    directory.value = report.directory;
    showReport(report, false);
    feedback(auditFeedback, "Template ready at " + saved.path);
  } catch (error) {
    const message = saved ? ("Template saved at " + saved.path + ". Refresh failed. ") : "Could not generate .env.example. ";
    feedback(auditFeedback, message + error.message, true);
  } finally {
    state.busy = false;
    updateControls();
  }
});

function renderCaptureList(captures) {
  const focused = requestList.contains(document.activeElement) ? document.activeElement.dataset.id : null;
  const fragment = document.createDocumentFragment();
  for (const capture of captures) {
    const item = element("li");
    const button = element("button", "request-item");
    button.type = "button";
    button.dataset.id = capture.id;
    button.setAttribute("aria-pressed", String(capture.id === state.selectedID));
    button.append(
      element("code", "method", capture.method),
      element("code", "request-path", capture.path),
      element("code", "http-status", capture.status),
      element("time", "request-time", localTime.format(new Date(capture.timestamp))),
    );
    button.addEventListener("click", () => selectCapture(capture.id));
    item.append(button);
    fragment.append(item);
  }
  requestList.replaceChildren(fragment);
  if (focused) requestList.querySelector('[data-id="' + focused + '"]')?.focus({ preventScroll: true });
  byID("request-empty").hidden = captures.length !== 0;
  byID("hook-tab-count").textContent = captures.length;
  byID("hook-tab-count").hidden = captures.length === 0;
}

function setHookStatus(text, isLive) {
  const statusEl = byID("hook-status");
  if (statusEl.dataset.label === text) return;
  statusEl.dataset.label = text;
  statusEl.replaceChildren(isLive ? liveDot() : signalDot(), text);
}

async function refreshCaptures() {
  const refresh = ++state.refresh;
  try {
    const captures = await api("/api/requests");
    if (refresh !== state.refresh) return;
    const status = captures.length ? ("Live · " + captures.length + " in memory") : "Live";
    setHookStatus(status, true);
    if (captures[0]?.id === state.captures[0]?.id && captures.length === state.captures.length) return;
    if (state.selectedID !== null && !captures.some((capture) => capture.id === state.selectedID)) {
      state.selectedID = null;
      inspector.replaceChildren(element("p", "empty-state", "This capture rolled out of memory."));
    }
    state.captures = captures;
    renderCaptureList(captures);
  } catch {
    if (refresh === state.refresh) setHookStatus("Connection lost · retrying", false);
  }
}

function detail(title, content, open = false) {
  const section = element("details");
  section.open = open;
  const pre = element("pre", "", content);
  pre.tabIndex = 0;
  section.append(element("summary", "", title), pre);
  return section;
}

function renderCapture(capture) {
  const meta = element("div", "request-meta");
  const date = new Date(capture.timestamp);
  const timestamp = element("time", "", fullTime.format(date));
  timestamp.dateTime = capture.timestamp;
  const size = capture.size + (capture.size === 1 ? " byte" : " bytes");
  const context = element("p");
  context.append(timestamp, " · HTTP " + capture.status + " · " + size + (capture.truncated ? " captured, truncated" : ""));
  meta.append(element("code", "", capture.method + " " + capture.uri), context);

  const sections = [meta];
  if (capture.bodyEncoding === "base64") {
    sections.push(detail("Payload · Base64", capture.body, true));
  } else if (capture.body === "") {
    sections.push(detail("Payload", "No request body", true));
  } else {
    try {
      const formatted = JSON.stringify(JSON.parse(capture.body), null, 2);
      sections.push(detail("JSON payload", formatted, true));
      if (formatted !== capture.body) sections.push(detail("Raw body", capture.body));
    } catch {
      sections.push(detail("Raw payload", capture.body, true));
    }
  }
  sections.push(
    detail("Headers", JSON.stringify(capture.headers, null, 2)),
    detail("Query parameters", JSON.stringify(capture.query, null, 2)),
  );
  inspector.replaceChildren(...sections);
}

async function selectCapture(id) {
  state.selectedID = id;
  for (const button of requestList.querySelectorAll("button")) {
    button.setAttribute("aria-pressed", String(Number(button.dataset.id) === id));
  }
  inspector.replaceChildren(element("p", "empty-state", "Loading capture…"));
  try {
    const capture = await api("/api/requests/" + id);
    if (state.selectedID === id) renderCapture(capture);
  } catch (error) {
    if (state.selectedID === id) inspector.replaceChildren(element("p", "empty-state", error.message));
  }
}

byID("copy").addEventListener("click", async () => {
  try {
    await navigator.clipboard.writeText(endpoint.value);
    feedback(hookFeedback, "Endpoint copied.");
  } catch {
    endpoint.focus();
    endpoint.select();
    feedback(hookFeedback, "Endpoint selected. Use your clipboard shortcut to copy it.");
  }
});

byID("send").addEventListener("click", async (event) => {
  const button = event.currentTarget;
  button.disabled = true;
  feedback(hookFeedback, "Sending test webhook…");
  try {
    const capture = await api("/hook/test?source=workbench", {
      event: "envdesk.test",
      timestamp: new Date().toISOString(),
    });
    await refreshCaptures();
    await selectCapture(capture.id);
    feedback(hookFeedback, "Test webhook captured.");
  } catch (error) {
    feedback(hookFeedback, "Test webhook failed. " + error.message, true);
  } finally {
    button.disabled = false;
  }
});

async function initializeAudit() {
  try {
    const config = await api("/api/config");
    directory.value = config.directory;
    await scan(config.directory);
  } catch (error) {
    feedback(auditFeedback, "Could not load the project directory. " + error.message, true);
    byID("matrix").replaceChildren(element("p", "empty-state", "Enter a readable local project directory to begin."));
  }
}

async function pollCaptures() {
  await refreshCaptures();
  window.setTimeout(pollCaptures, 1500);
}

initializeAudit();
pollCaptures();
