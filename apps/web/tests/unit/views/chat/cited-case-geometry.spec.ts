import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { runInNewContext } from "node:vm";
import { describe, expect, it } from "vitest";

function check(
  path = "/cases/review-agent",
  extraScroll = 0,
  nested = false,
  backtop?: DOMRect,
  blocked?: "report" | "ask"
) {
  const page = document.implementation.createHTMLDocument();
  page.body.innerHTML = `
    <div data-testid="chat-root" data-chat-state="populated">
      <span data-testid="chat-account-identity">Synthetic user</span>
      <main data-testid="chat-content-stack" style="overflow-y:auto">
        <div data-testid="chat-transcript" style="overflow-y:auto">
          <div class="cited-answer">
            <h3>Single-Cell RNA Sequencing</h3>
            <div class="citation-reference-row"><a href="#ref">View</a></div>
          </div>
        </div>
        <button data-testid="chat-demo-ask-button">Ask</button>
      </main>
    </div>`;
  const stack = page.querySelector("main");
  const transcript = page.querySelector('[data-testid="chat-transcript"]');
  const ask = page.querySelector("button");
  if (!stack || !transcript || !ask) throw new Error("Missing test layout");
  if (nested) {
    const answer = transcript.querySelector<HTMLElement>(".cited-answer");
    if (!answer) throw new Error("Missing answer");
    answer.style.overflowY = "auto";
    Object.defineProperties(answer, {
      clientHeight: { value: 500 },
      scrollHeight: { value: 700 },
    });
  }
  Object.defineProperties(stack, {
    clientHeight: { value: 800 },
    scrollHeight: { value: 800 + extraScroll },
  });
  Object.defineProperties(transcript, {
    clientHeight: { value: 700 },
    scrollHeight: { value: 1200 },
  });
  transcript.getBoundingClientRect = () => new DOMRect(0, 0, 400, 700);
  ask.getBoundingClientRect = () => new DOMRect(100, 720, 200, 48);
  page.elementFromPoint = (_x, y) => {
    if (y < 700) return blocked === "report" ? stack : transcript;
    return blocked === "ask" ? stack : ask;
  };
  if (backtop) {
    const control = page.createElement("div");
    control.className = "el-backtop";
    control.getBoundingClientRect = () => backtop;
    stack.append(control);
  }
  const script = readFileSync(
    resolve(__dirname, "../../../visual/chat/assert-cited-case.js"),
    "utf8"
  );
  return runInNewContext(script, {
    document: page,
    location: { pathname: path },
    window: { innerWidth: 400, innerHeight: 800 },
    getComputedStyle: (el: HTMLElement) => el.style,
  }) as unknown;
}

describe("authenticated cited case checks", () => {
  it.each(["report", "ask"] as const)(
    "rejects an overlay that intercepts input over the %s",
    (target) => {
      expect(() => check(undefined, 0, false, undefined, target)).toThrow(
        /obstructed/
      );
    }
  );

  it("rejects a back-to-top control covering the report or the Ask action", () => {
    for (const rect of [
      new DOMRect(320, 680, 40, 40),
      new DOMRect(290, 720, 40, 40),
    ]) {
      expect(() => check(undefined, 0, false, rect)).toThrow(/back-to-top/);
    }
  });

  it("allows a visible control outside both the report and the Ask action", () => {
    expect(
      check(undefined, 0, false, new DOMRect(320, 724, 40, 40))
    ).toMatchObject({ pass: true });
  });

  it("accepts a bounded transcript with the matching case", () => {
    expect(check()).toMatchObject({ pass: true, references: 1 });
  });
  it("rejects an unrelated route or another case's answer", () => {
    expect(() => check("/login")).toThrow(/case path/);
    expect(() => check("/cases/brief-gene-agent")).toThrow(/case content/);
  });
  it("rejects a second scrolling container", () => {
    expect(() => check(undefined, 34)).toThrow(/outer scroll/);
  });
  it("rejects an independently scrolling answer inside the transcript", () => {
    expect(() => check(undefined, 0, true)).toThrow(/nested scroll/);
  });
});
