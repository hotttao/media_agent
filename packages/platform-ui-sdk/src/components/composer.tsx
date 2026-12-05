import type { FormEvent } from "react";

export interface ComposerProps {
  value: string;
  onChange(value: string): void;
  onSubmit(value: string): Promise<boolean>;
  onInterrupt(): Promise<void>;
  disabled?: boolean;
  running?: boolean;
  interrupting?: boolean;
  labels: {
    input: string;
    placeholder: string;
    send: string;
    stop: string;
    stopping: string;
  };
}
// Owns no draft or execution state. The host clears only the acknowledged draft.
export function Composer({
  value,
  onChange,
  onSubmit,
  onInterrupt,
  disabled = false,
  running = false,
  interrupting = false,
  labels,
}: ComposerProps) {
  function submit(event: FormEvent) {
    event.preventDefault();
    if (!disabled && !running && value.trim()) void onSubmit(value);
  }
  return (
    <form
      onSubmit={submit}
      className="flex items-end gap-2 rounded-2xl border bg-white p-2 shadow-lg shadow-slate-200/60"
    >
      <textarea
        aria-label={labels.input}
        placeholder={labels.placeholder}
        value={value}
        onChange={(event) => onChange(event.target.value)}
        disabled={disabled}
        rows={1}
        onKeyDown={(event) => {
          if (
            event.key === "Enter" &&
            !event.shiftKey &&
            !event.nativeEvent.isComposing &&
            event.keyCode !== 229
          ) {
            event.preventDefault();
            event.currentTarget.form?.requestSubmit();
          }
        }}
        className="max-h-40 min-h-11 min-w-0 flex-1 resize-none bg-transparent px-3 py-2.5 text-sm outline-none"
      />
      {running ? (
        <button
          type="button"
          onClick={() => void onInterrupt()}
          disabled={interrupting || disabled}
          aria-label={interrupting ? labels.stopping : labels.stop}
          className="rounded-lg bg-red-600 p-3 text-sm text-white disabled:opacity-50"
        >
          ■
        </button>
      ) : (
        <button
          type="submit"
          disabled={disabled || !value.trim()}
          aria-label={labels.send}
          className="rounded-lg bg-slate-900 p-3 text-sm text-white disabled:opacity-50"
        >
          ↑
        </button>
      )}
    </form>
  );
}
