import { normalizePositiveTaskRowId } from "@/api/task";
import type { ChatMessage, ChatUIState } from "../types";

export function resolveCancellableTaskRowId(
  chatState: ChatUIState
): string | null {
  const row = chatState.renderedChat?.messages.at(-1);
  if (row?.role !== "assistant") return null;
  try {
    return normalizePositiveTaskRowId(row.id ?? "");
  } catch {
    return null;
  }
}

export function applyCancelledTaskDraft(
  chatState: ChatUIState,
  rowId: string,
  stoppedLabel: string
): ChatMessage | null {
  const messages = chatState.renderedChat?.messages;
  if (!messages) return null;
  const message = messages.find((row) => {
    if (row.role !== "assistant") return false;
    try {
      return normalizePositiveTaskRowId(row.id ?? "") === rowId;
    } catch {
      return false;
    }
  });
  if (!message) return null;
  message.status = "CANCELLED";
  message.streamTerminalFailure = "cancelled";
  const content =
    typeof message.content === "string" ? message.content.trim() : "";
  if (!content) {
    message.content = stoppedLabel;
  }
  return message;
}
