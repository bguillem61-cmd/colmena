// Abre todas las pantallas de la página que enseña una puerta, en un navegador de verdad, y apunta cada petición que hace.
//   node pruebas/cualquier-puerta.mjs URL      escribe un JSON. Lo usa pruebas/version_sin_nosotros.py
import { lanzar } from "./motor.mjs";

const PAGINAS = ["preguntar", "ayudar", "ias", "estado", "moneda", "mas", "como", "empresas", "comprobar", "privacidad", "aviso", "condiciones"];
const nav = await lanzar();
const c = await nav.newContext({ viewport: { width: 1280, height: 860 }, locale: "es-ES", userAgent: "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 Chrome/140 Safari/537.36" });
const p = await c.newPage();
const peticiones = [], fallos = [], textos = {};
c.on("request", (r) => peticiones.push({ tipo: r.resourceType(), url: r.url() }));
p.on("pageerror", (e) => fallos.push(String(e)));
await p.goto(process.argv[2]);
for (const x of PAGINAS) {
  await p.evaluate((h) => (location.hash = `#/${h}`), x);
  await p.waitForFunction((h) => document.querySelector("main")?.childElementCount > 0 && location.hash === `#/${h}`, x);
  await p.waitForTimeout(["ayudar", "ias", "estado", "moneda"].includes(x) ? 1500 : 200);
  await p.evaluate(() => { for (const d of document.querySelectorAll("main details")) d.open = true; }); // lo plegado también es de la página
  await p.waitForTimeout(150);
  textos[x] = await p.locator("main").innerText();
}
const letras = await p.evaluate(async () => (await document.fonts.ready, [...document.fonts].filter((f) => f.status === "loaded").length));
await p.evaluate(() => (location.hash = "#/ayudar"));
const boton = p.getByRole("link", { name: "Descargar para Linux" });
const descarga = await boton.waitFor({ timeout: 4000 }).then(() => boton.evaluate((e) => ({ url: e.href, nombre: e.download })), () => null);
console.log(JSON.stringify({ peticiones, fallos, textos, letras, descarga }));
await nav.close();
