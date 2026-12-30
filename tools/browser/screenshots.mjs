// Takes the web UI pictures (docs/images/web-*.png, with a copy in
// dist/web-screenshots for CI to upload) from a throwaway demo on loopback:
// invented data for a small web shop, empty HOME and data dir, no ANY_*
// settings from outside, no login. ANY_DOCS_DENYLIST may name a file of words
// that must not be pictured, one per line.
import { chromium } from "playwright-core";
import { execFileSync, spawn } from "node:child_process";
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import net from "node:net";
import os from "node:os";
import path from "node:path";

const bin = process.env.SERVER_BIN;
if (!bin) throw new Error("SERVER_BIN is not set");
const root = path.resolve(import.meta.dirname, "../..");
const dist = path.join(root, "dist", "web-screenshots");
const docs = path.join(root, "docs", "images");
rmSync(dist, { recursive: true, force: true });

let deny = [];
if (process.env.ANY_DOCS_DENYLIST) {
  const list = readFileSync(path.resolve(root, process.env.ANY_DOCS_DENYLIST), "utf8");
  deny = list.split(/\r?\n/).filter((w) => w.trim() !== "").map((w) => w.toLowerCase());
  if (!deny.length) throw new Error("ANY_DOCS_DENYLIST is empty");
} else {
  console.log("screenshots: ANY_DOCS_DENYLIST not set, word check skipped");
}

const dir = mkdtempSync(path.join(os.tmpdir(), "any-sdd-shots-"));
const home = path.join(dir, "home");
mkdirSync(home);
const cfg = path.join(dir, "config.yaml");
writeFileSync(cfg, `data_dir: ${path.join(dir, "data")}\n`);
const env = { PATH: process.env.PATH, HOME: home, ANY_SDD_CONFIG: cfg };
const cli = (...args) => execFileSync(bin, args, { env, cwd: home, stdio: ["ignore", "ignore", "inherit"] });

const port = await new Promise((res, rej) => {
  const s = net.createServer();
  s.once("error", rej);
  s.listen(0, "127.0.0.1", () => { const { port } = s.address(); s.close(() => res(port)); });
});
const base = `http://127.0.0.1:${port}`;

async function post(route, body) {
  const res = await fetch(`${base}/api/v1/${route}`, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify(body) });
  if (!res.ok) throw new Error(`${route}: ${res.status} ${await res.text()}`);
  return res.json();
}

const plan = `# Checkout flow

A shopper pays for the cart on one page.

## Cart summary

Items, shipping cost and total, editable until the order is placed.

## Payment

Card payments through the payment provider of the shop. The page never stores card numbers.

## Order confirmation

A thank-you page with the order number, and one email.
`;

function seed() {
  const specs = [
    ["product-search", "Product search"],
    ["wishlist", "Wishlist"],
    ["order-emails", "Order emails"],
    ["gift-cards", "Gift cards"],
    ["checkout-flow", "Checkout flow"],
  ];
  for (const [name, title] of specs) cli("spec", "create", name, "--title", title);

  const planFile = path.join(dir, "plan.md");
  writeFileSync(planFile, plan);
  cli("outline", "import", "checkout-flow", "plan", "--file", planFile);
  cli("outline", "publish", "checkout-flow", "plan");

  cli("task", "create", "checkout-flow", "--title", "Build the checkout page"); // T-1
  cli("task", "create", "checkout-flow", "--title", "Show the cart summary", "--part-of", "T-1"); // T-2
  cli("task", "create", "checkout-flow", "--title", "Connect the payment provider", "--part-of", "T-1"); // T-3
  cli("task", "create", "checkout-flow", "--title", "Send the confirmation email"); // T-4
  cli("task", "create", "checkout-flow", "--title", "Sign the payment provider contract", "--kind", "blocker"); // T-5
  cli("edge", "add", "T-3", "depends_on", "T-5");
  cli("edge", "add", "T-4", "depends_on", "T-3");
  for (const name of ["order-emails", "gift-cards", "checkout-flow"]) cli("spec", "update", name, "--status", "review");
  for (const name of ["gift-cards", "checkout-flow"]) cli("approve", name, "--verdict", "approve", "--note", "scope is clear");
  cli("task", "update", "T-2", "--status", "in_progress");
  cli("task", "update", "T-2", "--status", "review");
  cli("task", "update", "T-2", "--status", "done");
  cli("task", "update", "T-3", "--status", "in_progress");
}

async function seedDecisions() {
  const ask = (question, options, recommended, under) =>
    post("decisions", { target: "order-emails", question, options, recommended, ...under });
  const first = await ask("Which emails does a shopper get?", ["Order confirmation only", "Confirmation and shipping notice"], 1);
  const when = await ask("When is the shipping notice sent?", ["When the label is printed", "When the carrier picks up"], 1, { parent: first.id, parent_option: first.option_ids[1] });
  await ask("Does the notice carry a tracking link?", ["Yes", "No"], 0, { parent: when.id, parent_option: when.option_ids[0] });
  await ask("Which sender address is used?", ["orders@example.com", "hello@example.com"], 0);
  await post(`decisions/${first.id}/decide`, { chosen: 1 });
}

// One large spec for the task graph picture, seeded after the other pictures
// are taken so they do not show it. Tasks are T-6 onwards: title, parent,
// dependencies and how far it got.
function seedRelaunch() {
  const tasks = [
    ["Product catalogue", 0, [], ""], // T-6
    ["Import the product data", 6, [], "done"],
    ["Build the product page", 6, [7], "done"],
    ["Add search and filters", 6, [8], "in_progress"],
    ["Cart and checkout", 0, [], ""], // T-10
    ["Sign the payment contract", 0, [], "done", "blocker"],
    ["Keep the cart between visits", 10, [], "done"],
    ["Connect the payment provider", 10, [11], "done"],
    ["Build the checkout page", 10, [12, 13], "in_progress"],
    ["Order fulfilment", 0, [], ""], // T-15
    ["Get the carrier API key", 0, [], "", "blocker"],
    ["Print shipping labels", 15, [16], ""],
    ["Send order emails", 15, [14], ""],
    ["Track parcels on the order page", 15, [17], ""],
    ["Launch", 0, [], ""], // T-20
    ["Load test the checkout", 20, [14], ""],
    ["Redirect the old addresses", 20, [8], "review"],
    ["Write the help pages", 20, [], "in_progress"],
    ["Switch the domain", 20, [21, 22], ""],
  ];
  cli("spec", "create", "shop-relaunch", "--title", "Relaunch the web shop");
  tasks.forEach(([title, parent, , , kind]) =>
    cli("task", "create", "shop-relaunch", "--title", title, ...(parent ? ["--part-of", `T-${parent}`] : []), ...(kind ? ["--kind", kind] : [])));
  tasks.forEach(([, , deps], i) => deps.forEach((d) => cli("edge", "add", `T-${i + 6}`, "depends_on", `T-${d}`)));
  cli("spec", "update", "shop-relaunch", "--status", "review");
  cli("approve", "shop-relaunch", "--verdict", "approve", "--note", "scope is clear");
  const steps = ["in_progress", "review", "done"];
  tasks.forEach(([, , , status], i) => steps.slice(0, steps.indexOf(status) + 1)
    .forEach((to) => cli("task", "update", `T-${i + 6}`, "--status", to)));
}

// name, route, and an element that shows the page has its content.
const shots = [
  ["board", "/", ".bcard"],
  ["spec-list", "/specs", "tbody tr"],
  ["spec", "/specs/checkout-flow", "h1"],
  ["card-editor", "/specs/checkout-flow/outline/plan/cards/3/edit", "textarea"], // card 3: Payment
  ["review", "/specs/order-emails/approvals", "[role=treeitem]"],
  ["graph", "/specs/checkout-flow/graph", "#graph canvas"],
  ["task", "/tasks/3", "h1"],
  ["history", "/history", "tbody tr"],
  ["task-graph", "/specs/shop-relaunch/graph", "#graph canvas"], // keep last: it seeds a spec of its own
];

// A PNG chunk other than these could carry metadata (text, time, EXIF).
function checkPicture(name, png) {
  if (png.length > 300_000) throw new Error(`${name} is ${png.length} bytes, over 300 kB`);
  for (let at = 8; at < png.length; at += 12 + png.readUInt32BE(at)) {
    const type = png.toString("latin1", at + 4, at + 8);
    if (!["IHDR", "PLTE", "IDAT", "IEND", "sRGB", "gAMA", "sBIT"].includes(type)) throw new Error(`${name} has a ${type} chunk`);
  }
}

let srv, browser;
try {
  seed();
  srv = spawn(bin, ["serve", "--listen", `127.0.0.1:${port}`], { env, cwd: home, stdio: ["ignore", "inherit", "inherit"] });
  for (let i = 0; ; i++) {
    if (srv.exitCode !== null || i === 100) throw new Error("server not ready");
    try { if ((await fetch(base + "/readyz")).ok) break; } catch { /* not yet */ }
    await new Promise((r) => setTimeout(r, 100));
  }
  await seedDecisions();
  browser = await chromium.launch({ env: { ...env, LANG: "C.UTF-8" } });
  const context = await browser.newContext({ viewport: { width: 1280, height: 800 }, deviceScaleFactor: 1, locale: "en-US", timezoneId: "UTC", reducedMotion: "reduce" });
  const page = await context.newPage();
  const pictures = [];
  for (const [name, route, ready] of shots) {
    if (name === "task-graph") {
      seedRelaunch();
      await page.setViewportSize({ width: 1440, height: 600 });
    }
    const res = await page.goto(new URL(route, base).href, { waitUntil: "networkidle" });
    if (!res.ok()) throw new Error(`${name}: ${route} answered ${res.status()}`);
    await page.locator(ready).first().waitFor();
    if (name === "task-graph") await page.click("#gfull");
    const text = await page.evaluate(() =>
      [document.title, document.body.textContent, ...[...document.querySelectorAll("input, textarea, select")].map((e) => e.value)].join("\n").toLowerCase());
    // The word stays out of the message: the log may be public.
    if (deny.some((w) => text.includes(w))) throw new Error(`a denied word is on ${name}`);
    const png = await page.screenshot({ animations: "disabled", caret: "hide" });
    checkPicture(name, png);
    pictures.push([name, png]);
  }
  // Write only when every picture passed.
  for (const out of [dist, docs]) {
    mkdirSync(out, { recursive: true });
    for (const [name, png] of pictures) writeFileSync(path.join(out, `web-${name}.png`), png);
  }
  console.log(`screenshots: ${pictures.length} pictures written to docs/images and dist/web-screenshots`);
} finally {
  if (browser) await browser.close();
  srv?.kill();
  rmSync(dir, { recursive: true, force: true });
}
