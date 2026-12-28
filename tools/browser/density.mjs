import { chromium } from "playwright-core";
import { execFileSync, spawn } from "node:child_process";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import net from "node:net";
import os from "node:os";
import path from "node:path";

const bin = process.env.SERVER_BIN;
if (!bin) throw new Error("SERVER_BIN is not set");

const freePort = () => new Promise((res, rej) => {
  const s = net.createServer();
  s.once("error", rej);
  s.listen(0, "127.0.0.1", () => { const { port } = s.address(); s.close(() => res(port)); });
});

const dir = mkdtempSync(path.join(os.tmpdir(), "any-sdd-density-"));
const cfg = path.join(dir, "config.yaml");
writeFileSync(cfg, `data_dir: ${path.join(dir, "data")}\n`);
const env = { ...process.env, ANY_SDD_CONFIG: cfg };
const cli = (args, input) => execFileSync(bin, args, { env, input, stdio: ["pipe", "pipe", "inherit"] });

const spec = "density-demo";
cli(["spec", "create", spec, "--title", "Density demo with a title long enough to wrap on a phone screen"]);
for (const title of ["First task of the demo", "Second task with a longer title that has to wrap", "Third task"]) {
  cli(["task", "create", spec, "--title", title]);
}
const bodyFile = path.join(dir, "plan.md");
writeFileSync(bodyFile, "# Plan\n\nIntro.\n\n## First card\n\nSome text of the first card.\n\n```mermaid\nflowchart TD\n  A-->B\n```\n\n## Second card\n\nSome text of the second card.\n\n```mermaid\nflowchart TD\n  A-->\n```\n\n### Nested card\n\nNested text.\n");
cli(["doc", "put", spec, "plan", "--file", bodyFile]);
writeFileSync(bodyFile, readFileSync(bodyFile, "utf8") + "\nTail of version two.\n");
cli(["doc", "put", spec, "plan", "--file", bodyFile]);

const port = await freePort();
const base = `http://127.0.0.1:${port}`;
const srv = spawn(bin, ["serve", "--listen", `127.0.0.1:${port}`], { env, stdio: ["ignore", "inherit", "inherit"] });
const stop = () => { srv.kill(); rmSync(dir, { recursive: true, force: true }); };

async function ready() {
  for (let i = 0; i < 100; i++) {
    try { if ((await fetch(base + "/readyz")).ok) return; } catch { /* not yet */ }
    await new Promise((r) => setTimeout(r, 100));
  }
  throw new Error("server not ready");
}


// A decision tree seven levels deep, each follow-up under option 1 of the one above (so all but the root are locked), with a long unbreakable word.
async function addDecision(body) {
  const res = await fetch(base + "/api/v1/decisions", { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify({ target: spec, ...body }) });
  if (!res.ok) throw new Error(`decision add: ${res.status} ${await res.text()}`);
  return res.json();
}
async function seedDecisions() {
  let d = await addDecision({ question: "Root question with Supercalifragilisticexpialidocious_and_more_long_unbreakable_text_to_check_wrapping?", options: ["first option", "second option"] });
  for (let level = 2; level <= 7; level++) {
    d = await addDecision({ question: `Follow-up question on level ${level}?`, options: ["yes", "no"], parent: d.id, parent_option: 1 });
  }
}
async function api(method, p, body) {
  const res = await fetch(base + "/api/v1" + p, { method, headers: { "content-type": "application/json" }, body: JSON.stringify(body) });
  if (!res.ok) throw new Error(`${method} ${p}: ${res.status} ${await res.text()}`);
  return res.json();
}

// Dragging a card shows what it needs and what needs it; a drop against a
// dependency leaves the board as it is, flashes the card in the way and says why.
async function dependencyDrag() {
  const ref = {};
  for (const name of ["dep-base", "dep-user", "dep-ready"]) ref[name] = "S-" + (await api("POST", "/specs", { name, title: name })).id;
  await api("PATCH", "/specs/dep-ready", { status: "review" });
  await api("POST", "/specs/dep-ready/approvals", { verdict: "approve" });
  for (const name of ["dep-user", "dep-ready"]) await api("POST", "/edges", { from: ref[name], relation: "depends_on", to: ref["dep-base"] });
  const sel = (name) => `.bcard[data-spec="${name}"]`;
  const want = (what, got, exp) => { if (JSON.stringify(got) !== JSON.stringify(exp)) failures.push(`dependency drag, ${what}: got ${JSON.stringify(got)}, want ${JSON.stringify(exp)}`); };
  const below = `${ref["dep-user"]} depends on ${ref["dep-base"]}, so it stays below it`;
  for (const theme of ["standard", "epaper"]) {
    for (const kind of ["mouse", "touch"]) {
      const ctx = await browser.newContext({ viewport: { width: 1280, height: 800 } });
      const page = await ctx.newPage();
      const posts = [];
      page.on("request", (r) => r.method() === "POST" && posts.push(r.url()));
      await page.goto(`${base}/?theme=${theme}`, { waitUntil: "networkidle" });
      const look = (name) => page.locator(sel(name)).evaluate((c) => {
        const s = getComputedStyle(c);
        return [s.outlineStyle, getComputedStyle(c, "::after").content, c.classList.contains("flash")];
      });
      const pointer = (type, x, y) => page.evaluate(([type, x, y]) => {
        document.elementFromPoint(x, y).dispatchEvent(new PointerEvent(type, { pointerId: 7, pointerType: "touch", clientX: x, clientY: y, bubbles: true, cancelable: true }));
      }, [type, x, y]);
      // drags card name to the point at part (0 to 1) of the height of target, runs held, drops
      const drag = async (name, target, part, held) => {
        const from = await page.locator(sel(name)).boundingBox();
        const to = await page.locator(target).boundingBox();
        const [x0, y0, x1, y1] = [from.x + from.width - 8, from.y + from.height - 5, to.x + to.width / 2, to.y + to.height * part];
        if (kind === "mouse") {
          await page.mouse.move(x0, y0);
          await page.mouse.down();
          await page.mouse.move(x1, y1, { steps: 8 });
          await held();
          await page.mouse.up();
        } else {
          await pointer("pointerdown", x0, y0);
          await page.waitForSelector(".bcard.lifted");
          await pointer("pointermove", x1, y1);
          await held();
          await pointer("pointerup", x1, y1);
        }
      };
      const flashing = () => page.locator(".bcard.flash").evaluateAll((cs) => cs.map((c) => c.dataset.spec));
      const refused = async (what, line, card) => {
        want(`${what} flashes`, await flashing(), [card]);
        want(`${what} says why`, await page.locator(".bnote").textContent(), line);
        await page.waitForTimeout(1700);
        want(`${what} leaves no mark`, await page.locator(".bcard.flash, .bcard.needs, .bcard.needed-by").count(), 0);
        want(`${what} sends nothing`, posts, []);
      };
      const at = `${theme} ${kind}`;
      await drag("dep-user", sel("dep-base"), 0.2, async () => want(`${at} needs`, await look("dep-base"), ["solid", '"needs"', false]));
      await refused(`${at} up`, below, "dep-base");
      // a second refusal restarts the flash: it outlives the first one's 1.5 s
      await drag("dep-user", sel("dep-base"), 0.2, async () => {});
      await page.waitForTimeout(1000);
      await drag("dep-user", sel("dep-base"), 0.2, async () => {});
      await page.waitForTimeout(800);
      await refused(`${at} again`, below, "dep-base");
      await drag("dep-base", sel("dep-user"), 0.8, async () => want(`${at} needed by`, await look("dep-user"), ["dashed", '"needed by"', false]));
      await refused(`${at} down`, below, "dep-user");
      await drag("dep-ready", '.col[data-status="in_progress"]', 0.5, async () => {});
      await refused(`${at} start`, `${ref["dep-ready"]} depends on ${ref["dep-base"]}, which is not finished`, "dep-base");
      const moved = page.waitForEvent("load", { timeout: 5000 });
      await drag("dep-base", sel(spec), 0.2, async () => {});
      await moved.catch(() => failures.push(`dependency drag, ${at}: an allowed drop did not move the card`));
      want(`${at} allowed drop`, await page.locator('.col[data-status="draft"] .bcard').evaluateAll((cs) => cs.map((c) => c.dataset.spec)), ["dep-base", spec, "dep-user"]);
      await api("POST", `/specs/${spec}/move`, { relative_to: "dep-base", position: "before" });
      await ctx.close();
    }
  }
}
const pages = ["/", "/specs", "/tasks", "/history", `/specs/${spec}`, `/specs/${spec}/outline/plan`, `/specs/${spec}/outline/plan/doc`, `/specs/${spec}/graph`, `/specs/${spec}/approvals`, `/specs/${spec}/decisions/step`];
const viewports = [[360, 800], [768, 1024], [1280, 800]];
const maxRow = 72;
const minInput = 16;

const failures = [];
let browser;
try {
  await ready();
  await seedDecisions();
  browser = await chromium.launch();
  for (const [width, height] of viewports) {
    const ctx = await browser.newContext({ viewport: { width, height } });
    for (const p of pages) {
      const what = `${p} at ${width}`;
      const page = await ctx.newPage();
      const errors = [];
      page.on("console", (m) => m.type() === "error" && errors.push(m.text()));
      page.on("pageerror", (e) => errors.push(String(e)));
      await page.addInitScript(() => {
        window.__v = [];
        document.addEventListener("securitypolicyviolation", (e) => window.__v.push(e.violatedDirective + " " + e.blockedURI), true);
      });
      await page.goto(base + p, { waitUntil: "networkidle" });
      if (p.endsWith("/graph")) await page.locator("details.mermaid-src > summary").click();
      const diagrams = async (w) => {
        try { await page.waitForSelector("figure.mermaid svg", { timeout: 15000 }); } catch { /* counted below */ }
        const svgs = await page.locator("figure.mermaid svg").count();
        const left = await page.locator("pre > code.language-mermaid").count();
        if (svgs !== 1) failures.push(`${w}: ${svgs} diagrams, want 1`);
        if (p.includes("/outline/plan") && left !== 1) failures.push(`${w}: ${left} undrawn mermaid fences, want 1`);
      };
      if (p.includes("/outline/plan") || p.endsWith("/graph")) await diagrams(what);
      if (p.endsWith("/outline/plan/doc")) {
        await page.selectOption("select[name=version]", "1");
        await page.waitForURL(/version=1/);
        await diagrams(what + " after the version picker");
      }
      const m = await page.evaluate((minInput) => {
        const de = document.documentElement;
        const tr = document.querySelector("tbody tr") || document.querySelector("tr");
        const inputs = [...document.querySelectorAll("input:not([type=hidden],[type=checkbox],[type=radio],[type=submit],[type=button]), select")]
          .filter((el) => el.offsetParent !== null)
          .map((el) => parseFloat(getComputedStyle(el).fontSize));
        return {
          overflow: de.scrollWidth - de.clientWidth,
          row: tr ? tr.getBoundingClientRect().height : 0,
          smallest: inputs.length ? Math.min(...inputs) : minInput,
          violations: window.__v,
        };
      }, minInput);
      if (m.overflow > 0) failures.push(`${what}: horizontal overflow of ${m.overflow}px`);
      if (m.row > maxRow) failures.push(`${what}: first row is ${m.row}px, over ${maxRow}px`);
      if (width === 360 && m.smallest < minInput) failures.push(`${what}: input font size ${m.smallest}px, under ${minInput}px`);
      if (m.violations.length) failures.push(`${what}: CSP violations ${JSON.stringify(m.violations)}`);
      if (errors.length) failures.push(`${what}: console errors ${JSON.stringify(errors)}`);
      await page.close();
    }
    await ctx.close();
  }
  const fctx = await browser.newContext({ viewport: { width: 1280, height: 800 } });
  const fp = await fctx.newPage();
  await fp.goto(base + `/specs/${spec}/graph`, { waitUntil: "networkidle" });
  await fp.waitForSelector("#graph canvas");
  const gsize = () => fp.evaluate(() => {
    const r = document.getElementById("graph").getBoundingClientRect();
    return { w: r.width, h: r.height, vw: window.innerWidth, vh: window.innerHeight };
  });
  const toggle = fp.getByRole("button", { name: "Fullscreen" });
  await toggle.click();
  const on = await gsize();
  if ((await toggle.getAttribute("aria-pressed")) !== "true") failures.push("graph fullscreen: aria-pressed is not true after the click");
  if (!(await fp.locator("#gwrap.is-full").count())) failures.push("graph fullscreen: #gwrap lacks is-full");
  if (on.w !== on.vw || on.h < on.vh * 0.7) failures.push(`graph fullscreen: #graph is ${on.w}x${on.h} in a ${on.vw}x${on.vh} viewport`);
  await fp.keyboard.press("Escape");
  const off = await gsize();
  if ((await toggle.getAttribute("aria-pressed")) !== "false") failures.push("graph fullscreen: aria-pressed is not false after Escape");
  if (off.h >= off.vh) failures.push(`graph fullscreen: #graph is ${off.h}px after leaving, want under ${off.vh}px`);
  await fctx.close();
  const tctx = await browser.newContext({ viewport: { width: 1280, height: 800 } });
  const tp = await tctx.newPage();
  await tp.goto(base + `/specs/${spec}/approvals`, { waitUntil: "networkidle" });
  const level = () => tp.evaluate(() => document.activeElement.getAttribute("aria-level"));
  await tp.locator("[role=treeitem]").first().focus();
  await tp.keyboard.press("ArrowRight");
  if ((await level()) !== "2") failures.push(`tree: ArrowRight on an expanded item did not move to the first child (level ${await level()})`);
  // Left on an expanded item collapses it first, then moves to the parent (APG treeview)
  // (the seeded level-2 item always has a child)
  await tp.keyboard.press("ArrowLeft");
  const collapsed = await tp.evaluate(() => [document.activeElement.getAttribute("aria-level"), document.activeElement.getAttribute("aria-expanded")].join(" "));
  if (collapsed !== "2 false") failures.push(`tree: ArrowLeft on an expanded item did not collapse it in place (level, expanded: ${collapsed})`);
  await tp.keyboard.press("ArrowLeft");
  if ((await level()) !== "1") failures.push("tree: ArrowLeft did not move to the parent");
  await tp.keyboard.press("Enter");
  if ((await tp.locator("[role=treeitem]").first().getAttribute("aria-expanded")) !== "false") failures.push("tree: Enter did not collapse");
  await tp.keyboard.press("End");
  if ((await tp.locator("[role=treeitem][tabindex='0']").count()) !== 1) failures.push("tree: roving tabindex is not on exactly one item");
  await tctx.close();
  const ctx = await browser.newContext({ viewport: { width: 1280, height: 800 } });
  const page = await ctx.newPage();
  await page.goto(base + "/?theme=epaper", { waitUntil: "networkidle" });
  const epaper = () => page.evaluate(() => {
    const cs = getComputedStyle(document.body);
    return {
      contrast: document.documentElement.dataset.contrast,
      color: cs.color,
      background: cs.backgroundColor,
      transition: getComputedStyle(document.querySelector("button, a")).transitionDuration,
    };
  });
  const want = { contrast: "epaper", color: "rgb(0, 0, 0)", background: "rgb(255, 255, 255)", transition: "0s" };
  for (const step of ["?theme=epaper", "without the parameter"]) {
    if (step !== "?theme=epaper") await page.goto(base + "/", { waitUntil: "networkidle" });
    const got = await epaper();
    if (JSON.stringify(got) !== JSON.stringify(want)) failures.push(`e-paper ${step}: got ${JSON.stringify(got)}, want ${JSON.stringify(want)}`);
  }
  // decision views on e-paper, desktop and phone: no visible text under 16px (S-88)
  const phone = await browser.newContext({ viewport: { width: 360, height: 800 } });
  const pp = await phone.newPage();
  await pp.goto(base + "/?theme=epaper", { waitUntil: "networkidle" });
  for (const [width, pg] of [[1280, page], [360, pp]]) {
    for (const path of [`/specs/${spec}/approvals`, `/specs/${spec}/decisions/step`]) {
      await pg.goto(base + path, { waitUntil: "networkidle" });
      const small = await pg.evaluate(() => {
        const out = [];
        for (const el of document.querySelectorAll(".dtree *, .decision *, .decision, .stepcrumbs *, .lockedlist *, .steptop *, .dcount, .dretired *, .stepin *, .dempty")) {
          const own = Array.from(el.childNodes).some((n) => n.nodeType === Node.TEXT_NODE && n.textContent.trim() !== "");
          if (own && el.getClientRects().length > 0 && parseFloat(getComputedStyle(el).fontSize) < 16) out.push(`${el.tagName.toLowerCase()}.${el.className} ${getComputedStyle(el).fontSize}`);
        }
        return out.slice(0, 5);
      });
      if (small.length) failures.push(`e-paper ${path} at ${width}: text under 16px: ${small.join(", ")}`);
    }
  }
  await phone.close();
  await ctx.close();
  const more = await browser.newContext({ viewport: { width: 1280, height: 800 }, contrast: "more" });
  const mp = await more.newPage();
  await mp.goto(base + "/", { waitUntil: "networkidle" });
  const border = await mp.evaluate(() => getComputedStyle(document.querySelector(".col")).borderTopWidth);
  if (border !== "2px") failures.push(`prefers-contrast: more: .col border is ${border}, want 2px`);
  await more.close();
  // the red "!" (the demo spec has an open question): a 44px target that never drags its card and opens the question
  const mctx = await browser.newContext({ viewport: { width: 1280, height: 800 } });
  const bp = await mctx.newPage();
  await bp.goto(base + "/", { waitUntil: "networkidle" });
  const mark = bp.locator(".bcard .qmark");
  const box = await mark.boundingBox();
  if (box.width < 44 || box.height < 44) failures.push(`mark: tap target is ${box.width}x${box.height}, under 44px`);
  await bp.evaluate(() => document.addEventListener("dragstart", (e) => { window.__dragged = !e.defaultPrevented; }));
  await mark.hover();
  await bp.mouse.down();
  await bp.mouse.move(box.x + 300, box.y, { steps: 5 });
  await bp.mouse.up();
  if (await bp.evaluate(() => window.__dragged)) failures.push("mark: dragging it drags the card");
  const view = () => bp.evaluate(() => [document.querySelector("details.col").open, document.querySelector(".board").scrollLeft].join(" "));
  await bp.evaluate(() => {
    document.querySelector("details.col").open = true;
    document.querySelector(".board").scrollLeft = 100;
  });
  const before = await view();
  const reloaded = bp.waitForEvent("load", { timeout: 5000 });
  await bp.evaluate(() => document.dispatchEvent(new Event("visibilitychange")));
  await reloaded.catch(() => failures.push("board: no reload when the tab becomes visible"));
  if ((await view()) !== before) failures.push(`board: the reload changed the view from ${before} to ${await view()}`);
  await mark.click();
  await bp.waitForURL(/approvals#decision-\d+$/);
  if (!(await bp.evaluate(() => document.querySelector(".decision:target")))) failures.push("mark: no decision is targeted");
  await mctx.close();
  await dependencyDrag();
} finally {
  if (browser) await browser.close();
  stop();
}

for (const f of failures) console.log("FAIL | " + f);
console.log(`${pages.length * viewports.length} page views and the e-paper case, ${failures.length} failures`);
process.exit(failures.length ? 1 : 0);
