import type { UniversalEvent } from "../types";

export function decodeSessionEventFrame(
  frame: string,
  cursor: number,
): { event: UniversalEvent; cursor: number } | null {
  const lines = frame.split(/\r?\n/);
  const name = lines
    .find((line) => line.startsWith("event:"))
    ?.slice(6)
    .trim();
  if (name && name !== "message") return null;
  const data = lines
    .filter((line) => line.startsWith("data:"))
    .map((line) => line.slice(5).replace(/^ /, ""))
    .join("\n");
  if (!data) return null;
  const id = lines
    .find((line) => line.startsWith("id:"))
    ?.slice(3)
    .trim();
  let sequence = cursor;
  if (id !== undefined && id !== "") {
    if (!/^\d+$/.test(id)) return null;
    sequence = Number(id);
    if (!Number.isSafeInteger(sequence) || sequence <= cursor) return null;
  }
  const event: unknown = JSON.parse(data);
  if (
    !event ||
    typeof event !== "object" ||
    !("type" in event) ||
    typeof event.type !== "string"
  )
    throw new Error("Invalid session event");
  return { event: event as UniversalEvent, cursor: sequence };
}
export async function readSessionEvents(
  response: Response,
  cursor: number,
  signal: AbortSignal,
  onEvent: (event: UniversalEvent, sequence: number) => void,
): Promise<number> {
  if (
    !response.body ||
    response.headers.get("Content-Type")?.split(";")[0].trim() !==
      "text/event-stream"
  )
    throw new Error("Event subscription is unavailable");
  const reader = response.body.getReader();
  const decoder = new TextDecoder();
  let buffer = "";
  const abort = () => {
    void reader.cancel().catch(() => {});
  };
  signal.addEventListener("abort", abort, { once: true });
  try {
    while (!signal.aborted) {
      const { value, done } = await reader.read();
      if (signal.aborted) return cursor;
      buffer += decoder.decode(value, { stream: !done });
      let boundary = /\r?\n\r?\n/.exec(buffer);
      while (boundary !== null) {
        const frame = buffer.slice(0, boundary.index);
        buffer = buffer.slice(boundary.index + boundary[0].length);
        if (frame.length > 1024 * 1024)
          throw new Error("Session event too large");
        const decoded = decodeSessionEventFrame(frame, cursor);
        if (decoded) {
          cursor = decoded.cursor;
          onEvent(decoded.event, cursor);
        }
        boundary = /\r?\n\r?\n/.exec(buffer);
      }
      if (buffer.length > 1024 * 1024)
        throw new Error("Session event too large");
      if (done) return cursor;
    }
    return cursor;
  } finally {
    signal.removeEventListener("abort", abort);
    await reader.cancel().catch(() => {});
    reader.releaseLock();
  }
}
