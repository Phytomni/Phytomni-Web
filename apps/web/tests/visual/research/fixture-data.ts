export {
  DEEP_GENOME_CASE_MARKDOWN as REAL_DEEP_GENOME_MARKDOWN,
  DEEP_GENOME_CASE_REFERENCES as REAL_DEEP_GENOME_REFERENCES,
  DEEP_GENOME_CASE_RESOURCES as REAL_DEEP_GENOME_RESOURCES,
} from "@/views/deep-genome-agent/deep-genome-case";

import authorizedFigureUrl from "./fixtures/authorized-figure.svg?url&no-inline";
import authorizedStructureUrl from "./fixtures/authorized-structure.cif?url";
import type { AuthorizedScientificResource } from "@/utils/scientific-markdown/types";
import scientificSource from "../../../../server/common/document_format/testdata/scientific-formatting-contract.json";
import scientificReferences from "../../fixtures/scientific-formatting-contract.generated.json";
import { decodeCitationDocuments } from "@/views/chat/utils/format";

export const SCIENTIFIC_FORMATTING_MARKDOWN = scientificSource.content;
export const SCIENTIFIC_FORMATTING_REFERENCES =
  decodeCitationDocuments(scientificReferences) ?? [];

export const CONTRACT_DEEP_GENOME_MARKDOWN = [
  "# Scientific rendering contract",
  "",
  "## Evidence table",
  "",
  "| Feature | Value |",
  "| --- | ---: |",
  String.raw`| Escaped pipe | alpha \| beta |`,
  "| Math | $x^2$ |",
  "",
  "$$E = mc^2$$",
  "",
  "$$",
  String.raw`\sum_{i=1}^{n} \frac{x_i^2}{n}`,
  "$$",
  "",
  "Citation [1-2].",
  "",
  "<sup>1</sup> <sup>[1-2]</sup>",
  "",
  '<img src="/private/report.png" onerror="window.__scientificMarkdownHostileImageExecuted = true">',
  "",
  "![Authorized figure](figures/authorized-figure.svg)",
  "",
  "![Authorized structure](structures/authorized-structure.cif)",
  "",
  "![Missing result](.out/missing-result.png)",
].join("\n");

export const CONTRACT_DEEP_GENOME_RESOURCES: readonly AuthorizedScientificResource[] =
  [
    {
      id: "contract-figure",
      name: "Authorized figure",
      kind: "image",
      markdownHref: "figures/authorized-figure.svg",
      displayUrl: authorizedFigureUrl,
    },
    {
      id: "contract-structure",
      name: "Authorized structure",
      kind: "cif",
      markdownHref: "structures/authorized-structure.cif",
      displayUrl: authorizedStructureUrl,
    },
  ];
