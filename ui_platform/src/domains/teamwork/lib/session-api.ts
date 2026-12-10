import type { SessionAPI } from "@media/platform-ui-sdk";
import type { Run } from "../types";
import * as client from "./client";

function pause(signal: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    if (signal.aborted) {
      reject(signal.reason);
      return;
    }
    const abort = () => {
      clearTimeout(timer);
      reject(signal.reason);
    };
    const timer = setTimeout(() => {
      signal.removeEventListener("abort", abort);
      resolve();
    }, 400);
    signal.addEventListener("abort", abort, { once: true });
  });
}
// Composition supplies the existing Chat transport. Project writes exclusively
// use Project Chat Tasks; member-private Sessions never enter the chat list.
export function projectSessionAPI(
  base: SessionAPI,
  run: Pick<Run, "id" | "coordinator_session_id">,
): SessionAPI {
  let pending = "";
  function match(id: string) {
    if (id !== run.coordinator_session_id)
      throw Object.assign(new Error("Session mismatch"), { status: 403 });
  }
  return {
    ...base,
    listSessions: async (signal) =>
      (await base.listSessions(signal)).filter(
        (s) => s.id === run.coordinator_session_id,
      ),
    createSession: async () => {
      throw new Error("Create a Teamwork Run to start a session");
    },
    runTurn: async (id, text, key, signal) => {
      match(id);
      const accepted = await client.sendChat(run.id, text, key, signal);
      pending = accepted.task_id ?? accepted.id ?? "";
      if (!pending) throw new Error("Invalid project task response");
      const taskID = pending;
      try {
        for (;;) {
          const task = await client.getTask(taskID, signal);
          if (task.session_id !== id)
            throw Object.assign(new Error("Task Session mismatch"), {
              status: 403,
            });
          if (task.status === "cancelled" || task.status === "failed")
            throw Object.assign(
              new Error("Project task ended before its Turn"),
              { status: 409 },
            );
          if (task.turn_id) return task;
          await pause(signal);
        }
      } finally {
        if (pending === taskID) pending = "";
      }
    },
    interrupt: async (id, signal) => {
      match(id);
      if (pending) return client.cancelTask(pending, signal);
      return base.interrupt(id, signal);
    },
  };
}
