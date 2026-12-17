export interface DigitalDesignConfirmationAttachment {
  assetId: string;
  name: string;
}

export interface DigitalDesignConfirmationInput {
  question: string;
  geneId: string;
  speciesCode: string;
  attachments: ReadonlyArray<DigitalDesignConfirmationAttachment>;
}

export interface DigitalDesignConfirmationSnapshot {
  question: string;
  geneId: string;
  speciesCode: string;
  attachmentAssetIds: string[];
  attachmentNames: string[];
  fingerprint: string;
}

function normalizeConfirmationInput(input: DigitalDesignConfirmationInput) {
  const question = input.question.trim();
  const geneId = input.geneId.trim();
  const speciesCode = input.speciesCode.trim().toLowerCase();
  const attachmentAssetIds: string[] = [];
  const attachmentNames: string[] = [];
  for (const item of input.attachments) {
    const assetId = item.assetId.trim();
    if (!assetId) continue;
    attachmentAssetIds.push(assetId);
    const name = item.name.trim();
    if (name) {
      attachmentNames.push(name);
    }
  }
  return {
    question,
    geneId,
    speciesCode,
    attachmentAssetIds,
    attachmentNames,
  };
}

export function digitalDesignInputFingerprint(
  input: DigitalDesignConfirmationInput
): string {
  const normalized = normalizeConfirmationInput(input);
  return JSON.stringify([
    normalized.question,
    normalized.geneId,
    normalized.speciesCode,
    normalized.attachmentAssetIds,
  ]);
}

export function buildDigitalDesignConfirmationSnapshot(
  input: DigitalDesignConfirmationInput
): DigitalDesignConfirmationSnapshot {
  const normalized = normalizeConfirmationInput(input);
  return {
    ...normalized,
    fingerprint: JSON.stringify([
      normalized.question,
      normalized.geneId,
      normalized.speciesCode,
      normalized.attachmentAssetIds,
    ]),
  };
}

export function confirmationMatchesFingerprint(
  snapshot: DigitalDesignConfirmationSnapshot | null,
  fingerprint: string
): boolean {
  return snapshot !== null && snapshot.fingerprint === fingerprint;
}

function escapeRegExp(value: string): string {
  return value.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}

function containsWholeToken(text: string, token: string): boolean {
  if (!token) return false;
  const pattern = new RegExp(
    `(?:^|[^A-Za-z0-9_-])${escapeRegExp(token)}(?:$|[^A-Za-z0-9_-])`,
    "iu"
  );
  return pattern.test(text);
}

export function buildConsultationDraft(input: {
  question: string;
  geneId: string;
  speciesCode: string;
}): string {
  const question = input.question.trim();
  if (!question) return "";
  const geneId = input.geneId.trim();
  const speciesCode = input.speciesCode.trim().toLowerCase();
  const missingContext: string[] = [];
  if (geneId && !containsWholeToken(question, geneId)) {
    missingContext.push(geneId);
  }
  if (speciesCode && !containsWholeToken(question, speciesCode)) {
    missingContext.push(speciesCode);
  }
  if (missingContext.length === 0) {
    return question;
  }
  return `${question} (${missingContext.join(", ")})`;
}
