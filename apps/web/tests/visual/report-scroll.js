// Run after the page's content and identity checks. Take the baseline only
// after positioning the target; invoke the returned check after one gesture.
window.beginReportScrollCheck = (owner) => {
  const report = document.querySelector(
    '[data-scroll-root="agent-demo"], [data-testid="chat-transcript"]'
  );
  if (!report) throw new Error("missing report");
  const history = document.querySelector(".chat-history");
  const tables = [...report.querySelectorAll(".cited-answer table")];
  const table = tables.find((el) => el.scrollWidth > el.clientWidth + 1);
  const target = { report, history, table }[owner];
  if (!target) throw new Error("missing scroll target");
  const axis = owner === "table" ? "scrollLeft" : "scrollTop";
  const before = target[axis];
  const positions = new Map();
  for (let el of [report, history, ...tables]) {
    for (; el && !positions.has(el); el = el.parentElement) {
      positions.set(el, { scrollTop: el.scrollTop, scrollLeft: el.scrollLeft });
    }
  }
  return () => {
    const after = target[axis];
    if (Math.abs(after - before) < 1) throw new Error("target did not move");
    for (const [el, start] of positions) {
      if (!el.isConnected) throw new Error("scroll container replaced");
      for (const key of ["scrollTop", "scrollLeft"]) {
        if (el === target && key === axis) continue;
        if (el[key] !== start[key]) throw new Error("another axis also moved");
      }
    }
    return { owner, before, after };
  };
};
