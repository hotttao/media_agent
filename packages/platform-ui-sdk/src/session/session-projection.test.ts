import { mergeHistory, projectEvent } from "@media/platform-ui-sdk";
import { expect, it } from "vitest";
import type { ChatMessage } from "../types";

it("merges transient deltas, complete tools, and persisted replay without duplicate items", () => {
  let messages: ChatMessage[] = [];
  messages = projectEvent(messages, {
    type: "item.delta",
    item_id: "a",
    delta: { text: "Hel" },
  });
  messages = projectEvent(messages, {
    type: "item.delta",
    item_id: "a",
    delta: { text: "lo" },
  });
  expect(messages).toHaveLength(1);
  expect(messages[0].content_json).toContain("Hello");
  messages = projectEvent(messages, {
    type: "item.completed",
    item: { item_id: "a", content: [{ text: "Hello" }] },
  });
  const persisted = { ...messages[0], id: "persisted", sequence: 1 };
  messages = mergeHistory([persisted], messages);
  expect(messages).toHaveLength(1);
  expect(
    projectEvent(messages, {
      type: "item.delta",
      item_id: "a",
      delta: { text: " replay" },
    }),
  ).toEqual(messages);
  expect(
    projectEvent(messages, {
      type: "item.completed",
      item: {
        item_id: "tool",
        kind: "tool_call",
        content: [{ type: "tool_call", name: "Read" }],
      },
    }),
  ).toHaveLength(2);
});
