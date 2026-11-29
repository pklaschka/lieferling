import {AppService, Clipboard, Events, type Status} from "../backend";
import {ask, setDialogState} from "../lib/dialog";
import {$} from "../lib/dom";
import {errorText} from "../lib/text";
import {findApp} from "../state";
import {onAddFailed, showAddError} from "./add";
import {install, onInstalled, onInstallFailed} from "./install";
import {note} from "./list";
import {findRow, rowSection, showRowError} from "./row";

// Signing in where a private repository fails: the problem line of a row
// and the line under the add strip say which account is missing and offer
// »Anmelden …«. After signing in the list is fresh, and what the user
// wanted (adding, installing) runs by itself.

export interface SignInRequest {
  host: string; // github.com, codeberg.org
  repo?: string; // the repository that failed; the token is checked against it
  resume?: () => void; // what the user wanted, run once the account is stored
}

const tokenDialog = $<HTMLDialogElement>("#signin-token");
const tokenForm = $<HTMLFormElement>("form", tokenDialog);
const tokenInput = $<HTMLInputElement>("#token-input");
const tokenError = $<HTMLParagraphElement>("#token-error");
const tokenSubmit = $<HTMLButtonElement>('button[type="submit"]', tokenDialog);
const openPage = $<HTMLButtonElement>("[data-open-page]", tokenDialog);
const addSignIn = $<HTMLButtonElement>("#add-signin");
const codeDialog = $<HTMLDialogElement>("#signin-code");
const codeError = $<HTMLParagraphElement>(".field-error", codeDialog);
const codeWait = $<HTMLSpanElement>(".code-wait-text", codeDialog);
const copyButton = $<HTMLButtonElement>("[data-copy]", codeDialog);

// how each server signs in, from Accounts(): "device" or "token"; a server
// not listed signs in by token
const methods = new Map<string, string>();

// repositories whose install failed for lack of an account: signing in
// from their row installs them
const wanted = new Set<string>();
let addAsk = 0;
let current: {host: string; repo: string; pending?: Promise<unknown> & {cancel?: () => void}} | undefined;

async function readMethods() {
  try {
    for (const a of (await AppService.Accounts()) ?? []) methods.set(a.host, a.method);
  } catch {
    // signing in by token works everywhere
  }
}

export function setupSignIn() {
  readMethods();
  Events.On("accounts:changed", readMethods);
  setupCodeDialog();

  // replaces the plain problem line row.ts registers
  rowSection("problem", {
    setup(el, row) {
      $<HTMLButtonElement>(".problem-action", el).addEventListener("click", () => {
        const app = findApp(row.dataset.repo!);
        if (!app) return;
        const repo = app.repo;
        signIn({host: app.host, repo, resume: wanted.has(repo) ? () => install(repo) : undefined});
      });
    },
    fill(el, app, row) {
      showProblem(el, row, app);
    },
  });

  onInstallFailed(async (repo) => {
    let st: Status;
    try {
      st = await AppService.AccessFor(repo);
    } catch {
      return;
    }
    const row = findRow(repo);
    if (!st.access || !row) return;
    wanted.add(repo);
    showProblem($(".problem", row), row, st);
  });

  onAddFailed(async (repo, retry) => {
    const asked = ++addAsk;
    let st: Status;
    try {
      st = await AppService.AccessFor(repo);
    } catch {
      return;
    }
    if (asked !== addAsk) return; // the strip moved on meanwhile
    const line = sentence(st, "add");
    if (!st.access || !line.button) return;
    showAddError(line.text);
    addSignIn.textContent = line.button;
    addSignIn.hidden = false;
    addSignIn.onclick = () => signIn({host: st.host, repo: st.repo, resume: retry});
  }, () => {
    addSignIn.hidden = true;
    addAsk++;
  });
  // an install that ran needs no sign-in to resume it any more
  onInstalled((app) => wanted.delete(app.repo));

  openPage.addEventListener("click", async () => {
    if (!current || current.pending) return;
    try {
      await AppService.OpenLoginPage(current.host);
    } catch (err) {
      fail(errorText(err));
      return;
    }
    tokenInput.focus();
  });
  $("[data-close]", tokenDialog).addEventListener("click", () => tokenDialog.close());
  tokenDialog.addEventListener("close", () => {
    if (tokenDialog.open) return; // the late close of a run that was replaced
    current?.pending?.cancel?.();
    tokenInput.value = "";
  });
  tokenInput.addEventListener("input", () => {
    if (tokenDialog.dataset.state === "failed") idle();
  });
  tokenForm.addEventListener("submit", submitToken);
}

function showProblem(el: HTMLElement, row: HTMLLIElement, app: Status) {
  const button = $<HTMLButtonElement>(".problem-action", el);
  if (!app.access) {
    button.hidden = true;
    showRowError(row, app.error);
    return;
  }
  const line = sentence(app, "row");
  showRowError(row, line.text);
  button.hidden = !line.button;
  button.textContent = line.button ?? "";
  button.setAttribute("aria-label", app.access === "none" || line.button === "Anmelden …" ?
    `Für ${app.name} bei ${app.host} anmelden` :
    line.button === "Anderes Konto …" ? `Für ${app.name} mit einem anderen Konto bei ${app.host} anmelden` :
    `Token für ${app.host} erneuern (${app.name})`);
}

// sentence says what stands in the way and which button helps, if any.
function sentence(app: Status, where: "row" | "add"): {text: string; button?: string} {
  const host = app.host;
  const variable = app.tokenSource === "env";
  switch (app.access) {
    case "none":
      return where === "add" ?
        {text: `Nicht gefunden. Ist das Repository privat, braucht Lieferling ein Konto bei ${host}.`, button: "Anmelden …"} :
        {text: `${host} kennt dich auf diesem Mac noch nicht. Für private Repositories braucht Lieferling ein Konto.`, button: "Anmelden …"};
    case "denied":
      return variable ?
        {text: `Dein Konto bei ${host} darf die Releases dieses Repositorys nicht lesen. Das Token kommt aus der Variable ${app.tokenName}.`} :
        {text: `Dein Konto bei ${host} darf die Releases dieses Repositorys nicht lesen.`, button: "Anderes Konto …"};
    case "expired":
      if (variable) return {text: `${host} nimmt das Token aus der Variable ${app.tokenName} nicht mehr an.`};
      if (app.tokenSource === "gh") return {text: "Die Anmeldung der GitHub-CLI gilt nicht mehr.", button: "Anmelden …"};
      return {text: `${host} nimmt das Token nicht mehr an.`, button: "Erneuern …"};
    case "scope":
      return variable ?
        {text: `Das Token für ${host} darf keine Repositories lesen. Es kommt aus der Variable ${app.tokenName}.`} :
        {text: `Das Token für ${host} darf keine Repositories lesen.`, button: "Erneuern …"};
  }
  return {text: app.error};
}

// signIn opens the dialog for the host and resolves true once the account
// is stored. One at a time: a second call ends the first with false.
export async function signIn(req: SignInRequest): Promise<boolean> {
  const github = req.host === "github.com";
  const ok = methods.get(req.host) === "device" ? await signInWithCode(req) : await signInWithToken(req);
  if (!ok) return false;
  note(github ? "Bei GitHub angemeldet" : `Bei ${req.host} angemeldet`);
  if (req.repo) wanted.delete(req.repo);
  req.resume?.();
  return true;
}

async function signInWithToken(req: SignInRequest): Promise<boolean> {
  const github = req.host === "github.com";
  current?.pending?.cancel?.();
  current = {host: req.host, repo: req.repo ?? ""};
  $("#token-title", tokenDialog).textContent = github ? "Bei GitHub anmelden" : `Bei ${req.host} anmelden`;
  $("#token-intro", tokenDialog).textContent = github ?
    "Lieferling braucht ein Zugriffstoken, das Releases lesen darf. Bei GitHub heißt das Recht „Contents: Read-only“." :
    "Lieferling braucht ein Zugriffstoken, das Releases lesen darf. Zugriff auf den Code ist nicht nötig.";
  $(".step-note", tokenDialog).textContent = github ?
    "Öffnet GitHub mit dem passenden Recht. Wähle dort noch die Repositories aus." :
    `Öffnet ${req.host}. Wähle dort bei „repository“ das Recht „Lesen“.`;
  tokenInput.value = "";
  idle();
  const answer = ask(tokenDialog);
  openPage.focus();
  return await answer === "ok";
}

// ---- GitHub: a code confirmed in the browser -----------------------------

let codeRun: {req: SignInRequest; code: string; wait?: Promise<unknown> & {cancel?: () => void}} | undefined;

function setupCodeDialog() {
  copyButton.addEventListener("click", async () => {
    if (!codeRun) return;
    try {
      await Clipboard.SetText(codeRun.code);
      copyButton.textContent = "Kopiert";
      setTimeout(() => (copyButton.textContent = "Kopieren"), 1800);
    } catch {
      // the code is on screen
    }
  });
  $("[data-open-page]", codeDialog).addEventListener("click", () => {
    if (codeRun) AppService.OpenLoginPage(codeRun.req.host).catch(() => {});
  });
  $("[data-retry]", codeDialog).addEventListener("click", () => codeRun && startCode(codeRun.req));
  codeDialog.addEventListener("close", () => {
    if (codeDialog.open) return; // the late close of a run that was replaced
    codeRun?.wait?.cancel?.();
    codeRun = undefined;
  });
}

async function signInWithCode(req: SignInRequest): Promise<boolean> {
  const answer = ask(codeDialog);
  startCode(req);
  return await answer === "ok";
}

async function startCode(req: SignInRequest) {
  codeRun?.wait?.cancel?.();
  const run: NonNullable<typeof codeRun> = {req, code: ""};
  codeRun = run;
  setDialogState(codeDialog, "starting");
  $("[data-cancel]", codeDialog).textContent = "Abbrechen";
  codeWait.textContent = "Code wird angefordert …";
  let code;
  try {
    code = await AppService.StartLogin(req.host);
  } catch (err) {
    if (codeRun !== run) return;
    codeFailed(errorText(err));
    return;
  }
  if (codeRun !== run) return;
  run.code = code.userCode;
  $(".user-code", codeDialog).textContent = code.userCode;
  // the clipboard first, so the code is there when the browser comes up
  const intro = $("#code-intro", codeDialog);
  try {
    await Clipboard.SetText(code.userCode);
    intro.textContent = "Der Code liegt in der Zwischenablage. Füge ihn im Browser ein und erlaube Lieferling, deine Releases zu lesen.";
  } catch {
    intro.textContent = "Gib diesen Code im Browser ein und erlaube Lieferling, deine Releases zu lesen.";
  }
  setDialogState(codeDialog, "waiting");
  codeWait.textContent = "Wartet auf deine Bestätigung im Browser …";
  $<HTMLButtonElement>("[data-open-page]", codeDialog).focus();
  AppService.OpenLoginPage(req.host).catch(() => {});
  const wait = AppService.AwaitLogin(req.host, req.repo ?? "");
  run.wait = wait;
  try {
    const account = await wait;
    if (codeRun !== run || !codeDialog.open) return;
    if (!account?.host) {
      codeFailed("Die Anmeldung wurde abgebrochen.");
      return;
    }
    codeDialog.close("ok");
  } catch (err) {
    if (codeRun !== run) return;
    codeFailed(errorText(err));
  }
}

// codeFailed shows why; a new code helps unless GitHub refuses the app
// itself, which only a new Lieferling can fix.
function codeFailed(message: string) {
  setDialogState(codeDialog, "failed");
  codeError.textContent = message;
  const retry = $<HTMLButtonElement>("[data-retry]", codeDialog);
  const cancel = $<HTMLButtonElement>("[data-cancel]", codeDialog);
  const hopeless = message.startsWith("GitHub hat die Anmeldung abgelehnt");
  retry.hidden = hopeless;
  cancel.textContent = hopeless ? "Schließen" : "Abbrechen";
  (hopeless ? cancel : retry).focus();
}

// signingIn reports whether a sign-in dialog is open.
export function signingIn(): boolean {
  return tokenDialog.open || codeDialog.open;
}

function idle() {
  setDialogState(tokenDialog, "idle");
  tokenError.textContent = "";
  tokenInput.removeAttribute("aria-invalid");
  setChecking(false);
}

function fail(message: string) {
  setDialogState(tokenDialog, "failed");
  setChecking(false);
  tokenError.textContent = message;
}

// While checking, the field is read-only and the buttons only look disabled,
// so focus stays where it was and the new label is read out.
function setChecking(on: boolean) {
  tokenInput.readOnly = on;
  for (const b of [openPage, tokenSubmit]) {
    if (on) b.setAttribute("aria-disabled", "true");
    else b.removeAttribute("aria-disabled");
  }
  tokenSubmit.textContent = on ? "Wird geprüft …" : "Prüfen und sichern";
  if (on) tokenSubmit.setAttribute("aria-busy", "true");
  else tokenSubmit.removeAttribute("aria-busy");
}

async function submitToken(e: SubmitEvent) {
  e.preventDefault();
  const req = current;
  if (!req || req.pending) return;
  const token = tokenInput.value.trim();
  if (!token) {
    fail("Füge das Token ein.");
    tokenInput.setAttribute("aria-invalid", "true");
    tokenInput.focus();
    return;
  }
  setDialogState(tokenDialog, "checking");
  setChecking(true);
  const p = AppService.SubmitToken(req.host, token, req.repo);
  req.pending = p;
  try {
    await p;
    if (current !== req) return;
    tokenInput.value = "";
    tokenDialog.close("ok");
  } catch (err) {
    if (current !== req || !tokenDialog.open) return;
    fail(errorText(err));
    tokenInput.setAttribute("aria-invalid", "true");
    tokenInput.select();
    tokenInput.focus();
  } finally {
    req.pending = undefined;
  }
}
