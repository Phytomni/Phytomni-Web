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
    v-if="hasAnyContent"
    ref="panelRef"
    class="claim-evidence-panel"
    data-testid="claim-evidence-panel"
    :aria-label="$t('chat.claimEvidence.title')"
  >
    <header class="claim-evidence-panel__header">
      <h3 class="claim-evidence-panel__title">
        {{ $t("chat.claimEvidence.title") }}
      </h3>
      <span
        v-if="entries.length > 0 && !hasV2Section"
        class="claim-evidence-panel__count"
      >
        {{ $t("chat.claimEvidence.count", { count: entries.length }) }}
      </span>
      <span v-else-if="hasV2Section" class="claim-evidence-panel__count">
        {{
          $t("chat.claimEvidence.loadedRange", {
            loaded: inventoryItems.length,
            total: inventoryTotal,
          })
        }}
      </span>
    </header>

    <div
      v-if="verifying || effectiveVerificationStatus === 'running'"
      class="claim-v2-banner is-verifying"
      data-testid="claim-evidence-verifying"
      role="status"
      aria-live="polite"
    >
      {{ $t("chat.claimEvidence.verifying") }}
    </div>

    <div
      v-if="legacyUncollected"
      class="claim-v2-banner is-muted"
      data-testid="claim-legacy-uncollected"
      role="status"
    >
      {{ $t("chat.claimEvidence.legacyUncollected") }}
    </div>

    <div
      v-if="unavailableReason"
      class="claim-v2-banner is-warning"
      data-testid="claim-evidence-unavailable"
      role="status"
    >
      <strong>{{ $t("chat.claimEvidence.unavailableTitle") }}</strong>
      <span> ({{ unavailableReason }})</span>
    </div>

    <div
      v-if="renewalNotice"
      class="claim-v2-banner is-warning"
      data-testid="claim-renewal-notice"
      role="status"
    >
      {{
        $t("chat.claimEvidence.renewalNotice", {
          count: renewalNotice.count,
          reasons: renewalNotice.reasons.join(", "),
        })
      }}
    </div>

    <div v-if="hasV2Section" class="claim-v2-body">
      <div
        v-if="isNonV2Ref"
        class="claim-v2-banner is-warning"
        data-testid="claim-non-v2-notice"
        role="status"
      >
        {{ $t("chat.claimEvidence.nonV2RefNotice") }}
      </div>

      <div
        v-if="
          effectiveInventoryStatus ||
          effectiveVerificationStatus ||
          isInventoryPending
        "
        class="claim-v2-status-bar"
        data-testid="claim-check-status"
      >
        <span class="claim-v2-status-label">
          {{ $t("chat.claimEvidence.checkWorkflowTitle") }}:
        </span>
        <span
          v-if="isInventoryPending && !effectiveVerificationStatus"
          class="claim-v2-chip"
          data-testid="claim-status-pending"
        >
          {{ $t("chat.claimEvidence.statusPending") }}
        </span>
        <span v-if="effectiveInventoryStatus" class="claim-v2-chip">
          {{
            $t(`chat.claimEvidence.inventoryStatus.${effectiveInventoryStatus}`)
          }}
        </span>
        <span
          v-if="effectiveVerificationStatus === 'complete'"
          class="claim-v2-chip is-complete"
          data-testid="claim-process-complete"
        >
          {{ $t("chat.claimEvidence.processComplete") }}
        </span>
        <span v-else-if="effectiveVerificationStatus" class="claim-v2-chip">
          {{
            $t(
              `chat.claimEvidence.verificationStatus.${effectiveVerificationStatus}`
            )
          }}
        </span>
        <span
          v-if="hasD32InaccessibleOriginal"
          class="claim-v2-chip is-warning"
          data-testid="claim-original-unverified"
        >
          {{ $t("chat.claimEvidence.originalUnverified") }}
        </span>
      </div>

      <div
        v-if="isPartialInventory"
        class="claim-v2-banner is-muted"
        data-testid="claim-partial-inventory-notice"
        role="status"
      >
        {{
          $t("chat.claimEvidence.partialInventoryNotice", {
            loaded: inventoryItems.length,
            total: inventoryTotal,
          })
        }}
      </div>

      <div
        v-if="hasD32InaccessibleOriginal"
        class="claim-v2-banner is-warning"
        data-testid="claim-d32-notice"
        role="status"
      >
        {{
          $t("chat.claimEvidence.d32Notice", {
            reason: d32Reasons.join(", "),
          })
        }}
      </div>

      <div
        v-if="errorMessage"
        class="claim-v2-banner is-danger"
        data-testid="claim-evidence-error"
        role="alert"
      >
        {{ errorMessage }}
      </div>

      <div v-if="activeRef && !isNonV2Ref" class="claim-v2-actions">
        <button
          type="button"
          class="claim-v2-btn"
          data-testid="claim-evidence-download"
          :disabled="downloadState === 'loading'"
          @click="handleDownloadBundle"
        >
          {{ $t("chat.claimEvidence.downloadBundle") }}
        </button>
        <button
          v-if="activeClaimId"
          type="button"
          class="claim-v2-btn"
          data-testid="claim-request-supplement"
          @click="emitSupplementForActiveClaim"
        >
          {{ $t("chat.claimEvidence.requestSupplementButton") }}
        </button>
        <button
          type="button"
          class="claim-v2-btn"
          data-testid="claim-request-recheck"
          @click="emitRecheck"
        >
          {{ $t("chat.claimEvidence.requestRecheckButton") }}
        </button>
        <span
          v-if="downloadState !== 'idle'"
          class="claim-v2-download-status"
          data-testid="claim-evidence-download-status"
          role="status"
          aria-live="polite"
        >
          <template v-if="downloadState === 'loading'">
            {{ $t("chat.claimEvidence.downloadingBundle") }}
          </template>
          <template v-else-if="downloadState === 'complete'">
            {{ $t("chat.claimEvidence.downloadComplete") }}
          </template>
          <template v-else>
            {{
              $t("chat.claimEvidence.downloadFailed", {
                reason: downloadErrorReason,
              })
            }}
          </template>
        </span>
      </div>

      <section
        class="claim-v2-section"
        data-testid="claim-original-citations"
        :aria-label="$t('chat.claimEvidence.originalCitationsTitle')"
      >
        <div class="claim-v2-section__header">
          <h4 class="claim-v2-section__title">
            {{ $t("chat.claimEvidence.originalCitationsTitle") }}
          </h4>
          <span class="claim-v2-chip">
            <template v-if="originalSummary.total > 0">
              {{
                $t("chat.claimEvidence.originalCitationsRatio", {
                  supported: originalSummary.supported,
                  total: originalSummary.total,
                })
              }}
            </template>
            <template v-else>
              {{ $t("chat.claimEvidence.originalCitationsNotApplicable") }}
            </template>
          </span>
        </div>
        <p v-if="originalSummary.total > 0" class="claim-v2-section__meta">
          {{
            $t("chat.claimEvidence.originalCitationsBreakdown", {
              contradicted: originalSummary.contradicted,
              relatedOnly: originalSummary.relatedOnly,
              inaccessible: originalSummary.inaccessible,
              unattempted: originalSummary.unattempted,
              transientFailure: originalSummary.transientFailure,
            })
          }}
        </p>
        <ul v-if="originalSummary.items.length > 0" class="claim-v2-sublist">
          <li
            v-for="(cite, idx) in originalSummary.items"
            :key="`${cite.claim_id}-${cite.occurrence_id}-${cite.citation_ref}-${idx}`"
            class="claim-v2-subitem"
          >
            <span class="claim-v2-mono">{{ cite.citation_ref }}</span>
            <span v-if="cite.section_id" class="claim-v2-chip">
              {{ cite.section_id }}
            </span>
            <code class="claim-v2-mono">{{ cite.doc_id }}</code>
            <span class="claim-v2-chip">
              {{ $t(`chat.claimEvidence.accessibility.${cite.accessibility}`) }}
            </span>
            <span
              v-if="cite.relation"
              :class="['claim-evidence-relation', `is-${cite.relation}`]"
            >
              {{ $t(`chat.claimEvidence.relations.${cite.relation}`) }}
            </span>
            <span v-if="cite.inaccessible_reason" class="claim-v2-muted">
              ({{ cite.inaccessible_reason }})
            </span>
          </li>
        </ul>
      </section>

      <div
        v-if="!activeClaimId && inventoryItems.length > 0"
        class="claim-v2-section"
        data-testid="claim-traceability-hint"
      >
        <div class="claim-v2-section__header">
          <h4 class="claim-v2-section__title">
            {{ $t("chat.claimEvidence.traceabilityTitle") }}
          </h4>
          <span class="claim-v2-muted">
            {{ $t("chat.claimEvidence.traceabilitySelectClaimHint") }}
          </span>
        </div>
      </div>

      <section
        v-if="inventoryItems.length > 0"
        class="claim-v2-section"
        data-testid="claim-inventory-section"
      >
        <ul class="claim-evidence-panel__list">
          <li
            v-for="claim in inventoryItems"
            :key="claim.claim_id"
            class="claim-evidence-item"
          >
            <button
              type="button"
              class="claim-evidence-item__trigger"
              :data-testid="`claim-inventory-item-${claim.claim_id}`"
              :aria-pressed="
                activeClaimId === claim.claim_id ? 'true' : 'false'
              "
              @click="selectInventoryClaim(claim.claim_id)"
            >
              <span class="claim-evidence-item__claim-meta">
                <span class="claim-evidence-item__id">{{
                  claim.claim_id
                }}</span>
                <span
                  :class="['claim-v2-chip', `is-status-${claim.check_status}`]"
                >
                  {{
                    $t(`chat.claimEvidence.checkStatus.${claim.check_status}`)
                  }}
                </span>
                <span
                  v-if="claim.has_conflict"
                  class="claim-evidence-relation is-conflicts"
                >
                  {{ $t("chat.claimEvidence.relations.conflicts") }}
                </span>
                <span
                  v-if="claim.incomplete_reason"
                  class="claim-v2-muted"
                  :data-testid="`claim-incomplete-reason-${claim.claim_id}`"
                >
                  ({{ claim.incomplete_reason }})
                </span>
              </span>
              <span class="claim-evidence-item__text">{{ claim.text }}</span>
              <span class="claim-evidence-item__locate">
                {{ $t("chat.claimEvidence.locateEvidence") }}
              </span>
            </button>

            <div
              v-if="activeClaimId === claim.claim_id"
              class="claim-evidence-fragment is-evidence-target"
              data-testid="claim-detail-container"
            >
              <p v-if="detailLoading" class="claim-v2-muted">
                {{ $t("common.loading") }}
              </p>
              <template v-else>
                <p class="claim-v2-section__meta">
                  {{
                    $t("chat.claimEvidence.loadedRange", {
                      loaded: activeDetailRows.length,
                      total: activeDetailTotal,
                    })
                  }}
                </p>

                <div
                  class="claim-v2-bucket"
                  data-testid="claim-traceability-summary"
                >
                  <h5 class="claim-v2-bucket__title">
                    {{ $t("chat.claimEvidence.traceabilityTitle") }}
                  </h5>
                  <p class="claim-v2-section__meta">
                    {{
                      $t("chat.claimEvidence.traceableCount", {
                        traceable: traceabilityCounts.traceable,
                        supported: traceabilityCounts.supported,
                      })
                    }}
                  </p>
                  <p class="claim-v2-section__meta">
                    {{
                      $t("chat.claimEvidence.traceabilityScopeBreakdown", {
                        original: traceabilityCounts.byScope.original_citation,
                        sameRound: traceabilityCounts.byScope.same_round_other,
                        supplement: traceabilityCounts.byScope.supplement,
                      })
                    }}
                  </p>
                </div>

                <div
                  v-if="claim.has_conflict || conflictRows.length > 0"
                  class="claim-v2-bucket is-conflict"
                  data-testid="claim-conflicts"
                >
                  <h5 class="claim-v2-bucket__title">
                    {{ $t("chat.claimEvidence.conflictsTitle") }}
                  </h5>
                  <p class="claim-v2-section__meta">
                    {{ $t("chat.claimEvidence.conflictsNotice") }}
                  </p>
                  <ul v-if="conflictRows.length > 0" class="claim-v2-sublist">
                    <li
                      v-for="(row, rIdx) in conflictRows"
                      :key="`conflict-${row.doc_id ?? 'none'}-${row.locator ?? 'none'}-${rIdx}`"
                      class="claim-v2-subitem"
                    >
                      <span
                        :class="[
                          'claim-evidence-relation',
                          `is-${row.relation}`,
                        ]"
                      >
                        {{ $t(`chat.claimEvidence.relations.${row.relation}`) }}
                      </span>
                      <span
                        v-for="(assoc, aIdx) in row.associations"
                        :key="`cassoc-${aIdx}`"
                        class="claim-v2-chip"
                      >
                        {{ sourceScopeLabel(assoc.source_scope) }}
                      </span>
                      <span
                        v-if="row.verification_origin"
                        class="claim-v2-chip"
                      >
                        {{
                          $t(
                            `chat.claimEvidence.verificationOrigin.${row.verification_origin}`
                          )
                        }}
                      </span>
                      <span
                        v-if="!isRowTraceable(row)"
                        class="claim-v2-chip is-warning"
                      >
                        {{ $t("chat.claimEvidence.untraceableBadge") }}
                      </span>
                      <code v-if="row.doc_id" class="claim-v2-mono">{{
                        row.doc_id
                      }}</code>
                      <span v-if="row.version">{{ row.version }}</span>
                      <span v-if="row.locator">{{ row.locator }}</span>
                      <span v-if="row.snippet" class="claim-v2-snippet">{{
                        row.snippet
                      }}</span>
                    </li>
                  </ul>
                  <p
                    v-else
                    class="claim-v2-muted"
                    data-testid="claim-conflict-unloaded"
                  >
                    {{ $t("chat.claimEvidence.conflictUnloadedNotice") }}
                  </p>
                </div>

                <div
                  class="claim-v2-bucket"
                  data-testid="claim-detail-original"
                >
                  <h5 class="claim-v2-bucket__title">
                    {{ $t("chat.claimEvidence.detailOriginalTitle") }}
                  </h5>
                  <ul
                    v-if="originalDetailRows.length > 0"
                    class="claim-v2-sublist"
                  >
                    <li
                      v-for="(row, rIdx) in originalDetailRows"
                      :key="`orig-${row.doc_id ?? 'none'}-${row.locator ?? 'none'}-${rIdx}`"
                      class="claim-v2-subitem"
                    >
                      <span
                        :class="[
                          'claim-evidence-relation',
                          `is-${row.relation}`,
                        ]"
                      >
                        {{ $t(`chat.claimEvidence.relations.${row.relation}`) }}
                      </span>
                      <code v-if="row.doc_id" class="claim-v2-mono">{{
                        row.doc_id
                      }}</code>
                      <span v-if="row.version_source" class="claim-v2-chip">
                        {{
                          $t(
                            `chat.claimEvidence.versionSource.${row.version_source}`
                          )
                        }}
                      </span>
                      <span
                        v-if="row.verification_origin"
                        class="claim-v2-chip"
                      >
                        {{
                          $t(
                            `chat.claimEvidence.verificationOrigin.${row.verification_origin}`
                          )
                        }}
                      </span>
                      <span
                        v-if="!isRowTraceable(row)"
                        class="claim-v2-chip is-warning"
                      >
                        {{ $t("chat.claimEvidence.untraceableBadge") }}
                      </span>
                      <span v-if="row.locator">{{ row.locator }}</span>
                      <span v-if="row.snippet" class="claim-v2-snippet">{{
                        row.snippet
                      }}</span>
                    </li>
                  </ul>
                  <p v-else class="claim-v2-muted">
                    {{ $t("chat.claimEvidence.scopeEmpty") }}
                  </p>
                </div>

                <div
                  class="claim-v2-bucket"
                  data-testid="claim-same-round-other"
                >
                  <h5 class="claim-v2-bucket__title">
                    {{ $t("chat.claimEvidence.sameRoundOtherTitle") }}
                  </h5>
                  <ul v-if="sameRoundRows.length > 0" class="claim-v2-sublist">
                    <li
                      v-for="(row, rIdx) in sameRoundRows"
                      :key="`other-${row.doc_id ?? 'none'}-${row.locator ?? 'none'}-${rIdx}`"
                      class="claim-v2-subitem"
                    >
                      <span
                        :class="[
                          'claim-evidence-relation',
                          `is-${row.relation}`,
                        ]"
                      >
                        {{ $t(`chat.claimEvidence.relations.${row.relation}`) }}
                      </span>
                      <code v-if="row.doc_id" class="claim-v2-mono">{{
                        row.doc_id
                      }}</code>
                      <span v-if="row.version_source" class="claim-v2-chip">
                        {{
                          $t(
                            `chat.claimEvidence.versionSource.${row.version_source}`
                          )
                        }}
                      </span>
                      <span
                        v-if="!isRowTraceable(row)"
                        class="claim-v2-chip is-warning"
                      >
                        {{ $t("chat.claimEvidence.untraceableBadge") }}
                      </span>
                      <span v-if="row.locator">{{ row.locator }}</span>
                      <span v-if="row.snippet" class="claim-v2-snippet">{{
                        row.snippet
                      }}</span>
                    </li>
                  </ul>
                  <p v-else class="claim-v2-muted">
                    {{ $t("chat.claimEvidence.scopeEmpty") }}
                  </p>
                </div>

                <div class="claim-v2-bucket" data-testid="claim-supplement">
                  <h5 class="claim-v2-bucket__title">
                    {{ $t("chat.claimEvidence.supplementTitle") }}
                  </h5>
                  <p class="claim-v2-section__meta">
                    {{ $t("chat.claimEvidence.supplementNotice") }}
                  </p>
                  <ul v-if="supplementRows.length > 0" class="claim-v2-sublist">
                    <li
                      v-for="(row, rIdx) in supplementRows"
                      :key="`supp-${row.doc_id ?? 'none'}-${row.locator ?? 'none'}-${rIdx}`"
                      class="claim-v2-subitem"
                    >
                      <span
                        :class="[
                          'claim-evidence-relation',
                          `is-${row.relation}`,
                        ]"
                      >
                        {{ $t(`chat.claimEvidence.relations.${row.relation}`) }}
                      </span>
                      <code v-if="row.doc_id" class="claim-v2-mono">{{
                        row.doc_id
                      }}</code>
                      <span v-if="row.version">{{ row.version }}</span>
                      <span v-if="row.locator">{{ row.locator }}</span>
                      <span v-if="row.snippet" class="claim-v2-snippet">{{
                        row.snippet
                      }}</span>
                    </li>
                  </ul>
                  <p v-else class="claim-v2-muted">
                    {{ $t("chat.claimEvidence.scopeEmpty") }}
                  </p>
                </div>

                <div
                  v-if="unsupportedOrUnassociatedRows.length > 0"
                  class="claim-v2-bucket"
                  data-testid="claim-unsupported"
                >
                  <h5 class="claim-v2-bucket__title">
                    {{ $t("chat.claimEvidence.unsupportedTitle") }}
                  </h5>
                  <ul class="claim-v2-sublist">
                    <li
                      v-for="(row, rIdx) in unsupportedOrUnassociatedRows"
                      :key="`unsupp-${row.claim_id}-${rIdx}`"
                      class="claim-v2-subitem"
                    >
                      <span
                        :class="[
                          'claim-evidence-relation',
                          `is-${row.relation}`,
                        ]"
                      >
                        {{ $t(`chat.claimEvidence.relations.${row.relation}`) }}
                      </span>
                      <code v-if="row.doc_id" class="claim-v2-mono">{{
                        row.doc_id
                      }}</code>
                      <span v-if="row.locator">{{ row.locator }}</span>
                      <span v-if="row.snippet" class="claim-v2-snippet">{{
                        row.snippet
                      }}</span>
                    </li>
                  </ul>
                </div>

                <button
                  v-if="activeDetailNextCursor"
                  type="button"
                  class="claim-v2-btn"
                  data-testid="claim-detail-load-more"
                  :disabled="detailLoading"
                  @click="loadMoreDetail(claim.claim_id)"
                >
                  {{ $t("chat.claimEvidence.loadMore") }}
                </button>
              </template>
            </div>
          </li>
        </ul>

        <button
          v-if="inventoryNextCursor"
          type="button"
          class="claim-v2-btn"
          data-testid="claim-inventory-load-more"
          :disabled="inventoryLoading"
          @click="loadMoreInventory"
        >
          {{ $t("chat.claimEvidence.loadMore") }}
        </button>
      </section>
    </div>

    <div
      v-if="draftContext"
      class="claim-v2-draft-approval"
      data-testid="claim-draft-approval"
    >
      <h4 class="claim-v2-section__title">
        {{ $t("chat.claimEvidence.draftApprovalTitle") }}
      </h4>
      <p class="claim-v2-section__meta">
        {{
          $t("chat.claimEvidence.draftRevisionLabel", {
            revision: draftContext.draftRevision,
          })
        }}
        ·
        <code class="claim-v2-mono">{{
          draftContext.answerSha256.slice(0, 12)
        }}</code>
      </p>
      <p
        v-if="draftContext.verificationBinding"
        class="claim-v2-section__meta"
        data-testid="claim-draft-verification-status"
      >
        {{
          $t("chat.claimEvidence.draftStatusLabel", {
            status: $t(
              `chat.claimEvidence.verificationStatus.${draftContext.verificationBinding.verification_status}`
            ),
          })
        }}
      </p>
      <p v-if="effectiveDraftGap" class="claim-v2-banner is-warning">
        {{
          $t("chat.claimEvidence.draftGapLabel", {
            gap: effectiveDraftGap,
          })
        }}
      </p>
      <p class="claim-v2-section__meta">
        {{ $t("chat.claimEvidence.draftApprovalNotice") }}
      </p>
      <button
        type="button"
        class="claim-v2-btn is-primary"
        data-testid="claim-draft-approve-btn"
        @click="emitDraftApproval"
      >
        {{ $t("chat.claimEvidence.approveDraftButton") }}
      </button>
    </div>

    <ul v-if="entries.length > 0" class="claim-evidence-panel__list">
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
import { computed, onBeforeUnmount, ref, watch } from "vue";
import { useI18n } from "vue-i18n";
import {
  decodeClaimEvidenceList,
  resolveClaimEvidenceRefIndex,
} from "@/utils/citation-presentation";
import type {
  C3MessageClaimEvidenceRecord,
  ClaimEvidenceDeliveryEnvelope,
  ClaimEvidenceRow,
  ClaimInventoryItem,
  DraftApprovalBinding,
  DraftVerificationContext,
  EvidenceBundle,
  EvidenceRef,
  InventoryStatus,
  VerificationRequest,
  VerificationStatus,
} from "@/utils/claim-evidence-v2";
import {
  ClaimEvidenceAccessError,
  clearClaimEvidenceCache,
  downloadVerifiedClaimEvidenceBundle,
  isRowTraceable,
  loadClaimPage,
  renewClaimView,
  summarizeOriginalCitations,
} from "@/views/chat/claimEvidence";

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
    evidenceRef?: EvidenceRef | null;
    bundle?: EvidenceBundle | null;
    claimEvidenceV2?: C3MessageClaimEvidenceRecord | null;
    claimEvidenceEnvelope?: ClaimEvidenceDeliveryEnvelope | null;
    legacyUncollected?: boolean;
    verifying?: boolean;
    inventoryStatus?: InventoryStatus;
    verificationStatus?: VerificationStatus;
    draftContext?: DraftVerificationContext | null;
    accountScope?: string;
    chatId?: string;
    ns?: string;
    referencesCount?: number;
  }>(),
  {
    ns: "",
    referencesCount: 0,
    evidenceRef: null,
    bundle: null,
    claimEvidenceV2: null,
    claimEvidenceEnvelope: null,
    legacyUncollected: false,
    verifying: false,
    draftContext: null,
    accountScope: "",
    chatId: "",
  }
);

const emit = defineEmits<{
  "focus-reference": [refIndex: number];
  "select-claim": [
    payload: { key: string; anchorId: string; item: ClaimEvidenceItem },
  ];
  "approve-draft": [payload: DraftApprovalBinding];
  "request-supplement": [payload: VerificationRequest];
  "request-recheck": [payload: VerificationRequest];
}>();

const { t } = useI18n();
const panelRef = ref<HTMLElement | null>(null);
const activeKey = ref<string>();

const resolvedInitialBundle = computed<EvidenceBundle | null>(
  () => props.bundle ?? props.claimEvidenceEnvelope?.bundle ?? null
);

const resolvedInitialRef = computed<EvidenceRef | null>(
  () =>
    props.evidenceRef ??
    props.claimEvidenceV2?.claim_evidence_ref ??
    props.claimEvidenceEnvelope?.claim_evidence_ref ??
    null
);

const activeRef = ref<EvidenceRef | null>(resolvedInitialRef.value);
const inventoryItems = ref<ClaimInventoryItem[]>([]);
const inventoryTotal = ref(0);
const inventoryNextCursor = ref<string | null>(null);
const inventoryLoading = ref(false);
const activeClaimId = ref<string | null>(null);
const detailRowsByClaim = ref<Record<string, ClaimEvidenceRow[]>>({});
const detailTotalByClaim = ref<Record<string, number>>({});
const detailCursorByClaim = ref<Record<string, string | null>>({});
const detailLoading = ref(false);
const errorMessage = ref("");
const renewalNotice = ref<{ count: number; reasons: string[] } | null>(null);
const downloadState = ref<"idle" | "loading" | "complete" | "failed">("idle");
const downloadErrorReason = ref("");

let disposed = false;
let scopeGen = 0;
let inventoryGen = 0;
let detailGen = 0;
let downloadGen = 0;
let inventoryController: AbortController | null = null;
let detailController: AbortController | null = null;
let downloadController: AbortController | null = null;
let lastRefSnapshot: EvidenceRef | null = null;

type RequestLane = "inventory" | "detail" | "download";

function abortAllLanes(): void {
  scopeGen += 1;
  inventoryGen += 1;
  detailGen += 1;
  downloadGen += 1;
  inventoryController?.abort();
  inventoryController = null;
  detailController?.abort();
  detailController = null;
  downloadController?.abort();
  downloadController = null;
}

function laneGenFor(lane: RequestLane): number {
  if (lane === "inventory") return inventoryGen;
  if (lane === "detail") return detailGen;
  return downloadGen;
}

function beginInventoryGeneration(): {
  scope: number;
  gen: number;
  signal: AbortSignal;
} {
  inventoryController?.abort();
  inventoryController = new AbortController();
  inventoryGen += 1;
  return {
    scope: scopeGen,
    gen: inventoryGen,
    signal: inventoryController.signal,
  };
}

function beginDetailGeneration(): {
  scope: number;
  gen: number;
  signal: AbortSignal;
} {
  detailController?.abort();
  detailController = new AbortController();
  detailGen += 1;
  return {
    scope: scopeGen,
    gen: detailGen,
    signal: detailController.signal,
  };
}

function beginDownloadGeneration(): {
  scope: number;
  gen: number;
  signal: AbortSignal;
} {
  downloadController?.abort();
  downloadController = new AbortController();
  downloadGen += 1;
  return {
    scope: scopeGen,
    gen: downloadGen,
    signal: downloadController.signal,
  };
}

function isSameRef(
  left: EvidenceRef | null,
  right: EvidenceRef | null
): boolean {
  if (!left || !right) return false;
  return (
    left.id === right.id &&
    left.view_id === right.view_id &&
    left.content_sha256 === right.content_sha256 &&
    left.verification_id === right.verification_id
  );
}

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

const unavailableReason = computed<string | null>(() => {
  if (props.claimEvidenceV2?.delivery_state === "unavailable") {
    return props.claimEvidenceV2.unavailable_reason ?? "unavailable";
  }
  if (props.claimEvidenceEnvelope?.delivery_state === "unavailable") {
    return props.claimEvidenceEnvelope.unavailable_reason ?? "unavailable";
  }
  return null;
});

const isNonV2Ref = computed(
  () =>
    activeRef.value !== null && activeRef.value.answer_identity.kind !== "v2"
);

const hasV2Section = computed(() =>
  Boolean(activeRef.value || resolvedInitialBundle.value)
);

const hasAnyContent = computed(
  () =>
    entries.value.length > 0 ||
    hasV2Section.value ||
    Boolean(props.claimEvidenceV2) ||
    Boolean(props.claimEvidenceEnvelope) ||
    props.legacyUncollected ||
    props.verifying ||
    Boolean(props.draftContext)
);

const isPartialInventory = computed(
  () => activeRef.value !== null && inventoryNextCursor.value !== null
);

const isInventoryPending = computed(
  () =>
    activeRef.value !== null &&
    !isNonV2Ref.value &&
    inventoryLoading.value &&
    inventoryItems.value.length === 0
);

const derivedInventoryStatus = computed<InventoryStatus | undefined>(() => {
  if (inventoryItems.value.length === 0) return undefined;
  return inventoryNextCursor.value === null ? "complete" : "incomplete";
});

const derivedVerificationStatus = computed<VerificationStatus | undefined>(
  () => {
    if (inventoryItems.value.length === 0) return undefined;
    const statuses = inventoryItems.value.map((item) => item.check_status);
    if (statuses.some((status) => status === "running")) return "running";
    if (statuses.some((status) => status === "incomplete")) return "incomplete";
    if (statuses.some((status) => status === "no_checkable_material")) {
      return "incomplete";
    }
    if (statuses.every((status) => status === "not_requested")) {
      return "not_requested";
    }
    if (inventoryNextCursor.value !== null) return "incomplete";
    const inScope = inventoryItems.value.filter((item) => item.in_target_scope);
    if (inScope.every((item) => item.check_status === "complete")) {
      return "complete";
    }
    return "incomplete";
  }
);

const effectiveInventoryStatus = computed<InventoryStatus | undefined>(
  () =>
    props.inventoryStatus ??
    resolvedInitialBundle.value?.inventory_status ??
    derivedInventoryStatus.value
);

const effectiveVerificationStatus = computed<VerificationStatus | undefined>(
  () =>
    props.verificationStatus ??
    resolvedInitialBundle.value?.verification_status ??
    props.draftContext?.verificationBinding?.verification_status ??
    derivedVerificationStatus.value
);

const originalSummary = computed(() =>
  summarizeOriginalCitations(inventoryItems.value)
);

const d32Reasons = computed(() =>
  Array.from(
    new Set(
      originalSummary.value.items
        .filter(
          (item) =>
            item.accessibility === "inaccessible" && item.inaccessible_reason
        )
        .map((item) => item.inaccessible_reason as string)
    )
  )
);

const hasD32InaccessibleOriginal = computed(
  () =>
    effectiveVerificationStatus.value === "complete" &&
    originalSummary.value.inaccessible > 0
);

const activeDetailRows = computed<ClaimEvidenceRow[]>(() =>
  activeClaimId.value
    ? (detailRowsByClaim.value[activeClaimId.value] ?? [])
    : []
);

const activeDetailTotal = computed<number>(() =>
  activeClaimId.value ? (detailTotalByClaim.value[activeClaimId.value] ?? 0) : 0
);

const activeDetailNextCursor = computed<string | null>(() =>
  activeClaimId.value
    ? (detailCursorByClaim.value[activeClaimId.value] ?? null)
    : null
);

const hasScope = (row: ClaimEvidenceRow, scope: string): boolean =>
  row.associations.some((assoc) => assoc.source_scope === scope);

const originalDetailRows = computed(() =>
  activeDetailRows.value.filter((row) => hasScope(row, "original_citation"))
);

const sameRoundRows = computed(() =>
  activeDetailRows.value.filter((row) => hasScope(row, "same_round_other"))
);

const supplementRows = computed(() =>
  activeDetailRows.value.filter((row) => hasScope(row, "supplement"))
);

const unsupportedOrUnassociatedRows = computed(() =>
  activeDetailRows.value.filter(
    (row) => row.relation === "unsupported" || row.associations.length === 0
  )
);

const conflictRows = computed(() => {
  const supports = activeDetailRows.value.filter(
    (row) => row.relation === "supports"
  );
  const contradicts = activeDetailRows.value.filter(
    (row) => row.relation === "contradicts"
  );
  return supports.length > 0 && contradicts.length > 0
    ? [...supports, ...contradicts]
    : [];
});

const traceabilityCounts = computed(() => {
  const supportedRows = activeDetailRows.value.filter(
    (row) => row.relation === "supports"
  );
  const traceableRows = supportedRows.filter(isRowTraceable);
  return {
    supported: supportedRows.length,
    traceable: traceableRows.length,
    byScope: {
      original_citation: traceableRows.filter((row) =>
        hasScope(row, "original_citation")
      ).length,
      same_round_other: traceableRows.filter((row) =>
        hasScope(row, "same_round_other")
      ).length,
      supplement: traceableRows.filter((row) => hasScope(row, "supplement"))
        .length,
    },
  };
});

const effectiveDraftGap = computed(() => {
  if (!props.draftContext) return null;
  return (
    props.draftContext.verificationGap ??
    props.draftContext.verificationBinding?.unavailable_reason ??
    props.draftContext.verificationBinding?.incomplete_reason ??
    null
  );
});

function clearLocalV2State(): void {
  inventoryItems.value = [];
  inventoryTotal.value = 0;
  inventoryNextCursor.value = null;
  inventoryLoading.value = false;
  activeClaimId.value = null;
  detailRowsByClaim.value = {};
  detailTotalByClaim.value = {};
  detailCursorByClaim.value = {};
  detailLoading.value = false;
  errorMessage.value = "";
  downloadState.value = "idle";
  downloadErrorReason.value = "";
}

function cacheScopeForRef(
  refValue: EvidenceRef | null,
  accountScope: string,
  chatId: string
) {
  if (!refValue || refValue.answer_identity.kind !== "v2") return undefined;
  return {
    accountScope,
    chatId,
    executionId: refValue.answer_identity.execution_id,
    messageId: refValue.answer_identity.message_id,
    artifactId: refValue.id,
    viewId: refValue.view_id,
  };
}

async function handleAccessRevoked(
  sourceRef: EvidenceRef,
  expectedScope: number,
  lane: RequestLane,
  expectedLaneGen: number
): Promise<void> {
  if (
    disposed ||
    expectedScope !== scopeGen ||
    expectedLaneGen !== laneGenFor(lane) ||
    !isSameRef(activeRef.value, sourceRef)
  ) {
    return;
  }
  clearClaimEvidenceCache(
    cacheScopeForRef(sourceRef, props.accountScope, props.chatId)
  );
  abortAllLanes();
  clearLocalV2State();
  const ctx = beginInventoryGeneration();
  try {
    const renewed = await renewClaimView(sourceRef, {
      accountScope: props.accountScope,
      chatId: props.chatId,
      signal: ctx.signal,
    });
    if (disposed || ctx.scope !== scopeGen || ctx.gen !== inventoryGen) return;
    renewalNotice.value = {
      count: renewed.redacted_material_count,
      reasons: renewed.missing_material_reasons,
    };
    activeRef.value = renewed.claim_evidence_ref;
    lastRefSnapshot = renewed.claim_evidence_ref;
    await loadInventoryPage(null, 0, false, ctx.scope, ctx.gen, ctx.signal);
  } catch {
    if (disposed || ctx.scope !== scopeGen || ctx.gen !== inventoryGen) return;
    if (ctx.signal.aborted) return;
    errorMessage.value = t("chat.claimEvidence.loadInventoryError");
  }
}

async function loadInventoryPage(
  cursor: string | null,
  expectedOffset: number,
  append: boolean,
  scopeOverride?: number,
  genOverride?: number,
  signalOverride?: AbortSignal
): Promise<void> {
  const refValue = activeRef.value;
  if (!refValue || refValue.answer_identity.kind !== "v2") return;
  const ctx =
    scopeOverride !== undefined &&
    genOverride !== undefined &&
    signalOverride !== undefined
      ? { scope: scopeOverride, gen: genOverride, signal: signalOverride }
      : beginInventoryGeneration();
  inventoryLoading.value = !append;
  try {
    const page = await loadClaimPage(refValue, null, cursor, {
      accountScope: props.accountScope,
      chatId: props.chatId,
      expectedOffset,
      signal: ctx.signal,
    });
    if (
      disposed ||
      ctx.scope !== scopeGen ||
      ctx.gen !== inventoryGen ||
      !isSameRef(activeRef.value, refValue)
    ) {
      return;
    }
    const nextItems = page.items as ClaimInventoryItem[];
    inventoryItems.value = append
      ? [...inventoryItems.value, ...nextItems]
      : nextItems;
    inventoryTotal.value = page.total;
    inventoryNextCursor.value = page.next_cursor;
    errorMessage.value = "";
  } catch (err) {
    if (
      disposed ||
      ctx.scope !== scopeGen ||
      ctx.gen !== inventoryGen ||
      ctx.signal.aborted
    ) {
      return;
    }
    if (err instanceof ClaimEvidenceAccessError && err.needsRenewal) {
      await handleAccessRevoked(refValue, ctx.scope, "inventory", ctx.gen);
      return;
    }
    errorMessage.value = t("chat.claimEvidence.loadInventoryError");
  } finally {
    if (!disposed && ctx.scope === scopeGen && ctx.gen === inventoryGen) {
      inventoryLoading.value = false;
    }
  }
}

async function loadMoreInventory(): Promise<void> {
  if (!inventoryNextCursor.value) return;
  await loadInventoryPage(
    inventoryNextCursor.value,
    inventoryItems.value.length,
    true
  );
}

async function loadDetailPage(
  claimId: string,
  cursor: string | null,
  expectedOffset: number,
  append: boolean
): Promise<void> {
  const refValue = activeRef.value;
  if (!refValue || refValue.answer_identity.kind !== "v2") return;
  const ctx = beginDetailGeneration();
  detailLoading.value = !append;
  try {
    const page = await loadClaimPage(refValue, claimId, cursor, {
      accountScope: props.accountScope,
      chatId: props.chatId,
      expectedOffset,
      signal: ctx.signal,
    });
    if (
      disposed ||
      ctx.scope !== scopeGen ||
      ctx.gen !== detailGen ||
      !isSameRef(activeRef.value, refValue)
    ) {
      return;
    }
    const existing = append ? (detailRowsByClaim.value[claimId] ?? []) : [];
    detailRowsByClaim.value = {
      ...detailRowsByClaim.value,
      [claimId]: [...existing, ...(page.items as ClaimEvidenceRow[])],
    };
    detailTotalByClaim.value = {
      ...detailTotalByClaim.value,
      [claimId]: page.total,
    };
    detailCursorByClaim.value = {
      ...detailCursorByClaim.value,
      [claimId]: page.next_cursor,
    };
    errorMessage.value = "";
  } catch (err) {
    if (
      disposed ||
      ctx.scope !== scopeGen ||
      ctx.gen !== detailGen ||
      ctx.signal.aborted
    ) {
      return;
    }
    if (err instanceof ClaimEvidenceAccessError && err.needsRenewal) {
      await handleAccessRevoked(refValue, ctx.scope, "detail", ctx.gen);
      return;
    }
    errorMessage.value = t("chat.claimEvidence.loadDetailError");
  } finally {
    if (!disposed && ctx.scope === scopeGen && ctx.gen === detailGen) {
      detailLoading.value = false;
    }
  }
}

async function selectInventoryClaim(claimId: string): Promise<void> {
  activeClaimId.value = claimId;
  if (resolvedInitialBundle.value && !activeRef.value) {
    const rows = resolvedInitialBundle.value.claim_evidence.filter(
      (row) => row.claim_id === claimId
    );
    detailRowsByClaim.value = { ...detailRowsByClaim.value, [claimId]: rows };
    detailTotalByClaim.value = {
      ...detailTotalByClaim.value,
      [claimId]: rows.length,
    };
    detailCursorByClaim.value = {
      ...detailCursorByClaim.value,
      [claimId]: null,
    };
    return;
  }
  if (!detailRowsByClaim.value[claimId]) {
    await loadDetailPage(claimId, null, 0, false);
  }
}

async function loadMoreDetail(claimId: string): Promise<void> {
  const cursor = detailCursorByClaim.value[claimId];
  if (!cursor) return;
  const offset = detailRowsByClaim.value[claimId]?.length ?? 0;
  await loadDetailPage(claimId, cursor, offset, true);
}

async function handleDownloadBundle(): Promise<void> {
  const refValue = activeRef.value;
  if (!refValue || refValue.answer_identity.kind !== "v2") return;
  const ctx = beginDownloadGeneration();
  downloadState.value = "loading";
  downloadErrorReason.value = "";
  try {
    await downloadVerifiedClaimEvidenceBundle(refValue, {
      accountScope: props.accountScope,
      chatId: props.chatId,
      signal: ctx.signal,
    });
    if (
      disposed ||
      ctx.scope !== scopeGen ||
      ctx.gen !== downloadGen ||
      !isSameRef(activeRef.value, refValue)
    ) {
      return;
    }
    downloadState.value = "complete";
  } catch (err) {
    if (
      disposed ||
      ctx.scope !== scopeGen ||
      ctx.gen !== downloadGen ||
      !isSameRef(activeRef.value, refValue)
    ) {
      return;
    }
    if (ctx.signal.aborted) {
      downloadState.value = "idle";
      return;
    }
    downloadState.value = "failed";
    downloadErrorReason.value =
      err instanceof Error ? err.message : "verification_failed";
  }
}

function emitDraftApproval(): void {
  if (!props.draftContext) return;
  emit("approve-draft", {
    expected_answer_sha256: props.draftContext.answerSha256,
    expected_verification_id:
      props.draftContext.verificationBinding?.verification_id ?? null,
    expected_draft_revision: props.draftContext.draftRevision,
    verification_gap: effectiveDraftGap.value,
    approval_scope: "text_only",
  });
}

function emitSupplementForActiveClaim(): void {
  if (!activeClaimId.value) return;
  emit("request-supplement", {
    request_kind: "initial",
    mode: "selected",
    targets: {
      section_ids: [],
      quotes: [],
      claim_ids: [activeClaimId.value],
    },
    supplement: true,
    recheck_of: null,
  });
}

function emitRecheck(): void {
  if (isNonV2Ref.value) return;
  const verificationId =
    activeRef.value?.verification_id ??
    resolvedInitialBundle.value?.verification_id;
  if (!verificationId) return;
  emit("request-recheck", {
    request_kind: "recheck",
    recheck_of: verificationId,
  });
}

function hydrateFromProps(): void {
  clearLocalV2State();
  renewalNotice.value = null;
  if (resolvedInitialBundle.value && !resolvedInitialRef.value) {
    activeRef.value = null;
    lastRefSnapshot = null;
    inventoryItems.value = [...resolvedInitialBundle.value.claim_inventory];
    inventoryTotal.value = resolvedInitialBundle.value.claim_count;
    return;
  }
  const nextRef = resolvedInitialRef.value;
  activeRef.value = nextRef;
  lastRefSnapshot = nextRef;
  if (nextRef && nextRef.answer_identity.kind === "v2") {
    void loadInventoryPage(null, 0, false);
  }
}

watch(
  () => [
    props.accountScope,
    props.chatId,
    resolvedInitialRef.value?.id ?? "",
    resolvedInitialRef.value?.view_id ?? "",
    resolvedInitialRef.value?.content_sha256 ?? "",
    resolvedInitialRef.value?.answer_identity.kind === "v2"
      ? String(resolvedInitialRef.value.answer_identity.output_revision)
      : "",
    resolvedInitialBundle.value?.verification_id ?? "",
  ],
  (_next, prev) => {
    if (prev && lastRefSnapshot) {
      const [prevAccountScope, prevChatId] = prev;
      clearClaimEvidenceCache(
        cacheScopeForRef(lastRefSnapshot, prevAccountScope, prevChatId)
      );
    }
    abortAllLanes();
    hydrateFromProps();
  },
  { immediate: true }
);

onBeforeUnmount(() => {
  disposed = true;
  abortAllLanes();
  if (activeRef.value) {
    clearClaimEvidenceCache(
      cacheScopeForRef(activeRef.value, props.accountScope, props.chatId)
    );
  }
});

function sourceScopeLabel(scope: string): string {
  if (scope === "original_citation") {
    return t("chat.claimEvidence.originalCitationsTitle");
  }
  if (scope === "same_round_other") {
    return t("chat.claimEvidence.sameRoundOtherTitle");
  }
  if (scope === "supplement") {
    return t("chat.claimEvidence.supplementTitle");
  }
  return scope;
}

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

.claim-v2-body {
  display: grid;
  gap: var(--phy-space-12);
  margin-bottom: var(--phy-space-12);
}

.claim-v2-banner {
  padding: var(--phy-space-8) var(--phy-space-12);
  border: 1px solid var(--phy-color-border-subtle);
  border-radius: var(--phy-radius-md);
  font-size: 12.5px;
  line-height: 1.5;
  margin-bottom: var(--phy-space-8);
}

.claim-v2-banner.is-verifying {
  background: var(--phy-color-brand-blue-soft);
  color: var(--phy-color-action-text);
  border-color: var(--phy-color-action-text);
}

.claim-v2-banner.is-warning {
  color: var(--el-color-warning);
  background: color-mix(
    in srgb,
    var(--el-color-warning) 12%,
    var(--phy-color-bg-elevated)
  );
  border-color: var(--el-color-warning);
}

.claim-v2-banner.is-danger {
  color: var(--el-color-danger);
  background: color-mix(
    in srgb,
    var(--el-color-danger) 12%,
    var(--phy-color-bg-elevated)
  );
  border-color: var(--el-color-danger);
}

.claim-v2-banner.is-muted {
  background: var(--phy-color-fill-subtle);
  color: var(--phy-color-text-secondary);
}

.claim-v2-status-bar,
.claim-v2-actions,
.claim-v2-section__header {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--phy-space-8);
}

.claim-v2-status-label {
  font-size: 12.5px;
  font-weight: 600;
}

.claim-v2-chip {
  display: inline-flex;
  align-items: center;
  padding: 1px var(--phy-space-8);
  border: 1px solid var(--phy-color-border-subtle);
  border-radius: var(--phy-radius-pill);
  background: var(--phy-color-fill-subtle);
  color: var(--phy-color-text-secondary);
  font-size: 12px;
  line-height: 1.4;
}

.claim-v2-chip.is-complete {
  color: var(--phy-color-accent-text);
  background: var(--phy-color-accent-soft);
  border-color: var(--phy-color-accent);
}

.claim-v2-chip.is-warning {
  color: var(--el-color-warning);
  border-color: var(--el-color-warning);
}

.claim-v2-section {
  display: grid;
  gap: var(--phy-space-8);
  padding: var(--phy-space-8) var(--phy-space-12);
  border: 1px solid var(--phy-color-border-subtle);
  border-radius: var(--phy-radius-md);
  background: var(--phy-color-bg-elevated);
}

.claim-v2-section__title,
.claim-v2-bucket__title {
  margin: 0;
  font-size: 13px;
  font-weight: 600;
  color: var(--phy-color-text);
}

.claim-v2-section__meta,
.claim-v2-muted {
  margin: 0;
  font-size: 12px;
  line-height: 1.5;
  color: var(--phy-color-text-secondary);
}

.claim-v2-bucket {
  display: grid;
  gap: var(--phy-space-4);
  margin-top: var(--phy-space-8);
  padding: var(--phy-space-8);
  border: 1px solid var(--phy-color-border-subtle);
  border-radius: var(--phy-radius-sm);
  background: var(--phy-color-bg-elevated);
}

.claim-v2-bucket.is-conflict {
  border-color: var(--el-color-danger);
}

.claim-v2-sublist {
  display: grid;
  gap: var(--phy-space-4);
  margin: 0;
  padding: 0;
  list-style: none;
}

.claim-v2-subitem {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--phy-space-8);
  font-size: 12.5px;
  line-height: 1.5;
}

.claim-v2-mono {
  font-family: var(--phy-font-mono);
  font-size: 12px;
}

.claim-v2-snippet {
  color: var(--phy-color-text-secondary);
}

.claim-v2-btn {
  padding: var(--phy-space-4) var(--phy-space-12);
  border: 1px solid var(--phy-color-border-control);
  border-radius: var(--phy-radius-sm);
  background: var(--phy-color-bg-elevated);
  color: var(--phy-color-action-text);
  font: inherit;
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
}

.claim-v2-btn.is-primary {
  background: var(--phy-color-brand-blue-soft);
  border-color: var(--phy-color-action-text);
}

.claim-v2-btn:focus-visible {
  outline: 2px solid var(--phy-color-focus);
  outline-offset: 2px;
}

.claim-v2-download-status {
  font-size: 12px;
  color: var(--phy-color-text-secondary);
}

.claim-v2-draft-approval {
  display: grid;
  gap: var(--phy-space-8);
  margin-bottom: var(--phy-space-12);
  padding: var(--phy-space-12);
  border: 1px solid var(--phy-color-border-control);
  border-radius: var(--phy-radius-md);
  background: var(--phy-color-fill-subtle);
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

.claim-evidence-relation.is-conflicts,
.claim-evidence-relation.is-contradicts {
  color: var(--el-color-danger);
  background: color-mix(
    in srgb,
    var(--el-color-danger) 12%,
    var(--phy-color-bg-elevated)
  );
  border-color: var(--el-color-danger);
}

.claim-evidence-relation.is-related,
.claim-evidence-relation.is-related_only {
  color: var(--phy-color-action-text);
  background: var(--phy-color-brand-blue-soft);
  border-color: var(--phy-color-action-text);
}

.claim-evidence-relation.is-unlocated,
.claim-evidence-relation.is-unsupported {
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
