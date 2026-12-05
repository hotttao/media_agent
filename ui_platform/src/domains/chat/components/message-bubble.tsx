import { Transcript } from "@media/platform-ui-sdk";
import { useTranslation } from "react-i18next";
import type { ChatMessage } from "@/domains/chat/types";
export function MessageBubble({ message }: { message: ChatMessage }) {
  const { t } = useTranslation();
  return (
    <Transcript
      messages={[message]}
      labels={{
        user: t("chatSession.user"),
        assistant: t("chatSession.assistant"),
        tool: t("chatSession.tool"),
        toolCall: t("chatSession.toolCall"),
        toolResult: t("chatSession.toolResult"),
      }}
    />
  );
}
