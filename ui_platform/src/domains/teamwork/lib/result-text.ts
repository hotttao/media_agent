// The public Call result contains a summary of assistant ContentRefs. Present
// their text while keeping transport identities out of the result body.
export function projectCallResultText(raw: string): {
  text: string;
  truncated: boolean;
} {
  try {
    const result = JSON.parse(raw) as {
      summary?: unknown;
      truncated?: boolean;
    };
    if (typeof result.summary !== "string")
      return { text: "", truncated: result.truncated === true };
    function content(value: unknown): string {
      if (!value || typeof value !== "object") return "";
      const item = value as Record<string, unknown>;
      if (typeof item.text === "string") return item.text;
      if (typeof item.content === "string") return item.content;
      for (const key of ["blocks", "content"]) {
        if (Array.isArray(item[key]))
          return item[key].map(content).filter(Boolean).join("\n");
      }
      return "";
    }
    const text = result.summary
      .split("\n")
      .map((line) => {
        try {
          return content(JSON.parse(line));
        } catch {
          return line.trim().startsWith("{") || line.trim().startsWith("[")
            ? ""
            : line;
        }
      })
      .filter(Boolean)
      .join("\n");
    return { text, truncated: result.truncated === true };
  } catch {
    return { text: "", truncated: false };
  }
}
