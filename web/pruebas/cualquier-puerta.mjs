// Abre todas las pantallas de la página que enseña una puerta, en un navegador de verdad, y apunta cada petición que hace.
//   node pruebas/cualquier-puerta.mjs URL      escribe un JSON. Lo usa pruebas/version_sin_nosotros.py
import { createRequire } from "node:module";

const { chromium } = createRequire(import.meta.url)("playwright");
const PAGINAS = ["preguntar", "ayudar", "estado", "moneda", "mas", "como", "empresas", "comprobar", "privacidad", "aviso", "condiciones"];
const nav = await chromium.launch();
const c = await nav.newContext({ viewport: { width: 1280, height: 860 }, locale: "es-ES", userAgent: "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 Chrome/140 Safari/537.36" });
const p = await c.newPage();
const peticiones = [], fallos = [], textos = {};
c.on("request", (r) => peticiones.push({ tipo: r.resourceType(), url: r.url() }));
p.on("pageerror", (e) => fallos.push(String(e)));
await p.goto(process.argv[2]);
for (const x of PAGINAS) {
  await p.evaluate((h) => (location.hash = `#/${h}`), x);
  await p.waitForFunction((h) => document.querySelector("main")?.childElementCount > 0 && location.hash === `#/${h}`, x);
  await p.waitForTimeout(x === "ayudar" || x === "estado" || x === "moneda" ? 1500 : 200);
  textos[x] = await p.locator("main").innerText();
}
const letras = await p.evaluate(async () => (await document.fonts.ready, [...document.fonts].filter((f) => f.status === "loaded").length));
await p.evaluate(() => (location.hash = "#/ayudar"));
const boton = p.getByRole("link", { name: "Descargar para Linux" });
const descarga = await boton.waitFor({ timeout: 4000 }).then(() => boton.evaluate((e) => ({ url: e.href, nombre: e.download })), () => null);
console.log(JSON.stringify({ peticiones, fallos, textos, letras, descarga }));
await nav.close();
