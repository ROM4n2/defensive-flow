import type { StreamEvent } from "./types";

const COALESCEABLE_KINDS = new Set(["thinking", "text_delta"]);

function canMerge(a: StreamEvent, b: StreamEvent): boolean {
  return (
    COALESCEABLE_KINDS.has(a.kind) &&
    a.kind === b.kind &&
    (a.role ?? "") === (b.role ?? "") &&
    (a.profile_id ?? "") === (b.profile_id ?? "")
  );
}

function summarizeText(text: string): string {
  const firstLine =
    text
      .split(/\r?\n/)
      .map((line) => line.trim())
      .find(Boolean) ?? text.trim();
  return firstLine.length > 120 ? `${firstLine.slice(0, 120)}…` : firstLine;
}

function mergeTwo(prev: StreamEvent, next: StreamEvent): StreamEvent {
  const prevText = prev.detail ?? prev.summary ?? "";
  const nextText = next.detail ?? next.summary ?? "";
  const combined = prevText + nextText;
  return {
    ...prev,
    seq: next.seq,
    timestamp: next.timestamp,
    detail: combined,
    summary: summarizeText(combined)
  };
}

export function coalesceStreamEvents(events: StreamEvent[]): StreamEvent[] {
  const out: StreamEvent[] = [];
  for (const ev of events) {
    const last = out[out.length - 1];
    if (last && canMerge(last, ev)) {
      out[out.length - 1] = mergeTwo(last, ev);
    } else {
      out.push({ ...ev });
    }
  }
  return out;
}

export function appendCoalescedStreamEvent(
  prev: StreamEvent[],
  ev: StreamEvent,
  maxLen = 240
): StreamEvent[] {
  const last = prev[prev.length - 1];
  if (last && canMerge(last, ev)) {
    const next = prev.slice(0, -1);
    next.push(mergeTwo(last, ev));
    return next;
  }
  const appended = [...prev, { ...ev }];
  return appended.length > maxLen ? appended.slice(-maxLen) : appended;
}
