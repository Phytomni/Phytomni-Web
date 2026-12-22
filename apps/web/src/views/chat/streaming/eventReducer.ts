import {
  normalizeChatContextNotice,
  type ChatContextNotice,
  type CitationDocument,
  type ClaimEvidenceItem,
  type ContentBlock,
} from "../types";
import type { AguiEvent } from "./aguiEvents";
import { parseA2uiCustomValue } from "./a2uiParse";
import {
  applyExecutionEvent,
  createExecutionRunState,
  executionEventFromAGUI,
  type ExecutionRunState,
} from "./executionEvents";
import { decodeCitationDocuments } from "../utils/format";
import {
  decodeClaimEvidenceList,
  deduplicateClaimEvidence,
} from "@/utils/citation-presentation";
import {
  decodeClaimEvidenceDeliveryEnvelope,
  type ClaimEvidenceDeliveryEnvelope,
} from "@/utils/claim-evidence-v2";

// ReducerState folds the AG-UI event stream into ordered content blocks plus
// the fields the message needs to finalize (run id, follow-ups, done/error).
export interface ReducerState {
  blocks: ContentBlock[];
  runId: string;
  followUp: string[];
  references: CitationDocument[]; // phyto.references doc_list (P1 cited streaming)
  claimEvidence: ClaimEvidenceItem[]; // phyto.claim_evidence normalized items
  claimEvidenceEnvelope?: ClaimEvidenceDeliveryEnvelope;
  claimEvidenceVerifying?: boolean;
  claimEvidenceRevision?: number;
  contextNotice?: ChatContextNotice;
  /** Durable public execution facts, separate from transcript blocks. */
  executionRun?: ExecutionRunState;
  executionContractError?: string;
  done: boolean;
  error?: { message: string };
}

export function initReducerState(): ReducerState {
  return {
    blocks: [],
    runId: "",
    followUp: [],
    references: [],
    claimEvidence: [],
    done: false,
  };
}

// reduceAGUIEvent folds one event into a NEW state (pure; never mutates input).
// UI copy is the Web app's job: tool/step blocks carry structured identifiers
// (toolName/label), not Bot-authored display strings.
export function reduceAGUIEvent(
  state: ReducerState,
  ev: AguiEvent
): ReducerState {
  const blocks = state.blocks.map((b) => ({ ...b }));
  const next: ReducerState = { ...state, blocks };
  switch (ev.type) {
    case "RunStarted": {
      // Guard against a later RunStarted (retry / duplicate frame) with a
      // blank run_id clobbering an already-captured id — mirrors the Go
      // accumulator's non-overwrite invariant.
      const rid = stringField(ev.data.run_id);
      if (rid) next.runId = rid;
      break;
    }
    case "TextMessageContent":
      appendText(blocks, "markdown", stringField(ev.data.delta));
      break;
    case "ReasoningMessageContent":
      appendText(blocks, "reasoning", stringField(ev.data.delta));
      break;
    case "ToolCallStart":
      blocks.push({
        type: "tool",
        authority: "web",
        toolName: stringField(ev.data.tool_name),
      });
      break;
    case "ToolCallResult": {
      const summary = isRecord(ev.data.result_summary)
        ? ev.data.result_summary
        : undefined;
      const count = summary?.count;
      const tool = [...blocks].reverse().find((b) => b.type === "tool");
      if (tool && typeof count === "number" && Number.isFinite(count)) {
        tool.count = count;
      }
      break;
    }
    case "StepStarted":
      blocks.push({
        type: "step",
        authority: "web",
        label: stringField(ev.data.step_name),
      });
      break;
    case "Custom": {
      const name = stringField(ev.data.name);
      const value = ev.data.value;
      if (name === "phyto.run_event") {
        const decoded = executionEventFromAGUI(ev);
        if (!decoded) break;
        if (!decoded.ok) {
          next.executionContractError = decoded.reason;
          if (next.executionRun) {
            next.executionRun = { ...next.executionRun, delivery: "degraded" };
          }
          break;
        }
        const run =
          next.executionRun?.runId === decoded.value.runId
            ? next.executionRun
            : createExecutionRunState(decoded.value.runId);
        next.executionRun = applyExecutionEvent(run, decoded.value);
        if (!next.runId) next.runId = decoded.value.runId;
      } else if (name === "phyto.follow_up" && Array.isArray(value)) {
        next.followUp = value.filter(
          (item): item is string => typeof item === "string"
        );
      } else if (name === "phyto.references" && isRecord(value)) {
        // P1 cited streaming: finalize copies these into message.doc_list so
        // the ns-aware cited render path engages (citation ns invariant).
        const references = decodeCitationDocuments(value.doc_list);
        if (references?.length) next.references = references;
      } else if (name === "phyto.claim_evidence" && isRecord(value)) {
        const frameRevision =
          typeof value.output_revision === "number" &&
          Number.isSafeInteger(value.output_revision) &&
          value.output_revision >= 0
            ? value.output_revision
            : undefined;
        if (
          frameRevision !== undefined &&
          next.claimEvidenceRevision !== undefined &&
          frameRevision < next.claimEvidenceRevision
        ) {
          break;
        }
        if (value.schema_version === 2 && "delivery_state" in value) {
          const envelopeInput = { ...value };
          delete envelopeInput.output_revision;
          const decodedEnvelope =
            decodeClaimEvidenceDeliveryEnvelope(envelopeInput);
          if (decodedEnvelope.ok) {
            next.claimEvidenceEnvelope = decodedEnvelope.value;
            next.claimEvidenceVerifying = false;
            if (frameRevision !== undefined) {
              next.claimEvidenceRevision = frameRevision;
            }
          }
          break;
        }
        if (
          value.status === "running" ||
          value.verification_status === "running"
        ) {
          next.claimEvidenceVerifying = true;
          if (frameRevision !== undefined) {
            next.claimEvidenceRevision = frameRevision;
          }
          break;
        }
        const claimEvidence = decodeClaimEvidenceList(value.claim_evidence);
        if (claimEvidence?.length) {
          next.claimEvidenceVerifying = false;
          next.claimEvidence = deduplicateClaimEvidence([
            ...next.claimEvidence,
            ...claimEvidence,
          ]);
          if (frameRevision !== undefined) {
            next.claimEvidenceRevision = frameRevision;
          }
        }
      } else if (name === "phyto.context_staged") {
        const contextNotice = decodeContextStagedValue(value);
        if (!contextNotice) break;
        if (!next.contextNotice) {
          next.contextNotice = contextNotice;
        } else if (
          next.contextNotice.rebuilt !== contextNotice.rebuilt ||
          next.contextNotice.degraded !== contextNotice.degraded
        ) {
          // Keep the first valid notice; a conflicting duplicate is not a
          // trustworthy UI signal and must not replace it.
          break;
        }
      } else if (name === "phyto.a2ui") {
        const parsed = parseA2uiCustomValue(value);
        if (parsed.ok) {
          const surface = parsed.value;
          if (
            blocks.some(
              (block) => block.a2ui?.surface.surface_id === surface.surface_id
            )
          ) {
            console.warn("[phyto.a2ui] skipped frame: duplicate_surface_id");
            break;
          }
          blocks.push({
            type: "agent-surface",
            authority: "agent",
            interactive: true,
            a2ui: {
              surface,
              state: { status: "ready", round: 1 },
            },
          });
        } else {
          // Skip bad frames; keep the stream alive. Prefer warn over throw.
          console.warn("[phyto.a2ui] skipped frame:", parsed.reason);
        }
      }
      break;
    }
    case "TextMessageStart":
      break;
    case "TextMessageEnd":
      for (const block of blocks) {
        if (block.type === "markdown") block.complete = true;
      }
      break;
    case "RunFinished":
      next.done = true;
      break;
    case "RunError":
      // RunError is terminal. Preserve the first upstream message if a
      // transport layer later tries to append a synthetic error event.
      if (!next.error) {
        next.error = {
          message: stringField(ev.data.message) || "stream error",
        };
      }
      next.done = true;
      // A failed run expires only surfaces that are still open or submitting.
      // Terminal/protocol states are preserved so a late stream error cannot
      // overwrite an already-decided interaction.
      for (const b of blocks) {
        const runtime = b.a2ui;
        if (!runtime) continue;
        const { state: surfaceState } = runtime;
        if (surfaceState.status === "ready") {
          b.a2ui = {
            surface: runtime.surface,
            state: {
              status: "expired",
              round: surfaceState.round,
              code: "run_failed",
            },
          };
        } else if (surfaceState.status === "submitting") {
          b.a2ui = {
            surface: runtime.surface,
            state: {
              status: "expired",
              round: surfaceState.round,
              actionId: surfaceState.envelope.action_id,
              code: "run_failed",
            },
          };
        }
      }
      break;
  }
  return next;
}

function decodeContextStagedValue(
  value: unknown
): ChatContextNotice | undefined {
  if (!isRecord(value)) return undefined;
  if (
    !Object.prototype.hasOwnProperty.call(value, "context_rebuilt") ||
    !Object.prototype.hasOwnProperty.call(value, "context_degraded") ||
    typeof value.context_rebuilt !== "boolean" ||
    typeof value.context_degraded !== "boolean"
  ) {
    return undefined;
  }
  return normalizeChatContextNotice(value);
}

function stringField(value: unknown): string {
  return typeof value === "string" ? value : "";
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

// appendText appends a delta to the LAST block of the given type if it is the
// tail block, otherwise starts a new one — so interleaved tool/step events
// break text into separate markdown/reasoning blocks in arrival order.
function appendText(
  blocks: ContentBlock[],
  type: "markdown" | "reasoning",
  delta: string
): void {
  if (!delta) return;
  const tail = blocks[blocks.length - 1];
  if (
    tail &&
    tail.type === type &&
    (tail.type !== "markdown" || tail.complete !== true)
  ) {
    tail.text = (tail.text ?? "") + delta;
  } else {
    blocks.push({ type, authority: "web", text: delta });
  }
}
