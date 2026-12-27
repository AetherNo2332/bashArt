import type { Snapshot } from "../frames.js";

// The title rides on the first answer. No additional model step, tools or user-visible event.
export const TITLE_INSTRUCTION = [
  "When giving the final answer, put <session_title>short topic</session_title> on its own first line, then give the normal answer.",
  "Replace short topic with a concrete title in the user's language (4–16 Chinese characters or up to 6 words).",
  "Omit private identifiers, credentials and formatting. Never add this line to tool calls.",
].join(" ");

export function shouldTitleSession(snapshot: Snapshot): boolean {
  return snapshot.scope.type === "home" && snapshot.scope.id === "self" &&
    snapshot.history.length === 0 && !snapshot.recovery?.checkpoint &&
    !snapshot.recovery?.entries.some(entry => entry.run_id !== snapshot.run_id);
}

export function splitSessionTitle(text: string): { text: string; title?: string } {
  const prefix = /^\s*<session_title>([\s\S]*?)<\/session_title>\s*/i.exec(text);
  if (!prefix) return { text };
  const body = text.slice(prefix[0].length);
  const title = prefix[1]!.trim().replace(/[ \t]+/g, " ");
  if (!title || title === "short topic" || [...title].length > 48 || /[<>\p{Cc}\p{Zl}\p{Zp}\p{Bidi_Control}]/u.test(title)) {
    return { text: body };
  }
  return { text: body, title };
}
