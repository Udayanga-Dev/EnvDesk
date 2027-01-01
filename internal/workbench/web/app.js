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
  const label = carbon ? "Aluminum light" : "Carbon dark";
  const hint = carbon ? "Switch to Aluminum light theme" : "Switch to Carbon dark theme";
  document.documentElement.dataset.theme = carbon ? "carbon" : "aluminum";
  const themeBtn = byID("theme");
  const themeLabel = byID("theme-label");
  if (themeLabel) {
    themeLabel.textContent = label;
  } else {
    themeBtn.textContent = label;
  }
  themeBtn.setAttribute("aria-pressed", String(carbon));
  themeBtn.setAttribute("title", hint);
  themeBtn.setAttribute("aria-label", hint);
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
  byID("browse").disabled = state.busy;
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

/* Directory Browser Modal */
const browseState = {
  open: false,
  loading: false,
  currentPath: "",
  parentPath: "",
  roots: [],
  homeDir: "",
  cwd: "",
  directories: [],
  selectedPath: "",
  requestSeq: 0,
};

const browseModal = byID("browse-modal");
const browseRoots = byID("browse-roots");
const browseUp = byID("browse-up");
const browseHome = byID("browse-home");
const browseCwd = byID("browse-cwd");
const browseCurrentPath = byID("browse-current-path");
const browseFilter = byID("browse-filter");
const browseShowHidden = byID("browse-show-hidden");
const browseFeedback = byID("browse-feedback");
const browseList = byID("browse-list");
const browseEmpty = byID("browse-empty");
const browseSelection = byID("browse-selection");
const browseOpen = byID("browse-open");
const browseConfirm = byID("browse-confirm");

async function fetchBrowse(path, showHidden) {
  const params = new URLSearchParams();
  if (path) params.set("path", path);
  if (showHidden) params.set("showHidden", "true");
  const response = await fetch("/api/browse?" + params.toString(), {
    headers: { "X-EnvDesk-Request": "1" },
  });
  const result = await response.json();
  if (!response.ok) throw new Error(result.error || ("HTTP " + response.status));
  return result;
}

function visibleBrowseDirectories() {
  const query = browseFilter.value.trim().toLowerCase();
  if (!query) return browseState.directories;
  return browseState.directories.filter((entry) => entry.name.toLowerCase().includes(query));
}

function updateBrowseFooter() {
  const target = browseState.selectedPath || browseState.currentPath;
  browseOpen.disabled = !browseState.selectedPath || browseState.loading;
  browseConfirm.disabled = !target || browseState.loading;
  if (browseState.selectedPath) {
    const selected = browseState.directories.find((entry) => entry.path === browseState.selectedPath);
    browseSelection.textContent = selected ? ("Selected: " + selected.name) : browseState.selectedPath;
    browseSelection.title = browseState.selectedPath;
  } else if (browseState.currentPath) {
    browseSelection.textContent = "Current folder";
    browseSelection.title = browseState.currentPath;
  } else {
    browseSelection.textContent = "";
    browseSelection.title = "";
  }
}

function renderBrowseRoots() {
  const fragment = document.createDocumentFragment();
  const normalizedCurrent = browseState.currentPath.toLowerCase();
  for (const root of browseState.roots) {
    const button = element("button", "button browse-chip", root);
    button.type = "button";
    const normalizedRoot = root.toLowerCase();
    if (normalizedCurrent === normalizedRoot || normalizedCurrent.startsWith(normalizedRoot)) {
      button.classList.add("is-active");
    }
    button.addEventListener("click", () => loadBrowse(root));
    fragment.append(button);
  }
  browseRoots.replaceChildren(fragment);
  browseUp.disabled = !browseState.parentPath || browseState.loading;
  browseHome.disabled = !browseState.homeDir || browseState.loading;
  browseCwd.disabled = !browseState.cwd || browseState.loading;
}

function renderBrowseList() {
  const items = visibleBrowseDirectories();
  const fragment = document.createDocumentFragment();
  for (const entry of items) {
    const li = element("li");
    const row = element("button", "browse-row");
    row.type = "button";
    row.role = "option";
    row.dataset.path = entry.path;
    row.setAttribute("aria-selected", String(entry.path === browseState.selectedPath));

    const main = element("span", "browse-row-main");
    main.append(
      element("span", "browse-folder-glyph", "DIR"),
      element("span", "browse-row-name", entry.name),
    );
    row.append(main);

    if (entry.hasEnv || entry.hasGit) {
      const badges = element("span", "browse-badges");
      if (entry.hasEnv) badges.append(element("span", "browse-badge env", "ENV"));
      if (entry.hasGit) badges.append(element("span", "browse-badge", "GIT"));
      row.append(badges);
    }

    row.addEventListener("click", () => {
      browseState.selectedPath = entry.path;
      for (const node of browseList.querySelectorAll(".browse-row")) {
        node.setAttribute("aria-selected", String(node.dataset.path === entry.path));
      }
      updateBrowseFooter();
    });
    row.addEventListener("dblclick", () => loadBrowse(entry.path));
    li.append(row);
    fragment.append(li);
  }
  browseList.replaceChildren(fragment);

  if (items.length === 0) {
    const hasFilter = browseFilter.value.trim().length > 0;
    browseEmpty.textContent = hasFilter ? "No matching folders." : "No subdirectories in this folder.";
    browseEmpty.hidden = false;
  } else {
    browseEmpty.hidden = true;
  }
  updateBrowseFooter();
}

async function loadBrowse(path) {
  const seq = ++browseState.requestSeq;
  browseState.loading = true;
  browseState.selectedPath = "";
  feedback(browseFeedback, "Loading folders…");
  updateBrowseFooter();
  browseUp.disabled = true;
  browseHome.disabled = true;
  browseCwd.disabled = true;

  try {
    const data = await fetchBrowse(path, browseShowHidden.checked);
    if (seq !== browseState.requestSeq) return;
    browseState.currentPath = data.currentPath;
    browseState.parentPath = data.parentPath;
    browseState.roots = Array.isArray(data.roots) ? data.roots : [];
    browseState.homeDir = data.homeDir || "";
    browseState.cwd = data.cwd || "";
    browseState.directories = Array.isArray(data.directories) ? data.directories : [];
    browseCurrentPath.textContent = data.currentPath || "—";
    browseFilter.value = "";
    browseState.loading = false;
    feedback(browseFeedback, data.warning || "", Boolean(data.warning));
    renderBrowseRoots();
    renderBrowseList();
    byID("browse-list-wrap").scrollTop = 0;
  } catch (error) {
    if (seq !== browseState.requestSeq) return;
    browseState.loading = false;
    feedback(browseFeedback, "Could not browse directory. " + error.message, true);
    renderBrowseRoots();
    updateBrowseFooter();
  }
}

function openBrowseModal() {
  if (state.busy) return;
  browseState.open = true;
  browseModal.hidden = false;
  document.body.classList.add("modal-open");
  const startPath = directory.value.trim() || state.report?.directory || "";
  browseFilter.focus();
  loadBrowse(startPath);
}

function closeBrowseModal() {
  if (!browseState.open) return;
  browseState.open = false;
  browseModal.hidden = true;
  document.body.classList.remove("modal-open");
  byID("browse").focus();
}

function confirmBrowseSelection() {
  const target = browseState.selectedPath || browseState.currentPath;
  if (!target) return;
  closeBrowseModal();
  directory.value = target;
  scan(target);
}

byID("browse").addEventListener("click", openBrowseModal);
byID("browse-close").addEventListener("click", closeBrowseModal);
byID("browse-cancel").addEventListener("click", closeBrowseModal);
byID("browse-confirm").addEventListener("click", confirmBrowseSelection);
browseOpen.addEventListener("click", () => {
  if (browseState.selectedPath) loadBrowse(browseState.selectedPath);
});
browseUp.addEventListener("click", () => {
  if (browseState.parentPath) loadBrowse(browseState.parentPath);
});
browseHome.addEventListener("click", () => {
  if (browseState.homeDir) loadBrowse(browseState.homeDir);
});
browseCwd.addEventListener("click", () => {
  if (browseState.cwd) loadBrowse(browseState.cwd);
});
browseFilter.addEventListener("input", () => {
  const visible = visibleBrowseDirectories();
  if (browseState.selectedPath && !visible.some((entry) => entry.path === browseState.selectedPath)) {
    browseState.selectedPath = "";
  }
  renderBrowseList();
});
browseShowHidden.addEventListener("change", () => {
  loadBrowse(browseState.currentPath);
});
browseModal.addEventListener("click", (event) => {
  if (event.target === browseModal) closeBrowseModal();
});
document.addEventListener("keydown", (event) => {
  if (!browseState.open) return;
  if (event.key === "Escape") {
    event.preventDefault();
    closeBrowseModal();
    return;
  }
  if (event.key === "Enter" && browseState.selectedPath && document.activeElement !== browseFilter) {
    const target = event.target;
    if (target.closest && target.closest(".browse-row")) {
      event.preventDefault();
      loadBrowse(browseState.selectedPath);
    }
    return;
  }
  if ((event.key === "ArrowDown" || event.key === "ArrowUp") && browseList.children.length > 0) {
    const rows = Array.from(browseList.querySelectorAll(".browse-row"));
    if (!rows.length) return;
    if (document.activeElement !== browseFilter && !browseList.contains(document.activeElement)) return;
    event.preventDefault();
    const currentIndex = rows.findIndex((row) => row.dataset.path === browseState.selectedPath);
    const nextIndex = event.key === "ArrowDown"
      ? (currentIndex < 0 ? 0 : Math.min(rows.length - 1, currentIndex + 1))
      : (currentIndex <= 0 ? 0 : currentIndex - 1);
    const nextRow = rows[nextIndex];
    browseState.selectedPath = nextRow.dataset.path;
    rows.forEach((row) => row.setAttribute("aria-selected", String(row === nextRow)));
    nextRow.focus({ preventScroll: false });
    nextRow.scrollIntoView({ block: "nearest" });
    updateBrowseFooter();
  }
});

async function pollCaptures() {
  await refreshCaptures();
  window.setTimeout(pollCaptures, 1500);
}

initializeAudit();
pollCaptures();
