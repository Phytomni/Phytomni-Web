<template>
  <section
    ref="panelRef"
    class="research-evidence-panel"
    :aria-label="$t('chat.relatedDocuments')"
  >
    <h2 class="research-evidence-panel__title">
      {{ $t("chat.relatedDocuments") }}
    </h2>

    <div
      v-if="displayReferences.length > 0"
      class="research-evidence-panel__list"
      role="list"
    >
      <div
        v-for="ref in displayReferences"
        :id="ref.id"
        :key="ref.id"
        :class="[
          'research-evidence-panel__item',
          {
            'research-evidence-panel__item--active': activeReferenceIds.has(
              ref.id
            ),
            'is-citation-target': activeReferenceIds.has(ref.id),
          },
        ]"
        role="listitem"
        tabindex="-1"
        :aria-current="currentReferenceId === ref.id ? 'true' : undefined"
      >
        <CitationReferenceRow
          :index="ref.index"
          :citation="ref.citation"
          :claim-badges="claimBadgesByRefIndex.get(ref.index)"
          @focus-claim="emit('focus-claim', $event)"
        />
        <button
          v-if="materialFor(ref.index)?.excerpt"
          type="button"
          class="research-evidence-panel__material"
          data-testid="material-excerpt"
          @click="
            emit('material-activate', {
              kind: 'excerpt',
              referenceIndex: ref.index,
            })
          "
        >
          {{ $t("agents.deepGenome.material.excerpt") }}
        </button>
      </div>
    </div>
    <p v-else class="research-evidence-panel__empty">
      {{ $t("common.noData") }}
    </p>
    <span
      v-if="activeAnnouncement"
      :key="announcementNonce"
      class="sr-only"
      aria-live="polite"
      >{{ activeAnnouncement }}</span
    >
  </section>
</template>

<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { useI18n } from "vue-i18n";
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
import type {
  DeepGenomeMaterialSelection,
  DeepGenomeReferenceMaterial,
} from "./deep-genome-report";

// Parent rows own namespace, focus and grouped highlighting; content is typed.
const props = defineProps<{
  references?: readonly unknown[];
  claimEvidence?: readonly ClaimEvidenceItem[];
  ns: string;
  referenceMaterials?: readonly DeepGenomeReferenceMaterial[];
}>();
const emit = defineEmits<{
  "material-activate": [selection: DeepGenomeMaterialSelection];
  "focus-claim": [anchorId: string];
}>();
function materialFor(index: number) {
  return props.referenceMaterials?.find(
    (material) => material.referenceIndex === index
  );
}

const displayReferences = computed(() =>
  buildDisplayReferences(props.references || [], props.ns)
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

const { t } = useI18n();
const panelRef = ref<HTMLElement | null>(null);
const activeReferenceIds = ref<ReadonlySet<string>>(new Set());
const currentReferenceId = ref<string>();
const activeAnnouncement = ref("");
const announcementNonce = ref(0);

function focusReferences(indices: readonly number[]): boolean {
  const ids = indices.map((index) => displayReferences.value[index - 1]?.id);
  if (!panelRef.value || indices.length === 0 || ids.some((id) => !id)) {
    return false;
  }

  if (
    !focusReferenceRows({
      root: panelRef.value,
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
  activeAnnouncement.value = `${t("chat.relatedDocuments")}: ${indices.join(", ")}`;
  announcementNonce.value += 1;
  return true;
}

watch(displayReferences, () => {
  activeReferenceIds.value = new Set();
  currentReferenceId.value = undefined;
  activeAnnouncement.value = "";
});

defineExpose({ focusReferences });
</script>

<style scoped>
.research-evidence-panel {
  min-width: 0;
  max-width: 100%;
  color: var(--phy-color-text);
  font-family: var(--phy-font-shell);
  overflow-wrap: anywhere;
}

.research-evidence-panel__title {
  margin: 0 0 var(--phy-space-16);
  color: var(--phy-color-text);
  font-size: 1rem;
  font-weight: 600;
  line-height: 1.4;
}

.research-evidence-panel__list {
  display: grid;
  gap: var(--phy-space-8);
}

.research-evidence-panel__item {
  min-width: 0;
  padding: var(--phy-space-12) 0;
  border-bottom: 1px solid var(--phy-color-border-subtle);
  line-height: 1.6;
  overflow-wrap: anywhere;
  scroll-margin-block: var(--phy-space-16);
}

.research-evidence-panel__item--active {
  background: var(--phy-color-accent-soft);
}

.research-evidence-panel__item.is-citation-target {
  background: var(--phy-color-accent-soft);
}

.research-evidence-panel__item:focus-visible,
:deep(a:focus-visible) {
  outline: 2px solid var(--phy-color-focus);
  outline-offset: 2px;
  border-radius: var(--phy-radius-sm);
}

.research-evidence-panel__empty {
  margin: 0;
  color: var(--phy-color-text-muted);
}

.research-evidence-panel__material {
  min-height: var(--phy-control-height-default);
  margin-block-start: var(--phy-space-8);
  padding: var(--phy-space-8) var(--phy-space-12);
  border: 1px solid var(--phy-color-border-subtle);
  border-radius: var(--phy-radius-md);
  background: var(--phy-color-bg-elevated);
  color: var(--phy-color-action-text);
  font: inherit;
  cursor: pointer;
}
.research-evidence-panel__material:focus-visible {
  outline: 2px solid var(--phy-color-focus);
  outline-offset: 2px;
}

:deep(a) {
  color: var(--phy-color-action-text);
  text-underline-offset: 0.15em;
}

:deep(a:hover) {
  color: var(--phy-color-action-text-hover);
}
</style>
