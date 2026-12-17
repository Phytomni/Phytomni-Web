import type { ChatUIState } from "@/views/chat/types";

export interface ConsultationHandoff {
  query: string;
  preferredMode: "instant" | "expert";
}

let pendingHandoff: ConsultationHandoff | null = null;

export function stageConsultationHandoff(handoff: ConsultationHandoff): void {
  const query = handoff.query.trim();
  if (!query) {
    pendingHandoff = null;
    return;
  }
  pendingHandoff = {
    query,
    preferredMode: handoff.preferredMode,
  };
}

export function consumeConsultationHandoff(): ConsultationHandoff | null {
  const current = pendingHandoff;
  pendingHandoff = null;
  return current;
}

export function clearConsultationHandoff(): void {
  pendingHandoff = null;
}

export function applyConsultationHandoff(
  state: Pick<ChatUIState, "messageInput" | "mode" | "selectedAgent">,
  handoff: ConsultationHandoff,
  options: { instantModeEnabled: boolean; expertModeEnabled: boolean }
): boolean {
  const query = handoff.query.trim();
  if (!query) return false;
  state.messageInput = query;
  state.selectedAgent = "";
  if (handoff.preferredMode === "instant" && options.instantModeEnabled) {
    state.mode = "instant";
  } else if (options.expertModeEnabled) {
    state.mode = "expert";
  } else if (options.instantModeEnabled) {
    state.mode = "instant";
  }
  return true;
}
