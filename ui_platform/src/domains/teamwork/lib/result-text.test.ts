import { expect, it } from "vitest";
import { projectCallResultText } from "./result-text";

it("presents assistant content without transport identifiers", () => {
  const value = projectCallResultText(
    JSON.stringify({
      session_id: "private-id",
      task_id: "internal-id",
      summary:
        JSON.stringify({ blocks: [{ type: "text", text: '{"answer":42}' }] }) +
        "\n" +
        JSON.stringify({ text: "next message" }),
    }),
  );
  expect(value).toEqual({
    text: '{"answer":42}\nnext message',
    truncated: false,
  });
});
it("preserves plain summaries and indicates truncation without rendering broken envelopes", () => {
  expect(
    projectCallResultText(
      JSON.stringify({ summary: "plain result", truncated: true }),
    ),
  ).toEqual({ text: "plain result", truncated: true });
  expect(
    projectCallResultText(
      JSON.stringify({ summary: '{"blocks":[', truncated: true }),
    ),
  ).toEqual({ text: "", truncated: true });
  expect(projectCallResultText("invalid")).toEqual({
    text: "",
    truncated: false,
  });
});
