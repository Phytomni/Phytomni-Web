<template>
  <div
    v-if="routingNotice"
    class="routing-notice"
    :role="message.route_reason_code === 'CHAT_FALLBACK' ? 'status' : undefined"
    data-testid="routing-notice"
  >
    {{ routingNotice }}
  </div>
  <div
    v-if="message.contextNotice?.degraded"
    class="context-degraded"
    role="status"
  >
    {{ $t("chat.contextDegraded") }}
  </div>
  <p
    v-if="showReportUnavailable"
    class="agent-lifecycle"
    data-test="report-unavailable"
    role="status"
  >
    {{ t(reportPresentation.labelKey) }}
  </p>
  <BotReportWarnings :warning-keys="reportPresentation.warningKeys" />
  <!-- User message, lifecycle-owned DeepGenome, or an answer without reasoning steps -->
  <div
    v-if="
      message.role === 'user' ||
      hasArtifactPresentation ||
      isDeepGenomeMessage ||
      isResearchNonterminal ||
      (!message.steps && !message.tableHeaders)
    "
    :class="[
      'message-text',
      message.role === 'user'
        ? 'phy-bubble-user has-user'
        : !showArtifactPreview && 'phy-bubble-assistant',
    ]"
  >
    <!-- Streaming assistant messages (AG-UI content blocks) render via
         StreamMessage. Pass page ns=m${index} only when doc_list is nonempty so
         [N] stays literal until real reference rows exist; after the finalizer
         assigns phyto.references → doc_list, the same blocks rerender to
         #m<index>-ref-N links. Live-session only — history reload does not
         invent persisted streaming references. -->
    <div
      v-if="showLeadingLifecycleStatus"
      class="agent-lifecycle"
      role="status"
      aria-live="polite"
    >
      {{ $t(lifecycleLabel) }}
    </div>
    <template v-if="isResearchNonterminal && !hasArtifactPresentation" />
    <StreamMessage
      v-else-if="
        message.role === 'assistant' &&
        (message.streaming || (message.blocks && message.blocks.length))
      "
      :blocks="message.blocks || []"
      :references="message.doc_list"
      :claim-evidence="message.claim_evidence"
      :claim-evidence-v2="message.claim_evidence_v2"
      :claim-evidence-envelope="message.claim_evidence_envelope"
      :claim-evidence-verifying="message.claim_evidence_verifying"
      :draft-verification-context="message.draftVerificationContext"
      :account-scope="accountScope"
      :chat-id="chatId"
      :ns="message.doc_list?.length ? 'm' + index : undefined"
      :message-id="message.id"
      :stream-presentation-key="message.streamPresentationKey"
      :activity-expanded-by-message="activityExpandedByMessage"
      :streaming="!!message.streaming"
      :message-status="message.status"
      :stream-terminal-failure="message.streamTerminalFailure"
      @update:activity-expanded="onActivityExpanded"
      @a2ui-action="(event) => emit('a2ui-action', event)"
      @a2ui-retry="(surfaceId) => emit('a2ui-retry', surfaceId)"
      @citation-activate="(activation) => emit('citation-activate', activation)"
      @approve-draft="(binding) => emit('approve-draft', binding)"
      @request-supplement="(req) => emit('request-supplement', req)"
      @request-recheck="(req) => emit('request-recheck', req)"
    />
    <!-- GeneNetworkAgent image display -->
    <div
      v-else-if="
        message.role === 'assistant' &&
        message.tool_name === 'GeneNetworkAgent' &&
        !artifactPreview
      "
      class="gene-network-images"
    >
      <div
        v-if="lifecycleLabel"
        class="agent-lifecycle"
        role="status"
        aria-live="polite"
      >
        {{ $t(lifecycleLabel) }}
      </div>
      <ScientificMarkdownTypewriter
        v-if="hasSpecializedReport && message?.instantMessage && isLastMessage"
        :source="chatContentToText(message.content)"
        :citation-namespace="'m' + index"
        surface="chat"
        @finish="emit('finish')"
      />
      <ScientificMarkdown
        v-else-if="hasSpecializedReport"
        :source="chatContentToText(message.content)"
        :citation-namespace="'m' + index"
        surface="chat"
      />
      <div
        v-if="
          !isTerminalLifecycle &&
          (geneNetworkImagesLoading[message.id || ''] ||
            awaitingSpecializedImages)
        "
        class="images-loading"
      >
        <el-icon class="is-loading"><Loading /></el-icon>
        {{ $t("common.loading") }}
      </div>
      <div
        v-else-if="
          !isTerminalLifecycle &&
          geneNetworkImages[message.id || '']?.length > 0
        "
        class="images-container"
      >
        <img
          v-for="(imgUrl, imgIndex) in geneNetworkImages[message.id || '']"
          :key="imgIndex"
          :src="imgUrl"
          :alt="$t('chat.resultImageAlt', { index: imgIndex + 1 })"
          class="result-image"
        />
      </div>
      <div v-else-if="shouldShowSpecializedNoData" class="no-images">
        {{ $t("common.noData") }}
      </div>
    </div>
    <!-- DigitalDesignAgent image display -->
    <div
      v-else-if="
        message.role === 'assistant' &&
        message.tool_name === 'DigitalDesignAgent' &&
        !artifactPreview
      "
      class="gene-network-images"
    >
      <div
        v-if="lifecycleLabel"
        class="agent-lifecycle"
        role="status"
        aria-live="polite"
      >
        {{ $t(lifecycleLabel) }}
      </div>
      <ScientificMarkdownTypewriter
        v-if="hasSpecializedReport && message?.instantMessage && isLastMessage"
        :source="chatContentToText(message.content)"
        :citation-namespace="'m' + index"
        surface="chat"
        @finish="emit('finish')"
      />
      <ScientificMarkdown
        v-else-if="hasSpecializedReport"
        :source="chatContentToText(message.content)"
        :citation-namespace="'m' + index"
        surface="chat"
      />
      <div
        v-if="
          !isTerminalLifecycle &&
          (digitalDesignImagesLoading[message.id || ''] ||
            awaitingSpecializedImages)
        "
        class="images-loading"
      >
        <el-icon class="is-loading"><Loading /></el-icon>
        {{ $t("common.loading") }}
      </div>
      <div
        v-else-if="
          !isTerminalLifecycle &&
          digitalDesignImages[message.id || '']?.length > 0
        "
        class="images-container"
      >
        <img
          v-for="(imgUrl, imgIndex) in digitalDesignImages[message.id || '']"
          :key="imgIndex"
          :src="imgUrl"
          :alt="$t('chat.resultImageAlt', { index: imgIndex + 1 })"
          class="result-image"
        />
      </div>
      <div v-else-if="shouldShowSpecializedNoData" class="no-images">
        {{ $t("common.noData") }}
      </div>
    </div>
    <ResearchArtifactPreview
      v-else-if="hasArtifactPresentation && artifactPreview"
      :title="artifactPreview.title"
      :kind="artifactPreview.kind"
      :summary="artifactPreview.summary"
      :open-label="artifactPreview.openLabel"
      :format-scientific-agent-name="
        message.tool_name === 'InSilicoResearchAgent'
      "
      @open="emit('open-artifact')"
    />
    <template v-else-if="isDeepGenomeMessage">
      <template v-if="hasMeaningfulDeepGenomeReport">
        <DeepGenomeResultViewer
          ref="deepGenomeViewerRef"
          :markdown="
            artifactPresentation?.report ?? chatContentToText(message.content)
          "
          :references="message.doc_list || []"
          :resources="message.resources ?? []"
          :ns="'m' + index"
          :rendering-file-id="deepGenomeRowId"
          :show-actions="showDeepGenomeFinalActions"
          :show-references="hasDeepGenomeReferences"
          embedded
        />
        <ClaimEvidencePanel
          v-if="
            message.claim_evidence?.length ||
            message.claim_evidence_v2 ||
            message.claim_evidence_envelope ||
            message.claim_evidence_verifying ||
            message.draftVerificationContext
          "
          :claim-evidence="message.claim_evidence"
          :claim-evidence-v2="message.claim_evidence_v2"
          :claim-evidence-envelope="message.claim_evidence_envelope"
          :verifying="message.claim_evidence_verifying"
          :draft-context="message.draftVerificationContext"
          :account-scope="accountScope"
          :chat-id="chatId"
          :references-count="message.doc_list?.length ?? 0"
          :ns="'m' + index"
          @focus-reference="focusDeepGenomeReference"
          @approve-draft="(binding) => emit('approve-draft', binding)"
          @request-supplement="(req) => emit('request-supplement', req)"
          @request-recheck="(req) => emit('request-recheck', req)"
        />
      </template>
      <p
        v-else-if="showDeepGenomeResultUnavailable"
        class="deep-genome-result-unavailable"
      >
        {{ $t("chat.lifecycle.resultUnavailable") }}
      </p>
    </template>
    <CitedAnswer
      v-else-if="
        ((message.doc_list && message.doc_list.length > 0) ||
          (message.claim_evidence && message.claim_evidence.length > 0) ||
          message.claim_evidence_v2 ||
          message.claim_evidence_envelope ||
          message.claim_evidence_verifying ||
          message.draftVerificationContext) &&
        message.role === 'assistant'
      "
      :content="chatContentToText(message.content)"
      :references="message.doc_list"
      :claim-evidence="message.claim_evidence"
      :claim-evidence-v2="message.claim_evidence_v2"
      :claim-evidence-envelope="message.claim_evidence_envelope"
      :claim-evidence-verifying="message.claim_evidence_verifying"
      :draft-verification-context="message.draftVerificationContext"
      :account-scope="accountScope"
      :chat-id="chatId"
      :ns="'m' + index"
      surface="chat"
      :instant-message="(message?.instantMessage && isLastMessage) || false"
      @finish="emit('finish')"
      @approve-draft="(binding) => emit('approve-draft', binding)"
      @request-supplement="(req) => emit('request-supplement', req)"
      @request-recheck="(req) => emit('request-recheck', req)"
    />
    <template v-else-if="hidePlaceholderBody" />
    <ScientificMarkdownTypewriter
      v-else-if="message?.instantMessage && isLastMessage"
      :source="chatContentToText(message.content)"
      :citation-namespace="'m' + index"
      surface="chat"
      @finish="emit('finish')"
    />
    <ScientificMarkdown
      v-else
      :source="chatContentToText(message.content)"
      :citation-namespace="'m' + index"
      surface="chat"
    />
  </div>
  <!-- Table data display -->
  <div v-else-if="message.tableHeaders" class="table-response">
    <figure class="chat-data-figure">
      <figcaption :id="'table-caption-' + index">
        {{ tableCaptionText }}
      </figcaption>
      <PhyTableFrame>
        <el-table
          :data="tableRows"
          border
          class="chat-data-table"
          header-cell-class-name="chat-table-header-cell"
          max-height="min(24rem, 55vh)"
          style="width: 100%"
        >
          <el-table-column
            v-for="header in message.tableHeaders"
            :key="header.prop"
            :prop="header.prop"
            :label="humanizeTableHeaderLabel(header.label)"
            min-width="140"
          />
        </el-table>
      </PhyTableFrame>
    </figure>
  </div>
  <!-- Assistant answer with reasoning steps; currently unused 2025/07/21 -->
  <div v-else class="ai-response">
    <!-- Reasoning steps -->
    <div v-if="message.steps && message.steps.length > 0">
      <div class="steps-title">{{ $t("chat.stepResult") }}:</div>
      <div
        v-for="(step, stepIndex) in message.steps"
        :key="stepIndex"
        class="step-item"
      >
        <div v-if="stepIndex === 0" class="step-label">
          {{ $t("chat.useTool") }}
        </div>
        <div v-else class="step-label">
          {{ $t("chat.stepResult") }}
        </div>
        <div class="step-text">{{ step }}</div>
      </div>
    </div>
    <!-- Final answer -->
    <div class="final-answer">
      <ScientificMarkdownTypewriter
        v-if="message?.instantMessage && isLastMessage"
        :source="chatContentToText(message.content)"
        :citation-namespace="'m' + index"
        surface="chat"
        @finish="emit('finish')"
      />
      <ScientificMarkdown
        v-else
        :source="chatContentToText(message.content)"
        :citation-namespace="'m' + index"
        surface="chat"
      />
    </div>
  </div>
  <ResultArchiveDelivery
    v-if="message.role === 'assistant' && archiveDelivery"
    :delivery="archiveDelivery"
    :artifacts="message.artifacts ?? []"
    :retrying="archiveRetrying"
    @download="emit('download-result-archive', $event)"
    @retry="emit('retry-result-archive')"
  />
</template>

<script setup lang="ts">
import { Loading } from "@element-plus/icons-vue";
import ScientificMarkdown from "@/components/ScientificMarkdown.vue";
import ScientificMarkdownTypewriter from "@/components/ScientificMarkdownTypewriter.vue";
import CitedAnswer from "@/components/CitedAnswer.vue";
import ClaimEvidencePanel from "@/components/ClaimEvidencePanel.vue";
import DeepGenomeResultViewer from "@/components/DeepGenomeResultViewer.vue";
import ResearchArtifactPreview from "@/components/research/ResearchArtifactPreview.vue";
import BotReportWarnings from "@/components/research/BotReportWarnings.vue";
import ResultArchiveDelivery from "@/components/research/ResultArchiveDelivery.vue";
import { PhyTableFrame } from "@/components/shell";
import StreamMessage from "./StreamMessage.vue";
import { computed, ref, type ComponentPublicInstance } from "vue";
import { useI18n } from "vue-i18n";
import { focusReferenceRows } from "@/utils/scientific-markdown/reference-focus";
import type { AgentTaskLifecycle, ConversationArtifactLink } from "@/api/types";
import type { ChatMessage } from "../types";
import {
  CANONICAL_AGENT_DISPLAY_NAMES,
  CANONICAL_AGENT_ZH_NAMES,
  isCanonicalAgentTool,
} from "@/constants/agents";
import type { A2uiSurfaceActionEvent } from "../composables/useA2uiInteraction";
import type {
  DraftApprovalBinding,
  VerificationRequest,
} from "@/utils/claim-evidence-v2";
import type { ScientificCitationActivation } from "@/utils/scientific-markdown/types";
import { chatContentToRows, chatContentToText } from "../messageTypes";
import { humanizeTableHeaderLabel } from "../utils/format";
import { normalizePositiveTaskRowId } from "@/api/task";
import {
  artifactPresentationForMessage,
  isDeepGenomeTransportPlaceholder,
  isMeaningfulDeepGenomeReport,
} from "../utils/artifact-policy";
import { isApprovedReportText } from "../utils/valid-report-ledger";
import {
  reportLifecycleForMessage,
  reportPresentationFor,
} from "../utils/report-presentation";

const props = defineProps<{
  message: ChatMessage;
  index: number;
  isLastMessage: boolean;
  artifactPreview?: {
    title: string;
    kind: string;
    summary: string;
    openLabel: string;
  } | null;
  activityExpandedByMessage?: Record<string, boolean>;
  geneNetworkImages: Record<string, string[]>;
  geneNetworkImagesLoading: Record<string, boolean>;
  digitalDesignImages: Record<string, string[]>;
  digitalDesignImagesLoading: Record<string, boolean>;
  lifecycle?: AgentTaskLifecycle;
  archiveRetrying?: boolean;
  accountScope?: string;
  chatId?: string;
}>();

const emit = defineEmits<{
  finish: [];
  "open-artifact": [];
  "download-result-archive": [artifact: ConversationArtifactLink];
  "retry-result-archive": [];
  "update:activity-expanded": [stateKey: string, expanded: boolean];
  "a2ui-action": [event: A2uiSurfaceActionEvent];
  "a2ui-retry": [surfaceId: string];
  "citation-activate": [activation: ScientificCitationActivation];
  "approve-draft": [payload: DraftApprovalBinding];
  "request-supplement": [payload: VerificationRequest];
  "request-recheck": [payload: VerificationRequest];
}>();

const { t, locale } = useI18n();
const deepGenomeViewerRef = ref<ComponentPublicInstance | null>(null);

function focusDeepGenomeReference(refIndex: number): void {
  const viewerEl = deepGenomeViewerRef.value?.$el;
  if (!(viewerEl instanceof HTMLElement)) return;
  focusReferenceRows({
    root: viewerEl,
    namespace: `m${props.index}`,
    indices: [refIndex],
  });
}

const tableRows = computed(() => chatContentToRows(props.message.content));
const tableCaptionText = computed(() => {
  const titled = props.message.tableCaption?.trim();
  if (titled) return titled;
  return t("chat.tableRowCount", { count: tableRows.value.length });
});

const onActivityExpanded = (stateKey: string, expanded: boolean) => {
  emit("update:activity-expanded", stateKey, expanded);
};

const routingNotice = computed(() => {
  if (props.message.role !== "assistant") return "";
  const reason = props.message.route_reason_code;
  if (reason === "CHAT_FALLBACK") {
    return t("chat.routingFallbackChat");
  }
  const pendingAgent =
    !reason && !props.message.executionId && isActiveLifecycle.value;
  if (
    reason !== "ROUTER_SELECTED" &&
    reason !== "EXPLICIT_SELECTION" &&
    !pendingAgent
  ) {
    return "";
  }
  const tool = props.message.tool_name;
  if (!isCanonicalAgentTool(tool)) return "";
  const agent =
    locale.value === "zh-CN"
      ? CANONICAL_AGENT_ZH_NAMES[tool]
      : CANONICAL_AGENT_DISPLAY_NAMES[tool];
  return t("chat.routingSelectedAgent", { agent });
});

// Canonical tool_name spelling: 'DeepGenomeAgent'.
const isDeepGenomeMessage = computed(
  () =>
    props.message.role === "assistant" &&
    props.message.tool_name === "DeepGenomeAgent"
);
const isResearchMessage = computed(
  () =>
    props.message.role === "assistant" &&
    props.message.tool_name === "InSilicoResearchAgent"
);
const artifactPresentation = computed(() =>
  artifactPresentationForMessage(props.message)
);
const reportLifecycle = computed(() =>
  reportLifecycleForMessage(props.message)
);
const reportPresentation = computed(() =>
  reportPresentationFor(
    {
      ...reportLifecycle.value,
      status: effectiveLifecyclePhase.value ?? reportLifecycle.value.status,
    },
    artifactPresentation.value ?? undefined,
    props.message.tool_name
  )
);
const showReportUnavailable = computed(
  () =>
    props.message.role === "assistant" &&
    Boolean(
      reportLifecycle.value.report ||
      reportLifecycle.value.reportWarningCodes?.length
    ) &&
    !reportPresentation.value.active &&
    !reportPresentation.value.reportText
);
const archiveDelivery = computed(
  () => props.message.delivery ?? reportLifecycle.value.delivery
);
const hasArtifactPresentation = computed(
  () => artifactPresentation.value !== null
);
const hasMeaningfulDeepGenomeReport = computed(
  () =>
    isDeepGenomeMessage.value &&
    (artifactPresentation.value?.kind === "deep-genome" ||
      isMeaningfulDeepGenomeReport(props.message.content))
);
const hasDeepGenomeReferences = computed(
  () => isDeepGenomeMessage.value && (props.message.doc_list?.length ?? 0) > 0
);
// Rendering files belong to question_agent_logs, not V2 timeline messages.
const deepGenomeRowId = computed(() => {
  const { id, executionId } = props.message;
  if (!id || executionId) return undefined;
  try {
    return normalizePositiveTaskRowId(id);
  } catch {
    return undefined;
  }
});

function messageLifecyclePhase(): AgentTaskLifecycle["phase"] | null {
  const status = props.message.status?.trim().toUpperCase();
  if (
    status === "ADMITTED" ||
    status === "QUEUED" ||
    status === "DISPATCHING" ||
    status === "PENDING" ||
    status === "SUBMITTED"
  ) {
    return "PREPARING";
  }
  if (status === "TIMEOUT" || status === "TIMED_OUT") return "TIMED_OUT";
  if (status === "CANCELED") return "CANCELLED";
  if (
    isResearchMessage.value &&
    (status === "RESOLVING_INPUTS" || status === "PLANNING")
  ) {
    return status;
  }
  if (
    status === "PREPARING" ||
    status === "RUNNING" ||
    status === "FINALIZING" ||
    status === "SUCCEEDED" ||
    status === "FAILED" ||
    status === "TIMED_OUT" ||
    status === "CANCELLED"
  ) {
    return status;
  }
  if (
    isDeepGenomeMessage.value &&
    !hasMeaningfulDeepGenomeReport.value &&
    isDeepGenomeTransportPlaceholder(props.message.content) &&
    deepGenomeRowId.value
  ) {
    return "PREPARING";
  }
  return null;
}

const effectiveLifecyclePhase = computed(() => {
  const status = reportLifecycle.value.status;
  if (
    status === "SUCCEEDED" ||
    status === "FAILED" ||
    status === "TIMED_OUT" ||
    status === "CANCELLED"
  ) {
    return status;
  }
  return props.lifecycle?.phase ?? messageLifecyclePhase();
});
const isBlankExecutionShell = computed(
  () =>
    props.message.role === "assistant" &&
    Boolean(props.message.executionId) &&
    chatContentToText(props.message.content).trim() === "" &&
    !(props.message.blocks && props.message.blocks.length)
);
const isActiveLifecycle = computed(
  () =>
    effectiveLifecyclePhase.value === "PREPARING" ||
    effectiveLifecyclePhase.value === "RESOLVING_INPUTS" ||
    effectiveLifecyclePhase.value === "PLANNING" ||
    effectiveLifecyclePhase.value === "RUNNING" ||
    effectiveLifecyclePhase.value === "FINALIZING"
);
const isResearchNonterminal = computed(
  () => isResearchMessage.value && isActiveLifecycle.value
);
const lifecycleLabel = computed(() => {
  if (isBlankExecutionShell.value) {
    if (effectiveLifecyclePhase.value === "PREPARING") {
      return "chat.lifecycle.assistantPreparing";
    }
    if (effectiveLifecyclePhase.value === "RUNNING") {
      return "chat.lifecycle.assistantWorking";
    }
  }
  return effectiveLifecyclePhase.value
    ? `chat.lifecycle.${effectiveLifecyclePhase.value.toLowerCase()}`
    : "";
});
const showDeepGenomeFinalActions = computed(
  () =>
    effectiveLifecyclePhase.value === null ||
    effectiveLifecyclePhase.value === "SUCCEEDED"
);
const showDeepGenomeResultUnavailable = computed(
  () =>
    isDeepGenomeMessage.value &&
    effectiveLifecyclePhase.value === "SUCCEEDED" &&
    !hasMeaningfulDeepGenomeReport.value
);
const isSpecializedImageAgent = computed(
  () =>
    props.message.tool_name === "GeneNetworkAgent" ||
    props.message.tool_name === "DigitalDesignAgent"
);
const showLeadingLifecycleStatus = computed(
  () =>
    props.message.role === "assistant" &&
    lifecycleLabel.value !== "" &&
    (isResearchNonterminal.value ||
      (!props.message.streaming &&
        !(props.message.blocks && props.message.blocks.length))) &&
    !isSpecializedImageAgent.value
);
const showArtifactPreview = computed(
  () =>
    hasArtifactPresentation.value &&
    !!props.artifactPreview &&
    !props.message.streaming &&
    !props.message.blocks?.length
);
const isTerminalLifecycle = computed(
  () =>
    effectiveLifecyclePhase.value === "FAILED" ||
    effectiveLifecyclePhase.value === "TIMED_OUT" ||
    effectiveLifecyclePhase.value === "CANCELLED"
);
const hasSpecializedReport = computed(() =>
  isApprovedReportText(props.message.tool_name ?? "", props.message.content)
);
const hidePlaceholderBody = computed(
  () =>
    props.message.role === "assistant" &&
    !props.message.executionId &&
    effectiveLifecyclePhase.value !== null &&
    typeof props.message.content === "string" &&
    !hasSpecializedReport.value
);
const awaitingSpecializedImages = computed(
  () =>
    isActiveLifecycle.value &&
    (props.lifecycle?.artifact_summary.image_count ?? 0) > 0
);
const selectedImages = computed(() =>
  props.message.tool_name === "GeneNetworkAgent"
    ? props.geneNetworkImages[props.message.id || ""]
    : props.digitalDesignImages[props.message.id || ""]
);
const shouldShowSpecializedNoData = computed(() => {
  if (!props.lifecycle) {
    return (
      (effectiveLifecyclePhase.value === null ||
        effectiveLifecyclePhase.value === "SUCCEEDED") &&
      !hasSpecializedReport.value &&
      (selectedImages.value?.length ?? 0) === 0
    );
  }
  return (
    props.lifecycle.phase === "SUCCEEDED" &&
    !hasSpecializedReport.value &&
    (selectedImages.value?.length ?? 0) === 0 &&
    props.lifecycle.artifact_summary.image_count === 0 &&
    props.lifecycle.artifact_summary.output_directory_count === 0
  );
});
</script>

<style scoped lang="scss">
.routing-notice,
.context-degraded {
  margin: 0 0 var(--phy-space-8);
  color: var(--phy-color-text-muted);
  font-size: 13px;
  line-height: 1.4;
}

.agent-lifecycle {
  margin-bottom: var(--phy-space-8);
  color: var(--phy-color-text-muted);
  font-size: 13px;
}

.deep-genome-result-unavailable {
  margin: 0;
  padding: var(--phy-space-8) 0;
  color: var(--phy-color-text-muted);
  font-size: 14px;
}

/* Content owns internal overflow so wide children cannot stretch the transcript. */
.message-text {
  position: relative;
  min-width: 0;
  max-width: 100%;
  overflow-x: auto;
  word-break: break-word;
  box-sizing: border-box;

  &.phy-bubble-user {
    white-space: pre-wrap;
  }

  &.phy-bubble-assistant {
    white-space: normal;
  }

  :deep(pre),
  :deep(table),
  :deep(.el-table) {
    max-width: 100%;
    overflow-x: auto;
  }
}

.table-response {
  min-width: 0;
  max-width: 100%;
  overflow-x: auto;
  box-sizing: border-box;
  --el-table-header-bg-color: var(--phy-color-fill-subtle);
  --el-table-header-text-color: var(--phy-color-text);
  --el-table-tr-bg-color: var(--phy-color-bg-elevated);
  --el-table-text-color: var(--phy-color-text);

  :deep(th.chat-table-header-cell) {
    background-color: var(--phy-color-fill-subtle) !important;
    color: var(--phy-color-text);
    font-size: 12px;
    font-weight: 650;
    letter-spacing: 0.02em;
    box-shadow: inset 0 -1px 0 var(--phy-color-border-control);
  }

  :deep(.chat-data-table td.el-table__cell) {
    color: var(--phy-color-text);
    font-variant-numeric: tabular-nums;
  }
}

.chat-data-figure {
  margin: 0;
  min-width: 0;
  max-width: 100%;
}

.chat-data-figure figcaption {
  margin: 0 0 var(--phy-space-8);
  color: var(--phy-color-text-secondary);
  font-size: 13px;
  font-weight: 600;
  line-height: 1.4;
}

.gene-network-images {
  min-width: 0;
  max-width: 100%;
  overflow-x: auto;

  .images-loading {
    display: flex;
    align-items: center;
    gap: var(--phy-space-8);
    color: var(--phy-color-text-muted);
    font-size: 14px;
    padding: var(--phy-space-12) 0;
  }

  .images-container {
    display: flex;
    flex-direction: column;
    gap: var(--phy-space-12);
    min-width: 0;
    max-width: 100%;
    overflow-x: auto;

    .result-image {
      max-width: 100%;
      border-radius: var(--phy-radius-sm);
      box-shadow: var(--phy-shadow-soft);
    }
  }

  .no-images {
    color: var(--phy-color-text-muted);
    font-size: 14px;
    padding: var(--phy-space-12) 0;
  }
}
</style>
