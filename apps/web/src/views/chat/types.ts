import type { A2uiActionTransport } from "./streaming/a2uiAction";
import type { BotInteropPayload, BotRunProjection } from "./botProjection";
import type { BotLifecycleState } from "./streaming/botLifecycleReducer";
import type { AuthorizedScientificResource } from "@/utils/scientific-markdown/types";
import type { TransferSnapshot } from "@/utils/transfer-progress";
import type {
  AnalystAgentLog,
  AgentResultDelivery,
  AssetAttachmentRef,
  ConversationArtifactLink,
  ConversationContextNotice,
} from "@/api/types";
import type {
  C3MessageClaimEvidenceRecord,
  ClaimEvidenceDeliveryEnvelope,
  DraftVerificationContext,
  VerificationRequest,
} from "@/utils/claim-evidence-v2";
import type {
  AgentStep,
  ChatContent,
  CitationDocument,
  ClaimEvidenceItem,
  StreamContentBlock,
} from "./messageTypes";
import type { AgentTaskLifecycle } from "@/api/types";
import type { ResumableUploadItem } from "./upload/types";
import type { ChatAttachmentDisplay } from "./utils/asset-attachments";
import type {
  ExecutionRunState,
  ExecutionTargetResolution,
  ExecutionWorkspaceTab,
} from "./streaming/executionEvents";
import type {
  DeepGenomeMaterialDetailState,
  DeepGenomeReferenceMaterial,
} from "@/components/research/deep-genome-report";

export type { ResumableUploadItem, UploadStatus } from "./upload/types";

export type {
  AgentStep,
  ChatContent,
  CitationDocument,
  ClaimEvidenceItem,
  ClaimRelation,
  AgentSurfaceContentBlock,
  MarkdownContentBlock,
  ReasoningContentBlock,
  StepContentBlock,
  StreamContentBlock,
  ToolContentBlock,
} from "./messageTypes";

export interface Chat {
  id: number;
  dialogue_id: string;
  title: string;
  date: string;
  messages?: ChatMessage[];
  original?: string;
  tool_name?: string;
  isSending?: boolean; // per-conversation sending state
  messageInput?: string; // per-conversation input content
  fileList?: ResumableUploadItem[]; // per-conversation upload queue
  isFavorite: boolean; // favorite state
  isPending?: boolean; // local first turn remains selectable until reconciliation
}

/**
 * Live rendered chat view for one dialogue: partial Chat metadata plus a
 * concrete messages array (streaming placeholders, blocks, A2UI surfaces).
 */
export type ChatView = Partial<Chat> & {
  messages: ChatMessage[];
};

/**
 * Runtime-only identity and uplink owned by one streamed assistant message.
 * It is intentionally not dialogue UI state: an older streamed row must keep
 * its own run while a later row starts in the same conversation.
 */
export interface A2uiRuntimeContext {
  dialogueId: string;
  messageId: string;
  runId: string;
  transport: A2uiActionTransport;
}

export type ArtifactKind = "deep-genome" | "research" | "cited-report" | null;

export type ArtifactTab = "content" | "evidence" | "activity" | "downloads";

export type StreamTerminalFailure = "run-error" | "interrupted" | "cancelled";

export interface ChatMessage {
  role: string;
  content: ChatContent;
  id?: string;
  steps?: readonly AgentStep[];
  doc_list?: readonly CitationDocument[];
  claim_evidence?: readonly ClaimEvidenceItem[];
  claim_evidence_v2?: C3MessageClaimEvidenceRecord;
  claim_evidence_envelope?: ClaimEvidenceDeliveryEnvelope;
  claim_evidence_verifying?: boolean;
  draftVerificationContext?: DraftVerificationContext;
  tableHeaders?: Array<{
    prop: string;
    label: string;
  }>;
  /** Optional Bot-provided table caption; row-count fallback is rendered in UI. */
  tableCaption?: string;
  instantMessage?: boolean;
  /** Persisted row created_at; wait-card elapsed uses this after reload. */
  created_at?: string;
  status?: string;
  upload_path?: string;
  download_path?: string; // download path
  original?: string;
  tool_name?: string;
  /** Expert routing reason from Bot conversation_context. */
  route_reason_code?: string;
  followUpQuestions?: string[]; // follow-up questions list
  showFollowUpQuestions?: boolean; // whether to show follow-up questions
  showLog?: boolean;
  /** Structured completed assets used by new turns and hydrated history. */
  attachments?: readonly ChatAttachmentDisplay[];
  /** Legacy marker metadata retained only for pre-structured history rows. */
  attachedFiles?: readonly (ChatAttachment | ResumableUploadItem)[];
  compute_resource?: string; // compute resource info
  task_id?: string; // task ID
  server_file_path?: string; // server file path
  streaming?: boolean; // true while AG-UI stream is in flight (renderer shows cursor)
  /** Last painted SSE `id:` (positive integer string) for resume Last-Event-ID. */
  streamSeq?: string;
  blocks?: StreamContentBlock[]; // typed content blocks (streaming path); content stays for the axios path
  /**
   * Runtime-only UI identity for Activity disclosure while a stream placeholder
   * has no server `id`. Stamped from the send request key; never written to
   * FormData, reactions, Artifact eligibility, or A2UI run identity.
   */
  streamPresentationKey?: string;
  /** Runtime-only static Case identity; never a persisted row or Bot run. */
  casePresentationKey?: string;
  /** Runtime-only reason that stream-origin content is terminal UI copy. */
  streamTerminalFailure?: StreamTerminalFailure;
  /** Runtime-only A2UI context sourced exclusively from stream response headers. */
  a2uiRuntime?: A2uiRuntimeContext;
  /** Sanitized Bot lifecycle snapshot; raw API envelopes never enter message state. */
  botProjection?: BotRunProjection;
  /** Monotonic report state derived from the sanitized Bot projection. */
  botLifecycle?: BotLifecycleState;
  artifacts?: readonly ConversationArtifactLink[];
  /** Preauthorized report figures; demo tapes set this, live Chat signs artifacts. */
  resources?: readonly AuthorizedScientificResource[];
  referenceMaterials?: readonly DeepGenomeReferenceMaterial[];
  delivery?: AgentResultDelivery;
  /** Bounded, localized semantic-context status from the gateway. */
  contextNotice?: ChatContextNotice;
  /** Durable public event projection for the owning Bot run. */
  executionRun?: ExecutionRunState;
  /** Finite decoder failure; raw rejected payload is never retained. */
  executionContractError?: string;
  /** Stable Bot umbrella identity used for owner-scoped history hydration. */
  botRunId?: string;
  /** Stable browser/Web/Bot execution identity. This key never changes. */
  executionId?: string;
  /** Stable ordered-conversation identity metadata shared by GET and SSE. */
  messageIndex?: number;
  sourceMessageId?: string;
  parentMessageId?: string;
  messageType?: string;
  visibility?: "user" | "collapsed";
  contentRevision?: number;
  contentOffset?: number;
  contentLength?: number;
}

export interface ChatContextNotice {
  rebuilt: boolean;
  degraded: boolean;
}

/** Convert only the public snake_case context fields into message state. */
export function normalizeChatContextNotice(
  value: unknown
): ChatContextNotice | undefined {
  if (typeof value !== "object" || value === null || Array.isArray(value)) {
    return undefined;
  }
  const record = value as Record<string, unknown>;
  const hasRebuilt = Object.prototype.hasOwnProperty.call(
    record,
    "context_rebuilt"
  );
  const hasDegraded = Object.prototype.hasOwnProperty.call(
    record,
    "context_degraded"
  );
  if (!hasRebuilt && !hasDegraded) return undefined;
  if (
    (hasRebuilt && typeof record.context_rebuilt !== "boolean") ||
    (hasDegraded && typeof record.context_degraded !== "boolean")
  ) {
    return undefined;
  }
  const notice = {
    rebuilt: record.context_rebuilt === true,
    degraded: record.context_degraded === true,
  };
  return notice.rebuilt || notice.degraded ? notice : undefined;
}

/** Backward-compatible name for the bounded stream-block union. */
export type ContentBlock = StreamContentBlock;

export interface ChatResponse extends ConversationContextNotice {
  projection?: BotRunProjection;
  query: string;
  answer: string;
  id?: string;
  task_id?: string;
  tool_name?: string;
  status?: string;
  upload_path?: string;
  download_path?: string; // download path
  steps?: readonly AgentStep[];
  reaction_type?: string; // reaction (like/dislike) state field
  compute_resource?: string; // compute resource info
  follow_up_questions?: string | string[]; // follow-up questions list
  server_file_path?: string; // server file path
  /** Bot umbrella identity; never substitute the Web row id or a task id. */
  bot_run_id?: string | null;
  /** True when a successful response cannot be polled by Bot run id. */
  tracking_degraded?: boolean;
  /** Safe Web-owned interop outcome; raw Bot metadata is never retained. */
  degraded_interop?: boolean;
  interop?: BotInteropPayload | null;
  report_revision?: number;
  request_id?: string | null;
  context_rebuilt?: boolean;
  context_degraded?: boolean;
  route_reason_code?: string;
  /** Bounded input-required surface from the Web Go gateway. */
  a2ui?: unknown;
  artifacts?: ConversationArtifactLink[];
  result_archive_v1?: boolean;
  delivery?: AgentResultDelivery;
  claim_evidence?: readonly ClaimEvidenceItem[];
  attachments?: AssetAttachmentRef[];
  schema_version?: number;
  execution_id?: string;
  event_cursor?: number;
}

export type ChatHistoryHydrationStatus =
  "new" | "loading" | "ready" | "history-empty" | "error";

export type ChatHistoryErrorKind = "request" | "decode";

export interface UploadFile {
  name: string;
  size: number;
  type: string;
  file: File;
}

/** Persisted history attachment metadata has no live browser File object. */
export interface HistoricalUploadFile {
  name: string;
  size: number;
  type: string;
  file: null;
}

export type ChatAttachment = UploadFile | HistoricalUploadFile;

export interface ChatComposerHandle {
  openHeader: () => void;
  closeHeader: () => void;
  readonly popoverVisible: boolean | undefined;
}

/**
 * Per-dialogue UI + rendered-message owner. Shell focus (currentChatId, URL,
 * scroll) is separate; only `renderedChat` owns the live message tree.
 */
export interface ChatUIState {
  isSending: boolean;
  messageInput: string;
  fileList: ResumableUploadItem[];
  /** Runtime-only duplicate attachment focus target for this dialogue. */
  focusedUploadLocalId?: string;
  /** Localized duplicate attachment announcement for this dialogue. */
  attachmentAnnouncement?: string;
  /** Revision for repeated duplicate/rejection announcements in this dialogue. */
  attachmentAnnouncementNonce: number;
  historyQuestion: readonly ChatMessage[] | null;
  /** Lifecycle of this dialogue's persisted-history reconstruction. */
  historyHydration: ChatHistoryHydrationStatus;
  /** Bounded reason for a recoverable history hydration failure. */
  historyErrorKind: ChatHistoryErrorKind | null;
  copyVisible: number;
  copyTimeRef: ReturnType<typeof setTimeout> | undefined;
  logData: Record<string, AnalystAgentLog | undefined>;
  loadingLog: Record<string, boolean>;
  refreshingMessages: Record<string, boolean>;
  /** Last sanitized lifecycle snapshot for each positive Web task-row id. */
  agentRunLifecycles: Record<string, AgentTaskLifecycle>;
  reactions: Record<string, number>;
  /** Stable enum for analyst-log errors; translate at render time. */
  logErrorKinds: Record<string, "fetch" | undefined>;
  completing: boolean;
  mode: "instant" | "expert";
  isStreaming: boolean;
  streamingMessageId: string | null;
  uploadTransfer: TransferSnapshot | null;
  selectedAgent: string;
  /** Live message tree for this dialogue; default null until hydrated. */
  renderedChat: ChatView | null;
  /** Runtime-only active send/stream request key; empty when idle. */
  activeRequestId: string;
  /** True after Stop aborted the dialogue's in-flight request. */
  generationStopped: boolean;
  /** Opaque logical turn identity retained across uncertain send retries. */
  pendingTurnId: string | null;
  /** Browser-local fingerprint paired with pendingTurnId. */
  pendingTurnFingerprint: string | null;
  /** Opaque refresh identities keyed by the durable target message ID. */
  refreshTurnIds: Record<string, string>;
  /**
   * Per-message Activity disclosure map keyed by
   * `stream:<messageKey>:activity-<startIndex>`. Owned by chatStates so A→B→A
   * restores open/closed without leaking across dialogues.
   */
  activityExpandedByMessage: Record<string, boolean>;
  artifactOpen: boolean;
  activeArtifactIdentity: string | null;
  artifactTab: ArtifactTab;
  /** Runtime-only report identities already considered for automatic opening. */
  handledArtifactIdentities: string[];
  /** Retry state remains isolated to the owning dialogue and message. */
  archiveRetryingByMessageId: Record<string, boolean>;
  /** Durable execution facts, isolated by dialogue and run identity. */
  executionRuns: Record<string, ExecutionRunState>;
  selectedExecutionRunId: string | null;
  executionWorkspaceTabs: ExecutionWorkspaceTab[];
  activeExecutionWorkspaceTab: string | null;
  executionWorkspaceOpen: boolean;
  executionRailOpen: boolean;
  transcriptScrollTop: number;
  workspaceScrollTop: number;
  executionTargetDetails: Record<string, ExecutionTargetResolution | undefined>;
  executionTargetLoading: Record<string, boolean | undefined>;
  executionTargetErrors: Record<
    string,
    "unavailable" | "forbidden" | undefined
  >;
  /** Transient material detail data, never persisted as message/history content. */
  materialDetailsByArtifact: Record<string, DeepGenomeMaterialDetailState>;
  /** Optional explicit verification controls sent separately from user query text. */
  verificationRequest?: VerificationRequest | null;
}

/** Atomic chatStates key move — neither record mutates on target-collision. */
export type RekeyChatStateOutcome =
  | { outcome: "moved" }
  | { outcome: "same-id" }
  | { outcome: "source-absent" }
  | { outcome: "target-collision" };

/** Coordinator result for a temporary → server dialogue reconciliation attempt. */
export type DialogueReconciliationResult =
  | {
      status: "reconciled";
      tempId: string;
      serverId: string;
      rekey: RekeyChatStateOutcome;
    }
  | {
      status: "retained";
      tempId: string;
      reason: "no-match" | "ambiguous" | "collision" | "unmatched";
    };
