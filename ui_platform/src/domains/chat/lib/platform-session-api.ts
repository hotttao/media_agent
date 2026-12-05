import type { SessionAPI } from "@media/platform-ui-sdk";
import * as client from "./chat-client";

// Bound per Workspace by the page composition root, never a global endpoint.
export function createPlatformSessionAPI(workspaceID: string): SessionAPI {
  return {
    listSessions: (signal) => client.listSessions(workspaceID, signal),
    createSession: (title, signal) =>
      client.createSession(workspaceID, title, signal),
    listMessages: client.listMessages,
    listRequests: (id, signal) =>
      client.listAgentRequests(id, undefined, signal),
    runTurn: client.runTurn,
    interrupt: client.interruptTurn,
    resume: client.resumeSession,
    resolveRequest: client.resolveAgentRequest,
    subscribe: client.subscribeSessionEvents,
  };
}
