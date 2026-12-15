import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { runInNewContext } from "node:vm";
import { describe, expect, it } from "vitest";

function setup() {
  const page = document.implementation.createHTMLDocument();
  page.body.innerHTML = `
    <div class="chat-history"></div>
    <div data-testid="chat-content-stack">
      <div data-testid="chat-transcript">
        <div class="cited-answer"><table></table><table></table></div>
      </div>
    </div>`;
  const history = page.querySelector<HTMLElement>(".chat-history");
  const stack = page.querySelector<HTMLElement>(
    "[data-testid=chat-content-stack]"
  );
  const body = page.querySelector<HTMLElement>("[data-testid=chat-transcript]");
  const table = page.querySelector("table:last-child");
  if (!history || !stack || !body || !table) throw new Error("Missing layout");
  Object.defineProperties(table, {
    clientWidth: { value: 200 },
    scrollWidth: { value: 420 },
  });
  const probe = runInNewContext(
    readFileSync(
      resolve(__dirname, "../../../visual/report-scroll.js"),
      "utf8"
    ),
    { document: page, window: {} }
  ) as (owner: string) => () => unknown;
  return { probe, history, body, table, stack };
}

describe("report scroll isolation", () => {
  it("checks the overflowing table even if the first table fits", () => {
    const { probe, table, body } = setup();
    body.scrollTop = 400;
    const finish = probe("table");
    table.scrollLeft = 80;
    expect(finish()).toMatchObject({ before: 0, after: 80 });
  });

  it("rejects a sidebar gesture that moves the report as well", () => {
    const { probe, history, body } = setup();
    const finish = probe("history");
    history.scrollTop = 80;
    body.scrollTop = 10;
    expect(finish).toThrow(/also moved/);
  });

  it("rejects parent movement even if the report scrolls", () => {
    const { probe, body, stack } = setup();
    const finish = probe("report");
    body.scrollTop = 120;
    stack.scrollTop = 4;
    expect(finish).toThrow(/also moved/);
  });

  it("does not count an ignored gesture as a pass", () => {
    const { probe } = setup();
    expect(probe("report")).toThrow(/did not move/);
  });

  it("requires the same scroll containers throughout the gesture", () => {
    const { probe, table, body } = setup();
    const finish = probe("report");
    table.remove();
    body.scrollTop = 100;
    expect(finish).toThrow(/replaced/);
    expect(() => probe("table")).toThrow(/missing scroll target/);
  });
});
