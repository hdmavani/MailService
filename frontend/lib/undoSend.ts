// Undo send: how many seconds a sent message waits, so it can still be
// stopped. This browser's choice (Settings → Account); maild holds the
// message and sends it once the time is up, even if the tab closes.
const KEY = "mailservice.undoSend";

export const UNDO_SEND_CHOICES = [0, 5, 10, 20, 30] as const;
export const UNDO_SEND_DEFAULT = 10;

export function undoSendSeconds(): number {
  if (typeof window === "undefined") return UNDO_SEND_DEFAULT;
  const saved = Number.parseInt(window.localStorage.getItem(KEY) ?? "", 10);
  return (UNDO_SEND_CHOICES as readonly number[]).includes(saved) ? saved : UNDO_SEND_DEFAULT;
}

export function setUndoSendSeconds(seconds: number) {
  window.localStorage.setItem(KEY, String(seconds));
}
