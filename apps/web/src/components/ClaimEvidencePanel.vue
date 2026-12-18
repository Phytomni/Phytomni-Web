<script lang="ts">
import type { ClaimEvidenceItem } from "@/utils/citation-presentation";

export function sanitizeClaimAnchorPart(value: string): string {
  return value
    .trim()
    .replace(/[^A-Za-z0-9_-]+/g, "_")
    .replace(/^_+|_+$/g, "");
}

export function buildClaimEvidenceAnchorId(
  ns: string | undefined,
  index: number,
  claimId: string
): string {
  const scope = sanitizeClaimAnchorPart(ns ?? "") || "default";
  const claimKey = sanitizeClaimAnchorPart(claimId) || "claim";
  return `evidence-${scope}-${index}-${claimKey}`;
}

export function buildClaimEvidenceEntryKey(
  item: Pick<ClaimEvidenceItem, "claim_id" | "doc_id" | "version" | "locator">,
  index: number
): string {
  return `${index}__${item.claim_id}__${item.doc_id}__${item.version ?? ""}__${item.locator}`;
}
</script>

<template>
  <section
    v-if="entries.length > 0"
    ref="panelRef"
    class="claim-evidence-panel"
    data-testid="claim-evidence-panel"
    :aria-label="$t('chat.claimEvidence.title')"
  >
    <header class="claim-evidence-panel__header">
      <h3 class="claim-evidence-panel__title">
        {{ $t("chat.claimEvidence.title") }}
      </h3>
      <span class="claim-evidence-panel__count">
        {{ $t("chat.claimEvidence.count", { count: entries.length }) }}
      </span>
    </header>

    <ul class="claim-evidence-panel__list">
      <li
        v-for="entry in entries"
        :key="entry.key"
        class="claim-evidence-item"
        data-testid="claim-evidence-item"
      >
        <button
          type="button"
          class="claim-evidence-item__trigger"
          data-testid="claim-evidence-trigger"
          :aria-controls="entry.anchorId"
          :aria-pressed="activeKey === entry.key ? 'true' : 'false'"
          @click="activateEntry(entry, true)"
        >
          <span class="claim-evidence-item__claim-meta">
            <span class="claim-evidence-item__id">{{
              entry.item.claim_id
            }}</span>
            <span
              :class="['claim-evidence-relation', `is-${entry.item.relation}`]"
              data-testid="claim-evidence-relation"
            >
              {{ $t(`chat.claimEvidence.relations.${entry.item.relation}`) }}
            </span>
          </span>
          <span class="claim-evidence-item__text">{{ entry.item.text }}</span>
          <span class="claim-evidence-item__locate">
            {{ $t("chat.claimEvidence.locateEvidence") }}
          </span>
        </button>

        <div
          :id="entry.anchorId"
          :class="[
            'claim-evidence-fragment',
            { 'is-evidence-target': activeKey === entry.key },
          ]"
          data-testid="claim-evidence-fragment"
          tabindex="-1"
          :aria-current="activeKey === entry.key ? 'true' : undefined"
        >
          <div class="claim-evidence-fragment__meta">
            <span v-if="entry.item.doc_id" class="claim-evidence-fragment__doc">
              <span class="claim-evidence-fragment__label">
                {{ $t("chat.claimEvidence.docLabel") }}:
              </span>
              <code>{{ entry.item.doc_id }}</code>
              <span
                v-if="entry.item.version"
                class="claim-evidence-fragment__version"
              >
                ({{ entry.item.version }})
              </span>
            </span>

            <span
              v-if="entry.item.locator"
              class="claim-evidence-fragment__locator"
              data-testid="claim-evidence-locator"
            >
              <span class="claim-evidence-fragment__label">
                {{ $t("chat.claimEvidence.locatorLabel") }}:
              </span>
              <span>{{ entry.item.locator }}</span>
            </span>

            <span
              v-if="entry.item.relation === 'unlocated' || !entry.item.locator"
              class="claim-evidence-fragment__unlocated"
              data-testid="claim-evidence-unlocated"
            >
              {{ $t("chat.claimEvidence.unlocatedNotice") }}
            </span>

            <button
              v-if="entry.refIndex !== undefined"
              type="button"
              class="claim-evidence-fragment__ref-btn"
              data-testid="claim-evidence-ref-jump"
              @click="activateEntry(entry, true)"
            >
              {{
                $t("chat.claimEvidence.jumpToReference", {
                  index: entry.refIndex,
                })
              }}
            </button>
          </div>

          <blockquote
            v-if="!entry.item.excerpt_redacted && entry.item.evidence_excerpt"
            class="claim-evidence-fragment__excerpt"
            data-testid="claim-evidence-excerpt"
          >
            {{ entry.item.evidence_excerpt }}
          </blockquote>

          <p
            v-else-if="entry.item.excerpt_redacted"
            class="claim-evidence-fragment__redacted"
            data-testid="claim-evidence-redacted"
          >
            {{ $t("chat.claimEvidence.excerptRedacted") }}
          </p>
        </div>
      </li>
    </ul>
  </section>
</template>

<script setup lang="ts">
import { computed, ref, watch } from "vue";
import {
  decodeClaimEvidenceList,
  resolveClaimEvidenceRefIndex,
} from "@/utils/citation-presentation";

interface ClaimEvidenceEntry {
  key: string;
  anchorId: string;
  index: number;
  refIndex?: number;
  item: ClaimEvidenceItem;
}

const props = withDefaults(
  defineProps<{
    claimEvidence?: readonly ClaimEvidenceItem[];
    ns?: string;
    referencesCount?: number;
  }>(),
  {
    ns: "",
    referencesCount: 0,
  }
);

const emit = defineEmits<{
  "focus-reference": [refIndex: number];
  "select-claim": [
    payload: { key: string; anchorId: string; item: ClaimEvidenceItem },
  ];
}>();

const panelRef = ref<HTMLElement | null>(null);
const activeKey = ref<string>();

const entries = computed<ClaimEvidenceEntry[]>(() => {
  const decoded = decodeClaimEvidenceList(props.claimEvidence) ?? [];
  return decoded.map((item, index) => ({
    key: buildClaimEvidenceEntryKey(item, index),
    anchorId: buildClaimEvidenceAnchorId(props.ns, index, item.claim_id),
    index,
    refIndex: resolveClaimEvidenceRefIndex(item, props.referencesCount),
    item,
  }));
});

function findFragmentElement(anchorId: string): HTMLElement | undefined {
  if (!panelRef.value) return undefined;
  return Array.from(panelRef.value.querySelectorAll<HTMLElement>("[id]")).find(
    (element) => element.id === anchorId
  );
}

function activateEntry(entry: ClaimEvidenceEntry, focusRef: boolean): void {
  activeKey.value = entry.key;
  const target = findFragmentElement(entry.anchorId);
  target?.scrollIntoView?.({ block: "nearest" });
  if (focusRef && entry.refIndex !== undefined) {
    emit("focus-reference", entry.refIndex);
  } else {
    target?.focus?.();
  }
  emit("select-claim", {
    key: entry.key,
    anchorId: entry.anchorId,
    item: entry.item,
  });
}

function focusClaimByAnchorId(anchorId: string): boolean {
  const entry = entries.value.find(
    (candidate) => candidate.anchorId === anchorId
  );
  if (!entry) return false;
  activeKey.value = entry.key;
  const target = findFragmentElement(entry.anchorId);
  target?.scrollIntoView?.({ block: "nearest" });
  target?.focus?.();
  return true;
}

watch(entries, (nextEntries) => {
  if (!nextEntries.some((entry) => entry.key === activeKey.value)) {
    activeKey.value = undefined;
  }
});

defineExpose({ focusClaimByAnchorId });
</script>

<style scoped>
.claim-evidence-panel {
  min-width: 0;
  max-width: 100%;
  margin-top: var(--phy-space-12);
  padding-top: var(--phy-space-12);
  border-top: 1px solid var(--phy-color-border-subtle);
  color: var(--phy-color-text);
  overflow-wrap: anywhere;
}

.claim-evidence-panel__header {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: var(--phy-space-8);
  margin-bottom: var(--phy-space-8);
}

.claim-evidence-panel__title {
  margin: 0;
  font-size: 14px;
  font-weight: 600;
  line-height: 1.4;
  color: var(--phy-color-text);
}

.claim-evidence-panel__count {
  padding: 2px var(--phy-space-8);
  border-radius: var(--phy-radius-pill);
  background: var(--phy-color-fill-subtle);
  color: var(--phy-color-text-secondary);
  font-size: 12px;
  line-height: 1.4;
}

.claim-evidence-panel__list {
  display: grid;
  gap: var(--phy-space-8);
  margin: 0;
  padding: 0;
  list-style: none;
}

.claim-evidence-item {
  min-width: 0;
  border: 1px solid var(--phy-color-border-subtle);
  border-radius: var(--phy-radius-md);
  background: var(--phy-color-bg-elevated);
  overflow: hidden;
}

.claim-evidence-item__trigger {
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto;
  gap: var(--phy-space-8);
  align-items: start;
  width: 100%;
  padding: var(--phy-space-8) var(--phy-space-12);
  border: 0;
  background: transparent;
  color: inherit;
  font: inherit;
  text-align: left;
  cursor: pointer;
}

.claim-evidence-item__trigger:hover {
  background: var(--phy-color-fill-subtle);
}

.claim-evidence-item__trigger:focus-visible {
  outline: 2px solid var(--phy-color-focus);
  outline-offset: -2px;
}

.claim-evidence-item__claim-meta {
  grid-column: 1 / -1;
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--phy-space-8);
}

.claim-evidence-item__id {
  font-family: var(--phy-font-mono);
  font-size: 12px;
  font-weight: 600;
  color: var(--phy-color-text-secondary);
}

.claim-evidence-relation {
  display: inline-flex;
  align-items: center;
  padding: 1px var(--phy-space-8);
  border: 1px solid var(--phy-color-border-subtle);
  border-radius: var(--phy-radius-pill);
  font-size: 12px;
  font-weight: 600;
  line-height: 1.4;
}

.claim-evidence-relation.is-supports {
  color: var(--phy-color-accent-text);
  background: var(--phy-color-accent-soft);
  border-color: var(--phy-color-accent);
}

.claim-evidence-relation.is-conflicts {
  color: var(--el-color-danger);
  background: color-mix(
    in srgb,
    var(--el-color-danger) 12%,
    var(--phy-color-bg-elevated)
  );
  border-color: var(--el-color-danger);
}

.claim-evidence-relation.is-related {
  color: var(--phy-color-action-text);
  background: var(--phy-color-brand-blue-soft);
  border-color: var(--phy-color-action-text);
}

.claim-evidence-relation.is-unlocated {
  color: var(--el-color-warning);
  background: color-mix(
    in srgb,
    var(--el-color-warning) 14%,
    var(--phy-color-bg-elevated)
  );
  border-color: var(--el-color-warning);
}

.claim-evidence-item__text {
  min-width: 0;
  font-size: 13.5px;
  line-height: 1.5;
  color: var(--phy-color-text);
}

.claim-evidence-item__locate {
  font-size: 12px;
  font-weight: 600;
  color: var(--phy-color-action-text);
  white-space: nowrap;
}

.claim-evidence-fragment {
  min-width: 0;
  padding: var(--phy-space-8) var(--phy-space-12);
  border-top: 1px solid var(--phy-color-border-subtle);
  background: var(--phy-color-fill-subtle);
  scroll-margin-block: var(--phy-space-16);
}

.claim-evidence-fragment.is-evidence-target {
  background: var(--phy-color-accent-soft);
  box-shadow: inset 3px 0 0 var(--phy-color-accent);
}

.claim-evidence-fragment:focus-visible {
  outline: 2px solid var(--phy-color-focus);
  outline-offset: -2px;
}

.claim-evidence-fragment__meta {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--phy-space-4) var(--phy-space-12);
  font-size: 12.5px;
  line-height: 1.5;
  color: var(--phy-color-text-secondary);
}

.claim-evidence-fragment__label {
  font-weight: 600;
  color: var(--phy-color-text);
}

.claim-evidence-fragment__doc code {
  font-family: var(--phy-font-mono);
  font-size: 12px;
}

.claim-evidence-fragment__unlocated {
  color: var(--el-color-warning);
  font-weight: 500;
}

.claim-evidence-fragment__ref-btn {
  padding: 2px var(--phy-space-8);
  border: 1px solid var(--phy-color-border-control);
  border-radius: var(--phy-radius-sm);
  background: var(--phy-color-bg-elevated);
  color: var(--phy-color-action-text);
  font: inherit;
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
}

.claim-evidence-fragment__ref-btn:hover {
  color: var(--phy-color-action-text-hover);
  background: var(--phy-color-brand-blue-soft);
}

.claim-evidence-fragment__ref-btn:focus-visible {
  outline: 2px solid var(--phy-color-focus);
  outline-offset: 2px;
}

.claim-evidence-fragment__excerpt {
  margin: var(--phy-space-8) 0 0;
  padding: var(--phy-space-4) 0 var(--phy-space-4) var(--phy-space-12);
  border-left: 2px solid var(--phy-color-border-control);
  font-size: 13px;
  line-height: 1.5;
  color: var(--phy-color-text-secondary);
  white-space: pre-wrap;
}

.claim-evidence-fragment__redacted {
  margin: var(--phy-space-8) 0 0;
  font-size: 12.5px;
  font-style: italic;
  color: var(--phy-color-text-muted);
}
</style>
