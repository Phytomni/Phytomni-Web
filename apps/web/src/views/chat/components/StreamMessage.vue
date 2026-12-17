<template>
  <div class="stream-message">
    <template v-for="item in presentationItems" :key="item.key">
      <ChatActivity
        v-if="item.kind === 'activity'"
        :blocks="item.blocks"
        :state-key="activityStateKeyFor(item.startIndex)"
        :expanded="isActivityExpanded(item.startIndex)"
        :streaming="streaming"
        :status-label="t(activityStatus.labelKey)"
        :status-tone="activityStatus.tone"
        :ns="citationNs"
        :reference-count="references?.length ?? 0"
        @update:expanded="(v) => onActivityExpanded(item.startIndex, v)"
        @citation-activate="onCitationActivate"
      />
      <MarkdownBlock
        v-else-if="item.block.type === 'markdown'"
        :block="item.block"
        :ns="citationNs"
        :reference-count="references?.length ?? 0"
        :streaming="streaming"
        @citation-activate="onCitationActivate"
      />
      <ReasoningBlock
        v-else-if="item.block.type === 'reasoning'"
        :block="item.block"
        :ns="citationNs"
        :reference-count="references?.length ?? 0"
        :streaming="streaming"
        @citation-activate="onCitationActivate"
      />
      <component
        :is="renderer(item.block.type)"
        v-else-if="renderer(item.block.type)"
        :block="item.block"
        :ns="citationNs"
        @action="onA2uiAction(item.block, $event)"
        @retry="onA2uiRetry(item.block)"
      />
    </template>
    <!--
      Live-session: phyto.references → message.doc_list is wired for the current
      stream so [N] can target #m<index>-ref-N rows. Stream end persists that
      same list into the cited answer JSON {content, doc_list}; history reload
      hydrates from the stored answer. A blocks-only message without doc_list
      still has no safe citation targets — do not invent rows here.
    -->
    <CitationReferenceList
      v-if="references && references.length > 0"
      ref="referenceListRef"
      :references="references"
      :ns="citationNs"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from "vue";
import { useI18n } from "vue-i18n";
import CitationReferenceList from "@/components/CitationReferenceList.vue";
import ChatActivity from "./ChatActivity.vue";
import MarkdownBlock from "./blocks/MarkdownBlock.vue";
import ReasoningBlock from "./blocks/ReasoningBlock.vue";
import type { ContentBlock, StreamTerminalFailure } from "../types";
import { resolveMessageActivityStatus } from "../executionActivityPresentation";
import type { A2uiActionIntent } from "../streaming/a2uiContract";
import type { A2uiSurfaceActionEvent } from "../composables/useA2uiInteraction";
import type { ScientificCitationActivation } from "@/utils/scientific-markdown/types";
import { resolveBlockRenderer } from "../streaming/blockRegistry";
import {
  activityDisclosureStateKey,
  buildPresentationItems,
  resolveMessagePresentationKey,
} from "../streaming/presentation";

const props = withDefaults(
  defineProps<{
    blocks: ContentBlock[];
    /** Page-unique citation namespace (m<index>); empty/absent → literal [N]. */
    ns?: string;
    /** Live phyto.references rows (message.doc_list); render only when nonempty. */
    references?: readonly unknown[];
    /** Server message id when present (preferred Activity identity). */
    messageId?: string;
    /** Runtime-only request-key stamp on the streaming placeholder. */
    streamPresentationKey?: string;
    /** Per-dialogue Activity open map from chatStates. */
    activityExpandedByMessage?: Record<string, boolean>;
    /** True while the AG-UI stream is still in flight. */
    streaming?: boolean;
    /** Optional authoritative message status for terminal/waiting headers. */
    messageStatus?: string | null;
    /** Runtime-only stream failure reason when a stream stops abnormally. */
    streamTerminalFailure?: StreamTerminalFailure;
  }>(),
  {
    activityExpandedByMessage: () => ({}),
    streaming: false,
  }
);

const { t } = useI18n();
const activityStatus = computed(() =>
  resolveMessageActivityStatus({
    streaming: props.streaming,
    messageStatus: props.messageStatus,
    streamTerminalFailure: props.streamTerminalFailure,
  })
);

const emit = defineEmits<{
  "update:activity-expanded": [stateKey: string, expanded: boolean];
  "a2ui-action": [event: A2uiSurfaceActionEvent];
  "a2ui-retry": [surfaceId: string];
  "citation-activate": [activation: ScientificCitationActivation];
}>();

// Defense in depth: never pass a non-empty ns to markdown/reasoning (or the
// reference list) unless real reference rows exist — avoids dead #mN-ref-K
// anchors when a caller supplies ns without references.
const citationNs = computed(() =>
  props.references && props.references.length ? (props.ns ?? "") : ""
);

const messageKey = computed(() =>
  resolveMessagePresentationKey({
    id: props.messageId,
    streamPresentationKey: props.streamPresentationKey,
  })
);

const presentationItems = computed(() => buildPresentationItems(props.blocks));
const referenceListRef = ref<{
  focusReferences(indices: readonly number[]): boolean;
} | null>(null);

const renderer = (type: string) => resolveBlockRenderer(type);

function onA2uiAction(block: ContentBlock, intent: A2uiActionIntent) {
  const surfaceId = block.a2ui?.surface.surface_id;
  if (!surfaceId) return;
  emit("a2ui-action", { surfaceId, intent });
}

function onA2uiRetry(block: ContentBlock) {
  const surfaceId = block.a2ui?.surface.surface_id;
  if (!surfaceId) return;
  emit("a2ui-retry", surfaceId);
}

function onCitationActivate(activation: ScientificCitationActivation) {
  if (activation.namespace === citationNs.value) {
    referenceListRef.value?.focusReferences(activation.indices);
  }
  emit("citation-activate", activation);
}

function activityStateKeyFor(startIndex: number): string | null {
  if (!messageKey.value) return null;
  return activityDisclosureStateKey(messageKey.value, startIndex);
}

function isActivityExpanded(startIndex: number): boolean {
  const key = activityStateKeyFor(startIndex);
  if (!key) return true;
  return props.activityExpandedByMessage?.[key] === true;
}

function onActivityExpanded(startIndex: number, expanded: boolean) {
  const key = activityStateKeyFor(startIndex);
  if (!key) return;
  emit("update:activity-expanded", key, expanded);
}
</script>
