<template>
  <section
    class="genome-delivery-panel"
    data-test="genome-delivery-panel"
    :data-contract-mode="deliveryView.contract_mode"
    aria-live="polite"
  >
    <header class="genome-delivery-panel__header">
      <h2 class="genome-delivery-panel__title">
        {{ t("chat.genomeDelivery.title") }}
      </h2>
      <span class="genome-delivery-panel__version">
        {{ deliveryView.contract_version }}
      </span>
    </header>

    <template v-if="deliveryView.contract_mode === 'legacy_readonly'">
      <div
        class="genome-delivery-panel__banner genome-delivery-panel__banner--warning"
        data-test="genome-delivery-legacy-readonly"
        role="status"
      >
        {{
          t("chat.genomeDelivery.legacyReadonlyBanner", {
            version: deliveryView.contract_version,
          })
        }}
      </div>

      <dl
        class="genome-delivery-panel__meta"
        data-test="genome-delivery-legacy-meta"
      >
        <div class="genome-delivery-panel__meta-item">
          <dt>{{ t("chat.genomeDelivery.meta.status") }}</dt>
          <dd>{{ deliveryView.status }}</dd>
        </div>
        <div class="genome-delivery-panel__meta-item">
          <dt>{{ t("chat.genomeDelivery.meta.service") }}</dt>
          <dd>{{ deliveryView.service }}</dd>
        </div>
        <div class="genome-delivery-panel__meta-item">
          <dt>{{ t("chat.genomeDelivery.meta.complete") }}</dt>
          <dd>
            {{
              deliveryView.complete
                ? t("chat.genomeDelivery.meta.yes")
                : t("chat.genomeDelivery.meta.no")
            }}
          </dd>
        </div>
        <div class="genome-delivery-panel__meta-item">
          <dt>{{ t("chat.genomeDelivery.meta.reusable") }}</dt>
          <dd>
            {{
              deliveryView.reusable
                ? t("chat.genomeDelivery.meta.yes")
                : t("chat.genomeDelivery.meta.no")
            }}
          </dd>
        </div>
      </dl>

      <div
        v-if="deliveryView.formal_missing.length > 0"
        class="genome-delivery-panel__alert"
        data-test="genome-delivery-formal-missing"
        role="alert"
      >
        <p class="genome-delivery-panel__alert-title">
          {{ t("chat.genomeDelivery.formalMissingTitle") }}
        </p>
        <p class="genome-delivery-panel__alert-hint">
          {{ t("chat.genomeDelivery.formalMissingHint") }}
        </p>
        <ul class="genome-delivery-panel__chips">
          <li
            v-for="item in deliveryView.formal_missing"
            :key="item"
            class="genome-delivery-panel__chip genome-delivery-panel__chip--missing"
          >
            {{ item }}
          </li>
        </ul>
      </div>

      <p
        v-if="deliveryView.rejection_reasons.length > 0"
        class="genome-delivery-panel__reasons"
        data-test="genome-delivery-reasons"
      >
        {{ t("chat.genomeDelivery.meta.reasons") }}:
        {{ deliveryView.rejection_reasons.join(", ") }}
      </p>
    </template>

    <template v-else>
      <div
        v-if="!deliveryView.authorized"
        class="genome-delivery-panel__banner genome-delivery-panel__banner--danger"
        data-test="genome-delivery-unauthorized"
        role="alert"
      >
        {{ t("chat.genomeDelivery.unauthorizedBanner") }}
      </div>

      <template v-else>
        <div
          v-if="deliveryView.retracted"
          class="genome-delivery-panel__banner genome-delivery-panel__banner--danger"
          data-test="genome-delivery-retracted"
          role="alert"
        >
          {{ t("chat.genomeDelivery.retractedBanner") }}
        </div>

        <div
          v-if="deliveryView.bot_ready && !deliveryView.web_owner_readable"
          class="genome-delivery-panel__banner genome-delivery-panel__banner--warning"
          data-test="genome-delivery-bot-ready-pending"
          role="status"
        >
          {{ t("chat.genomeDelivery.botReadyPendingBanner") }}
        </div>

        <div
          v-if="showCorrectionNotice"
          class="genome-delivery-panel__banner genome-delivery-panel__banner--warning"
          data-test="genome-delivery-correction-notice"
          role="status"
        >
          {{
            t("chat.genomeDelivery.correctionBanner", {
              historicalService: deliveryView.historical_service,
            })
          }}
        </div>

        <div
          v-if="deliveryView.legacy_record"
          class="genome-delivery-panel__banner genome-delivery-panel__banner--info"
          data-test="genome-delivery-legacy-record-notice"
          role="status"
        >
          {{ t("chat.genomeDelivery.legacyRecordBanner") }}
        </div>

        <div
          v-if="deliveryView.access_scope === 'delegated_file'"
          class="genome-delivery-panel__banner genome-delivery-panel__banner--info"
          data-test="genome-delivery-delegated-notice"
          role="status"
        >
          {{ t("chat.genomeDelivery.delegatedScopeNotice") }}
        </div>

        <section
          class="genome-delivery-panel__section"
          data-test="genome-delivery-formal-section"
        >
          <h3 class="genome-delivery-panel__section-title">
            {{ t("chat.genomeDelivery.formalSectionTitle") }}
          </h3>

          <div
            v-if="deliveryView.formal_missing.length > 0"
            class="genome-delivery-panel__alert"
            data-test="genome-delivery-formal-missing"
            role="alert"
          >
            <p class="genome-delivery-panel__alert-title">
              {{ t("chat.genomeDelivery.formalMissingTitle") }}
            </p>
            <p class="genome-delivery-panel__alert-hint">
              {{ t("chat.genomeDelivery.formalMissingHint") }}
            </p>
            <ul class="genome-delivery-panel__chips">
              <li
                v-for="item in deliveryView.formal_missing"
                :key="item"
                class="genome-delivery-panel__chip genome-delivery-panel__chip--missing"
              >
                {{ item }}
              </li>
            </ul>
          </div>

          <div
            v-if="formalGroupsWithFiles.length > 0"
            class="genome-delivery-panel__groups"
          >
            <article
              v-for="group in formalGroupsWithFiles"
              :key="group.group_id"
              class="genome-delivery-panel__group"
              :data-group-id="group.group_id"
            >
              <header class="genome-delivery-panel__group-header">
                <span class="genome-delivery-panel__group-meta">
                  {{
                    t("chat.genomeDelivery.meta.groupMeta", {
                      groupId: group.group_id,
                      revision: group.group_revision,
                    })
                  }}
                </span>
                <span
                  class="genome-delivery-panel__badge genome-delivery-panel__badge--formal"
                >
                  {{ t("chat.genomeDelivery.formalBadge") }}
                </span>
              </header>
              <ul class="genome-delivery-panel__files">
                <li
                  v-for="file in group.files"
                  :key="file.file_id"
                  class="genome-delivery-panel__file"
                  :data-file-id="file.file_id"
                >
                  <span class="genome-delivery-panel__file-name">
                    {{ file.name }}
                  </span>
                  <span class="genome-delivery-panel__file-item">
                    {{ file.item }}
                  </span>
                  <span
                    v-if="file.invalidated"
                    class="genome-delivery-panel__badge genome-delivery-panel__badge--warning"
                    data-test="genome-delivery-invalidated-badge"
                  >
                    {{ t("chat.genomeDelivery.invalidatedBadge") }}
                  </span>
                </li>
              </ul>
            </article>
          </div>

          <ul
            v-else-if="standaloneFormalFiles.length > 0"
            class="genome-delivery-panel__files"
          >
            <li
              v-for="file in standaloneFormalFiles"
              :key="file.file_id"
              class="genome-delivery-panel__file"
              :data-file-id="file.file_id"
            >
              <span class="genome-delivery-panel__file-name">
                {{ file.name }}
              </span>
              <span class="genome-delivery-panel__file-item">
                {{ file.item }}
              </span>
              <span
                class="genome-delivery-panel__badge genome-delivery-panel__badge--formal"
              >
                {{ t("chat.genomeDelivery.formalBadge") }}
              </span>
              <span
                v-if="file.invalidated"
                class="genome-delivery-panel__badge genome-delivery-panel__badge--warning"
                data-test="genome-delivery-invalidated-badge"
              >
                {{ t("chat.genomeDelivery.invalidatedBadge") }}
              </span>
            </li>
          </ul>

          <p
            v-else
            class="genome-delivery-panel__empty"
            data-test="genome-delivery-formal-empty"
          >
            {{ t("chat.genomeDelivery.formalEmpty") }}
          </p>
        </section>

        <section
          v-if="supplementGroups.length > 0"
          class="genome-delivery-panel__section genome-delivery-panel__section--supplements"
          data-test="genome-delivery-supplements-section"
        >
          <h3 class="genome-delivery-panel__section-title">
            {{ t("chat.genomeDelivery.supplementsSectionTitle") }}
          </h3>
          <p class="genome-delivery-panel__hint">
            {{ t("chat.genomeDelivery.supplementsHint") }}
          </p>
          <div class="genome-delivery-panel__groups">
            <article
              v-for="group in supplementGroups"
              :key="group.group_id"
              class="genome-delivery-panel__group"
              :data-group-id="group.group_id"
            >
              <header class="genome-delivery-panel__group-header">
                <span class="genome-delivery-panel__group-meta">
                  {{
                    t("chat.genomeDelivery.meta.groupMeta", {
                      groupId: group.group_id,
                      revision: group.group_revision,
                    })
                  }}
                </span>
                <span
                  class="genome-delivery-panel__badge genome-delivery-panel__badge--supplemental"
                >
                  {{ t("chat.genomeDelivery.supplementalBadge") }}
                </span>
                <span
                  v-if="
                    group.delivered_late ||
                    group.linked_late ||
                    deliveryView.late
                  "
                  class="genome-delivery-panel__badge genome-delivery-panel__badge--late"
                  data-test="genome-delivery-late-badge"
                >
                  {{ t("chat.genomeDelivery.lateBadge") }}
                </span>
              </header>
              <p
                v-if="group.scope_note"
                class="genome-delivery-panel__group-note"
              >
                {{ group.scope_note }}
              </p>
              <ul class="genome-delivery-panel__files">
                <li
                  v-for="file in group.files"
                  :key="file.file_id"
                  class="genome-delivery-panel__file"
                  :data-file-id="file.file_id"
                >
                  <span class="genome-delivery-panel__file-name">
                    {{ file.name }}
                  </span>
                  <span class="genome-delivery-panel__file-item">
                    {{ file.item }}
                  </span>
                  <span
                    v-if="file.delivered_late"
                    class="genome-delivery-panel__badge genome-delivery-panel__badge--late"
                  >
                    {{ t("chat.genomeDelivery.lateBadge") }}
                  </span>
                  <span
                    v-if="file.invalidated"
                    class="genome-delivery-panel__badge genome-delivery-panel__badge--warning"
                    data-test="genome-delivery-invalidated-badge"
                  >
                    {{ t("chat.genomeDelivery.invalidatedBadge") }}
                  </span>
                </li>
              </ul>
            </article>
          </div>
        </section>

        <section
          class="genome-delivery-panel__section"
          data-test="genome-delivery-axes"
        >
          <h3 class="genome-delivery-panel__section-title">
            {{ t("chat.genomeDelivery.axesSectionTitle") }}
          </h3>
          <dl class="genome-delivery-panel__axes-grid">
            <div
              v-for="axis in verdictAxes"
              :key="axis.key"
              class="genome-delivery-panel__axis"
              :data-test="`genome-delivery-axis-${axis.key}`"
            >
              <dt>{{ axis.label }}</dt>
              <dd>{{ axis.value }}</dd>
            </div>
          </dl>
        </section>
      </template>

      <p
        v-if="deliveryView.rejection_reasons.length > 0"
        class="genome-delivery-panel__reasons"
        data-test="genome-delivery-reasons"
      >
        {{ t("chat.genomeDelivery.meta.reasons") }}:
        {{ deliveryView.rejection_reasons.join(", ") }}
      </p>
    </template>
  </section>
</template>

<script setup lang="ts">
import { computed } from "vue";
import { useI18n } from "vue-i18n";
import type {
  GenomeDeliveryFile,
  GenomeDeliveryGroup,
  GenomeDeliveryView,
} from "@/utils/genome-delivery";

const props = defineProps<{
  deliveryView: GenomeDeliveryView;
}>();

const { t } = useI18n();

const showCorrectionNotice = computed(() => {
  const view = props.deliveryView;
  if (view.contract_mode !== "v2" || !view.authorized) return false;
  return (
    view.historical_service === "success" &&
    (!view.current_goal_met || !view.reusable) &&
    (view.axes.reuse === "invalidated" ||
      view.reusable_reason === "key_evidence_corrected" ||
      view.rejection_reasons.includes("key_evidence_corrected") ||
      !view.current_goal_met)
  );
});

const formalGroupsWithFiles = computed<GenomeDeliveryGroup[]>(() => {
  const view = props.deliveryView;
  if (view.contract_mode !== "v2" || !view.authorized) return [];
  return view.formal_groups
    .filter((group) => group.category === "formal")
    .map((group) => ({
      ...group,
      files: group.files.filter((file) => file.category === "formal"),
    }))
    .filter((group) => group.files.length > 0);
});

const standaloneFormalFiles = computed<GenomeDeliveryFile[]>(() => {
  const view = props.deliveryView;
  if (view.contract_mode !== "v2" || !view.authorized) return [];
  const source = view.formal_files.length > 0 ? view.formal_files : view.files;
  return source.filter((file) => file.category === "formal");
});

const supplementGroups = computed<GenomeDeliveryGroup[]>(() => {
  const view = props.deliveryView;
  if (view.contract_mode !== "v2" || !view.authorized) return [];
  return view.supplements
    .filter((group) => group.category === "supplemental")
    .map((group) => ({
      ...group,
      files: group.files.filter((file) => file.category === "supplemental"),
    }));
});

const verdictAxes = computed(() => {
  const view = props.deliveryView;
  if (view.contract_mode !== "v2") return [];
  return [
    {
      key: "execution",
      label: t("chat.genomeDelivery.axis.execution"),
      value: view.axes.execution,
    },
    {
      key: "delivery",
      label: t("chat.genomeDelivery.axis.delivery"),
      value: view.axes.delivery,
    },
    {
      key: "service",
      label: t("chat.genomeDelivery.axis.service"),
      value: view.axes.service,
    },
    {
      key: "goal",
      label: t("chat.genomeDelivery.axis.goal"),
      value: view.axes.goal,
    },
    {
      key: "reproduction",
      label: t("chat.genomeDelivery.axis.reproduction"),
      value: view.axes.reproduction,
    },
    {
      key: "reuse",
      label: t("chat.genomeDelivery.axis.reuse"),
      value: view.axes.reuse,
    },
  ];
});
</script>

<style scoped>
.genome-delivery-panel {
  display: grid;
  gap: var(--phy-space-12);
  min-width: 0;
  padding: var(--phy-space-16);
  border: 1px solid var(--phy-color-border-subtle);
  border-radius: var(--phy-radius-md);
  background: var(--phy-color-bg-elevated);
  color: var(--phy-color-text);
  font-family: var(--phy-font-shell);
}

.genome-delivery-panel__header {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: var(--phy-space-8);
}

.genome-delivery-panel__title {
  margin: 0;
  font-size: 1rem;
  font-weight: 600;
  line-height: 1.4;
}

.genome-delivery-panel__version {
  font-family: var(--phy-font-mono);
  font-size: 0.75rem;
  color: var(--phy-color-text-muted);
}

.genome-delivery-panel__banner,
.genome-delivery-panel__alert {
  padding: var(--phy-space-12);
  border: 1px solid var(--phy-color-border-subtle);
  border-radius: var(--phy-radius-sm);
  background: var(--phy-color-fill-subtle);
  font-size: 0.875rem;
  line-height: 1.5;
}

.genome-delivery-panel__banner--info {
  border-color: var(--phy-color-bubble-assistant-border);
  background: var(--phy-color-bubble-assistant);
}

.genome-delivery-panel__banner--warning {
  border-color: var(--phy-color-warning-border);
  background: var(--phy-color-warning-bg);
  color: var(--phy-color-warning-text);
}

.genome-delivery-panel__banner--danger,
.genome-delivery-panel__alert {
  border-color: var(--phy-color-danger-border);
  background: var(--phy-color-danger-bg);
  color: var(--phy-color-danger-text);
}

.genome-delivery-panel__alert-title {
  margin: 0 0 var(--phy-space-4);
  font-weight: 600;
}

.genome-delivery-panel__alert-hint,
.genome-delivery-panel__hint,
.genome-delivery-panel__group-note,
.genome-delivery-panel__empty,
.genome-delivery-panel__reasons {
  margin: 0;
  font-size: 0.875rem;
  color: var(--phy-color-text-secondary);
  line-height: 1.45;
}

.genome-delivery-panel__alert-hint {
  color: var(--phy-color-text);
}

.genome-delivery-panel__chips {
  display: flex;
  flex-wrap: wrap;
  gap: var(--phy-space-8);
  margin: var(--phy-space-8) 0 0;
  padding: 0;
  list-style: none;
}

.genome-delivery-panel__chip {
  padding: 2px var(--phy-space-8);
  border: 1px solid var(--phy-color-border-control);
  border-radius: var(--phy-radius-pill);
  background: var(--phy-color-bg-elevated);
  font-family: var(--phy-font-mono);
  font-size: 0.75rem;
}

.genome-delivery-panel__chip--missing {
  border-color: var(--phy-color-danger-border);
  color: var(--phy-color-danger-text);
}

.genome-delivery-panel__section {
  display: grid;
  gap: var(--phy-space-8);
  padding-top: var(--phy-space-12);
  border-top: 1px solid var(--phy-color-border-subtle);
}

.genome-delivery-panel__section-title {
  margin: 0;
  font-size: 0.875rem;
  font-weight: 600;
  color: var(--phy-color-text);
}

.genome-delivery-panel__groups {
  display: grid;
  gap: var(--phy-space-8);
}

.genome-delivery-panel__group {
  display: grid;
  gap: var(--phy-space-8);
  padding: var(--phy-space-12);
  border: 1px solid var(--phy-color-border-subtle);
  border-radius: var(--phy-radius-sm);
  background: var(--phy-color-bg-page);
}

.genome-delivery-panel__group-header {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--phy-space-8);
}

.genome-delivery-panel__group-meta {
  font-family: var(--phy-font-mono);
  font-size: 0.75rem;
  color: var(--phy-color-text-muted);
}

.genome-delivery-panel__files {
  display: grid;
  gap: var(--phy-space-4);
  margin: 0;
  padding: 0;
  list-style: none;
}

.genome-delivery-panel__file {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--phy-space-8);
  min-width: 0;
  padding: var(--phy-space-4) 0;
  border-top: 1px solid var(--phy-color-border-subtle);
}

.genome-delivery-panel__file:first-child {
  border-top: none;
  padding-top: 0;
}

.genome-delivery-panel__file-name {
  min-width: 0;
  font-size: 0.875rem;
  font-weight: 500;
  overflow-wrap: anywhere;
}

.genome-delivery-panel__file-item {
  font-family: var(--phy-font-mono);
  font-size: 0.75rem;
  color: var(--phy-color-text-muted);
}

.genome-delivery-panel__badge {
  display: inline-flex;
  align-items: center;
  padding: 2px var(--phy-space-8);
  border-radius: var(--phy-radius-pill);
  font-size: 0.75rem;
  font-weight: 600;
  line-height: 1.3;
}

.genome-delivery-panel__badge--formal {
  background: var(--phy-color-accent-soft);
  color: var(--phy-color-accent-text);
}

.genome-delivery-panel__badge--supplemental {
  background: var(--phy-color-brand-blue-soft);
  color: var(--phy-color-brand-blue-text);
}

.genome-delivery-panel__badge--late,
.genome-delivery-panel__badge--warning {
  border: 1px solid var(--phy-color-warning-border);
  background: var(--phy-color-warning-bg);
  color: var(--phy-color-warning-text);
}

.genome-delivery-panel__meta,
.genome-delivery-panel__axes-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(120px, 1fr));
  gap: var(--phy-space-8);
  margin: 0;
}

.genome-delivery-panel__meta-item,
.genome-delivery-panel__axis {
  display: grid;
  gap: 2px;
  padding: var(--phy-space-8);
  border: 1px solid var(--phy-color-border-subtle);
  border-radius: var(--phy-radius-sm);
  background: var(--phy-color-bg-page);
}

.genome-delivery-panel__meta-item dt,
.genome-delivery-panel__axis dt {
  font-size: 0.75rem;
  color: var(--phy-color-text-muted);
}

.genome-delivery-panel__meta-item dd,
.genome-delivery-panel__axis dd {
  margin: 0;
  font-family: var(--phy-font-mono);
  font-size: 0.8125rem;
  font-weight: 600;
  color: var(--phy-color-text);
}
</style>
