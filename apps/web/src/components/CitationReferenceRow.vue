<template>
  <div class="citation-reference-row">
    <span class="citation-reference-row__number">{{ index }}.</span>
    <div class="citation-reference-row__body">
      <template v-if="presentation">
        <span class="citation-reference-row__sentence"
          ><template
            v-for="(run, position) in presentation.runs"
            :key="position"
            ><component
              :is="
                run.vertical === 'superscript'
                  ? 'sup'
                  : run.vertical === 'subscript'
                    ? 'sub'
                    : 'span'
              "
              :class="
                run.vertical ? `scientific-inline--${run.vertical}` : undefined
              "
              ><strong v-if="run.bold"
                ><em v-if="run.italic">{{ run.text }}</em
                ><template v-else>{{ run.text }}</template></strong
              ><em v-else-if="run.italic">{{ run.text }}</em
              ><template v-else>{{ run.text }}</template></component
            ></template
          ></span
        >
        <div
          v-if="presentation.links.length"
          class="citation-reference-row__links"
        >
          <a
            v-for="(link, position) in presentation.links"
            :key="position"
            :href="link.href"
            target="_blank"
            rel="noopener noreferrer"
            >{{ link.label }}</a
          >
        </div>
      </template>
      <span v-else>{{ $t("chat.referenceUnavailable") }}</span>
      <div
        v-if="claimBadges && claimBadges.length"
        class="citation-reference-row__claims"
        data-testid="citation-reference-claims"
      >
        <button
          v-for="badge in claimBadges"
          :key="badge.key"
          type="button"
          :class="[
            'citation-reference-row__claim-badge',
            `is-${badge.relation}`,
          ]"
          @click="emit('focus-claim', badge.anchorId)"
        >
          <span>{{ badge.claimId }}</span>
          <span v-if="badge.locator">· {{ badge.locator }}</span>
        </button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from "vue";
import {
  decodeCitationPresentation,
  type CitationPresentation,
  type ClaimRelation,
} from "@/utils/citation-presentation";

export interface CitationClaimBadge {
  key: string;
  claimId: string;
  relation: ClaimRelation;
  locator: string;
  anchorId: string;
}

const props = defineProps<{
  index: number;
  citation: CitationPresentation | null;
  claimBadges?: readonly CitationClaimBadge[];
}>();

const emit = defineEmits<{
  "focus-claim": [anchorId: string];
}>();
const presentation = computed(() => decodeCitationPresentation(props.citation));
</script>

<style scoped>
.citation-reference-row {
  display: grid;
  grid-template-columns: max-content minmax(0, 1fr);
  gap: var(--phy-space-8);
  min-width: 0;
  max-width: 100%;
  line-height: 1.6;
}
.citation-reference-row__body {
  min-width: 0;
  overflow-wrap: anywhere;
}
.citation-reference-row__sentence {
  white-space: pre-wrap;
}
.citation-reference-row__links {
  display: flex;
  flex-wrap: wrap;
  gap: var(--phy-space-4) var(--phy-space-12);
  margin-top: var(--phy-space-4);
}
.citation-reference-row__links a {
  min-width: 0;
  color: var(--phy-color-action-text);
  text-underline-offset: 0.15em;
  overflow-wrap: anywhere;
}
.citation-reference-row__links a:hover {
  color: var(--phy-color-action-text-hover);
}
.citation-reference-row__links a:focus-visible {
  outline: 2px solid var(--phy-color-focus);
  outline-offset: 2px;
  border-radius: var(--phy-radius-sm);
}
.citation-reference-row__claims {
  display: flex;
  flex-wrap: wrap;
  gap: var(--phy-space-4);
  margin-top: var(--phy-space-4);
}
.citation-reference-row__claim-badge {
  display: inline-flex;
  align-items: center;
  gap: var(--phy-space-4);
  max-width: 100%;
  padding: 1px var(--phy-space-8);
  border: 1px solid var(--phy-color-border-subtle);
  border-radius: var(--phy-radius-pill);
  background: var(--phy-color-fill-subtle);
  color: var(--phy-color-text-secondary);
  font: inherit;
  font-size: 12px;
  line-height: 1.4;
  cursor: pointer;
  overflow-wrap: anywhere;
}
.citation-reference-row__claim-badge.is-supports {
  color: var(--phy-color-accent-text);
  background: var(--phy-color-accent-soft);
  border-color: var(--phy-color-accent);
}
.citation-reference-row__claim-badge.is-conflicts {
  color: var(--el-color-danger);
  border-color: var(--el-color-danger);
}
.citation-reference-row__claim-badge.is-related {
  color: var(--phy-color-action-text);
  background: var(--phy-color-brand-blue-soft);
  border-color: var(--phy-color-action-text);
}
.citation-reference-row__claim-badge.is-unlocated {
  color: var(--el-color-warning);
  border-color: var(--el-color-warning);
}
.citation-reference-row__claim-badge:focus-visible {
  outline: 2px solid var(--phy-color-focus);
  outline-offset: 2px;
}
</style>
