import {AppService, type Status, type Version} from "../backend";
import {ask, setDialogState} from "../lib/dialog";
import {$} from "../lib/dom";
import {fillPickList, type PickItem} from "../lib/picklist";
import {errorText} from "../lib/text";
import {busy} from "../state";
import {install} from "./install";
import {rowAction} from "./row";

// »Andere Version installieren …«: every release of the app, pre-releases
// included, as a pick list with one radio per release. The chosen one is
// installed the same way as an update; afterwards the row simply shows the
// newest release as an update again.

const dialog = $<HTMLDialogElement>("#versions");
const list = $<HTMLUListElement>(".versions-list", dialog);
const ok = $<HTMLButtonElement>('button[value="install"]', dialog);
const cancel = $<HTMLButtonElement>('button[value="cancel"]', dialog);
const failure = $<HTMLParagraphElement>(".field-error", dialog);

const months = ["Jan.", "Feb.", "März", "Apr.", "Mai", "Juni", "Juli", "Aug.", "Sep.", "Okt.", "Nov.", "Dez."];

// date sets a day as the forge's release pages do: »28. Sep. 2026«
function date(iso: string): string {
  const d = new Date(iso);
  return `${d.getDate()}. ${months[d.getMonth()]} ${d.getFullYear()}`;
}

export function setupVersions() {
  rowAction("versions", {
    run: chooseVersion,
    // Lieferling replacing itself with an older copy would leave you with
    // whatever that copy can do; the release page is the way for that
    update: (item, app) => (item.disabled = app.self || busy.has(app.repo)),
  });
  list.addEventListener("change", updateButton);
}

let asked = 0; // the newest question; an older answer from the forge is dropped

async function chooseVersion(app: Status) {
  const question = ++asked;
  $("#versions-title", dialog).textContent = `${app.name}: andere Version installieren`;
  list.replaceChildren();
  cancel.textContent = "Abbrechen";
  setDialogState(dialog, "loading");
  const answer = ask(dialog);

  try {
    const versions = (await AppService.Versions(app.repo)) ?? [];
    if (question !== asked || !dialog.open) return;
    if (versions.length === 0) throw new Error("Dieses Repository hat noch kein Release.");
    fillPickList(list, versions.map(item), "radio", "version");
    const preset = suggested(versions);
    if (preset) list.querySelector<HTMLInputElement>(`input[value="${CSS.escape(preset)}"]`)!.checked = true;
    setDialogState(dialog, "ready");
    updateButton();
    list.querySelector<HTMLInputElement>("input:checked, input:not(:disabled)")?.focus();
  } catch (err) {
    if (question !== asked) return;
    failure.textContent = `Releases nicht erreichbar: ${errorText(err)}`;
    cancel.textContent = "Schließen";
    setDialogState(dialog, "failed");
  }

  if (await answer !== "install" || question !== asked) return;
  const version = chosen();
  if (version) install(app.repo, {version});
}

function item(v: Version): PickItem {
  const when = v.publishedAt ? date(v.publishedAt) : "";
  if (!v.installable) {
    return {value: v.version, state: "invalid", detail: when, tag: v.prerelease, note: "Nichts für diesen Mac", disabled: true};
  }
  return {value: v.version, state: v.installed ? "known" : "new", detail: when, tag: v.prerelease, note: v.installed ? "installiert" : ""};
}

// suggested is the release below the installed one: the way back after an
// update that went wrong. Nothing is picked when nothing is installed here.
function suggested(versions: Version[]): string | undefined {
  const at = versions.findIndex((v) => v.installed);
  if (at < 0) return;
  return versions.slice(at + 1).find((v) => v.installable)?.version;
}

function chosen(): string | undefined {
  return list.querySelector<HTMLInputElement>("input:checked:not(:disabled)")?.value;
}

function updateButton() {
  const v = chosen();
  ok.textContent = v ? `${v} installieren` : "Version installieren";
  ok.disabled = !v;
}
