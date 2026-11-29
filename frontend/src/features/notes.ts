import {AppService, type Delivery, type NoteNode, type Notes, type Status} from "../backend";
import {$, clone} from "../lib/dom";
import {date, errorText, plural} from "../lib/text";
import {rowSection, showRowError} from "./row";

// The delivery note under a parcel (»Lieferschein«, issue #29): one printed
// line under the label, unfolding to the release notes.
//
//   pending    an update is out: »Lieferschein · 3 Releases seit 1.4.0«,
//              tagged »Achtung« when one of them looks breaking
//   delivered  Lieferling installed an update since the window opened:
//              »Geliefert · 1.6.2 heute um 10:42«, tagged »Neu«, with the
//              versions this Mac had (»Sendungsverlauf«)
//
// Other rows show no line. The notes are loaded when the line is opened.
//
// Release notes are written by whoever publishes a release. They arrive as a
// tree of typed nodes (package notes in Go) and become elements here through
// one switch; no HTML string is ever parsed, and no attribute but a link's
// href (which the core checked) is set from them.

type Mode = "pending" | "delivered";
type State = "idle" | "loading" | "ready" | "empty" | "error";

interface Note {
  key: string; // repo|from|to
  mode: Mode;
  from: string;
  to: string;
  repo: string;
  forge: string;
  releases: string; // the repository's releases, for when the notes fail
  result?: Notes;
  asked?: number; // the request whose answer counts
}

const releaseTemplate = $<HTMLTemplateElement>("#notes-release");
const notes = new WeakMap<HTMLDetailsElement, Note>();
let requests = 0;

// The window's start: a delivery after it is »new«. Lieferling restarts when
// it updates itself, so its own delivery gets two minutes of grace.
const sessionStart = Date.now();
const selfGrace = 2 * 60_000;

export function setupNotes() {
  rowSection("notes", {setup, fill});
}

function setup(el: HTMLElement, row: HTMLLIElement) {
  const details = el as HTMLDetailsElement;
  // toggle does not bubble, so one listener per note
  details.addEventListener("toggle", () => {
    const n = notes.get(details);
    if (details.open && n && !n.result && n.asked === undefined) void load(details);
  });
  $<HTMLButtonElement>(".notes-retry", details).addEventListener("click", () => {
    // the button hides while loading: keep the focus on the note's line
    $<HTMLElement>("summary", details).focus();
    void load(details);
  });
  // links in the notes and the footer open in the browser
  $<HTMLElement>(".notes-box", details).addEventListener("click", async (e) => {
    const a = (e.target as Element).closest<HTMLAnchorElement>("a[href]");
    if (!a) return;
    e.preventDefault();
    try {
      await AppService.OpenURL(a.href);
    } catch (err) {
      showRowError(row, errorText(err));
    }
  });
}

function modeOf(app: Status): {mode: Mode; from: string; to: string} | null {
  if (app.updateAvailable && app.installed && app.releasesBehind > 0) {
    return {mode: "pending", from: app.installed, to: app.latest};
  }
  if (!app.updateAvailable && app.previous && app.deliveredAt) {
    const at = Date.parse(app.deliveredAt);
    if (at >= sessionStart - (app.self ? selfGrace : 0)) {
      return {mode: "delivered", from: app.previous, to: app.installed};
    }
  }
  return null;
}

function fill(el: HTMLElement, app: Status) {
  const details = el as HTMLDetailsElement;
  const m = modeOf(app);
  details.hidden = !m;
  if (!m) {
    details.open = false;
    notes.delete(details);
    return;
  }
  const key = `${app.repo}|${m.from}|${m.to}`;
  const label = $(".notes-label", details);
  const summary = $(".notes-summary", details);
  const tag = $<HTMLElement>("summary .notes-tag", details);
  details.dataset.mode = m.mode;
  if (m.mode === "pending") {
    label.textContent = "Lieferschein";
    summary.textContent = `${plural(app.releasesBehind, "Release", "Releases")} seit ${app.installed}`;
    tag.hidden = !app.breaking;
    tag.dataset.tone = "stop";
    tag.textContent = "Achtung";
  } else {
    label.textContent = "Geliefert";
    summary.textContent = `${app.installed} ${when(app.deliveredAt)}`;
    tag.hidden = false;
    tag.dataset.tone = "done";
    tag.textContent = "Neu";
  }

  // a refresh with the same range keeps whatever is shown, open or not
  if (notes.get(details)?.key === key) return;
  notes.set(details, {key, ...m, repo: app.repo, forge: app.forge, releases: app.repoUrl ? `${app.repoUrl}/releases` : ""});
  show(details, "idle");
  if (details.open) void load(details);
}

async function load(details: HTMLDetailsElement) {
  const n = notes.get(details);
  if (!n) return;
  const asked = ++requests;
  n.asked = asked;
  // a quick answer shows no loading line, so the box does not jump
  const slow = setTimeout(() => n.asked === asked && show(details, "loading"), 150);
  try {
    const result = await AppService.DeliveryNote(n.repo, n.from, n.to);
    clearTimeout(slow);
    if (notes.get(details) !== n || n.asked !== asked) return; // a newer range or request
    n.result = result;
    const any = (result.releases ?? []).some((r) => r.body?.length);
    if (any) render(details, n, result);
    show(details, any ? "ready" : "empty");
  } catch (err) {
    clearTimeout(slow);
    if (notes.get(details) !== n || n.asked !== asked) return;
    n.asked = undefined;
    show(details, "error", `Die Release-Notizen ließen sich nicht laden. ${errorText(err)}`);
  }
}

function show(details: HTMLDetailsElement, state: State, error = "") {
  const n = notes.get(details);
  details.dataset.state = state;
  const box = $<HTMLElement>(".notes-box", details);
  const status = $<HTMLElement>(".notes-status", details);
  const message = $(".notes-message", details);
  const list = $<HTMLOListElement>(".notes-releases", details);
  const history = $<HTMLElement>(".notes-history", details);
  const foot = $<HTMLElement>(".notes-foot", details);
  const link = $<HTMLAnchorElement>(".notes-link", details);

  box.toggleAttribute("aria-busy", state === "loading");
  status.hidden = state !== "loading" && state !== "error";
  $<HTMLButtonElement>(".notes-retry", details).hidden = state !== "error";
  // only the failure is announced; »loading« would just be noise
  message.setAttribute("aria-live", state === "error" ? "polite" : "off");
  if (state === "loading") message.textContent = "Die Release-Notizen werden geladen …";
  if (state === "error") message.textContent = error;
  if (state === "idle") list.replaceChildren();
  list.hidden = state !== "ready";
  if (state === "ready") scrollable(list);
  history.hidden = state !== "ready" || n?.mode !== "delivered" || !n.result?.history?.length;

  // the footer: with the notes of a pending update, as the one line of an
  // empty note, and as the way out when the notes failed (the mockup shows
  // the delivered note without it)
  const result = n?.result;
  foot.hidden = !(state === "empty" || state === "ready" && n?.mode === "pending" || state === "error" && n?.releases);
  if (n) {
    $(".notes-source", details).textContent = state === "error" ? "" : state === "empty" ?
      `Zu ${result?.releases?.length === 1 ? "diesem Release" : "diesen Releases"} gibt es keine Notizen.` :
      `Aus den Release-Notizen von ${n.repo}`;
    link.href = result?.url || n.releases;
    link.textContent = `Auf ${n.forge || "der Website"} ansehen`;
  }
}

// The list is a tab stop, and holds the wheel, only when it scrolls.
const watched = new WeakSet<HTMLElement>();
const resized = new ResizeObserver((entries) => {
  for (const e of entries) mark(e.target as HTMLElement);
});

function mark(list: HTMLElement) {
  const scrolls = list.scrollHeight > list.clientHeight + 1;
  list.toggleAttribute("data-scrolls", scrolls);
  if (scrolls) list.tabIndex = 0;
  else list.removeAttribute("tabindex");
}

function scrollable(list: HTMLElement) {
  mark(list);
  if (!watched.has(list)) {
    watched.add(list);
    resized.observe(list);
  }
}

function render(details: HTMLDetailsElement, n: Note, result: Notes) {
  const items = (result.releases ?? []).map((r) => {
    const li = clone<HTMLLIElement>(releaseTemplate);
    $(".notes-version", li).textContent = r.version;
    $(".notes-date", li).textContent = r.publishedAt ? date(r.publishedAt) : "";
    $<HTMLElement>(".notes-tag", li).hidden = !r.breaking;
    const body = $<HTMLElement>(".notes-body", li);
    if (r.body?.length) {
      body.append(...r.body.map(build));
      if (r.cut) body.append(cutNote(r.url || result.url));
    } else {
      body.append(note("Keine Notizen."));
    }
    return li;
  });
  $(".notes-releases", details).replaceChildren(...items);
  if (n.mode === "delivered") {
    const stops = (result.history ?? []).slice(0, 5).map(stop);
    $(".notes-stops", details).replaceChildren(...stops);
  }
}

// »… gekürzt«, with a link to where the rest is
function cutNote(url: string): HTMLElement {
  const p = note("… gekürzt, der Rest steht ");
  const a = document.createElement("a");
  a.href = url;
  a.textContent = "auf der Release-Seite";
  p.append(a, ".");
  return p;
}

function note(text: string): HTMLElement {
  const p = document.createElement("p");
  p.className = "notes-none";
  p.textContent = text;
  return p;
}

// build turns one node of the notes into an element. Headings become
// paragraphs set as headings: real ones would flood the outline of a list.
function build(node: NoteNode): Node {
  const kids = () => (node.kids ?? []).map(build);
  const el = (tag: string, className = "") => {
    const e = document.createElement(tag);
    if (className) e.className = className;
    e.append(...kids());
    return e;
  };
  switch (node.t) {
    case "text":
      return document.createTextNode(node.text ?? "");
    case "p":
      return el("p");
    case "h":
      return el("p", "notes-h");
    case "ul":
      return el("ul");
    case "ol":
      return el("ol");
    case "li":
      return el("li");
    case "strong":
      return el("strong");
    case "em":
      return el("em");
    case "br":
      return document.createElement("br");
    case "code":
    case "pre": {
      const e = document.createElement(node.t === "pre" ? "pre" : "code");
      e.textContent = node.text ?? "";
      return e;
    }
    case "a": {
      const a = el("a") as HTMLAnchorElement;
      if (node.href?.startsWith("https://")) a.href = node.href;
      return a;
    }
  }
  const f = document.createDocumentFragment(); // unknown: its content
  f.append(...kids());
  return f;
}

// one stop of the history: »1.6.2 seit heute«, »1.4.0 3. Okt. bis heute«
function stop(d: Delivery): HTMLElement {
  const span = document.createElement("span");
  span.className = "notes-stop";
  const v = document.createElement("b");
  v.textContent = d.version;
  const from = d.from ? relativeDay(d.from) : "";
  const text = !d.until ? (from ? `seit ${from}` : "") :
    from ? `${from} bis ${relativeDay(d.until)}` : `bis ${relativeDay(d.until)}`;
  span.append(v, " ", text);
  return span;
}

function relativeDay(iso: string): string {
  const d = new Date(iso);
  const today = new Date();
  const yesterday = new Date(today);
  yesterday.setDate(today.getDate() - 1);
  if (d.toDateString() === today.toDateString()) return "heute";
  if (d.toDateString() === yesterday.toDateString()) return "gestern";
  return date(iso, d.getFullYear() !== today.getFullYear());
}

// »heute um 10:42«, »gestern um 8:05«, »am 3. Okt. um 10:42«
function when(iso: string): string {
  const d = new Date(iso);
  const time = d.toLocaleTimeString("de-DE", {hour: "2-digit", minute: "2-digit"});
  const day = relativeDay(iso);
  return `${day === "heute" || day === "gestern" ? day : `am ${day}`} um ${time}`;
}
