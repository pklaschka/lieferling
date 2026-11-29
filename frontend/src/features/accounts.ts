import {type Account, AppService, Events} from "../backend";
import {ask, setDialogState} from "../lib/dialog";
import {$, clone} from "../lib/dom";
import {errorText, plural} from "../lib/text";
import {signIn, signingIn} from "./signin";

// The overview »Konten auf diesem Mac«, from the app menu: which servers
// this Mac is signed in to, and signing out or renewing. It is the
// exception; signing in starts where a repository fails.

const dialog = $<HTMLDialogElement>("#accounts");
const list = $<HTMLUListElement>(".accounts-list", dialog);
const error = $<HTMLParagraphElement>(".field-error", dialog);
const template = $<HTMLTemplateElement>("#account-row");
const day = new Intl.DateTimeFormat("de", {day: "numeric", month: "short"});

export function setupAccounts() {
  Events.On("accounts:open", openAccounts);
  Events.On("accounts:changed", () => dialog.open && fill());
}

async function openAccounts() {
  if (signingIn()) return; // one modal at a time; the sign-in comes first
  error.textContent = "";
  const closed = ask(dialog);
  fill();
  await closed;
}

// fill draws the list; focusHost puts the focus back on that server's row
// after its button was replaced.
async function fill(focusHost = "") {
  if (!list.children.length) setDialogState(dialog, "loading");
  try {
    const accounts = await AppService.Accounts();
    list.replaceChildren(...(accounts ?? []).map(row));
    setDialogState(dialog, "ready");
  } catch (err) {
    error.textContent = errorText(err);
    setDialogState(dialog, list.children.length ? "ready" : "failed");
  }
  if (focusHost && dialog.open) {
    const b = list.querySelector<HTMLButtonElement>(`li[data-host="${CSS.escape(focusHost)}"] .account-action:not([hidden])`);
    (b ?? $<HTMLButtonElement>('button[value="done"]', dialog)).focus();
  }
}

const sources: Record<string, string> = {keychain: "im Schlüsselbund", gh: "über die GitHub-CLI"};

function row(a: Account): HTMLLIElement {
  const li = clone<HTMLLIElement>(template);
  li.dataset.state = a.state;
  li.dataset.host = a.host;
  $(".account-host", li).textContent = a.host;
  const tag = $(".account-tag", li);
  tag.textContent = {signedIn: "Angemeldet", none: "Kein Konto", expired: "Abgelaufen"}[a.state] ?? "";

  const source = a.source === "env" ? `über die Variable ${a.sourceName}` : sources[a.source] ?? "";
  const borrowed = a.source === "gh" || a.source === "env";
  const parts: string[] = [];
  if (a.state === "none") {
    parts.push(a.waiting ? (a.waiting === 1 ? "1 App wartet auf eine Anmeldung" : `${a.waiting} Apps warten auf eine Anmeldung`) :
      "Keine App wartet auf eine Anmeldung");
  } else {
    if (a.login) parts.push(a.login);
    if (a.state === "expired") {
      parts.push(a.invalidSince ? `Token seit ${day.format(new Date(a.invalidSince))} ungültig` : "Token ungültig");
    } else {
      if (source) parts.push(source);
      if (a.apps) parts.push(plural(a.apps, "App", "Apps"));
    }
  }
  const detail = $(".account-detail", li);
  detail.textContent = parts.join(" · ");
  if (a.source === "gh" && a.state !== "expired") {
    // signing out of the GitHub CLI is the CLI's business: say how
    const code = document.createElement("code");
    code.textContent = "gh auth logout";
    detail.append(`${parts.length ? " · " : ""}Abmelden mit `, code);
  }

  const button = $<HTMLButtonElement>(".account-action", li);
  const action = a.state === "none" ? "Anmelden …" :
    borrowed ? (a.state === "expired" && a.source === "gh" ? "Anmelden …" : "") :
    a.state === "expired" ? "Erneuern …" : "Abmelden";
  button.hidden = !action;
  button.textContent = action;
  button.className = a.state === "none" ? "button ink account-action" : "button account-action";
  button.setAttribute("aria-label", `${action.replace(" …", "")}: ${a.host}`);
  button.addEventListener("click", async () => {
    if (action === "Abmelden") {
      button.disabled = true;
      error.textContent = "";
      try {
        await AppService.Logout(a.host);
      } catch (err) {
        error.textContent = errorText(err);
        button.disabled = false;
        return;
      }
      await fill(a.host);
      return;
    }
    // one modal at a time: the sign-in replaces the overview, which comes
    // back once it is over, unless another sign-in took its place
    dialog.close();
    await signIn({host: a.host});
    if (!signingIn()) openAccounts();
  });
  return li;
}
