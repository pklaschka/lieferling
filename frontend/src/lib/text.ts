export function errorText(err: unknown): string {
  const msg = err instanceof Error ? err.message : String(err);
  return msg.replace(/^[a-z]+:\s*/i, "") || "Unbekannter Fehler";
}

export function plural(n: number, one: string, many: string) {
  return `${n} ${n === 1 ? one : many}`;
}

const months = ["Jan.", "Feb.", "März", "Apr.", "Mai", "Juni", "Juli", "Aug.", "Sep.", "Okt.", "Nov.", "Dez."];

// date sets a day as the forge's release pages do: »28. Sep. 2026«; without
// the year when withYear is false
export function date(iso: string, withYear = true): string {
  const d = new Date(iso);
  const day = `${d.getDate()}. ${months[d.getMonth()]}`;
  return withYear ? `${day} ${d.getFullYear()}` : day;
}
