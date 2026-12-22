<template>
  <div class="cited-answer">
    <ScientificMarkdownTypewriter
      v-if="instantMessage"
      :source="content"
      :citation-namespace="ns"
      :reference-count="references?.length ?? 0"
      :resources="resources"
      :surface="surface"
      @finish="emit('finish')"
      @citation-activate="handleCitationActivate"
      @resource-activate="emit('resource-activate', $event)"
    />
    <ScientificMarkdown
      v-else
      :source="content"
      :citation-namespace="ns"
      :reference-count="references?.length ?? 0"
      :resources="resources"
      :surface="surface"
      @citation-activate="handleCitationActivate"
      @resource-activate="emit('resource-activate', $event)"
    />
    <ClaimEvidencePanel
      v-if="
        (claimEvidence && claimEvidence.length > 0) ||
        claimEvidenceV2 ||
        claimEvidenceEnvelope ||
        claimEvidenceVerifying ||
        draftVerificationContext
      "
      ref="claimEvidencePanelRef"
      :claim-evidence="claimEvidence"
      :claim-evidence-v2="claimEvidenceV2"
      :claim-evidence-envelope="claimEvidenceEnvelope"
      :verifying="claimEvidenceVerifying"
      :draft-context="draftVerificationContext"
      :account-scope="accountScope"
      :chat-id="chatId"
      :references-count="references?.length ?? 0"
      :ns="ns"
      @focus-reference="handleFocusReference"
      @approve-draft="emit('approve-draft', $event)"
      @request-supplement="emit('request-supplement', $event)"
      @request-recheck="emit('request-recheck', $event)"
    />
    <CitationReferenceList
      v-if="referencePresentation === 'inline'"
      ref="referenceListRef"
      :references="references"
      :claim-evidence="claimEvidence"
      :ns="ns"
      @focus-claim="handleFocusClaim"
    />
  </div>
</template>

<script setup lang="ts">
import { ref } from "vue";
import ScientificMarkdown from "@/components/ScientificMarkdown.vue";
import ScientificMarkdownTypewriter from "@/components/ScientificMarkdownTypewriter.vue";
import CitationReferenceList from "@/components/CitationReferenceList.vue";
import ClaimEvidencePanel from "@/components/ClaimEvidencePanel.vue";
import type { ClaimEvidenceItem } from "@/utils/citation-presentation";
import type {
  C3MessageClaimEvidenceRecord,
  ClaimEvidenceDeliveryEnvelope,
  DraftApprovalBinding,
  DraftVerificationContext,
  VerificationRequest,
} from "@/utils/claim-evidence-v2";
import type {
  AuthorizedScientificResource,
  MarkdownSurface,
  ScientificCitationActivation,
  ScientificResourceActivation,
} from "@/utils/scientific-markdown/types";

// Pure presentational renderer for cited-family answers (Knowledge / Review / BriefGene).
// Body -> the shared scientific renderer; reference list -> CitationReferenceList.
// This component never reads chatStates / the store — the chat view passes the
// typing state and finish callback in (parallel-chat invariant).
const props = withDefaults(
  defineProps<{
    content: string;
    references?: readonly unknown[];
    claimEvidence?: readonly ClaimEvidenceItem[];
    claimEvidenceV2?: C3MessageClaimEvidenceRecord | null;
    claimEvidenceEnvelope?: ClaimEvidenceDeliveryEnvelope | null;
    claimEvidenceVerifying?: boolean;
    draftVerificationContext?: DraftVerificationContext | null;
    accountScope?: string;
    chatId?: string;
    resources?: readonly AuthorizedScientificResource[];
    instantMessage?: boolean;
    ns: string;
    surface?: MarkdownSurface;
    referencePresentation?: "inline" | "external";
  }>(),
  {
    instantMessage: false,
    surface: "reading",
    referencePresentation: "inline",
    resources: () => [],
  }
);

const emit = defineEmits<{
  finish: [];
  "citation-activate": [activation: ScientificCitationActivation];
  "resource-activate": [activation: ScientificResourceActivation];
  "approve-draft": [payload: DraftApprovalBinding];
  "request-supplement": [payload: VerificationRequest];
  "request-recheck": [payload: VerificationRequest];
}>();

const referenceListRef = ref<{
  focusReferences(indices: readonly number[]): boolean;
} | null>(null);
const claimEvidencePanelRef = ref<{
  focusClaimByAnchorId(anchorId: string): boolean;
} | null>(null);

function handleCitationActivate(
  activation: ScientificCitationActivation
): void {
  if (activation.namespace !== props.ns) return;
  if (props.referencePresentation === "inline") {
    referenceListRef.value?.focusReferences(activation.indices);
    return;
  }
  emit("citation-activate", activation);
}

function handleFocusReference(refIndex: number): void {
  if (props.referencePresentation === "inline") {
    referenceListRef.value?.focusReferences([refIndex]);
    return;
  }
  if (props.ns) {
    emit("citation-activate", { namespace: props.ns, indices: [refIndex] });
  }
}

function handleFocusClaim(anchorId: string): boolean {
  return claimEvidencePanelRef.value?.focusClaimByAnchorId(anchorId) ?? false;
}

defineExpose({
  focusClaimByAnchorId: handleFocusClaim,
});
</script>

<style scoped>
.cited-answer {
  min-width: 0;
  max-width: 100%;
  overflow-wrap: anywhere;
}
</style>
