// Run after redact-identity.js. Never return account, URL or report text.
(() => {
  const expected = new Map([
    ["/cases/review-agent", "Single-Cell RNA Sequencing"],
    ["/cases/brief-gene-agent", "Brief Gene Analysis of Os01g0177400"],
  ]).get(location.pathname);
  if (!expected) throw new Error("unexpected cited case path");

  const root = document.querySelector(
    '[data-testid="chat-root"][data-chat-state="populated"]'
  );
  const identity = document.querySelector(
    '[data-testid="chat-account-identity"]'
  );
  if (!root || identity?.textContent !== "Synthetic user")
    throw new Error("missing redacted chat");
  const transcript = root.querySelector(
    '[data-testid="chat-content-stack"] [data-testid="chat-transcript"]'
  );
  const answer = transcript?.querySelector(".cited-answer");
  const references = answer?.querySelectorAll(".citation-reference-row").length;
  if (
    !answer?.querySelector("h1,h2,h3,h4")?.textContent?.includes(expected) ||
    !references ||
    !answer.querySelector(".citation-reference-row a")
  )
    throw new Error("unexpected case content");

  if (
    !["auto", "scroll"].includes(getComputedStyle(transcript).overflowY) ||
    transcript.clientHeight <= 0 ||
    transcript.scrollHeight <= transcript.clientHeight ||
    transcript.scrollWidth > transcript.clientWidth + 1
  )
    throw new Error("invalid case transcript scroll area");
  for (const el of transcript.querySelectorAll("*")) {
    if (
      el.scrollHeight > el.clientHeight + 1 &&
      ["auto", "scroll"].includes(getComputedStyle(el).overflowY)
    )
      throw new Error("unexpected nested scroll");
  }
  for (let el = transcript.parentElement; el; el = el.parentElement) {
    if (
      el.scrollHeight > el.clientHeight + 1 &&
      (el === document.scrollingElement ||
        ["auto", "scroll"].includes(getComputedStyle(el).overflowY))
    )
      throw new Error("unexpected outer scroll");
  }
  if (document.documentElement.scrollWidth > window.innerWidth + 1)
    throw new Error("case page overflows horizontally");

  const button = root.querySelector('[data-testid="chat-demo-ask-button"]');
  const rect = button?.getBoundingClientRect();
  if (
    !rect ||
    rect.height <= 0 ||
    rect.top < transcript.getBoundingClientRect().bottom - 1 ||
    rect.bottom > window.innerHeight + 1
  )
    throw new Error("case action outside its reserved space");
  for (const target of [transcript, button]) {
    const box = target.getBoundingClientRect();
    const hit = document.elementFromPoint(
      box.left + box.width / 2,
      box.top + box.height / 2
    );
    if (!target.contains(hit)) throw new Error("case interaction obstructed");
  }
  const backtop = root.querySelector(".el-backtop")?.getBoundingClientRect();
  if (backtop) {
    const overlaps = (box) =>
      backtop.left < box.right &&
      backtop.right > box.left &&
      backtop.top < box.bottom &&
      backtop.bottom > box.top;
    if (
      backtop.width <= 0 ||
      backtop.height <= 0 ||
      backtop.left < 0 ||
      backtop.right > window.innerWidth ||
      backtop.top < 0 ||
      backtop.bottom > window.innerHeight ||
      overlaps(transcript.getBoundingClientRect()) ||
      overlaps(rect)
    )
      throw new Error("case back-to-top control outside its reserved space");
  }
  return { pass: true, references };
})();
