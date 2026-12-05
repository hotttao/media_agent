import { useEffect, useRef, useSyncExternalStore } from "react";
import type { SessionRuntime } from "./session-runtime";

// Any number of views can subscribe. Only the composition owner manages lifetime.
export function useSessionState(runtime: SessionRuntime) {
  return useSyncExternalStore(
    runtime.subscribe,
    runtime.getState,
    runtime.getState,
  );
}
export function useSessionLifecycle(runtime: SessionRuntime) {
  const lease = useRef({ runtime, version: 0 });
  useEffect(() => {
    const version = lease.current.version + 1;
    lease.current = { runtime, version };
    return () =>
      queueMicrotask(() => {
        if (
          lease.current.runtime !== runtime ||
          lease.current.version === version
        )
          runtime.destroy();
      });
  }, [runtime]);
}
