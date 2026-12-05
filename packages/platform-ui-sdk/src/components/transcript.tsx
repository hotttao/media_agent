import type { ReactNode } from "react";
import type { ChatMessage } from "../types";

export interface MessageContent {
  type?: string | number;
  text?: string;
  output?: string;
  name?: string;
  label?: string;
  detail?: string;
  is_error?: boolean;
  status?: string;
}
export interface TranscriptProps {
  messages: ChatMessage[];
  labels: {
    user: string;
    assistant: string;
    tool: string;
    toolCall: string;
    toolResult: string;
  };
  markdown?: (text: string) => ReactNode;
  renderTool?: (part: MessageContent) => ReactNode;
  statusLabels?: Record<string, string>;
}
function parts(raw: string): MessageContent[] {
  try {
    const body: unknown = JSON.parse(raw);
    const content = Array.isArray(body)
      ? body
      : body && typeof body === "object" && "content" in body
        ? body.content
        : undefined;
    if (!Array.isArray(content))
      return [{ text: typeof body === "string" ? body : raw }];
    const status =
      body &&
      !Array.isArray(body) &&
      typeof body === "object" &&
      "status" in body &&
      typeof body.status === "string"
        ? body.status
        : undefined;
    return content
      .filter(
        (value): value is MessageContent =>
          !!value && typeof value === "object",
      )
      .map((part) => ({
        type:
          typeof part.type === "string" || typeof part.type === "number"
            ? part.type
            : undefined,
        text: typeof part.text === "string" ? part.text : undefined,
        output: typeof part.output === "string" ? part.output : undefined,
        name: typeof part.name === "string" ? part.name : undefined,
        label: typeof part.label === "string" ? part.label : undefined,
        detail: typeof part.detail === "string" ? part.detail : undefined,
        is_error: part.is_error === true,
        status: part.is_error
          ? "failed"
          : typeof part.status === "string"
            ? part.status
            : status,
      }));
  } catch {
    return [{ text: raw }];
  }
}
export function Transcript({
  messages,
  labels,
  markdown,
  renderTool,
  statusLabels = {},
}: TranscriptProps) {
  return (
    <div className="space-y-4" role="log" aria-live="polite">
      {messages.map((message) => (
        <article
          key={message.id}
          className={`flex min-w-0 ${message.role === "user" ? "justify-end" : "justify-start"}`}
        >
          <div
            className={`min-w-0 max-w-[82%] whitespace-pre-wrap rounded-2xl px-4 py-3 text-sm leading-6 shadow-sm [overflow-wrap:anywhere] ${message.role === "user" ? "bg-slate-900 text-white" : message.role === "tool" ? "border bg-amber-50 text-amber-950" : "border bg-white"}`}
          >
            <div className="mb-1 text-[10px] font-semibold uppercase tracking-[0.16em] opacity-55">
              {labels[message.role]}
            </div>
            {parts(message.content_json).map((part, index) => {
              if (part.type === "tool_call" || part.type === "tool_result")
                return (
                  <div
                    key={index}
                    className="min-w-0 rounded-lg border p-2"
                    data-testid="tool-content"
                  >
                    {renderTool ? (
                      renderTool(part)
                    ) : (
                      <>
                        <strong>
                          {part.name ??
                            part.label ??
                            (part.type === "tool_call"
                              ? labels.toolCall
                              : labels.toolResult)}
                        </strong>
                        {part.status && (
                          <span className="ml-2 text-xs opacity-70">
                            {statusLabels[part.status] ?? part.status}
                          </span>
                        )}
                        {typeof part.output === "string" && (
                          <pre className="max-h-72 overflow-auto whitespace-pre-wrap [overflow-wrap:anywhere]">
                            {part.output}
                          </pre>
                        )}
                        {typeof part.text === "string" && (
                          <div>{part.text}</div>
                        )}
                      </>
                    )}
                  </div>
                );
              const text =
                typeof part.text === "string"
                  ? part.text
                  : typeof part.output === "string"
                    ? part.output
                    : typeof part.label === "string"
                      ? part.label
                      : "";
              return <div key={index}>{markdown ? markdown(text) : text}</div>;
            })}
          </div>
        </article>
      ))}
    </div>
  );
}
