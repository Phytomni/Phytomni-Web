import { describe, expect, it } from "vitest";
import {
  convertToTableData,
  decodeTableDataInput,
  decodeTableMessagePresentation,
  formatTableAsTSV,
  humanizeTableHeaderLabel,
  tablePresentationFromInput,
} from "@/views/chat/utils/format";

describe("humanizeTableHeaderLabel", () => {
  it.each([
    ["query_gene_id_t1", "Query gene ID"],
    ["query_protein_t1", "Query protein"],
    ["interact_gene_id_t1", "Interact gene ID"],
    ["interact_protein_t1", "Interact protein"],
    ["query_gene_id_t12", "Query gene ID"],
    ["gene_id", "Gene ID"],
    ["cds_length", "CDS length"],
    ["fpkm", "FPKM"],
    ["ids", "IDs"],
    ["Gene", "Gene"],
    ["Trait", "Trait"],
    ["Query Gene ID", "Query Gene ID"],
    ["CDS length (bp)", "CDS length (bp)"],
    ["  query_gene_id_t1  ", "Query gene ID"],
    ["", ""],
    ["_t1", "_t1"],
  ])("maps %j to %j", (input, expected) => {
    expect(humanizeTableHeaderLabel(input)).toBe(expected);
  });
});

describe("decodeTableDataInput title", () => {
  it("keeps a trimmed Bot title", () => {
    expect(
      decodeTableDataInput({
        title: "  Proteins interacting with Os04g0269100  ",
        headers: ["gene"],
        rows: [["g1"]],
      })
    ).toEqual({
      title: "Proteins interacting with Os04g0269100",
      headers: ["gene"],
      rows: [["g1"]],
    });
  });

  it("omits blank or non-string titles", () => {
    expect(
      decodeTableDataInput({ title: "  ", headers: ["gene"], rows: [] })
    ).toEqual({ headers: ["gene"], rows: [] });
    expect(
      decodeTableDataInput({ title: 12, headers: ["gene"], rows: [] })
    ).toEqual({ headers: ["gene"], rows: [] });
  });
});

describe("DataAgent collision-free table decoding & TSV copy", () => {
  it("disambiguates duplicate and colliding headers without overwriting earlier columns", () => {
    const table = tablePresentationFromInput(
      {
        headers: ["Gene ID", "Gene ID", "gene_id", "", "  "],
        rows: [
          ["Os01g0100100", "LOC_Os01g01010", "ALT-1", "empty-1", "empty-2"],
        ],
      },
      "raw"
    );

    expect(table.tableHeaders.map((h) => h.label)).toEqual([
      "Gene ID",
      "Gene ID",
      "gene_id",
      "",
      "  ",
    ]);
    expect(new Set(table.tableHeaders.map((h) => h.prop)).size).toBe(5);
    expect(table.tableHeaders.map((h) => table.content[0]?.[h.prop])).toEqual([
      "Os01g0100100",
      "LOC_Os01g01010",
      "ALT-1",
      "empty-1",
      "empty-2",
    ]);
  });

  it("preserves tableCaption, scalars, null->empty, and multiline cells in decodeTableMessagePresentation", () => {
    const raw = JSON.stringify({
      title: "  Rice growth genes  ",
      headers: ["Gene ID", "Gene ID", "Score", "Verified", "Notes"],
      rows: [["Os01g0100100", null, 0, false, 'line1\nline2\tquoted "x"']],
    });
    const decoded = decodeTableMessagePresentation(raw);
    expect(decoded).toBeDefined();
    expect(decoded?.tableCaption).toBe("Rice growth genes");
    expect(decoded?.tableHeaders.map((h) => h.label)).toEqual([
      "Gene ID",
      "Gene ID",
      "Score",
      "Verified",
      "Notes",
    ]);
    expect(
      decoded?.tableHeaders.map((h) => decoded.content[0]?.[h.prop])
    ).toEqual(["Os01g0100100", "", 0, false, 'line1\nline2\tquoted "x"']);
  });

  it("pads ragged/short rows safely in convertToTableData", () => {
    const rows = convertToTableData({
      headers: ["RAP-DB", "RGAP/MSU", "Note"],
      rows: [["Os01g0100100"], ["Os02g0100100", null, 42, "extra"]],
    });
    expect(rows).toEqual([
      { "rap-db": "Os01g0100100", "rgap/msu": "", note: "" },
      { "rap-db": "Os02g0100100", "rgap/msu": "", note: 42 },
    ]);
  });

  it("formats ordered table rows as RFC-4180 escaped TSV", () => {
    const headers = [
      { prop: "rap_db", label: "Gene ID" },
      { prop: "rap_db__1", label: "Gene ID" },
      { prop: "score", label: "Score" },
      { prop: "note", label: "Note" },
    ];
    const rows = [
      {
        rap_db: "Os01g0100100",
        rap_db__1: "",
        score: 0,
        note: 'line1\r\nline2\t"ok"',
      },
      {
        rap_db: "Os02g0200200",
        rap_db__1: "LOC_Os02g02020",
        score: false,
        note: "plain",
      },
    ];
    expect(formatTableAsTSV(headers, rows, '{"raw":true}')).toBe(
      [
        "Gene ID\tGene ID\tScore\tNote",
        'Os01g0100100\t\t0\t"line1\nline2\t""ok"""',
        "Os02g0200200\tLOC_Os02g02020\tfalse\tplain",
      ].join("\n")
    );
  });

  it("preserves both rice IDs across copy and history", () => {
    const raw = JSON.stringify({
      title: "Rice dual IDs",
      headers: ["Gene ID", "Gene ID", "Description"],
      rows: [
        ["Os01g0100100", "LOC_Os01g01010", "line1\nline2"],
        ["Os03g0100200", null, "missing RGAP"],
      ],
    });
    const decoded = decodeTableMessagePresentation(raw);
    expect(decoded).toBeDefined();
    expect(decoded?.tableCaption).toBe("Rice dual IDs");
    const tsv = formatTableAsTSV(
      decoded?.tableHeaders,
      decoded?.content,
      decoded?.original
    );
    expect(tsv).toBe(
      [
        "Gene ID\tGene ID\tDescription",
        'Os01g0100100\tLOC_Os01g01010\t"line1\nline2"',
        "Os03g0100200\t\tmissing RGAP",
      ].join("\n")
    );
  });

  it("preserves plain-text fallbackOriginal when content is not row records and avoids leaking empty-header JSON", () => {
    expect(
      formatTableAsTSV(
        [{ prop: "gene", label: "Gene" }],
        "Rendered table",
        "Gene\nOs01g"
      )
    ).toBe("Gene\nOs01g");

    expect(formatTableAsTSV([], [], '{"headers":[],"rows":[]}')).toBe("");
    expect(
      formatTableAsTSV(
        [{ prop: "gene", label: "Gene" }],
        "Rendered table",
        '{"headers":[],"rows":[]}'
      )
    ).toBe("");

    expect(
      formatTableAsTSV([{ prop: "gene", label: "Gene" }], [], undefined)
    ).toBe("Gene");
  });
});
