import { AgentRequestCard as SharedAgentRequestCard } from "@media/platform-ui-sdk";
import { useTranslation } from "react-i18next";
import type { AgentRequest } from "@/domains/chat/types";
export function AgentRequestCard(props: {
  request: AgentRequest;
  onResolve(response: Record<string, unknown>): Promise<void>;
}) {
  const { t } = useTranslation();
  return (
    <SharedAgentRequestCard
      {...props}
      labels={{
        allowOnce: t("agentRequest.allowOnce"),
        allowAlways: t("agentRequest.allowAlways"),
        rejectOnce: t("agentRequest.rejectOnce"),
        rejectAlways: t("agentRequest.rejectAlways"),
        permission: t("agentRequest.permission"),
        input: t("agentRequest.input"),
        failed: t("agentRequest.failed"),
        command: t("agentRequest.command"),
        confirm: t("agentRequest.confirm"),
        cancel: t("agentRequest.cancel"),
        inputLabel: t("agentRequest.inputLabel"),
        send: t("agentRequest.send"),
      }}
    />
  );
}
