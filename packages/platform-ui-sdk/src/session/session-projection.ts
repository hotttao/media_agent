import type { ChatMessage, UniversalEvent } from "../types";
export function createClientId(): string {
  if (typeof globalThis.crypto?.randomUUID === "function") {
    return globalThis.crypto.randomUUID();
  }
  const bytes = new Uint8Array(16);
  if (typeof globalThis.crypto?.getRandomValues === "function") {
    globalThis.crypto.getRandomValues(bytes);
  } else {
    for (let index = 0; index < bytes.length; index += 1) {
      bytes[index] = Math.floor(Math.random() * 256);
    }
  }
  bytes[6] = (bytes[6] & 0x0f) | 0x40;
  bytes[8] = (bytes[8] & 0x3f) | 0x80;
  const hex = Array.from(bytes, (value) =>
    value.toString(16).padStart(2, "0"),
  ).join("");
  return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`;
}

function itemID(message: ChatMessage): string | undefined {
  try {
    const body = JSON.parse(message.content_json);
    return !Array.isArray(body) && typeof body?.item_id === "string"
      ? body.item_id
      : undefined;
  } catch {
    return undefined;
  }
}
export function mergeHistory(
  history: ChatMessage[],
  current: ChatMessage[],
): ChatMessage[] {
  const persisted = new Set(history.map(itemID).filter(Boolean));
  return [
    ...history,
    ...current.filter(
      (m) => m.id.startsWith("live:") && !persisted.has(itemID(m)),
    ),
  ];
}
export function projectEvent(
  messages: ChatMessage[],
  event: UniversalEvent,
): ChatMessage[] {
  if (!event.type.startsWith("item.")) return messages;
  const id = event.item?.item_id ?? event.item_id;
  if (!id) return messages;
  const existing = messages.find((m) => itemID(m) === id);
  if (existing && !existing.id.startsWith("live:")) return messages;
  let item = event.item;
  if (event.type === "item.delta" && event.delta?.text) {
    let old = {
      item_id: id,
      role: "assistant",
      content: [{ type: "text", text: "" }],
    };
    try {
      if (existing) old = JSON.parse(existing.content_json);
    } catch {
      /* fresh delta */
    }
    item = {
      ...old,
      content: [
        {
          type: "text",
          text: (old.content?.[0]?.text ?? "") + event.delta.text,
        },
      ],
    };
  }
  if (!item) return messages;
  const next: ChatMessage = {
    id: "live:" + id,
    turn_id: "streaming",
    role:
      String(item.role).toLowerCase().includes("tool") ||
      item.kind === "tool_result"
        ? "tool"
        : item.role === "user"
          ? "user"
          : "assistant",
    content_json: JSON.stringify({ ...item, item_id: id }),
    sequence: 0,
    created_at: 0,
  };
  return existing
    ? messages.map((m) => (m.id === existing.id ? next : m))
    : [...messages, next];
}
