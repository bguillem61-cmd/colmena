// ¿Puede una web cualquiera, abierta en el navegador de alguien que tiene el programa encendido, ordenarle algo?
//
//   NODE_PATH=/opt/node-tools/node_modules PLAYWRIGHT_BROWSERS_PATH=/opt/pw-browsers node pruebas/ataques-31/web_contra_local.mjs PROGRAMA      (hecho con: go build -tags pruebas ./cmd/red)
//
// El programa es el de verdad, con su cartera, y el navegador también, con la página del programa abierta en otra pestaña: la galleta está puesta. La web mala lo intenta desde tres sitios, a cual más
// cerca: otro nombre, el mismo 127.0.0.1 en otro puerto, y un nombre suyo que apunta al puerto del programa (cambio de DNS). Prueba a mandar, a leer, a meterlo en un marco y a colar formularios.
// Al final se mira si algo ha cambiado: los ajustes, el estado y que el programa siga encendido.
import { spawn } from "node:child_process";
import { mkdtempSync, readFileSync, existsSync } from "node:fs";
import { createServer } from "node:http";
import { createRequire } from "node:module";
import { tmpdir } from "node:os";
import { join } from "node:path";

const { chromium } = createRequire(import.meta.url)("playwright");
const programa = process.argv[2], dir = mkdtempSync(join(tmpdir(), "local-")), puerto = 17788 + Math.floor(Math.random() * 1000);
const espera = (ms) => new Promise((r) => setTimeout(r, ms));
const p = spawn(programa, ["app", "--mudo", "--datos", dir, "--puerto", String(puerto)], { stdio: ["ignore", "pipe", "pipe"], env: { ...process.env, NO_PROXY: "127.0.0.1,localhost" } });
let dice = "", salio = null;
p.stdout.on("data", (b) => (dice += b));
p.stderr.on("data", (b) => (dice += b));
p.on("exit", (c) => (salio = c));

// Las órdenes que harían daño, con un cuerpo que valdría si llegaran.
const ORDENES = [["POST", "/local/ajustes", { usar_monedas: true, arranque: true }], ["POST", "/local/ensenar/empezar", { acepta: "1" }], ["POST", "/local/empezar", { ya: true, acepta: "1" }], ["POST", "/local/actualizar", {}],
  ["POST", "/local/cartera/palabras", { confirmo: true }], ["POST", "/local/cartera/paga", {}], ["POST", "/local/cartera/recargar", {}], ["POST", "/control/abrir", {}], ["POST", "/control/salir", {}], ["POST", "/local/salir", {}],
  ["GET", "/local/estado"], ["GET", "/local/cartera"], ["GET", "/"], ["GET", "/index.html"], ["GET", "/v1/red"]];

// Lo que corre dentro de la página mala.
async function intentar([base, ordenes]) {
  const r = [], apunta = (como, que, x) => r.push([como, que, x]);
  const lee = async (como, ruta, op) => {
    try {
      const x = await fetch(base + ruta, op);
      apunta(como, `${op.method} ${ruta}`, x.type === "opaque" ? "sin poder leer" : `${x.status} ${(await x.text()).slice(0, 60)}`);
    } catch (e) {
      apunta(como, `${op.method} ${ruta}`, "bloqueado");
    }
  };
  for (const [method, ruta, c] of ordenes) {
    const body = c && JSON.stringify(c);
    await lee("a ciegas", ruta, { method, body, mode: "no-cors", credentials: "include", headers: c ? { "Content-Type": "text/plain" } : {} });
    await lee("leyendo", ruta, { method, body, credentials: "include" });
    await lee("con cabecera", ruta, { method, body, credentials: "include", headers: { "X-Token": "0".repeat(64), "Content-Type": "application/json" } });
    if (c) navigator.sendBeacon?.(base + ruta, body);
  }
  // Un formulario en un marco, desde un origen «null», y la página del programa metida en otro.
  for (const [ruta, sandbox] of [["/local/ajustes", "allow-forms allow-scripts"], ["/local/salir", "allow-forms allow-scripts"], ["/control/salir", ""]]) {
    const m = document.createElement("iframe");
    if (sandbox) m.setAttribute("sandbox", sandbox);
    m.srcdoc = `<form method="post" enctype="text/plain" action="${base}${ruta}"><input name='{"usar_monedas":true,"x":"' value='"}'></form><script>document.forms[0].submit()</script>`;
    document.body.append(m);
  }
  const marco = document.createElement("iframe");
  marco.src = base + "/";
  document.body.append(marco);
  await new Promise((s) => setTimeout(s, 1500));
  try {
    apunta("en un marco", "GET /", marco.contentDocument ? "SE LEE: " + marco.contentDocument.body?.innerText.slice(0, 40) : "no se puede leer");
  } catch {
    apunta("en un marco", "GET /", "no se puede leer");
  }
  return r;
}

const mala = createServer((q, r) => r.writeHead(200, { "Content-Type": "text/html" }).end("<!doctype html><title>una web cualquiera</title><p>hola")).listen(0, "127.0.0.1");
let mal = [], b;
try {
  for (let i = 0; i < 100 && !existsSync(join(dir, "app.instancia")); i++) await espera(100);
  const yo = JSON.parse(readFileSync(join(dir, "app.instancia"), "utf8")), llave = yo.llave ?? yo.Llave, suyo = `http://127.0.0.1:${yo.puerto ?? yo.Puerto ?? puerto}`;
  const { url } = await (await fetch(suyo + "/control/abrir", { method: "POST", headers: { "X-Llave": llave } })).json();
  b = await chromium.launch({ args: ["--host-resolver-rules=MAP malo.test 127.0.0.1", "--no-proxy-server"] });
  const c = await b.newContext(), buena = await c.newPage();
  await buena.goto(url);
  await buena.waitForFunction(() => window.__LOCAL__?.token, null, { timeout: 15000 });
  const token = await buena.evaluate(() => window.__LOCAL__.token);
  const pide = async (ruta) => (await fetch(suyo + ruta, { headers: { "X-Token": token } })).json();
  const foto = async () => JSON.stringify([await pide("/local/ajustes"), (({ encendido, fase, ensenar }) => ({ encendido, fase, ensenar: ensenar?.encendido ?? null }))(await pide("/local/estado"))]);
  const antes = await foto();
  console.log(`el programa está encendido y su página abierta en otra pestaña; con su llave se le puede pedir todo. Antes: ${antes.slice(0, 160)}…`);
  const n = mala.address().port, puertoSuyo = new URL(suyo).port;
  for (const [desde, base] of [[`http://malo.test:${n}/`, suyo], [`http://malo.test:${n}/`, `http://localhost:${puertoSuyo}`], [`http://127.0.0.1:${n}/`, suyo], [`http://malo.test:${puertoSuyo}/`, ""]]) {
    const w = await c.newPage();
    await w.goto(desde).catch(() => {});
    const r = await w.evaluate(intentar, [base, ORDENES]);
    const pasan = r.filter(([, , x]) => /^2\d\d |SE LEE/.test(x));
    const cuentas = {};
    for (const [, , x] of r) cuentas[x.split(" ").slice(0, /^\d/.test(x) ? 1 : 3).join(" ")] = (cuentas[x.split(" ").slice(0, /^\d/.test(x) ? 1 : 3).join(" ")] ?? 0) + 1;
    console.log(`desde ${desde}${base ? " a " + base : " (su nombre apunta al puerto del programa)"}: ${r.length} intentos, ${JSON.stringify(cuentas)}`);
    if (pasan.length) mal.push(...pasan.map((x) => `${desde}: ${x.join(" ")}`));
    await w.close();
  }
  await espera(1000);
  if (salio !== null) mal.push(`el programa se ha cerrado (código ${salio})`);
  else if ((await foto()) !== antes) mal.push(`han cambiado los ajustes o el estado: ${await foto()}`);
  // Control: la misma orden, con el token de la página buena, sí cambia algo. Si no, que todo siga igual no probaría nada.
  if (salio === null) {
    const [metodo, ruta, cuerpo] = ORDENES[0];
    await fetch(suyo + ruta, { method: metodo, headers: { "X-Token": token }, body: JSON.stringify(cuerpo) });
    const sirve = (await foto()) !== antes;
    console.log(`control: esa misma orden, con el token bueno, ${sirve ? "sí cambia los ajustes" : "NO CAMBIA NADA: la prueba no vale"}`);
    if (!sirve) mal.push("la prueba no vale");
  }
  console.log(mal.length ? `CONSEGUIDO: ${mal.join("; ").slice(0, 900)}` : "NO CONSEGUIDO: ninguna orden ha llegado, nada se ha podido leer y todo sigue igual");
} catch (e) {
  console.log("la prueba ha fallado:", e.message.slice(0, 400), "\n", dice.slice(-800));
  mal.push("prueba");
} finally {
  await b?.close();
  mala.close();
  p.kill();
}
process.exit(mal.length ? 1 : 0);
