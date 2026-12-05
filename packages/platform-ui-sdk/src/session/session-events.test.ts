import { expect, it } from "vitest";
import { decodeSessionEventFrame, readSessionEvents } from "./session-events";

it("advances only safe durable ids and ignores duplicate/control frames", () => {
  expect(decodeSessionEventFrame("event: heartbeat\ndata: {}", 7)).toBeNull();
  expect(
    decodeSessionEventFrame('id: 7\ndata: {"type":"turn.completed"}', 7),
  ).toBeNull();
  expect(
    decodeSessionEventFrame('id: 8e0\ndata: {"type":"turn.completed"}', 7),
  ).toBeNull();
  expect(
    decodeSessionEventFrame('data: {"type":"item.delta"}', 7)?.cursor,
  ).toBe(7);
  expect(
    decodeSessionEventFrame('id: 8\ndata: {"type":"item.completed"}', 7)
      ?.cursor,
  ).toBe(8);
});
it("decodes split UTF-8 frames and releases the body when canceled", async () => {
  const encoder = new TextEncoder();
  const bytes = encoder.encode(
    'id: 8\r\ndata: {"type":"item.delta","delta":{"text":"你好"}}\r\n\r\n',
  );
  const data = new ReadableStream<Uint8Array>({
    start(controller) {
      for (const byte of bytes) controller.enqueue(new Uint8Array([byte]));
      controller.close();
    },
  });
  const events: string[] = [];
  expect(
    await readSessionEvents(
      new Response(data, { headers: { "Content-Type": "text/event-stream" } }),
      7,
      new AbortController().signal,
      (event) => events.push(event.delta?.text ?? ""),
    ),
  ).toBe(8);
  expect(events).toEqual(["你好"]);
  let canceled = false;
  const controller = new AbortController();
  const stream = new ReadableStream({
    cancel() {
      canceled = true;
    },
  });
  const pending = readSessionEvents(
    new Response(stream, { headers: { "Content-Type": "text/event-stream" } }),
    0,
    controller.signal,
    () => {},
  );
  controller.abort();
  await pending;
  expect(canceled).toBe(true);
});
