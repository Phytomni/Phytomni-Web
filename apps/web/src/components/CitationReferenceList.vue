<template>
  <div
    v-if="references && references.length > 0"
    ref="listRef"
    class="doc-list"
  >
    <div class="doc-list-title">{{ $t("chat.relatedDocuments") }}:</div>
    <div
      v-for="ref in displayReferences"
      :key="ref.id"
      :id="ref.id"
      :class="[
        'doc-list-item',
        { 'is-citation-target': activeReferenceIds.has(ref.id) },
      ]"
      tabindex="-1"
      :aria-current="currentReferenceId === ref.id ? 'true' : undefined"
    >
      <CitationReferenceRow
        :index="ref.index"
        :citation="ref.citation"
        :claim-badges="claimBadgesByRefIndex.get(ref.index)"
        @focus-claim="emit('focus-claim', $event)"
      />
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from "vue";
import CitationReferenceRow, {
  type CitationClaimBadge,
} from "@/components/CitationReferenceRow.vue";
import {
  buildClaimEvidenceAnchorId,
  buildClaimEvidenceEntryKey,
} from "@/components/ClaimEvidencePanel.vue";
import {
  decodeClaimEvidenceList,
  resolveClaimEvidenceRefIndex,
  type ClaimEvidenceItem,
} from "@/utils/citation-presentation";
import { buildDisplayReferences } from "@/utils/reference-renderer";
import { focusReferenceRows } from "@/utils/scientific-markdown/reference-focus";

// Typed rows render only canonical text, semantic emphasis and validated links.
const props = defineProps<{
  references?: readonly unknown[];
  /** Developer-owned page namespace (e.g. m<index>); never agent text. */
  ns: string;
  claimEvidence?: readonly ClaimEvidenceItem[];
}>();

const emit = defineEmits<{
  "focus-claim": [anchorId: string];
}>();

const displayReferences = computed(() =>
  buildDisplayReferences(props.references ?? [], props.ns)
);
const claimBadgesByRefIndex = computed(() => {
  const map = new Map<number, CitationClaimBadge[]>();
  const decoded = decodeClaimEvidenceList(props.claimEvidence) ?? [];
  const docLength = displayReferences.value.length;
  decoded.forEach((item, index) => {
    const refIndex = resolveClaimEvidenceRefIndex(item, docLength);
    if (refIndex === undefined) return;
    const badge: CitationClaimBadge = {
      key: buildClaimEvidenceEntryKey(item, index),
      claimId: item.claim_id,
      relation: item.relation,
      locator: item.locator,
      anchorId: buildClaimEvidenceAnchorId(props.ns, index, item.claim_id),
    };
    const list = map.get(refIndex);
    if (list) list.push(badge);
    else map.set(refIndex, [badge]);
  });
  return map;
});
const listRef = ref<HTMLElement | null>(null);
const activeReferenceIds = ref<ReadonlySet<string>>(new Set());
const currentReferenceId = ref<string>();

function focusReferences(indices: readonly number[]): boolean {
  const ids = indices.map((index) => displayReferences.value[index - 1]?.id);
  if (!listRef.value || indices.length === 0 || ids.some((id) => !id)) {
    return false;
  }

  if (
    !focusReferenceRows({
      root: listRef.value,
      namespace: props.ns,
      indices,
    })
  ) {
    return false;
  }

  activeReferenceIds.value = new Set(
    ids.filter((id): id is string => typeof id === "string")
  );
  currentReferenceId.value = ids[0];
  return true;
}

watch(displayReferences, () => {
  activeReferenceIds.value = new Set();
  currentReferenceId.value = undefined;
});

defineExpose({ focusReferences });
</script>

<style lang="scss" scoped>
.doc-list {
  min-width: 0;
  max-width: 100%;
  margin-top: 12px;
  overflow-wrap: anywhere;
}

.doc-list-title {
  font-weight: 600;
  margin-bottom: 6px;
}

.doc-list-item {
  min-width: 0;
  margin: 4px 0;
  line-height: 1.6;
  overflow-wrap: anywhere;
}

.doc-list-item.is-citation-target {
  padding-inline: var(--phy-space-8);
  border-radius: var(--phy-radius-sm);
  background: var(--phy-color-accent-soft);
  box-shadow: inset 3px 0 0 var(--phy-color-accent);
}

.doc-list-item:focus-visible {
  outline: 2px solid var(--phy-color-focus);
  outline-offset: 2px;
}
</style>
