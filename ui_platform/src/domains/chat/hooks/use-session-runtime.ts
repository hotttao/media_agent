import {
  createSessionRuntime,
  useSessionLifecycle,
  useSessionState,
} from "@media/platform-ui-sdk";
import { useMemo } from "react";
import { createPlatformSessionAPI } from "../lib/platform-session-api";

// Session state is scoped by authenticated principal and Workspace, not by Slot visibility.
export function useSessionRuntime(workspaceID: string, principalID: string) {
  // biome-ignore lint/correctness/useExhaustiveDependencies: Principal changes must replace the store even when the Workspace stays the same.
  const runtime = useMemo(
    () => createSessionRuntime({ api: createPlatformSessionAPI(workspaceID) }),
    [workspaceID, principalID],
  );
  useSessionLifecycle(runtime);
  return { runtime, state: useSessionState(runtime) };
}
