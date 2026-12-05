import { useState } from "react";
import type { AgentRequest } from "../types";

function textValue(value: unknown, fallback: string): string {
  return typeof value === "string" && value.trim() ? value : fallback;
}

function optionsOf(
  request: AgentRequest,
): Array<{ id: string; label: string }> {
  const options = request.payload.options;
  if (!Array.isArray(options)) return [];
  return options.flatMap((value) => {
    if (!value || typeof value !== "object") return [];
    const item = value as Record<string, unknown>;
    const id = item.option_id ?? item.optionId;
    return typeof id === "string"
      ? [
          {
            id,
            label: textValue(item.name ?? item.label ?? item.description, id),
          },
        ]
      : [];
  });
}

export function AgentRequestCard({
  request,
  onResolve,
  labels,
}: {
  request: AgentRequest;
  labels: Record<
    | "allowOnce"
    | "allowAlways"
    | "rejectOnce"
    | "rejectAlways"
    | "permission"
    | "input"
    | "failed"
    | "command"
    | "confirm"
    | "cancel"
    | "inputLabel"
    | "send",
    string
  >;
  onResolve(response: Record<string, unknown>): Promise<void>;
}) {
  const permissionLabels: Record<string, string> = {
    allow_once: labels.allowOnce,
    allow_always: labels.allowAlways,
    reject_once: labels.rejectOnce,
    reject_always: labels.rejectAlways,
  };
  const tool = request.payload.tool_call ?? request.payload.toolCall;
  const toolTitle =
    tool && typeof tool === "object"
      ? (tool as Record<string, unknown>).title
      : undefined;
  const raw =
    tool && typeof tool === "object"
      ? (tool as Record<string, unknown>).raw_input
      : undefined;
  const commandValue =
    raw && typeof raw === "object"
      ? (raw as Record<string, unknown>).command
      : undefined;
  const command =
    typeof commandValue === "string"
      ? commandValue
      : Array.isArray(commandValue) &&
          commandValue.every((part) => typeof part === "string")
        ? JSON.stringify(commandValue, null, 2)
        : "";
  const [value, setValue] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const label = textValue(
    request.payload.question ?? request.payload.prompt ?? toolTitle,
    request.request_type === "permission" ? labels.permission : labels.input,
  );
  async function resolve(response: Record<string, unknown>) {
    if (busy) return;
    setBusy(true);
    setError("");
    try {
      await onResolve(response);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : labels.failed);
      setBusy(false);
    }
  }
  return (
    <section
      aria-label={`${request.request_type} request`}
      className="rounded-2xl border border-amber-200 bg-amber-50 p-4 text-sm"
    >
      <p className="font-medium text-amber-950">{label}</p>
      {request.request_type === "permission" && command && (
        <div role="group" aria-label={labels.command}>
          <pre className="mt-3 max-h-48 overflow-auto whitespace-pre-wrap break-words rounded-lg border border-amber-200 bg-white p-3 text-xs">
            {command}
          </pre>
        </div>
      )}
      {request.request_type === "permission" && (
        <div className="mt-3 flex flex-wrap gap-2">
          {optionsOf(request).map((option) => (
            <button
              key={option.id}
              type="button"
              className="rounded-lg border border-amber-300 bg-white px-3 py-2 disabled:opacity-50"
              disabled={busy}
              onClick={() => void resolve({ option_id: option.id })}
            >
              {permissionLabels[option.label] ?? option.label}
            </button>
          ))}
        </div>
      )}
      {request.request_type === "confirm" && (
        <div className="mt-3 flex gap-2">
          <button
            type="button"
            className="rounded-lg border border-amber-300 bg-white px-3 py-2 disabled:opacity-50"
            disabled={busy}
            onClick={() => void resolve({ confirmed: true })}
          >
            {labels.confirm}
          </button>
          <button
            type="button"
            className="rounded-lg border border-amber-300 bg-white px-3 py-2 disabled:opacity-50"
            disabled={busy}
            onClick={() => void resolve({ confirmed: false })}
          >
            {labels.cancel}
          </button>
        </div>
      )}
      {request.request_type !== "permission" &&
        request.request_type !== "confirm" && (
          <form
            className="mt-3 flex gap-2"
            onSubmit={(event) => {
              event.preventDefault();
              if (value.trim()) void resolve({ value: value.trim() });
            }}
          >
            <input
              aria-label={labels.inputLabel}
              value={value}
              disabled={busy}
              onChange={(event) => setValue(event.target.value)}
              className="min-w-0 flex-1 rounded-xl border border-amber-300 bg-white px-3 py-2"
            />
            <button
              className="rounded-lg border border-amber-300 bg-white px-3 py-2 disabled:opacity-50"
              type="submit"
              disabled={busy || !value.trim()}
            >
              {labels.send}
            </button>
          </form>
        )}
      {error && <p className="mt-2 text-xs text-red-700">{error}</p>}
    </section>
  );
}
