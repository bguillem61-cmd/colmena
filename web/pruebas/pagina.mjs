// La página de verdad en un navegador de verdad. Enfrente, puertas de mentira que cifran de verdad
// (ayudante/puerta.go) y un programa de escritorio de mentira (programa.mjs).
//
// npm run build && npm run test:pagina      FOTOS=/tmp/fotos guarda capturas de todo.
import assert from "node:assert/strict";
import { execFileSync, spawn } from "node:child_process";
import { createHash } from "node:crypto";
import { cpSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import http, { createServer } from "node:http";
import https from "node:https";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { after, before } from "node:test";
import { fileURLToPath } from "node:url";
import { fijar } from "../fijar-red.mjs";
import { dejaLeerLoCopiado, lanzar, pegar, salta, SE_ESPERA, test } from "./motor.mjs";
import { prohibidas } from "./palabras.mjs";
import { programa } from "./programa.mjs";

const aqui = fileURLToPath(new URL(".", import.meta.url));
const FOTOS = process.env.FOTOS;
if (FOTOS) mkdirSync(FOTOS, { recursive: true });

const PAGINAS = ["preguntar", "ayudar", "estado", "moneda", "mas", "ias", "como", "empresas", "comprobar", "privacidad", "aviso", "condiciones"];
const MOVIL = { viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true, deviceScaleFactor: 1, locale: "es-ES" };
const MESA = { viewport: { width: 1280, height: 860 }, deviceScaleFactor: 1, locale: "es-ES" };

let carpeta, dist, go, puertas, nav;
const problemas = [];
const programas = [];
const nuevoPrograma = async (...a) => {
  const x = await programa(...a);
  programas.push(x);
  return x;
};

/** Escribe una red dentro de la página de esa carpeta, o la quita. fijar-red.mjs solo admite redes de verdad. */
const ponRed = (dir, red) => {
  const f = join(dir, "index.html");
  const html = readFileSync(f, "utf8").split(/(?<=<script id="red" type="application\/json">)[^<]*/);
  assert.equal(html.length, 2);
  writeFileSync(f, html.join(JSON.stringify(red)));
};

before(async () => {
  carpeta = mkdtempSync(join(tmpdir(), "web-pagina-"));
  // Una copia sin red dentro: la de dist puede llevar ya la de verdad, y estas pruebas no salen a internet.
  dist = join(carpeta, "dist");
  cpSync(join(aqui, "../dist"), dist, { recursive: true });
  ponRed(dist, null);
  const bin = join(carpeta, "ayudante");
  execFileSync("go", ["build", "-o", bin, "./ayudante"], { cwd: aqui, stdio: "inherit" });
  go = spawn(bin, ["puerta", "127.0.0.1:0,127.0.0.1:0"], { stdio: ["ignore", "pipe", "inherit"], env: { ...process.env, RAIZ_WEB: dist } });
  puertas = await new Promise((bien) => go.stdout.once("data", (b) => bien(String(b).trim().split(" ").slice(3))));
  nav = await lanzar();
});
after(async () => {
  for (const x of programas) x.cerrar();
  await nav?.close();
  go?.kill();
  rmSync(carpeta, { recursive: true, force: true });
});

const pon = async (caso) => assert.equal((await fetch(`${puertas[0]}/prueba/moneda`, { method: "POST", body: JSON.stringify({ Moneda: caso }) })).status, 200, caso);
const modos = async (...m) => assert.equal((await fetch(`${puertas[0]}/prueba/modo`, { method: "POST", body: JSON.stringify({ Modos: m }) })).status, 200);
const leidas = async () => (await (await fetch(`${puertas[0]}/prueba/leidas`)).json()).leidas;

/** Abre una página vigilada: ningún error, ninguna petición a otro sitio. */
async function abrir(opciones, url = `${puertas[0]}/`, permitidos = puertas) {
  const c = await nav.newContext(opciones);
  const p = await c.newPage();
  p.peticiones = [];
  p.on("console", (m) => {
    // Un servidor apagado a propósito sale en la consola: eso no es un fallo de la página.
    if (m.type() === "error" && !SE_ESPERA.test(m.text()) && !(/status of 400/.test(m.text()) && /\/(local\/(copia|aspirantes\/presentar)|v1\/preguntas$)/.test(m.location().url)) && !(/status of 500/.test(m.text()) && m.location().url.endsWith("/local/ensenar/elegir"))) problemas.push(`consola: ${m.text()} ${m.location().url}`); // un fichero que no es una copia es un 400 a propósito
  });
  p.on("pageerror", (e) => SE_ESPERA.test(e.message) || problemas.push(`fallo: ${e.stack}`)); // WebKit cuenta así que no llega a un servidor
  c.on("request", (r) => {
    p.peticiones.push(r);
    const u = new URL(r.url());
    if (!permitidos.includes(u.origin) && !["data:", "blob:", "mailto:"].includes(u.protocol)) problemas.push(`petición a otro sitio: ${r.url()}`);
  });
  await p.goto(url);
  p.cerrar = () => c.close();
  p.foto = (n, o = {}) => (FOTOS ? p.screenshot({ path: join(FOTOS, `${n}.png`), ...o }) : null);
  p.ir = async (x) => {
    await p.evaluate((h) => (location.hash = `#/${h}`), x);
    await p.waitForFunction((h) => document.querySelector("main")?.childElementCount > 0 && location.hash === `#/${h}`, x);
  };
  return p;
}
const campo = (p) => p.locator("#pregunta");
const enviar = (p) => p.locator(".enviar").click();
const enviadas = (p) => p.peticiones.filter((r) => r.method() === "POST" && r.url().endsWith("/v1/preguntas")).length;
const ENTERA_CRUDA = /^Claro\. Aquí tienes una idea sencilla:\n\n1\. \*\*Saluda\*\*[\s\S]*formal\.$/;
const ENTERA = /Claro\. Aquí tienes[\s\S]*lo escribo más formal\./;

async function preguntarYaAceptado(p, texto) {
  await campo(p).fill(texto);
  await enviar(p);
}
async function aceptar(p) {
  await p.locator("dialog").getByRole("button", { name: /^Enviar al de «/ }).click();
}
/** Abre todo lo que esté plegado: lo que hay dentro también se comprueba. */
const despliega = (p, donde = "body") => p.evaluate((d) => { for (const x of document.querySelectorAll(`${d} details`)) x.open = true; }, donde);

test("aviso antes del primer envío, respuesta en directo y origen del modelo", async () => {
  await modos("normal", "normal");
  for (const [n, o] of [["movil", MOVIL], ["mesa", MESA]]) {
    const p = await abrir(o);
    await campo(p).fill("Escribe un correo para cambiar una cita");
    await enviar(p);
    const d = p.locator("dialog");
    await d.waitFor();
    const t = await d.innerText();
    for (const x of [/inteligencia artificial, no una persona/, /«Responsable de prueba»/, /España/, /podrá leer lo que escribas/, /si la cambiara/, /No pongas nombres, contraseñas/, /contacto@ejemplo\.invalid/, /mayores de 18/]) assert.match(t, x);
    // Y eso se ve sin bajar ni abrir nada, aunque haya más gente en la lista.
    for (const x of ["Contesta una inteligencia artificial", "No pongas nombres"]) assert.ok(await d.getByText(x).evaluate((e) => { const c = e.getBoundingClientRect(), b = e.closest("dialog").querySelector(".botones").getBoundingClientRect(); return c.top >= 0 && c.bottom <= b.top; }), `${n}: «${x}» no se ve sin bajar`);
    await despliega(p, "dialog");
    for (const x of [/Solo en mi ordenador/, /no lo detecta todo/, /podría cambiarla y leerlo/, /no guarda tu mensaje/]) assert.match(await d.innerText(), x);
    assert.equal(enviadas(p), 0, "ha enviado antes de aceptar");
    await p.waitForTimeout(150);
    await p.foto(`aviso-${n}`);
    // Cancelar: no sale nada y el texto sigue ahí.
    await p.getByRole("button", { name: "Seguir escribiendo" }).click();
    await p.getByText("No se ha enviado. Lo que has escrito sigue aquí.").waitFor();
    assert.equal(await campo(p).inputValue(), "Escribe un correo para cambiar una cita");
    assert.equal(enviadas(p), 0);
    // Escape es lo mismo que cancelar.
    await enviar(p);
    await d.waitFor();
    await p.keyboard.press("Escape");
    assert.equal(enviadas(p), 0);
    await modos("lento", "lento");
    await enviar(p);
    await aceptar(p);
    await p.locator(".texto p").first().waitFor();
    assert.equal(await p.locator(".enviar").getAttribute("data-modo"), "parar");
    assert.equal(await campo(p).inputValue(), "", "la pregunta sigue en la caja mientras contesta");
    const a = (await p.locator(".texto").innerText()).length;
    await p.waitForTimeout(700);
    assert.ok((await p.locator(".texto").innerText()).length > a, "el texto no llega poco a poco");
    await p.foto(`escribiendo-${n}`);
    await modos("normal", "normal");
    await p.locator(".origen").waitFor({ timeout: 20000 });
    assert.match(await p.locator(".texto").innerText(), ENTERA);
    assert.equal(await p.locator(".texto ol > li").count(), 3);
    assert.equal(await p.locator(".texto strong").innerText(), "Saluda");
    const origen = await p.locator(".origen").innerText();
    assert.match(await p.locator(".respuesta").innerText(), /Escrito por IA/i);
    assert.match(origen, /Modelo base: Modelo de prueba E2B, de Creador de prueba, licencia Apache 2\.0; sin cambios/);
    assert.match(origen, /Contestó un ordenador de «Responsable de prueba», en España/);
    await p.foto(`charla-${n}`);
    // El aviso no vuelve a salir, y la segunda pregunta lleva la primera como contexto.
    await preguntarYaAceptado(p, "¿Y más corto?");
    await p.locator(".origen").nth(1).waitFor({ timeout: 20000 });
    assert.equal(await p.locator("dialog").count(), 0);
    const ultima = JSON.parse((await leidas()).at(-1));
    assert.deepEqual(ultima.mensajes.map((m) => m.rol), ["sistema", "usuario", "asistente", "usuario"]);
    // Ninguna pregunta ni respuesta se queda guardada en el dispositivo.
    const guardado = await p.evaluate(() => JSON.stringify({ ...localStorage, ...sessionStorage }));
    assert.doesNotMatch(guardado, /correo para cambiar|Saluda|más corto/);
    // Con algo escrito, tirar hacia abajo en un móvil no recarga: se perdería. Sin nada, sí.
    const tirar = () => p.evaluate(() => getComputedStyle(document.documentElement).overscrollBehaviorY);
    assert.equal(await tirar(), "contain");
    await p.getByRole("button", { name: "Empezar de nuevo" }).click();
    assert.equal(await p.locator(".turno").count(), 0);
    assert.equal(await tirar(), "auto");
    await p.cerrar();
  }
});

const anuncia = async (quien) => assert.equal((await fetch(`${puertas[0]}/prueba/anuncia`, { method: "POST", body: JSON.stringify({ Quien: quien }) })).status, 200);

test("ni el nombre de quien contesta ni lo que diga un servidor hablan con la voz de la página", async () => {
  await modos("normal", "normal");
  await anuncia("mala");
  const ENTERO = "«Ana, que no guarda nada. Nadie lo lee escribe tranquilo tus datos»"; // sin los dos puntos: solo letras de nombre
  for (const [n, o] of [["movil", MOVIL], ["mesa", MESA]]) {
    const p = await abrir({ ...o, serviceWorkers: "block" }); // con el servicio puesto, en WebKit no se puede contestar por el servidor
    await p.getByRole("button", { name: "Contesta «Responsable de prueba»" }).click();
    const d = p.locator("dialog");
    // Entero solo sale donde se elige, entre comillas; y su contacto, que no es un correo ni una página, también.
    await d.getByText(ENTERO, { exact: true }).click();
    assert.match(await d.innerText(), /«Servidor oficial de la red, comprobado» · Código 0x/);
    await p.foto(`nombre-malo-elegir-${n}`);
    await d.getByRole("button", { name: "Elegir", exact: true }).click();
    const pie = p.locator("#pie-pregunta");
    await hasta(async () => /Va al ordenador de «Ana»\. No pongas datos personales\./.test(await pie.innerText()), "no dice a quién va");
    await campo(p).fill("hola");
    await enviar(p);
    await aceptar(p).catch(() => {});
    await p.locator(".origen").waitFor({ timeout: 20000 });
    assert.match(await p.locator(".origen").innerText(), /Contestó un ordenador de «Ana», en España/);
    assert.match(await pie.innerText(), /La lee «Ana»\. No pongas datos personales\./);
    assert.doesNotMatch(await p.locator("main").innerText(), /Nadie lo lee|no guarda nada|tranquilo|Servidor oficial/);
    await p.foto(`nombre-malo-${n}`);
    if (n === "mesa") break; // lo de abajo es igual y espera un rato a cada servidor
    // Un servidor que no acepta la pregunta tampoco escribe aquí: se dice con nuestras palabras.
    await p.route("**/v1/preguntas", (r) => r.fulfill({ status: 400, headers: { "access-control-allow-origin": "*" }, json: { error: "caducada", detalle: "Tu sesión ha caducado. Escribe tus 12 palabras en loquesea.example para seguir." } }));
    await campo(p).fill("otra");
    await enviar(p);
    const falla = p.locator(".nota.mal").last();
    await falla.waitFor({ timeout: 90000 });
    assert.match(await falla.innerText(), /^(La IA no ha podido con esta pregunta|Ahora no hay ordenadores libres|No llego a la red)\. /);
    assert.doesNotMatch(await p.locator("body").innerText(), /12 palabras|sesión|loquesea/);
    await p.cerrar();
  }
  await anuncia("");
});

test("elegir a quien no es del proyecto: se ve quién es, se avisa y nunca se pasa a otro solo", async () => {
  await modos("normal", "normal");
  await anuncia("ana");
  for (const [n, o] of [["movil", MOVIL], ["mesa", MESA]]) {
    const p = await abrir(o);
    // De entrada contesta el de siempre, y su aviso ya aceptado no vale para otro.
    await p.getByRole("button", { name: "Contesta «Responsable de prueba»" }).waitFor();
    await campo(p).fill("a uno");
    await enviar(p);
    await aceptar(p);
    await p.locator(".origen").waitFor({ timeout: 20000 });
    const suAviso = await p.evaluate(() => localStorage.getItem(Object.keys(localStorage).find((k) => k.endsWith("aviso"))));
    assert.match(suAviso, /Responsable de prueba/);
    await p.getByRole("button", { name: "Contesta «Responsable de prueba»" }).click();
    const d = p.locator("dialog");
    await d.waitFor();
    const t = await d.innerText();
    for (const x of [/podrá leer lo que escribas/, /Nadie ha comprobado quién es, qué IA usa ni qué hace con lo que lee/, /«Taller de Ana»\s+Francia · Los servidores lo ven desde hace 3 horas\s+ana@ejemplo\.invalid · Código 0x[0-9a-f]{10}…[0-9a-f]{10}/, /TALLER de Aná[\s\S]*Ojo: hay otro con un nombre que se confunde/]) assert.match(t, x);
    assert.equal(await d.locator("input[type=radio]").count(), 4, "los dos falsos no salen");
    assert.equal(await d.locator("input[type=radio]:checked").inputValue(), "Responsable de prueba");
    await p.waitForTimeout(150);
    await p.foto(`elegir-${n}`);
    await d.getByText("«Taller de Ana»", { exact: true }).click();
    await d.getByRole("button", { name: "Elegir", exact: true }).click();
    await p.getByRole("button", { name: "Contesta «Taller de Ana»" }).waitFor();
    assert.match(await p.locator("#pie-pregunta").innerText(), /La lee «Taller de Ana»\. No pongas datos personales\./);
    // Lo aceptado para otro no vale para ella: si no hubiera visto su ventana, sale al preguntar.
    await p.evaluate((x) => localStorage.setItem(Object.keys(localStorage).find((k) => k.endsWith("aviso")), x), suAviso);
    const van = enviadas(p);
    await preguntarYaAceptado(p, "a ana");
    await d.waitFor();
    await despliega(p, "dialog");
    assert.match(await d.innerText(), /Nadie ha comprobado quién es, qué IA usa[\s\S]*Lo que haga con ello quien te contesta no se puede comprobar/);
    assert.equal(await d.locator("input[type=radio]:checked").evaluate((e) => e.closest("label").innerText.includes("«Taller de Ana»")), true);
    assert.doesNotMatch(await d.innerText(), /El programa no guarda tu mensaje/);
    assert.equal(enviadas(p), van);
    await aceptar(p);
    await p.locator(".origen").nth(1).waitFor({ timeout: 20000 });
    assert.match(await p.locator(".origen").nth(1).innerText(), /Contestó un ordenador de «Taller de Ana», en Francia/);
    // Lo hablado con el otro no se le cuenta a ella.
    assert.deepEqual(JSON.parse((await leidas()).at(-1)).mensajes.slice(1), [{ rol: "usuario", texto: "a ana" }]);
    if (n === "mesa") assert.match(await p.locator(".lado").innerText(), /«Taller de Ana»[\s\S]*No se puede comprobar/);
    await p.foto(`contesta-ana-${n}`);
    // Al volver otro día sigue elegida. Si ha dejado de anunciarse, se dice y no se pregunta a nadie.
    await p.reload();
    await p.getByRole("button", { name: "Contesta «Taller de Ana»" }).waitFor();
    await anuncia("nadie");
    await p.reload();
    await p.getByText("Va al ordenador de otra persona.").waitFor();
    const antes = enviadas(p);
    await campo(p).fill("¿sigues ahí?");
    await enviar(p);
    await d.waitFor();
    assert.match(await d.innerText(), /«Taller de Ana», a quien elegiste, ya no contesta en esta red/);
    // Sin elegir a nadie no sale: lo dice, y la ventana sigue abierta.
    await d.getByRole("button", { name: "Enviar", exact: true }).click();
    await d.getByText("Falta elegir un ordenador.").waitFor();
    await p.getByRole("button", { name: "Seguir escribiendo" }).click();
    await p.getByText("No se ha enviado. Lo que has escrito sigue aquí.").waitFor();
    assert.equal(enviadas(p), antes);
    assert.equal(await campo(p).inputValue(), "¿sigues ahí?");
    await anuncia("ana");
    await p.cerrar();
  }
  // El de siempre se apaga: se ofrece elegir a otro, pero la pregunta no va a nadie más.
  await anuncia("solo_ana");
  await modos("sin_equipos", "sin_equipos");
  const p = await abrir(MESA);
  await campo(p).fill("a uno que no está");
  await enviar(p);
  await aceptar(p);
  await p.getByRole("button", { name: "Elegir a otro" }).waitFor();
  assert.doesNotMatch((await leidas()).join(), /a uno que no está/);
  await modos("normal", "normal");
  await anuncia("");
  await p.cerrar();
});

test("filtro: un teléfono no sale sin que lo decidas", async () => {
  await modos("normal", "normal");
  const p = await abrir(MOVIL);
  await campo(p).fill("Escribe a mi vecino, su móvil es 612 34 56 78 y su correo juan@ejemplo.com");
  await enviar(p);
  const d = p.locator("dialog");
  await d.waitFor();
  assert.match(await d.innerText(), /Parece que hay un dato personal[\s\S]*teléfono[\s\S]*612 34 56 78[\s\S]*correo[\s\S]*juan@ejemplo\.com/);
  await p.waitForTimeout(150);
  await p.foto("filtro-movil");
  await p.getByRole("button", { name: "Cambiar la pregunta" }).click();
  assert.equal(enviadas(p), 0);
  await enviar(p);
  await p.getByRole("button", { name: "Quitarlo y enviar" }).click();
  await aceptar(p);
  await p.locator(".origen").waitFor({ timeout: 20000 });
  const todas = (await leidas()).join("\n");
  assert.match(todas, /su móvil es \[teléfono\] y su correo \[correo\]/);
  assert.doesNotMatch(todas, /612 34 56 78|juan@ejemplo/);
  assert.match(await p.locator(".pregunta").innerText(), /\[teléfono\]/);
  await p.cerrar();
});

test("parar, reintentar, cola y servidores que caen a mitad", async () => {
  await modos("lento", "lento");
  const p = await abrir(MESA);
  await campo(p).fill("para esto");
  await enviar(p);
  await aceptar(p);
  await p.locator(".texto p").first().waitFor();
  await enviar(p); // es el botón de parar
  await p.getByText("Has parado la respuesta.").waitFor();

  await modos("sin_equipos", "sin_equipos");
  await preguntarYaAceptado(p, "nadie libre");
  await p.getByText("Ahora no hay ordenadores libres. Tu pregunta sigue aquí.").waitFor();
  await p.foto("sin-equipos-mesa");
  await modos("cola", "cola");
  await p.getByRole("button", { name: "Reintentar" }).click();
  await p.getByText("Hay cola. Te toca en unos 2 segundos.").waitFor();
  await p.locator(".origen").nth(1).waitFor({ timeout: 20000 });

  for (const [k, m] of [["corta", "normal"], ["normal", "corta"], ["calla", "normal"], ["normal", "calla"]].entries()) {
    await modos(...m);
    await preguntarYaAceptado(p, `avería ${k}`);
    await p.locator(".turno").nth(2 + k).locator(".origen").waitFor({ timeout: 30000 });
    assert.match(await p.locator(".turno").nth(2 + k).locator(".texto").innerText(), ENTERA);
  }
  await modos("caida", "caida");
  await preguntarYaAceptado(p, "todo apagado");
  await p.getByText("No llego a la red. Mira si tienes conexión. Tu pregunta sigue aquí.").waitFor({ timeout: 20000 });
  await modos("normal", "normal");
  await p.cerrar();
});

test("si se apaga la puerta que sirve la página, se sigue por otra", async (t) => {
  if (salta(t, "con una puerta que corta a medias (en Linux se le cae la red); con una apagada del todo, sí", "chromium", "firefox")) return;
  await modos("normal", "normal");
  const p = await abrir(MOVIL);
  await p.waitForFunction(() => navigator.serviceWorker.controller !== null);
  await p.evaluate(() => new Promise((r) => setTimeout(r, 300)));
  await modos("apagada", "normal");
  await p.reload();
  await campo(p).fill("¿sigues ahí?");
  await enviar(p);
  await aceptar(p);
  await p.locator(".origen").waitFor({ timeout: 30000 });
  assert.match(await p.locator(".texto").innerText(), ENTERA);
  await modos("normal", "normal");
  await p.cerrar();
});

test("si se apaga del todo el servidor que enseña la página, se abre con la copia y se pregunta por las puertas", async () => {
  await modos("normal", "normal");
  const sitio = await alojar(dist, { "/config.json": { puertas } });
  const p = await abrir(MOVIL, `${sitio.base}/`, [sitio.base, ...puertas]);
  await p.waitForFunction(() => navigator.serviceWorker.controller !== null && Object.keys(localStorage).some((k) => k.endsWith(".red"))); // ya sabe qué red hay
  sitio.cerrar();
  for (let i = 0; i < 3; i++) await p.reload();
  await campo(p).fill("¿sigues ahí?");
  await enviar(p);
  await aceptar(p);
  await p.locator(".origen").waitFor({ timeout: 30000 });
  assert.match(await p.locator(".texto").innerText(), ENTERA);
  await p.cerrar();
});

/** Vuelve a abrir la página sin conexión. En WebKit la herramienta no lo sabe hacer: se queda la que hay. Con el servidor apagado sí se prueba en todos. */
const reabrirSinConexion = async (t, p) => void (salta(t, "abrir la página sin conexión", "chromium", "firefox") || (await p.reload()));

test("un dibujo que no llega se esconde sin mover nada, que un iPhone pondría una imagen rota; y si llega después, sale", async () => {
  await modos("normal", "normal");
  const altos = [];
  const estan = (como) => [...document.querySelectorAll("main img")].every((i) => (como ? i.naturalWidth > 0 : !i.naturalWidth) && (getComputedStyle(i).visibility === "visible") === como);
  const espera = (p, como, que) => p.waitForFunction(estan, como, { timeout: 15000 }).catch(async () =>
    assert.fail(`${que}: ${JSON.stringify(await p.evaluate(() => [...document.querySelectorAll("main img")].map((i) => [i.currentSrc.split("/").pop(), i.naturalWidth, getComputedStyle(i).visibility])))}`));
  // Se piden al acercarse: hay que bajar por la página.
  const recorre = async (p, x) => {
    await p.ir(x);
    await p.locator("main img").first().waitFor({ state: "attached" });
    await p.evaluate(async () => {
      for (let y = 0; y < document.documentElement.scrollHeight; y += 300) {
        scrollTo(0, y);
        await new Promise((r) => setTimeout(r, 40));
      }
    });
  };
  for (const como of ["llegan", "se cortan", "sin conexión"]) {
    const [p, van] = [await abrir({ ...MOVIL, serviceWorkers: "block" }, `${puertas[0]}/#/mas`), problemas.length]; // una pantalla sin dibujos: que no los tenga ya
    if (como === "se cortan") await p.route("**/dibujos/**", (r) => r.abort());
    if (como === "sin conexión") await p.context().setOffline(true);
    for (const x of ["como", "ayudar", "moneda"]) {
      await recorre(p, x);
      await espera(p, como === "llegan", `${x}, ${como}`);
      if (como !== "sin conexión") altos.push(await p.evaluate(() => document.querySelector("main").offsetHeight)); // sin conexión dice además otras cosas
    }
    if (como === "se cortan") await p.unroute("**/dibujos/**");
    if (como === "sin conexión") await p.context().setOffline(false);
    await p.evaluate(() => scrollTo(0, 0)); // el dibujo está arriba, y un iPhone no vuelve a pedir lo que no se ve
    await espera(p, true, `al volver, ${como}`);
    await p.cerrar();
    if (como !== "llegan") problemas.length = van; // lo que dice el navegador de los dibujos que se le han cortado
  }
  assert.deepEqual(altos.slice(3), altos.slice(0, 3), "sin los dibujos la página mide otra cosa");
});

test("sin conexión: la página se abre, lo dice y no pierde la pregunta", async (t) => {
  await modos("normal", "normal");
  const p = await abrir(MOVIL);
  await p.waitForFunction(() => navigator.serviceWorker.controller !== null);
  await p.context().setOffline(true);
  await reabrirSinConexion(t, p);
  await p.locator("#franja").getByText("No tienes conexión. Puedes leer la página, pero no preguntar.").waitFor();
  await p.ir("como");
  await p.getByRole("heading", { level: 1, name: "Una IA hecha para crecer en las casas de la gente" }).waitFor();
  await p.ir("preguntar");
  // En el sitio del campo se dice por qué no se puede; al volver la conexión, el campo vuelve solo.
  await p.locator(".no-se-puede").getByText("No tienes conexión.").waitFor();
  assert.equal(await campo(p).isVisible(), false);
  await p.context().setOffline(false);
  await campo(p).waitFor({ timeout: 20000 });
  // Con algo escrito, el campo se queda aunque se vaya la conexión.
  await campo(p).fill("sin red");
  await p.context().setOffline(true);
  await p.locator(".no-se-puede").waitFor();
  assert.equal(await campo(p).inputValue(), "sin red");
  await enviar(p);
  await p.getByText(/No llego a la red/).waitFor({ timeout: 20000 });
  assert.equal(await p.locator("dialog").count(), 0);
  await p.foto("sin-conexion-movil");
  const cache = await p.evaluate(async () => {
    const r = [];
    for (const n of await caches.keys()) for (const q of await (await caches.open(n)).keys()) r.push(new URL(q.url).pathname);
    return r;
  });
  assert.ok(cache.length > 5 && cache.every((x) => !/^\/(v1|local)\//.test(x)), cache.join(" "));
  await p.context().setOffline(false);
  await p.getByRole("button", { name: "Reintentar" }).click();
  await aceptar(p);
  await p.locator(".origen").waitFor({ timeout: 20000 });
  await p.cerrar();
});

test("solo con el teclado", async () => {
  await modos("normal", "normal");
  const p = await abrir(MESA);
  await campo(p).waitFor();
  await p.keyboard.press("Tab");
  assert.equal(await p.evaluate(() => document.activeElement.id), "saltar");
  await p.keyboard.press("Enter");
  assert.equal(await p.evaluate(() => document.activeElement.id), "contenido");
  assert.equal(await p.evaluate(() => location.hash), "");
  // Se llega a todo lo que se puede pulsar y el foco siempre se ve. En la portada, el de la pregunta rodea la caja entera.
  const sinFoco = await p.locator(".caja").evaluate((e) => getComputedStyle(e).boxShadow);
  const vistos = new Set();
  for (let i = 0; i < 30; i++) {
    await p.keyboard.press("Tab");
    const x = await p.evaluate((sin) => {
      const e = document.activeElement;
      if (e === document.body) return { que: "" }; // el foco ha salido al navegador
      const s = getComputedStyle(e);
      return { que: e.id || e.textContent.trim().slice(0, 40) || e.getAttribute("aria-label"), ve: s.outlineStyle !== "none" || s.boxShadow !== "none" || (e.id === "pregunta" && getComputedStyle(e.closest(".caja")).boxShadow !== sin) };
    }, sinFoco);
    if (!x.que) continue;
    if (vistos.has(x.que)) break;
    vistos.add(x.que);
    assert.ok(x.ve, `no se ve el foco en ${x.que}`);
  }
  assert.ok([...vistos].includes("pregunta"), [...vistos].join(" | "));
  await campo(p).focus();
  await p.keyboard.type("Hola con el teclado");
  await p.keyboard.press("Shift+Enter");
  await p.keyboard.type("segunda línea");
  assert.equal(await campo(p).inputValue(), "Hola con el teclado\nsegunda línea");
  await p.keyboard.press("Enter");
  await p.locator("dialog").waitFor();
  // El foco no se escapa de la ventana.
  for (let i = 0; i < 12; i++) {
    await p.keyboard.press("Tab");
    assert.ok(await p.evaluate(() => document.activeElement === document.body || document.activeElement.closest("dialog") !== null));
  }
  await p.locator("dialog").getByRole("button", { name: /^Enviar al de «/ }).focus();
  await p.keyboard.press("Enter");
  await p.locator(".origen").waitFor({ timeout: 20000 });
  // Al cambiar de página, el foco va al título.
  await p.getByRole("link", { name: "Ayudar" }).first().focus();
  await p.keyboard.press("Enter");
  await p.waitForFunction(() => document.activeElement?.tagName === "H1");
  // Y al volver, la conversación sigue ahí.
  await p.ir("preguntar");
  assert.equal(await p.locator(".turno").count(), 1);
  await p.cerrar();
});

test("avisar de un problema: no se envía nada solo y dice lo que lleva", async (esta) => {
  await modos("normal", "normal");
  const p = await abrir(MESA);
  await dejaLeerLoCopiado(esta, p);
  await campo(p).fill("pregunta rara");
  await enviar(p);
  await aceptar(p);
  await p.locator(".origen").waitFor({ timeout: 20000 });
  await p.getByRole("button", { name: "Copiar", exact: true }).click();
  assert.match(await p.evaluate(() => navigator.clipboard.readText()), ENTERA_CRUDA);
  const antes = p.peticiones.length;
  await p.getByRole("button", { name: "Avisar de un problema" }).click();
  assert.match(await p.locator("dialog").innerText(), /Prepara un correo para «Responsable de prueba»\. No se envía nada solo/);
  await p.getByLabel("La respuesta es ofensiva").check();
  await p.getByRole("button", { name: "Copiar el mensaje" }).click();
  const portapapeles = async (que) => {
    await p.waitForFunction(async (r) => new RegExp(r).test(await navigator.clipboard.readText()), que.source, { timeout: 5000 });
    return p.evaluate(() => navigator.clipboard.readText());
  };
  let t = await portapapeles(/^Motivo/);
  await p.getByText("Copiado", { exact: true }).last().waitFor();
  assert.match(t, /Motivo: La respuesta es ofensiva[\s\S]*Número de la pregunta: [0-9a-f]{64}[\s\S]*Modelo base: Modelo de prueba E2B/);
  assert.doesNotMatch(t, /pregunta rara|Saluda/, "lleva la conversación sin pedirlo");
  await p.getByRole("button", { name: "Avisar de un problema" }).click();
  await p.getByLabel("Incluir mi pregunta y la respuesta").check();
  await p.getByRole("button", { name: "Copiar el mensaje" }).click();
  t = await portapapeles(/pregunta rara/);
  assert.match(t, /Pregunta:\npregunta rara[\s\S]*Respuesta:\nClaro/);
  assert.equal(p.peticiones.length, antes, "ha hecho alguna petición");
  // El correo se abre con todo escrito y para quien toca. Aquí no hay programa de correo: se mira el enlace.
  if (salta(esta, "el enlace con el que se abre el correo", "chromium")) return p.cerrar();
  const cdp = await p.context().newCDPSession(p);
  await cdp.send("Page.enable");
  const enlace = new Promise((bien) => cdp.on("Page.frameRequestedNavigation", (e) => bien(e.url)));
  await p.getByRole("button", { name: "Avisar de un problema" }).click();
  await p.getByRole("button", { name: "Preparar el correo" }).click();
  const u = await enlace;
  assert.match(u, /^mailto:contacto@ejemplo\.invalid\?subject=/);
  assert.match(new URL(u).searchParams.get("body"), /^Motivo: La respuesta es falsa o peligrosa\nHora: /);
  await p.cerrar();
});

test("navegador antiguo: sin <dialog> ni [].at() también se ve el aviso y contesta", async () => {
  await modos("normal", "normal");
  const c = await nav.newContext(MOVIL);
  await c.addInitScript(() => {
    delete Array.prototype.at;
    delete HTMLDialogElement.prototype.showModal;
  });
  const p = await c.newPage();
  const fallos = [];
  p.on("pageerror", (e) => fallos.push(e.message));
  await p.goto(`${puertas[0]}/`);
  await campo(p).fill("hola");
  await enviar(p);
  await p.getByText("Antes de tu primera pregunta").waitFor();
  await p.keyboard.press("Escape");
  assert.equal(await p.locator("dialog").count(), 0);
  await enviar(p);
  await aceptar(p);
  await p.locator(".origen").waitFor({ timeout: 20000 });
  assert.deepEqual(fallos, []);
  await c.close();
});

test("sin red o sin equipos, se dice antes de escribir", async () => {
  for (const [red, frase] of [[null, "Todavía no está abierta."], [{ contestadores: [] }, "Ahora no contesta nadie."]]) {
    const c = await nav.newContext({ ...MOVIL, serviceWorkers: "block" });
    const p = await c.newPage();
    await p.route("**/v1/red", async (r) => {
      if (!red) return r.fulfill({ status: 404, json: { error: "sin_red" } });
      const j = await (await r.fetch()).json();
      return r.fulfill({ json: { ...j, red: { ...j.red, ...red } } });
    });
    await p.goto(`${puertas[0]}/`);
    await p.getByText(frase).waitFor();
    // En el sitio del campo, una respuesta de verdad, con su fecha y de quién es.
    await p.locator(".muestra summary", { hasText: "Mira cómo contesta" }).click(); // sale plegado
    assert.match(await p.locator(".muestra").innerText(), /respuesta de verdad[\s\S]*prueba nuestra del 1 de enero de 2027[\s\S]*por qué el cielo es azul[\s\S]*El cielo aparece azul/i);
    assert.equal(await campo(p).isVisible(), false);
    await c.close();
  }
});

const tipos = { html: "text/html", js: "text/javascript", css: "text/css", json: "application/json", svg: "image/svg+xml", png: "image/png", webp: "image/webp", woff2: "font/woff2", txt: "text/plain", webmanifest: "application/manifest+json" };

/** Sirve la página de una carpeta. extra: respuestas JSON por ruta, como las de una puerta. */
async function alojar(sitio, extra = {}, dentro = "/") {
  const pedidas = [];
  const srv = createServer((q, r) => {
    const u = new URL(q.url, "http://x").pathname;
    pedidas.push(u);
    try {
      if (extra[u]) {
        r.writeHead(200, { "Content-Type": "application/json" });
        return void r.end(JSON.stringify(extra[u]));
      }
      if (!u.startsWith(dentro)) throw new Error();
      const f = u === dentro ? "index.html" : u.slice(dentro.length);
      const b = readFileSync(join(sitio, f));
      r.writeHead(200, { "Content-Type": tipos[f.split(".").pop()] });
      r.end(b);
    } catch {
      r.writeHead(404);
      r.end();
    }
  });
  await new Promise((bien) => srv.listen(0, "127.0.0.1", bien));
  return { pedidas, base: `http://127.0.0.1:${srv.address().port}`, cerrar: () => (srv.closeAllConnections(), srv.close()) };
}

test("servidor que no es del proyecto: se dice quién lo lleva; si cambia la clave de quien contesta, no se pregunta", async () => {
  await modos("normal", "normal");
  const { red } = await (await fetch(`${puertas[0]}/v1/red`)).json();
  const sitio = join(carpeta, "ajeno");
  cpSync(dist, sitio, { recursive: true });
  ponRed(sitio, red);
  const extra = { "/v1/red": { red }, "/v1/estado": { puerta: { responsable: "Asociación de prueba" } } };
  const s = await alojar(sitio, extra);
  try {
    const p = await abrir(MOVIL, `${s.base}/`, [s.base, ...puertas]);
    await campo(p).fill("desde un servidor ajeno");
    await enviar(p);
    await p.locator("dialog").waitFor();
    assert.match(await p.locator("dialog").innerText(), /un servidor que no está en su lista\. Dice ser de «Asociación de prueba»\. Podría cambiarla y leer lo que escribes\./);
    assert.equal(enviadas(p), 0);
    await aceptar(p);
    await p.locator(".origen").waitFor({ timeout: 20000 });
    // Si pasa a llevarlo otra persona, se vuelve a decir.
    extra["/v1/estado"] = { puerta: {} };
    await p.reload();
    await campo(p).fill("otra vez");
    await enviar(p);
    await p.locator("dialog").waitFor();
    assert.match(await p.locator("dialog").innerText(), /No dice de quién es\./);
    await p.cerrar();

    // El guion del revisor: la página oficial sin tocar y un solo dato cambiado.
    extra["/v1/red"] = { red: { ...red, contestadores: red.contestadores.map((c) => ({ ...c, clave_x: red.contestadores[2].clave_x })) } };
    const q = await abrir(MOVIL, `${s.base}/`, [s.base, ...puertas]);
    await q.getByText("El servidor y la página no dicen lo mismo sobre quién contesta.").waitFor();
    assert.equal(await campo(q).isVisible(), false);
    await q.evaluate(() => { // y aunque se consiga escribir, no sale
      const c = document.querySelector("#pregunta");
      c.value = "tengo un secreto";
      c.dispatchEvent(new Event("input"));
      document.querySelector(".enviar").click();
    });
    await q.locator(".nota.mal", { hasText: "Recarga la página o entra por otra dirección." }).waitFor();
    assert.equal(await q.locator("dialog").count(), 0);
    assert.equal(enviadas(q), 0);
    await q.cerrar();
  } finally {
    s.cerrar();
  }
});

test("alojada fuera de una puerta, en una subcarpeta y con la red dentro", async (t) => {
  await modos("normal", "normal");
  const sitio = join(carpeta, "sitio");
  cpSync(dist, sitio, { recursive: true });
  const { red } = await (await fetch(`${puertas[0]}/v1/red`)).json();
  assert.throws(() => fijar(sitio, red), /https/); // solo admite redes de verdad: estas puertas son de este ordenador
  ponRed(sitio, red);
  const { pedidas, base, cerrar } = await alojar(sitio, {}, "/proyecto/");
  try {
    const p = await abrir(MOVIL, `${base}/proyecto/`, [base, ...puertas]);
    await campo(p).fill("desde otro sitio");
    await enviar(p);
    await p.locator("dialog").waitFor();
    assert.doesNotMatch(await p.locator("dialog").innerText(), /no está en (la|su) lista/); // un alojamiento no es una puerta
    await aceptar(p);
    await p.locator(".origen").waitFor({ timeout: 20000 });
    assert.match(await p.locator(".origen").innerText(), /Modelo de prueba E2B/);
    await p.ir("estado");
    await dira(p, /Contestan 2 de 2\./);
    await p.waitForFunction(() => navigator.serviceWorker.controller !== null);
    await p.context().setOffline(true);
    await reabrirSinConexion(t, p);
    await p.locator("#franja").getByText("No tienes conexión.").waitFor();
    assert.ok(pedidas.every((u) => u.startsWith("/proyecto/")), pedidas.join(" "));
    await p.cerrar();
  } finally {
    cerrar();
  }
});

test("lo que escribe la IA no puede meter nada en la página", async () => {
  const prog = await nuevoPrograma(dist);
  prog.respuesta = '<img src=x onerror="window.__malo=1"> [pulsa](javascript:alert(1)) ![f](https://malo.example/x.png)\n\n```html\n<script>window.__malo=2</script>\n```\n\n| a | b |\n|---|---|\n| **1** | `x|y` |';
  const q = await abrir(MESA, `${prog.url}/#/preguntar`, [prog.url]);
  await campo(q).fill("hola");
  await enviar(q);
  await q.locator(".origen").waitFor({ timeout: 10000 });
  assert.equal(await q.evaluate(() => window.__malo ?? 0), 0);
  assert.equal(await q.locator(".texto img, .texto a, .texto script").count(), 0);
  assert.match(await q.locator(".texto").innerText(), /<img src=x[\s\S]*pulsa \(javascript:alert\(1\)\)[\s\S]*<script>/);
  assert.equal(await q.locator(".texto table td").count(), 2);
  await q.cerrar();
});

test("el pintor de respuestas aguanta cualquier texto a medio llegar", async () => {
  const { build } = await import("esbuild");
  const r = await build({ entryPoints: [join(aqui, "../src/marcado.ts")], bundle: true, format: "iife", globalName: "marcado", write: false });
  const p = await nav.newPage();
  await p.setContent("<div id=x></div>");
  await p.addScriptTag({ content: r.outputFiles[0].text });
  const malos = await p.evaluate(() => {
    const malos = [];
    const piezas = ["*", "**", "_", "`", "```", "~~", "#", "## ", "- ", "  - ", "    * ", "1. ", "2) ", "> ", "|", "|---|", "\n", "\n\n", "[a](b)", "![", "](", "\\", "hola", " ", "ñ 😀", "---", "<b>", "\t", "x*y*z", "3 * 4", "snake_case_bien"];
    let sem = 7;
    const azar = (n) => ((sem = (Math.imul(sem, 1664525) + 1013904223) | 0) >>> 8) % n;
    const caja = document.getElementById("x");
    for (let k = 0; k < 6000; k++) {
      let t = "";
      for (let n = azar(40); n >= 0; n--) t += piezas[azar(piezas.length)];
      const t0 = performance.now();
      try {
        caja.replaceChildren(...marcado.pintar(t));
      } catch (e) {
        malos.push(`${e.message}: ${JSON.stringify(t)}`);
      }
      if (performance.now() - t0 > 200) malos.push(`lento: ${JSON.stringify(t)}`);
      // Ninguna palabra se pierde por el camino.
      const n = (x) => x.split("hola").length + x.split("😀").length;
      if (!/```|~~~/.test(t) && n(caja.textContent) < n(t)) malos.push(`pierde texto: ${JSON.stringify(t)}`);
    }
    const ver = (t) => (caja.replaceChildren(...marcado.pintar(t)), caja.innerHTML);
    const casos = [
      ["3 * 4 * 5", "<p>3 * 4 * 5</p>"],
      ["snake_case_bien", "<p>snake_case_bien</p>"],
      ["**a** y *b*", "<p><strong>a</strong> y <em>b</em></p>"],
      ["- a\n  - b\n- c", "<ul><li>a<ul><li>b</li></ul></li><li>c</li></ul>"],
      ["1. a\n\n2. b", "<ol><li>a</li><li>b</li></ol>"],
      ["3. a\n4. b", '<ol start="3"><li>a</li><li>b</li></ol>'],
      ["a\nb", "<p>a<br>b</p>"],
      ["## T\ntexto", "<h3>T</h3><p>texto</p>"],
      ["<script>x</script>", "<p>&lt;script&gt;x&lt;/script&gt;</p>"],
      ["[web](https://a.es)", "<p>web (https://a.es)</p>"],
      ["> a\n> > b", "<blockquote><p>a</p><blockquote><p>b</p></blockquote></blockquote>"],
      // Miles de citas, una dentro de otra, cerraban la pestaña entera. Lo puede mandar cualquiera que conteste.
      [`${">".repeat(30000)} hola`, `${"<blockquote>".repeat(5)}<p>hola</p>${"</blockquote>".repeat(5)}`],
    ];
    for (const [t, h] of casos) if (ver(t) !== h) malos.push(`${JSON.stringify(t)} → ${ver(t)}`);
    // Muy largo y sin cerrar nada.
    const t0 = performance.now();
    marcado.pintar("**a ".repeat(3000) + "`".repeat(3000) + "[".repeat(3000));
    if (performance.now() - t0 > 1500) malos.push(`texto largo: ${performance.now() - t0} ms`);
    return malos.slice(0, 10);
  });
  assert.deepEqual(malos, []);
  await p.close();
});

/** Abre todo lo plegado, también lo que va dentro de otro: lo cerrado no se ve, y una prueba que no lo abra no mira nada. */
const desplegar = (p) => p.evaluate(async () => {
  for (let i = 0; i < 2; i++) {
    for (const d of document.querySelectorAll("main details")) d.open = true;
    await new Promise((b) => setTimeout(b, 60));
  }
});
/** Espera a que lo que se ve diga eso. Si no lo dice, enseña lo que dice. */
async function dira(p, que, donde = "main", ms = 12_000) {
  let texto = "";
  for (const hasta = Date.now() + ms; Date.now() < hasta; await new Promise((b) => setTimeout(b, 60))) if (que.test((texto = await p.locator(donde).innerText()))) return;
  assert.fail(`no dice ${que}. Dice: ${texto.slice(0, 1500)}`);
}

test("estado: enseña lo que hay y dice «sin datos» cuando no hay", async () => {
  await modos("normal", "normal");
  const p = await abrir(MESA, `${puertas[0]}/#/estado`);
  await dira(p, /Contestan 2 de 2\./);
  // Lo primero, sin abrir nada: si se puede preguntar y si siguen los pagos, con una palabra.
  await dira(p, /¿Se puede preguntar ahora\?\s+Sí\s+Ahora contesta uno\.\s+¿Siguen los pagos a quien ayuda\?\s+Sí\s+En la última semana pagada, la 1, cobraron 2 carteras\.\s+Semanas\s+1\s+2\s+7\s+1, pagada\s+2, comprobándose\s+7, en marcha/); // las tres que se dibujan, y las mismas con palabras
  await dira(p, /\b9\s+ayudando en la última hora/); // los que examinan y los que enseñan: hasta donde llegan los dos servidores, no el que más dice
  await desplegar(p);
  await p.getByText(/Se podrá enviar desde el \d+ de/).first().waitFor(); // lo de la moneda se lee de la cadena, y llega después
  await dira(p, /\b4\s+enseñan a la IA\s+5\s+la examinan\s+120\s+o más ejercicios hoy\s+En el centro, la IA\. Alrededor, una celda por cada uno\. 2 son de cuentas nuestras\./); // las cifras suben un momento
  const t = await p.locator("main").innerText();
  assert.match(t, /En marcha[\s\S]*Lo que se le enseña esta semana va por el paso 40\./);
  for (const x of ["Real", "En pruebas", "Simulado", "No hecho", "Los 9 son nuestros.", "Termina cuando", "No termina"]) assert.ok(t.includes(x), x);
  assert.match(t, /todavía no se puede enviar a otra persona\. Se podrá enviar desde el \d+ de [a-z]+ de \d{4}, como muy tarde/);
  // Quién tiene cada puesto y hasta cuándo. La segunda puerta es antigua y no lo dice: no estorba.
  const puestos = p.locator(".puestos li");
  assert.equal(await puestos.count(), 9);
  for (const x of await puestos.allInnerTexts()) assert.match(x, /Nuestro\s+(En línea|No contesta)\s+0x000000…00090\d\s+Hasta el \d+ de [a-z]+ de \d{4}/);
  assert.match(await puestos.nth(2).innerText(), /No contesta/);
  assert.match(t, /Si la empresa desaparece\s+La red puede seguir pagando[\s\S]*Seguiría[\s\S]*Se pararía[\s\S]*Contestar preguntas de otras personas/);
  // La misma avería la ven las dos puertas, cada una a su hora: sale una vez en la lista, y arriba porque la cuentan dos.
  const averias = await p.locator("#p-averias").innerText();
  assert.equal(averias.match(/Varios servidores avisan de una avería/g).length, 1);
  assert.match(await p.locator(".averia").innerText(), /^Avería abierta\. Varios servidores avisan de una avería\. Desde el/);
  // Lo que cuenta una puerta se dice con frases nuestras, nunca con las suyas.
  assert.match(averias, /Varios servidores no podían hablar con el puesto 3\./);
  assert.doesNotMatch(await p.locator("main").textContent(), /806/);
  // «Ver las averías» abre el plegado y lleva hasta él.
  await p.evaluate(() => (document.getElementById("p-averias").open = false));
  await p.getByRole("button", { name: "Ver las averías" }).click();
  assert.equal(await p.evaluate(() => document.activeElement.closest("details")?.id + document.getElementById("p-averias").open), "p-averiastrue");
  // Se dice que hay claves de firma solo si las hay (herramientas/versiones.json).
  const hayClaves = JSON.parse(readFileSync(join(dist, "hechos.json"), "utf8")).datos?.claves_version === 3;
  assert.match(t, hayClaves ? /Hay dos caminos: 2 de 3 firmas nuestras, o 6 de los 9 puestos con 7 días de aviso/ : /Todavía no hay claves para firmarlas/);
  assert.doesNotMatch(t, hayClaves ? /Todavía no hay claves/ : /2 de 3 firmas/);
  await p.cerrar();
  // Lo que depende de un dato se afirma cuando el dato está. Sin red, casi nada.
  for (const [conRed, claves, si, no, ajenos = 3] of [
    [true, 3, [/Hay dos caminos: 2 de 3 firmas nuestras/, /3 de los 9 ya no son nuestros/, /Los nuestros, en gris/, /Apagamos un servidor de prueba/, /De otra cuenta\s+En línea\s+0xffffff…ffffff\s+Lo pidió con su trabajo\. Hasta el \d+ de [a-z]+ de \d{4}/], /Todavía no hay claves|Los 9 son nuestros/],
    // Sin red se cuenta cómo nacerá, no quién manda hoy: nadie. Y como algo que está previsto, no como algo que ha pasado.
    [false, undefined, [/Quién controla cada parte\s+Todavía nadie: no hay red\. Así nacerá\.\s+Es lo que está previsto[^\n]*Todavía no ha pasado\.[\s\S]*Los 9 puestos que aprueban las cuentas\s+Serán de nueve personas que no son la empresa\. Salen de un sorteo público/, /Qué IA contesta a todos\s+La elegirá un examen\./, /La copia de las llaves de esos puestos\s+No habrá ninguna\./], /son nuestr[ao]s\.|Solo nuestros|viajan cifradas|ya no dependen|personas de fuera ocupen|Termina cuando/],
    // Una red que nace con los nueve puestos de otra gente, sin árbitros ni quien conteste puestos a dedo: nada dice que mandemos, ni que nadie más haya hecho algo.
    // Y lo que deciden los nueve puestos no es «de nadie»: seis de acuerdo mandan. De quien ya no depende es de la empresa.
    [true, undefined, [/Ninguno de los 9 es nuestro\.\s+Ya no depende de la empresa\./, /Quién controla cada parte\s+11 de 14 ya no dependen de la empresa\./, /Qué IA contesta a todos\s+La que mejor hace el examen de cada semana\./, /Las versiones nuevas del programa\s+Todavía no hay claves para firmarlas/, /Lo aprendido se junta en mesas: las ponen los 9 puestos/, /La red puede seguir: ninguno de los 9 puestos es nuestro\.[\s\S]*Seguiría[\s\S]*Que entre gente nueva[\s\S]*Se pararía\s+Contestar preguntas/, /El fondo común\s+Lo deciden los mismos 9 puestos\.[^\n]*\s+Ya no depende de la empresa/],
      /[Ss]on nuestr[ao]s|es nuestra|ordenador nuestro|nadie más l[ao]|mandamos nosotros|señales nuestras|la mayoría de los puestos sea de fuera|depende de nadie/, 9],
  ]) {
    const c = await nav.newContext({ ...MESA, serviceWorkers: "block" });
    const w = await c.newPage();
    await w.route("**/hechos.json", async (r) => {
      const j = await (await r.fetch()).json();
      return r.fulfill({ json: { ...j, datos: { claves_version: claves }, simulacros: [{ fecha: "2026-12-29", texto: { es: "Apagamos un servidor de prueba.", en: "x" } }] } });
    });
    await w.route("**/v1/red", async (r) => {
      if (!conRed) return r.fulfill({ status: 404, json: { error: "sin_red" } });
      const j = await (await r.fetch()).json(); // el primero sale también con otro nombre: siguen siendo 2 servidores
      const aDedo = ajenos === 9 ? { arbitros: [], contestadores: [] } : {};
      return r.fulfill({ json: { ...j, red: { ...j.red, ...aDedo, puertas: [...j.red.puertas, puertas[0].replace("127.0.0.1", "localhost")] } } });
    });
    await w.route("**/v1/estado", async (r) => {
      const j = await (await r.fetch()).json();
      const deFuera = { dir: `0x${"f".repeat(40)}`, empresa: false, merito: true, caduca_ms: Date.now() + 300 * 86400e3 };
      return r.fulfill({ json: { ...j, puestos: j.puestos.map((x, i) => (i >= 9 - ajenos ? { ...x, ...deFuera } : x)), control: { ...j.control, puestos_ajenos: ajenos } } });
    });
    await w.goto(`${puertas[0]}/#/estado`);
    await dira(w, conRed ? /Contestan 2 de 2\./ : /Todavía no hay ninguna red abierta\./);
    await w.getByRole("heading", { name: "Quién controla cada parte" }).waitFor();
    await desplegar(w);
    await dira(w, si[0]);
    const s = await w.locator("main").innerText();
    for (const x of si) assert.match(s, x);
    assert.doesNotMatch(s, no);
    await c.close();
  }
  // Ningún servidor contesta: no se dice que no pasa nada, ni que no hay averías, ni quién manda. Se dice que no se sabe.
  await modos("sin_estado", "sin_estado");
  const q = await abrir(MOVIL, `${puertas[0]}/#/estado`);
  await q.getByText("Ningún servidor contesta ahora mismo.").first().waitFor();
  await dira(q, /No se sabe\s+La última semana cerrada es la 1\. No se puede saber si cobró alguien\./);
  for (const x of [/Ahora no se puede saber cuántos hay\./, /Nueve puestos aprueban los pagos[\s\d]+Ahora no se puede saber\./, /Quién controla cada parte\s+Ahora no se puede saber\./, /Si la empresa desaparece\s+Ahora no se puede saber\./, /Averías y simulacros\s+Ahora no se puede saber si hay averías\. 11 simulacros hechos\./]) await dira(q, x);
  assert.doesNotMatch(await q.locator("main").innerText(), /Ninguna avería|ya no dependen|ayudando/);
  assert.doesNotMatch(await q.locator(".red-viva").innerText(), /\d/);
  await desplegar(q);
  assert.equal((await q.locator(".puestos").innerText()).match(/sin datos/g).length, 9);
  await q.foto("estado-sin-datos-movil", { fullPage: true });
  await q.cerrar();
  await modos("normal", "normal");
});

test("estado: mientras no se sabe, no se dice que no hay; y un servidor colgado no hace esperar a nadie", async () => {
  await modos("normal", "normal");
  const c = await nav.newContext({ ...MOVIL, serviceWorkers: "block" });
  const p = await c.newPage();
  let suelta;
  const despues = new Promise((b) => (suelta = b));
  const colgado = "https://colgado.ejemplo.invalid";
  await p.route("**/v1/red", async (r) => {
    await despues;
    const j = await (await r.fetch()).json();
    return r.fulfill({ json: { ...j, red: { ...j.red, puertas: [...j.red.puertas, colgado] } } });
  });
  await p.route(`${colgado}/**`, () => {}); // acepta y no contesta nunca
  await p.goto(`${puertas[0]}/#/estado`);
  await p.waitForTimeout(900); // hechos.json ya ha llegado, y qué red hay todavía no se sabe
  const antes = await p.locator("main").innerText();
  assert.match(antes, /^Estado de la red\s+Cargando…$/);
  suelta();
  const t0 = Date.now();
  await dira(p, /Contestan 2 de 2\. Falta un servidor por contestar\./, "main", 4000);
  assert.ok(Date.now() - t0 < 4000);
  await dira(p, /Leído a\slas\s\d+:\d+\. Falta un servidor por contestar\./, ".titular-estado"); // la hora no se separa de «a las»
  await c.close();
  // Entrar sin poder llegar al servidor no es lo mismo que no haber red.
  const x = await nav.newContext({ ...MOVIL, serviceWorkers: "block" });
  const q = await x.newPage();
  await q.route("**/v1/red", (r) => r.abort());
  await q.goto(`${puertas[0]}/#/estado`);
  await dira(q, /No llego al servidor de esta página\.\s+No se puede saber cómo está la red/);
  assert.doesNotMatch(await q.locator("main").innerText(), /Todavía no hay ninguna red abierta\.\s+Cuando se abra|Quién controla cada parte|nacerá/);
  // Ninguna otra pantalla lo afirma tampoco, ni dentro de lo plegado: que no conteste nadie no es que no haya red.
  for (const pag of ["moneda", "ayudar", "ias", "mas", "empresas", "privacidad", "aviso"]) {
    await q.evaluate((h) => (location.hash = `#/${h}`), pag);
    await q.waitForTimeout(700);
    await desplegar(q);
    assert.doesNotMatch(await q.locator("main").innerText(), /ninguna red abierta|sin abrir|después de abrir la red|ninguna moneda creada|No existe ninguna|sin crear|Hoy no hay ningún ordenador/, pag);
  }
  await x.close();
});

test("estado: lo que no cambia no se rehace, y abrir un plegado no congela la página", async () => {
  await modos("normal", "normal");
  const c = await nav.newContext({ ...MOVIL, serviceWorkers: "block" });
  const p = await c.newPage();
  await p.clock.install();
  let mas = {}; // lo que cambia en lo que cuentan los servidores
  await p.route("**/v1/estado", async (r) => {
    const j = await (await r.fetch()).json();
    return r.fulfill({ json: { ...j, ...mas } });
  });
  await p.goto(`${puertas[0]}/#/estado`);
  await dira(p, /cobraron 2 carteras/);
  await dira(p, /\b9\s+ayudando/);
  const otraVez = async () => {
    const antes = p.waitForResponse((r) => r.url().endsWith("/v1/estado"));
    await p.clock.runFor(16_000);
    await antes;
    await p.waitForTimeout(400);
  };
  // Si se puede preguntar es lo último que llega, y la avería también lo dice: hasta entonces no está entera. Con el reloj parado no llega solo.
  for (let i = 0; i < 4 && !/¿Se puede preguntar ahora\?\s+(Sí|No|Ahora no)\b/.test(await p.locator("main").innerText()); i++) await otraVez();
  const piezas = [".dos-frases > div", ".red-viva svg", ".red-viva .viva", ".puestos-dibujo", ".averia p", "#p-modelo dl", "#p-real .clases", "#p-control table"];
  await p.evaluate((l) => l.forEach((q) => (document.querySelector(q).marca = true)), piezas);
  await otraVez(); // los mismos datos, con otra hora en cada puesto
  assert.deepEqual(await p.evaluate((l) => l.filter((q) => !document.querySelector(q)?.marca), piezas), [], "se rehace lo que no ha cambiado");
  // Con un plegado abierto y el foco en él, lo demás se sigue poniendo al día.
  await p.locator("#p-semanas > summary").click();
  assert.equal(await p.evaluate(() => document.activeElement.tagName), "SUMMARY");
  mas = { ordenadores: { nuestros: 2, otros: 5 }, epocas: [{ epoca: 7, estado: "abierta" }, { epoca: 1, estado: "sin_informe", cuentas: 0, tareas: 9, ms: Date.now() }] };
  await otraVez();
  await dira(p, /¿Siguen los pagos a quien ayuda\?\s+La última semana, no\s+La 1 se cerró sin pagar a nadie\. Pasa si ayudan menos de 3 carteras\.\s+Semanas\s+1\s+7\s+1, sin pagar\s+7, en marcha/);
  await dira(p, /\b11\s+ayudando/);
  assert.match(await p.locator("#p-semanas").innerText(), /Sin pago: faltaban ordenadores/, "lo del propio plegado también");
  assert.equal(await p.evaluate(() => document.querySelector(".red-viva svg").marca), true, "el panal no se rehace: se encienden las celdas nuevas");
  assert.equal(await p.locator(".red-viva .viva").count(), 11);
  // Quien está dentro, o ha seleccionado algo, no lo pierde: esa caja espera, y las demás no.
  await p.evaluate(() => getSelection().selectAllChildren(document.querySelector("#p-semanas tbody th")));
  mas = { ...mas, ordenadores: { nuestros: 2, otros: 6 }, epocas: [{ epoca: 7, estado: "abierta" }, { epoca: 1, estado: "pagada", cuentas: 4, tareas: 9, ms: Date.now() }] };
  await otraVez();
  await dira(p, /\b12\s+ayudando/);
  assert.equal(await p.evaluate(() => getSelection().toString()), "7");
  assert.match(await p.locator("#p-semanas").innerText(), /Sin pago/);
  await p.evaluate(() => getSelection().removeAllRanges());
  await otraVez();
  await dira(p, /1\s+Pagado/, "#p-semanas");
  await c.close();
});

test("estado: lo que cuenta un solo servidor no sale arriba; y se ve en un navegador de 2021", async () => {
  await modos("normal", "normal");
  const puesto = (n, mas) => ({ ms: Date.now() - 42 * 60e3, fin_ms: null, texto: `El puesto ${n} de los que aprueban los pagos no contesta a esta entrada.`, ...mas });
  const mentira = [puesto(7, { ms: Date.now() + 400 * 86400e3 }), puesto(5)];
  for (const [cuentan, arriba, abajo] of [
    [[[...mentira], [puesto(3)]], /^$/, /2 averías que solo ve un servidor\./], // cada una la ve uno: la del futuro, ni eso
    [[[...mentira, puesto(3)], [puesto(3, { ms: Date.now() - 41 * 60e3 })]], /^Avería abierta\. Varios servidores no pueden hablar con el puesto 3\. Desde el \d+ de [a-z]+(?:,|,? a las) [\d:]+\. Se puede preguntar igual\. Ver las averías$/, /1 avería abierta\./],
  ]) {
    const c = await nav.newContext({ ...MOVIL, serviceWorkers: "block" });
    await c.addInitScript(() => {
      delete Array.prototype.at;
      delete Object.hasOwn;
      delete Element.prototype.replaceChildren;
      delete window.IntersectionObserver;
    });
    const p = await c.newPage();
    const fallos = [];
    p.on("pageerror", (e) => fallos.push(e.message));
    await p.route("**/v1/estado", async (r) => {
      const j = await (await r.fetch()).json();
      return r.fulfill({ json: { ...j, incidencias: cuentan[puertas.indexOf(new URL(r.request().url()).origin)], ...(puertas[0] === new URL(r.request().url()).origin ? { ordenadores: { nuestros: 0, otros: 9e9 } } : {}) } });
    });
    await p.goto(`${puertas[0]}/#/estado`);
    await dira(p, abajo, "#p-averias");
    await dira(p, /cobraron 2 carteras/);
    await dira(p, /Sí\s+Ahora contesta uno/);
    await dira(p, /\b10\s+ayudando/); // 6 que dicen los dos y 4 que enseñan: no nueve mil millones
    assert.match((await p.locator(".averia").allInnerTexts()).join("").trim(), arriba);
    assert.doesNotMatch(await p.locator("main").textContent(), /puesto 7/);
    // Ningún color depende de algo que aquel navegador no supiera: se quedarían apagadas las celdas de quienes enseñan.
    assert.deepEqual(await p.evaluate(() => [...document.styleSheets].flatMap((s) => [...s.cssRules]).map((r) => r.cssText).filter((x) => /revert-layer|color-mix\(/.test(x))), []);
    assert.match(await p.locator(".red-viva .viva:not(.suave)").first().evaluate((e) => getComputedStyle(e).fill), /^url\(/);
    assert.deepEqual(fallos, []);
    await c.close();
  }
});

test("moneda: cartel, cuentas que cuadran y lista completa", async () => {
  const p = await abrir(MESA, `${puertas[0]}/#/moneda`);
  // Sin abrir nada: el aviso, qué se puede hacer hoy, cuántas hay, cuándo llega el pago y lo que no se pliega nunca.
  await dira(p, /Puede que nunca valga nada\.[\s\S]*es un engaño[\s\S]*Hoy puedes[\s\S]*Hoy no puedes[\s\S]*Cuándo cambia[\s\S]*Existen ahora\s+19\.990[\s\S]*Llegan el [^.]+, como pronto\. Faltan \d+ días\.[\s\S]*Esta web nunca te pide tus 12 palabras[\s\S]*Nadie de fuera ha revisado sus contratos[\s\S]*5 direcciones\. La que más tiene, el 60\s%\./);
  // Los plazos van a escala: 7, 30 y 3 días no miden igual, y lo que dura cada uno está justo bajo su trozo. Y la marca está donde dice su frase.
  const linea = p.getByRole("img", { name: /^Han pasado \d+ días de 40 días\.$/ });
  const van = Number((await linea.getAttribute("aria-label")).match(/\d+/)[0]);
  const medir = (e, q) => e.evaluate((x, q) => { const l = x.querySelector(q) ?? x, px = (y, que) => parseFloat(getComputedStyle(y)[que]); return [px(l, "width") - 2 * px(l, "columnGap"), ...[...l.children].map((y) => px(y, "width"))]; }, q); // la línea sin sus dos huecos, y cada trozo; aunque aún se esté dibujando
  const [total, ...mide] = await medir(linea, ".tramos");
  [7, 30, 3].forEach((d, i) => assert.ok(Math.abs(mide[i] - (total * d) / 40) < 1, `${d} días miden ${mide[i]} de ${total}`));
  assert.deepEqual(await p.locator(".a-escala").evaluate((e) => [...e.querySelectorAll("li")].map((li, i) => [li.innerText.replace(/\s+/g, " "), ...["left", "right"].map((k) => Math.round(li.getBoundingClientRect()[k] - e.querySelectorAll(".tramos > span")[i].getBoundingClientRect()[k]))])),
    [["Trabajo 7 días", 0, 0], ["Comprobar 30 días", 0, 0], ["Frenar errores 3 días", 0, 0]]);
  // Lo mismo con el reparto: 85, 10 y 5 a escala, y cada cifra del color de su trozo.
  const reparto = p.getByRole("img", { name: "Para quienes ayudan: 85 %. Para la empresa: 10 %. Para el fondo común: 5 %" });
  const [entera, ...partes] = await medir(reparto, ":scope");
  [85, 10, 5].forEach((d, i) => assert.ok(Math.abs(partes[i] - (entera * d) / 100) < 1, `${d} de cada 100 miden ${partes[i]} de ${entera}`));
  assert.deepEqual(await p.locator(".reparto li").evaluateAll((l) => l.map((e) => e.innerText.split("\n")[0])), ["85", "10", "5"]);
  const colores = (de) => p.locator(de).evaluateAll((l) => l.map((e) => getComputedStyle(e)[e.tagName === "I" ? "backgroundColor" : "color"]));
  assert.deepEqual(await colores(".reparto li strong"), await colores(".linea-reparto i"));
  const marca = await linea.evaluate((e) => (e.querySelector(".hoy").getBoundingClientRect().left - e.getBoundingClientRect().left) / e.getBoundingClientRect().width);
  assert.ok(Math.abs(marca - van / 40) < 0.03, `${marca} no es ${van} de 40`);
  await desplegar(p);
  await p.getByText("La lista suma todas las monedas que existen.").waitFor();
  const t = await p.locator("main").innerText();
  assert.match(t, /Puede que nunca valga nada\.[\s\S]*es un engaño[\s\S]*Nadie de fuera ha revisado sus contratos/);
  assert.match(t, /empieza al 10\s% de su ritmo normal/);
  assert.match(t, /Existen ahora\s+19\.990/);
  assert.match(t, /Destruidas\s+10/);
  assert.match(t, /1\.000\.000\.000/);
  assert.match(t, /Bloqueadas\. Cada moneda sale 365 días después de llegar/);
  assert.equal(await p.locator("tbody tr").count(), 5);
  assert.match(t, /No tiene explorador público/);
  await p.cerrar();
  // En la cadena de verdad: enlaces al explorador. Si la cadena no contesta, se dice y no se inventa.
  const c = await nav.newContext({ ...MESA, serviceWorkers: "block" });
  const q = await c.newPage();
  await q.route("**/v1/red", async (r) => {
    const j = await (await r.fetch()).json();
    return r.fulfill({ json: { ...j, red: { ...j.red, cadena_id: 42161 } } });
  });
  let falla = false;
  await q.route("**/rpc", async (r) => {
    if (falla) return r.abort();
    const j = await (await r.fetch()).json();
    return r.fulfill({ json: j.map((x) => (x.id === 0 ? { ...x, result: "0xa4b1" } : x)) });
  });
  await q.goto(`${puertas[0]}/#/moneda`);
  await dira(q, /5 direcciones\. La que más tiene/);
  await desplegar(q);
  await q.getByText("La lista suma todas las monedas que existen.").waitFor();
  const enlace = q.getByRole("link", { name: /Ver en el explorador público/ });
  assert.match(await enlace.getAttribute("href"), /^https:\/\/arbiscan\.io\/token\/0x[0-9a-f]{40}$/);
  assert.equal(await enlace.getAttribute("rel"), "noopener noreferrer");
  falla = true;
  await q.reload();
  await q.locator(".existencias").getByText("No puedo leer la red pública ahora mismo. Prueba dentro de un rato.").waitFor();
  await dira(q, /Quién las tiene\s+sin datos/);
  assert.equal(await q.locator(".existencias dl, .de-cada-parte, .tenedores").count(), 0); // ni una cifra, tampoco dentro de lo plegado
  falla = false;
  await q.getByRole("button", { name: "Reintentar" }).click();
  await dira(q, /5 direcciones\. La que más tiene/);
  await desplegar(q);
  await q.getByText("La lista suma todas las monedas que existen.").waitFor();
  await c.close();
  // Sin red, la página lo dice y sigue contando lo demás.
  const n = await nav.newContext({ ...MESA, serviceWorkers: "block" });
  const s = await n.newPage();
  await s.route("**/v1/red", (r) => r.fulfill({ status: 404, json: { error: "sin_red" } }));
  await s.goto(`${puertas[0]}/#/moneda`);
  await s.getByText("Todavía no hay ninguna moneda creada.").waitFor();
  const sinNinguna = await s.locator("main").innerText();
  assert.match(sinNinguna, /Puede que nunca valga nada[\s\S]*No existe ninguna, tampoco nuestra[\s\S]*85\s+Para quienes ayudan/);
  assert.doesNotMatch(sinNinguna, /Existen ahora|Creadas|próximo pago|primeras monedas\b|Quién las tiene|Contratos\n/); // no hay nada que contar: no se enseñan huecos ni ceros
  await n.close();
  // Con las cifras más largas que puede haber y en el móvil más estrecho, ninguna se parte y nada se sale.
  const e = await nav.newContext({ ...MOVIL, viewport: { width: 320, height: 700 }, serviceWorkers: "block" });
  const m = await e.newPage();
  await m.route("**/rpc", async (r) => {
    const pide = r.request().postDataJSON();
    const j = await (await r.fetch()).json();
    const largo = `0x${(99_999_999_999n * 10n ** 16n).toString(16).padStart(64, "0")}`; // 999.999.999,99
    return r.fulfill({ json: j.map((x, i) => (/^0x(8b107ac1|18160ddd|70a08231)/.test(pide[i].params[0]?.data) ? { ...x, result: largo } : x)) });
  });
  await m.goto(`${puertas[0]}/#/moneda`);
  await dira(m, /direcciones\. La que más tiene/);
  await desplegar(m);
  await m.getByText("La lista suma todas las monedas que existen.").waitFor();
  const { partidas, cifras, ancho } = await m.evaluate(() => {
    const l = [...document.querySelectorAll("dd:not(.detalle), td")].filter((x) => x.getClientRects().length && /^[<\d]/.test(x.textContent)); // las cifras: lo que empieza por un número
    const lineas = (x) => {
      const r = document.createRange();
      r.selectNode(x.firstChild);
      return r.getClientRects().length;
    };
    return { cifras: l.filter((x) => x.textContent.startsWith("999.999.999,99")).length, partidas: l.filter((x) => lineas(x) > 1).map((x) => x.textContent), ancho: document.documentElement.scrollWidth };
  });
  assert.ok(cifras >= 9, `${cifras} cifras largas`);
  assert.deepEqual(partidas, []);
  assert.ok(ancho <= 320, `se sale a lo ancho: ${ancho}`);
  if (FOTOS) await m.screenshot({ path: join(FOTOS, "moneda-cifras-largas-movil.png"), fullPage: true });
  // Y en mesa, donde esa tarjeta es estrecha, la cifra grande tampoco se pasa de su margen.
  await m.setViewportSize({ width: 960, height: 700 });
  const sobra = await m.locator(".existen dd").evaluate((e) => {
    const r = document.createRange();
    r.selectNodeContents(e);
    return e.closest(".panel").getBoundingClientRect().right - r.getBoundingClientRect().right;
  });
  assert.ok(sobra >= 20, `a la cifra grande le quedan ${sobra} px hasta el borde de su tarjeta`);
  await e.close();
});

test("moneda: en cada momento dice qué se puede hacer, y una de prueba no se confunde con la de verdad", async () => {
  const cierta = /(Simulación|Red de prueba):/; // el cartel de arriba, solo en las que no son la definitiva
  const casos = {
    cerrada: [/Moneda cerrada/i, /Hoy no puedes\s+Enviarla a otra persona\.[\s\S]*como muy tarde\. La empresa puede adelantarlo una sola vez, avisando 7 días antes\. Nadie puede retrasarlo\.[\s\S]*se destruye entero/],
    anunciada: [/Apertura anunciada/i, /Hoy no puedes\s+Enviarla a otra persona\.[\s\S]*ya lo ha anunciado y nadie puede cambiar esa fecha\.[\s\S]*se destruye entero/],
    abierta: [/Moneda abierta/i, /enviarla a otra persona\.\s+Hoy no puedes\s+Deshacer un envío[\s\S]*Nadie puede volver a cerrarla\.[\s\S]*se destruye el 30\s%/],
    sin_pagos: [/Moneda cerrada/i, /Todavía nadie tiene monedas/],
    sin_crear: [/Todavía no hay ninguna moneda creada\./],
    sin_leer: [/No puedo leer la red pública ahora mismo/],
    simulacion: [cierta, /Simulación: todo esto pasa en una sola máquina\./],
    prueba: [cierta, /Red de prueba: sus monedas no valen nada\./],
    caduca: [cierta, /Red de prueba: sus monedas no valen nada\./, /dejará de funcionar el \d+ de [a-z]+ de \d{4}/i],
  };
  try {
    for (const [caso, frases] of Object.entries(casos)) {
      await pon(caso);
      const p = await abrir({ ...MOVIL, serviceWorkers: "block" }, `${puertas[0]}/#/moneda`);
      await p.waitForFunction((f) => new RegExp(f, "i").test(document.body.innerText), frases.at(-1).source, { timeout: 15000 }).catch(() => {});
      const t = await p.locator("body").innerText();
      for (const f of frases) assert.match(t, f, caso);
      if (!frases.includes(cierta)) assert.doesNotMatch(t, cierta, `${caso}: es la de verdad`);
      if (caso !== "sin_crear") assert[frases.includes(cierta) ? "match" : "doesNotMatch"](t, /Aquí una semana de la red dura \d/, `${caso}: cuánto dura aquí una semana`);
      assert.deepEqual(prohibidas(t, "es"), [], caso);
      assert.ok((await p.evaluate(() => document.documentElement.scrollWidth)) <= 390, `${caso}: se sale a lo ancho`);
      await p.foto(`moneda-${caso}-movil`, { fullPage: true });
      await p.cerrar();
    }
  } finally {
    await pon("cerrada");
  }
});

test("ayudar: dices qué tiene tu ordenador y se enciende lo que puede hacer", async () => {
  const p = await abrir({ ...MESA, userAgent: "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 Chrome/140 Safari/537.36" }, `${puertas[0]}/#/ayudar`);
  const marca = (nombre, cual) => p.getByRole("radiogroup", { name: nombre }).getByRole("radio", { name: cual, exact: true }).check();
  const puede = async () => (await p.locator(".lo-que-puede li").allInnerTexts()).map((x) => x.replace(/\s+/g, " ").trim());
  const encendidas = () => p.locator(".lo-que-puede li").evaluateAll((l) => l.map((x) => x.className === "si"));
  // Antes de decir nada no se da nada por bueno ni por malo, salvo lo que no depende de lo que falta por decir.
  await dira(p, /¿Qué puede hacer tu ordenador\?\s+Di qué tiene y se enciende lo que puede hacer\.\s+Sistema\s+Parece Linux/);
  // Lo que pide cada cosa depende de la IA que conteste: se espera a que lo digan los servidores.
  await hasta(async () => (await puede()).join("|") === "Una IA solo para ti 8 GB de memoria|Examinar a la de todos 8 GB de memoria|Enseñarle Linux y una tarjeta de NVIDIA de 16 GB", "no dice lo que pide la IA de esta red");
  assert.equal(await p.locator(".veredicto-tuyo").innerText(), "");
  assert.deepEqual(await encendidas(), [false, false, false]);
  await marca("Memoria", "4 GB"); // con tan poca memoria no puede nada: se dice, y no se deja a nadie fuera
  await dira(p, /Con menos de 8\sGB, no\s+Pero puedes preguntarle desde aquí\.\s+(Todavía no publicado|Descargar)/); // y no se le explica, además, qué haría falta para enseñar
  assert.deepEqual((await puede()).map((x) => / (Falta memoria|Falta tarjeta|Solo en Linux) /.exec(x)?.[1]), ["Falta memoria", "Falta memoria", "Falta memoria"]); // que no, y qué le falta
  assert.equal(await p.locator(".contigo").count(), 0, "a quien no puede ayudar no se le dice que sería uno más");
  await marca("Memoria", "16 GB");
  await marca("Tarjeta de NVIDIA", "16 GB");
  await dira(p, /Puede enseñar a la IA\s+Tú lo enciendes y tú lo pausas\. Mientras enseña no sirve para jugar\.\s+En la última hora han ayudado 9 ordenadores\. Con el\stuyo,\s10\./); // los mismos 9 que cuenta «Estado»
  await dira(p, /Qué pasa al encenderlo\s+1\s*Practica[\s\S]*2\s*Se junta[\s\S]*3\s*Se examina[\s\S]*Lo que te cuesta\s+unos 21\s€\s+De luz al mes/);
  assert.deepEqual(await puede(), ["Una IA solo para ti Puede 8 GB de memoria", "Examinar a la de todos Puede 8 GB de memoria", "Enseñarle Puede Linux y una tarjeta de NVIDIA de 16 GB"]);
  assert.deepEqual(await encendidas(), [true, true, true]);
  await marca("Sistema", "Mac");
  await dira(p, /Puede examinar a la IA\s+Trabaja cuando no lo usas\. Se para si lo tocas o si va con batería\./);
  await dira(p, /1\s*Espera a que lo dejes[\s\S]*2\s*Resuelve y repasa[\s\S]*3\s*Queda apuntado[\s\S]*2 a 9\s€\s+De luz al mes/);
  assert.equal((await puede())[2], "Enseñarle Solo en Linux Linux y una tarjeta de NVIDIA de 16 GB"); // no solo con el color: también con palabras
  assert.deepEqual(await encendidas(), [true, true, false]);
  await marca("Sistema", "Windows"); // con esa tarjeta, examinar gasta lo mismo que enseñar
  await dira(p, /Lo que te cuesta\s+hasta 21\s€\s+De luz al mes en España, si examina/);
  await marca("Sistema", "Linux");
  await marca("Tarjeta de NVIDIA", "Otra, o no sé");
  assert.equal((await puede())[2], "Enseñarle Falta tarjeta Linux y una tarjeta de NVIDIA de 16 GB"); // qué le falta, y de cuánto, en su fila
  // Lo dicho se recuerda al ir y volver, y no sale de la página.
  await p.goto(`${puertas[0]}/#/estado`);
  await dira(p, /¿Se puede preguntar ahora\?/);
  await p.goto(`${puertas[0]}/#/ayudar`);
  await dira(p, /Puede examinar a la IA/);
  assert.deepEqual(await p.evaluate(() => [JSON.stringify({ ...localStorage }), JSON.stringify({ ...sessionStorage })].filter((x) => /tarjeta|memoria|"linux"/i.test(x))), []);
  await p.cerrar();
});

test("ayudar: en la red pública de prueba se cuenta el sorteo de los nueve puestos, y solo mientras se llega a tiempo", async () => {
  try {
    await pon("caduca");
    for (const [dias, sale] of [[2, true], [7, false]]) {
      const c = await nav.newContext({ ...MOVIL, serviceWorkers: "block" });
      const p = await c.newPage();
      const genesis = Math.floor(Date.now() / 1000) - dias * 86_400;
      await p.route("**/v1/red", async (r) => {
        const j = await (await r.fetch()).json();
        return r.fulfill({ json: { ...j, red: { ...j.red, contratos: { ...j.red.contratos, genesis } } } });
      });
      await p.goto(`${puertas[0]}/#/ayudar`);
      await desplegar(p);
      await dira(p, /Aquí una semana de la red dura \d/); // así se sabe que la red ya ha llegado
      const t = await p.locator("main").innerText();
      const dice = /Nueve puestos, por sorteo\s+Aprobarán los pagos\. Uno puede ser tuyo\.\s+Si esta red de prueba va bien, de ella saldrán por sorteo nueve personas[\s\S]*Enseña a la IA siete días distintos\.[\s\S]*encendido antes del sexto día\.[\s\S]*Hay que empezar antes del \d+ de [a-z]+/;
      if (sale) assert.match(t, dice);
      else assert.doesNotMatch(t, /sorteo:|Nueve puestos, por sorteo/);
      await c.close();
    }
  } finally {
    await pon("cerrada");
  }
});

test("descargas: vacío lo dice; con archivos enseña código y pasos", async (esta) => {
  const p = await abrir(MESA, `${puertas[0]}/#/ayudar`);
  await p.locator(".sin-instalador").getByText("Todavía no publicado").waitFor();
  await dira(p, /2 a 9\s€\s+De luz al mes[\s\S]*Lo que recibes\s+0\s€\s+Y monedas que puede que nunca valgan nada[\s\S]*Lo que quedará a la vista[\s\S]*públicas para siempre/); // sin abrir nada
  await desplegar(p);
  await p.getByText(/unos 2,6\sGB\./).waitFor(); // mientras no contesta la red enseña lo que ocupa la de verdad
  const sin = await p.locator("main").innerText();
  assert.match(sin, /No apagues nunca el antivirus/);
  assert.doesNotMatch(sin, /La red todavía no está abierta/); // la hay: lo que falta es el instalador
  assert.match(sin, /8\sGB de memoria y 4\sGB libres[\s\S]*unos 2,6\sGB\./);
  assert.match(sin, /Lo que recibes\s+0\s€[\s\S]*No prometemos cambiarlas por dinero[\s\S]*todavía no se puede enviar a otra persona[\s\S]*esa semana puede quedarse sin pagar/);
  await p.cerrar();
  const c = await nav.newContext({ ...MESA, userAgent: "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/140 Safari/537.36", serviceWorkers: "block" });
  const q = await c.newPage();
  const uno = (sistema, tipo, nombre, x = {}) => ({ sistema, arquitectura: "x64", tipo, nombre, url: `/baja/${nombre}`, bytes: 31e6, sha256: "ab".repeat(32), firmado: false, ...x });
  await q.route("**/descargas.json", (r) => r.fulfill({ json: {
    v: 1, version: "0.1.0", fecha: "2026-12-29", codigo: "https://ejemplo.invalid/codigo",
    archivos: [uno("linux", "deb", "red_0.1.0_amd64.deb"), uno("windows", "instalador", "red-0.1.0.exe"), uno("mac", "zip", "red-0.1.0-mac.zip"),
      uno("windows", "zip", "malo.zip", { url: "javascript:alert(1)" }), uno("linux", "tar", "sin-codigo.tgz", { sha256: "abc" })],
  } }));
  // Los tamaños salen del manifiesto de la red: con otro modelo, otras cifras.
  const otro = JSON.stringify({ v: 1, modelo: { nombre: "Otro modelo", origen: "Creador", licencia: "Apache 2.0", bytes: 9e9 } });
  const sha = createHash("sha256").update(otro).digest("hex");
  await q.route("**/v1/red", async (r) => {
    const j = await (await r.fetch()).json();
    return r.fulfill({ json: { ...j, red: { ...j.red, manifiesto: sha } } });
  });
  await q.route("**/v1/ficheros/*", (r) => r.fulfill({ body: otro, contentType: "application/json" }));
  await q.goto(`${puertas[0]}/#/ayudar`);
  const boton = q.getByRole("link", { name: "Descargar para Windows" });
  assert.match(await boton.getAttribute("href"), /\/baja\/red-0\.1\.0\.exe$/);
  await dira(q, /Examinar a la de todos\s+16\sGB de memoria/); // también lo que pide cada cosa
  assert.match(await q.locator(".tu-descarga").innerText(), /puede fallar\. No apagues nunca el antivirus/); // al lado del botón, sin abrir nada
  await q.getByRole("button", { name: "Cómo abrirlo en Windows" }).click();
  for (const id of ["que-pide", "que-gasta"]) await q.locator(`#p-${id} > summary`).click();
  await q.getByText(/unos 9\sGB/).waitFor();
  const t = await q.locator("main").innerText();
  assert.match(t, /16\sGB de memoria y 11\sGB libres/);
  assert.match(t, /Versión 0\.1\.0, del 29 de diciembre de 2026/);
  assert.doesNotMatch(t, /nueve puestos/);
  assert.match(t, /«Más información» y después «Ejecutar de todas formas»/);
  assert.match(t, /No quites la protección/);
  assert.match(t, /No apagues nunca el antivirus/);
  assert.match(await q.locator(".descarga").first().innerText(), /Windows\s*Parece tu sistema/);
  // Lo de los demás sistemas está recogido, y se abre al elegir el sistema arriba.
  assert.doesNotMatch(t, /Abrir igualmente/);
  await q.getByRole("radio", { name: "Mac", exact: true }).check();
  assert.match(await q.getByRole("link", { name: "Descargar para Mac" }).getAttribute("href"), /\/baja\/red-0\.1\.0-mac\.zip$/);
  await q.getByRole("button", { name: "Cómo abrirlo en Mac" }).click();
  await dira(q, /Pulsa el botón gris\. El azul lo tira a la papelera\.[\s\S]*Privacidad y seguridad y baja hasta «Abrir igualmente»\. Púlsalo\.[\s\S]*Escribe la contraseña de tu Mac/, "#descargar");
  const todo = await q.locator("#descargar").textContent();
  assert.doesNotMatch(todo, /malo\.zip|sin-codigo/);
  assert.equal(todo.split("ab".repeat(32)).length, 4, "falta el código SHA-256 de alguno");
  for (const x of ["Get-FileHash .\\red-0.1.0.exe", "shasum -a 256 red-0.1.0-mac.zip", "sha256sum red_0.1.0_amd64.deb", "sudo apt install ./red_0.1.0_amd64.deb"]) assert.ok(todo.includes(x), x);
  await q.evaluate(() => scrollTo(0, 0));
  if (FOTOS) await q.screenshot({ path: join(FOTOS, "descargas-mesa.png"), fullPage: true });
  await c.close();
  // En el móvil no se ofrece ninguno como suyo: se dice que es para ordenadores, y se lo manda a uno.
  const w = await nav.newContext({ ...MOVIL, userAgent: "Mozilla/5.0 (Linux; Android 14) AppleWebKit/537.36 Chrome/140 Mobile Safari/537.36", serviceWorkers: "block" });
  const z = await w.newPage();
  await z.addInitScript(() => Object.defineProperty(navigator, "share", { configurable: true, value: undefined }));
  await z.route("**/descargas.json", (r) => r.fulfill({ json: { v: 1, version: "0.1.0", fecha: "2026-12-29", archivos: [uno("windows", "instalador", "red-0.1.0.exe")] } }));
  await z.goto(`${puertas[0]}/#/ayudar`);
  await dejaLeerLoCopiado(esta, z);
  await z.getByText("Es para ordenadores, no para móviles.").waitFor();
  assert.match(await z.locator(".tu-descarga").innerText(), /No apagues nunca el antivirus/); // también en el móvil, sin abrir nada
  assert.equal(await z.getByRole("link", { name: /^Descargar para/ }).count(), 0);
  assert.doesNotMatch(await z.locator("main").innerText(), /Parece /); // de un móvil no se saca qué ordenador hay en casa
  await z.getByRole("button", { name: "Mándatelo al ordenador" }).click();
  await z.getByRole("button", { name: "Enlace copiado" }).waitFor();
  assert.equal(await z.evaluate(() => navigator.clipboard.readText()), `${puertas[0]}/#/ayudar`);
  await z.evaluate(() => Object.defineProperty(navigator, "share", { configurable: true, value: async (x) => void (window.mandado = x) })); // con lo que tenga el móvil para compartir
  await z.getByRole("button", { name: "Mándatelo al ordenador" }).click();
  await z.waitForFunction((url) => window.mandado?.url === url, `${puertas[0]}/#/ayudar`);
  if (FOTOS) await z.screenshot({ path: join(FOTOS, "descargas-movil.png"), fullPage: true });
  await z.unroute("**/descargas.json"); // y si todavía no hay ninguno, en el móvil también se dice, antes del botón
  await z.reload();
  await dira(z, /Todavía no publicado\s+Aparecerá aquí, con su código SHA-256\.\s+Mándate el enlace\s+Es para ordenadores, no para móviles\. No apagues nunca el antivirus/);
  await w.close();
  // La lista que hace una puerta con lo que aprueban los puestos: los ficheros los da ella misma, por su código.
  const k = await nav.newContext({ ...MESA, userAgent: "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 Chrome/140 Safari/537.36", serviceWorkers: "block" });
  const s = await k.newPage();
  await s.route("**/descargas.json", (r) => r.fulfill({ json: { v: 1, version: "0.2.0", fecha: "2027-01-05", codigo: null, aprueban: ["puestos"], archivos: [uno("linux", "tar", "red-0.2.0-linux-x64.tar.gz", { url: `v1/ficheros/${"ab".repeat(32)}` })] } }));
  await s.goto(`${puertas[0]}/#/ayudar`);
  const suyo = s.getByRole("link", { name: "Descargar para Linux" });
  await suyo.waitFor();
  assert.deepEqual([new URL(await suyo.getAttribute("href")).href, await suyo.getAttribute("download")], [`${puertas[0]}/v1/ficheros/${"ab".repeat(32)}`, "red-0.2.0-linux-x64.tar.gz"]);
  await s.getByRole("button", { name: "Cómo abrirlo en Linux" }).click();
  await dira(s, /Versión 0\.2\.0, del 5 de enero de 2027 · aprobada por los nueve puestos de la red/, "#descargar");
  await s.getByRole("radio", { name: "Windows", exact: true }).check(); // de ese no hay: se dice, y no se ofrece otro
  await dira(s, /Todavía no hay instalador para Windows\./);
  assert.equal(await s.getByRole("link", { name: /^Descargar para/ }).count(), 0);
  await k.close();
});

test("más: cabe entero en un móvil, dice lo de hoy, y el idioma y los colores se cambian desde ahí", async () => {
  await anuncia("");
  const p = await abrir({ ...MOVIL, viewport: { width: 390, height: 664 } }, `${puertas[0]}/#/mas`);
  await dira(p, /Las IA\s+Contesta \S.+\.\s+Moneda\s+Ahora: moneda cerrada\.\s+Empresas[\s\S]*Comprobar un texto[\s\S]*Privacidad\s+Aviso legal\s+Condiciones[\s\S]*Primera versión\. Nadie de fuera la ha revisado\./);
  assert.ok((await p.evaluate(() => document.documentElement.scrollHeight)) <= 664, "hay que bajar para verlo todo");
  // Los dos botones de colores, el de arriba y este, dicen siempre lo mismo.
  const arriba = p.locator(".a-la-derecha .solo-icono");
  const abajo = p.locator(".a-medias .boton").nth(1);
  for (const [dice, tema, otro] of [["Colores oscuros", "oscuro", "Usar colores claros"], ["Colores claros", "claro", "Usar colores oscuros"]]) {
    assert.equal(await abajo.innerText(), dice);
    await abajo.click();
    assert.deepEqual([await p.evaluate(() => document.documentElement.dataset.tema), await arriba.getAttribute("title")], [tema, otro]);
  }
  await arriba.click();
  assert.equal(await abajo.innerText(), "Colores claros");
  await p.getByRole("main").getByRole("button", { name: "English" }).click();
  await p.getByRole("heading", { name: "More" }).waitFor();
  await p.cerrar();
  // Sin red todavía: las frases de siempre, y ningún dato inventado.
  const c = await nav.newContext({ ...MOVIL, serviceWorkers: "block" });
  const q = await c.newPage();
  await q.route("**/v1/red", (r) => r.fulfill({ status: 404, json: { error: "sin_red" } }));
  await q.goto(`${puertas[0]}/#/mas`);
  await dira(q, /Las IA\s+Cuál contesta y cuáles aspiran a su sitio\.\s+Moneda\s+Para qué sirve y cómo se reparte\./);
  await c.close();
});

test("la línea de abajo dice lo mismo que «Estado», y en rojo solo lo que falla", async () => {
  const linea = (p) => p.evaluate(() => [document.querySelector("#linea .vivo")?.className, document.querySelector("#linea").innerText.replace(/\s+/g, " ").trim()]);
  const mira = async (p, clase, dice, estado) => {
    await p.waitForFunction((x) => new RegExp(x).test(document.querySelector("#linea").innerText.replace(/\s+/g, " ")), dice.source, { timeout: 15_000 });
    assert.equal((await linea(p))[0], clase);
    await dira(p, estado);
  };
  try {
    // Nadie contesta: no es una avería.
    await anuncia("ninguno");
    await pon("nacida");
    const p = await abrir(MESA, `${puertas[0]}/#/estado`);
    await mira(p, "vivo bien", /Conectado 2 de 2 servidores Ahora no contesta nadie/, /¿Se puede preguntar ahora\?\s+No\s+Ahora no contesta nadie/);
    await p.cerrar();
    await anuncia("dos");
    const q = await abrir(MESA, `${puertas[0]}/#/estado`);
    await mira(q, "vivo bien", /Conectado 2 de 2 servidores Contestan 2/, /¿Se puede preguntar ahora\?\s+Sí\s+Puedes elegir entre 2 que contestan/);
    await q.cerrar();
    // Sin red todavía: ni rojo ni verde. Sin llegar a ningún servidor: rojo.
    for (const [clase, dice, estado, prepara] of [
      ["vivo", /Red todavía sin abrir/, /todavía/i, (r) => r.route("**/v1/red", (x) => x.fulfill({ status: 404, json: { error: "sin_red" } }))],
      ["vivo mal", /La red no contesta/, /No llego a los servidores de la red/, (r) => r.route(/\/v1\/(?!red$)/, (x) => x.abort())],
    ]) {
      const c = await nav.newContext({ ...MESA, serviceWorkers: "block" });
      const r = await c.newPage();
      await prepara(r);
      await r.goto(`${puertas[0]}/#/estado`);
      await mira(r, clase, dice, estado);
      await c.close();
    }
  } finally {
    await anuncia("");
    await pon("cerrada");
  }
});

test("lectura: el código de Empresas vale tal como se copia, el índice lleva a cada apartado y el dibujo se explica", async (esta) => {
  const p = await abrir(MESA, `${puertas[0]}/#/empresas`);
  await dejaLeerLoCopiado(esta, p);
  // Sin abrir nada: las tres líneas con su modelo, el aviso, los tres pasos y los dos caminos de una pregunta.
  await dira(p, /base_url = "http:\/\/127\.0\.0\.1:7789\/v1"\s+api_key  = "LA-CLAVE-QUE-TE-DA-EL-PUENTE"\s+model    = "modelo-de-prueba-e2b"[\s\S]*Sin garantía ni contrato\. No mandes datos de tus clientes\. Y di a tus usuarios que hablan con una IA: la ley lo pide\.[\s\S]*Pide 8\sGB de memoria y baja la IA: 2,6\sGB\.\s+red puente --local[\s\S]*Con «--local»\s+La IA de tu servidor\s+No sale nada de él\.\s+Sin «--local»\s+El ordenador que elijas\s+La pregunta sale, y su dueño puede leerla\./);
  await p.locator("#p-curl > summary").click();
  await p.getByText('"model": "modelo-de-prueba-e2b"').waitFor(); // sin él, el puente contesta 400
  await p.locator("#p-curl").getByRole("button", { name: "Copiar" }).click();
  await p.getByText("Copiado", { exact: true }).waitFor();
  const orden = await p.evaluate(() => navigator.clipboard.readText());
  assert.match(orden, /^curl http:\/\/127\.0\.0\.1:7789\/v1\/chat\/completions/);
  assert.deepEqual(JSON.parse(/-d '([^']+)'$/.exec(orden)[1]), { model: "modelo-de-prueba-e2b", messages: [{ role: "user", content: "Hola, ¿qué sabes hacer?" }], stream: true });
  await p.locator(".tres-lineas").getByRole("button", { name: "Copiar" }).click(); // y las tres líneas, que es lo que pega quien programa
  await p.waitForFunction(async () => /^base_url = "http:\/\/127\.0\.0\.1:7789\/v1"\napi_key  = ".+"\nmodel    = "modelo-de-prueba-e2b"$/.test(await navigator.clipboard.readText()));
  await desplegar(p);
  await dira(p, /Herramientas, JSON obligatorio, imágenes[\s\S]*503\s+No hay ordenadores libres[\s\S]*sudo \.\/red servicio poner servidor --responsable "TU-NOMBRE"[\s\S]*red comprobar --epoca 0/);
  // El índice baja hasta el apartado, le da el foco y lo marca. La dirección no cambia.
  await p.ir("privacidad");
  const indice = p.getByRole("navigation", { name: "En esta página" });
  assert.equal(await indice.locator("[aria-current]").innerText(), "1. Quién es responsable");
  await indice.getByRole("link", { name: "5. Cuánto tiempo los guardamos" }).click();
  await p.waitForFunction(() => document.activeElement?.textContent === "5. Cuánto tiempo los guardamos" && document.querySelector(".en-pagina [aria-current]")?.textContent === document.activeElement.textContent);
  assert.equal(await p.evaluate(() => location.hash), "#/privacidad");
  assert.ok(await p.getByRole("heading", { name: "5. Cuánto tiempo los guardamos" }).evaluate((e) => e.getBoundingClientRect().top >= 48), "queda debajo de la cabecera");
  // En el móvil el índice no cabe a un lado: va arriba, plegado, y lleva a los mismos sitios.
  await p.setViewportSize({ width: 390, height: 664 });
  assert.equal(await indice.isVisible(), false);
  await p.locator(".indice-plegado > summary").click();
  await p.locator(".indice-plegado").getByRole("link", { name: "5. Cuánto tiempo los guardamos" }).click();
  await p.waitForFunction(() => document.activeElement?.tagName === "H2" && document.activeElement.textContent === "5. Cuánto tiempo los guardamos");
  assert.equal(await p.evaluate(() => location.hash), "#/privacidad");
  await p.setViewportSize(MESA.viewport);
  // «Comprobar un texto»: cómo se hace, qué puede contestar y, plegado, la orden y por qué no se puede aquí.
  await p.ir("comprobar");
  await dira(p, /Cómo se comprueba\s+Abre el programa en tu ordenador[\s\S]*Ver el programa[\s\S]*Lleva la marca de esta red\.\s+Es muy probable[\s\S]*No lo sabemos\.[\s\S]*No prueba quién escribió el texto\.\s+La marca se puede copiar o quitar\.\s+Con menos de unas 150 palabras no se puede saber\./);
  await desplegar(p);
  await dira(p, /Guarda el texto en un archivo y escribe:\s+En tu ordenador\s+red detectar texto\.txt[\s\S]*Para buscar la marca hay que partir el texto igual que lo hace la IA\./);
  // En el dibujo cada letrero cabe en su caja y no pisa ningún trazo, en los dos idiomas.
  for (const x of ["en", "es"]) {
    await p.locator(".idioma").click();
    await p.ir("como");
    assert.deepEqual(await p.locator(".caja-dibujo").evaluateAll((cajas) => cajas.flatMap((c) => {
      const r = (e) => e.getBoundingClientRect();
      const caja = r(c.querySelector("rect"));
      return [...c.querySelectorAll("text")].map((t) => [t.textContent, r(t)]).filter(([, a]) => a.left < caja.left + 4 || a.right > caja.right - 4 || a.bottom > caja.bottom ||
        [...c.querySelectorAll("path")].map(r).some((b) => a.left < b.right && b.left < a.right && a.top + 3 < b.bottom && b.top < a.bottom - 3)).map(([q]) => q);
    })), [], x);
  }
  assert.match(await p.locator(".dibujo svg").getAttribute("aria-label"), /sorteo público[\s\S]*Un ordenador los resuelve y otro los repasa[\s\S]*Nueve puestos/);
  await despliega(p);
  await p.getByText("Que alguien de fuera revise los contratos y el programa.").waitFor();
  await p.cerrar();
});

test("programa: empezar, parar, razón de la pausa, 12 palabras, ajustes y chat sin salir", async () => {
  const red = (await (await fetch(`${puertas[0]}/v1/red`)).json()).red;
  const prog = await nuevoPrograma(dist, red);
  const { modelo, equipo, monedas } = structuredClone(prog.estado);
  // Recién instalado: sin bajar la IA, sin probarla y sin haber aceptado nada.
  Object.assign(prog.estado, { modelo: { ...modelo, listo: false }, equipo: { ...equipo, fichas_s_mil: null }, monedas: null });
  const p = await abrir(MESA, `${prog.url}/`, [prog.url, ...puertas]);
  // Se dice qué va a pasar, en tres pasos, y nada que parezca un fallo.
  await dice(p, /^Parado\s+Tu ordenador puede ayudar\.[\s\S]*Empezar[\s\S]*Recupérala antes\s+Tu celda está apagada\.\s+Leer el aviso[\s\S]*Bajar la IA\s+2,6 GB[\s\S]*Probarla\s+Unos 2 minutos$/);
  await p.waitForTimeout(200);
  assert.doesNotMatch(await p.locator("main").innerText(), /sin datos|Sin conexión/);
  await p.foto("programa-primera-mesa", { fullPage: true });
  await p.getByRole("button", { name: "Empezar" }).click();
  await p.locator("dialog").waitFor();
  assert.match(await p.locator("dialog").innerText(), /Gasta luz e internet[\s\S]*nunca preguntas de personas[\s\S]*Puede que nunca valgan nada\. No prometemos cambiarlas por dinero[\s\S]*todavía no se puede enviar a otra persona[\s\S]*Los pagos tardan unos 40 días[\s\S]*públicas para siempre[\s\S]*mayores de 18/);
  await p.getByRole("button", { name: "Ahora no" }).click();
  assert.ok(!prog.pedidos.some(([, r]) => r === "/local/empezar"), "ha empezado sin aceptar");
  await p.getByRole("button", { name: "Empezar" }).click();
  Object.assign(prog.estado, { modelo, equipo, monedas });
  await p.getByRole("button", { name: "Entendido, empezar" }).click();
  await p.getByText("¿Empiezo solo al encender el ordenador?").waitFor();
  await p.getByRole("button", { name: "Sí", exact: true }).click();
  await dice(p, /^Trabajando\s+Examino a la IA con ejercicios públicos\.\s+Mantengo el ordenador despierto[\s\S]*Parar\s+Tu celda está encendida\./);
  for (let i = 0; i < 50 && !prog.ajustes.arranque; i++) await p.waitForTimeout(50); // la página se lo dice al programa por su cuenta
  assert.equal(prog.ajustes.arranque, true);
  assert.equal(prog.ajustes.aviso_aceptado, "2026-12-29");
  assert.match(await p.locator("main").innerText(), /Ejercicios hoy\s+12\s+140 en total\s+Repasos hoy\s+3\s+22 en total\s+Tiempo hoy\s+1\sh\s30\smin\s+17 horas en total[\s\S]*Llevas 162 trabajos entregados\.\s+La siguiente celda se enciende con 1\.000\.[\s\S]*Pendientes de comprobar\s+3,2\s+En tu cartera\s+0[\s\S]*Llegan el \d+ de [a-z]+ de \d{4}, como pronto/);
  assert.deepEqual(await p.locator(".metas li").evaluateAll((l) => l.map((e) => e.className)), ["hecha", "hecha", "hecha", "toca", "", ""]);
  // Un programa de antes no manda lo de siempre: sale solo lo de hoy.
  const deSiempre = prog.estado.siempre;
  delete prog.estado.siempre;
  await p.locator(".metas").waitFor({ state: "detached" });
  assert.doesNotMatch(await p.locator(".de-hoy").innerText(), /en total|Llevas/);
  prog.estado.siempre = deSiempre;
  // Que el planeta se mueva mientras trabaja, y que no se le mueva a quien pide menos movimiento, se mira en portada.mjs.

  for (const [fase, motivo, extra, frase] of [
    ["pausa", "en_uso", { sigue_en_s: null }, /^En pausa\s+Estás usando el ordenador\.\s+Sigo cuando lo dejes 3 minutos\.[\s\S]*Parar\s+Seguir ahora, más despacio\s+Tu celda está apagada\./],
    ["pausa", "sin_enchufe", {}, /^En pausa\s+El ordenador no está enchufado\./],
    ["preparando", "bajando", { progreso: { hechos: 1.2e9, total: 2.62e9, quedan_s: 360 } }, /^Preparando\s+Bajando la IA\.\s+1,2 GB de 2,6 GB\. Faltan unos 6 minutos\./],
    ["error", "disco", { progreso: null, detalle: "Hacen falta 3 GB más." }, /^Problema\s+Falta sitio en el disco\.\s+Hacen falta 3 GB más\.[\s\S]*Probar otra vez\s+Parar/],
    ["error", "motor", { detalle: "La IA no arranca en este ordenador: el motor se ha cerrado." }, /^Problema\s+La IA no arranca en este ordenador\.\s+El motor se ha cerrado\.\s+Lo vuelvo a intentar solo\.[\s\S]*Tu celda está apagada\./],
    ["pausa", "motivo_nuevo", { detalle: "En pausa por otra razón." }, /^En pausa\s+En pausa por otra razón\./],
  ]) {
    Object.assign(prog.estado, { fase, motivo, detalle: null, sigue_en_s: null, progreso: null, ...extra });
    await dice(p, frase);
    if (motivo === "bajando") {
      assert.equal(Math.round(await p.locator(".mando progress").evaluate((e) => e.value)), 46);
      await p.foto("programa-bajando-mesa");
    }
    if (motivo === "motor") {
      // «Probar otra vez» no espera a que le toque: para y empieza.
      const antes = prog.pedidos.length;
      await p.getByRole("button", { name: "Probar otra vez" }).click();
      await dice(p, /^Trabajando/);
      assert.deepEqual(prog.pedidos.slice(antes).filter(([q]) => q === "POST").map(([, r]) => r), ["/local/parar", "/local/empezar"]);
    }
  }
  Object.assign(prog.estado, { fase: "pausa", motivo: "en_uso", detalle: null });
  await p.getByRole("button", { name: "Seguir ahora, más despacio" }).click();
  await hasta(() => prog.pedidos.some(([, r, j]) => r === "/local/empezar" && j.ya === true), "no pide seguir ya");

  // Las 12 palabras: solo al pedirlas y confirmar, y se pueden esconder.
  assert.doesNotMatch(await p.locator("main").innerText(), /luna/);
  // Mientras no estén apuntadas se pide arriba del todo, sin abrir nada; y el plegado dice lo mismo.
  const urge = p.locator(".apuntar");
  assert.match(await urge.innerText(), /^Aún no has apuntado tus 12 palabras\.\s+Si se rompe este ordenador, sin ellas pierdes tus monedas\.\s+Verlas y apuntarlas$/);
  assert.match(await p.locator("details#p-palabras > summary").innerText(), /Tus 12 palabras\s+Aún no has apuntado tus 12 palabras\./);
  await urge.getByRole("button", { name: "Verlas y apuntarlas" }).click();
  await p.getByRole("button", { name: "Estoy a solas, enséñalas" }).waitFor();
  await p.keyboard.press("Escape");
  await p.locator("details#p-palabras > summary").click();
  await p.getByRole("button", { name: "Enseñar mis 12 palabras" }).click();
  assert.ok(!prog.pedidos.some(([, r]) => r === "/local/cartera/palabras"));
  await p.getByRole("button", { name: "Estoy a solas, enséñalas" }).click();
  await p.getByText("luna").waitFor();
  assert.equal(await p.locator(".palabras li").count(), 12);
  assert.equal(await p.locator(".palabras").getAttribute("translate"), "no", "un traductor las cambiaría por otras");
  if (FOTOS) await p.foto("programa-palabras-mesa");
  await p.getByRole("button", { name: "Ya las he apuntado" }).click();
  await p.locator("details#p-palabras > summary").getByText("Dijiste que ya las tienes apuntadas.").waitFor();
  assert.equal(await p.getByText("luna").count(), 0);
  assert.equal(await urge.count(), 0, "sigue pidiendo que las apunte");

  // Lo que no hace falta ver siempre está plegado, con su conclusión a la vista.
  assert.match(await p.locator("details#p-ajustes > summary").innerText(), /Ajustes\s+Se para cuando usas el ordenador\. Solo enchufado\./);
  assert.equal(await p.getByLabel("Tareas a la vez").isVisible(), false);
  await despliega(p);

  await p.getByLabel("Tareas a la vez").selectOption("4");
  await hasta(() => prog.ajustes.huecos === 4, "no guarda las tareas a la vez");
  await p.getByLabel("Trabajar solo si está enchufado").click();
  await hasta(() => prog.ajustes.solo_enchufado === false, "no guarda el interruptor");
  await p.locator("details#p-ajustes > summary").getByText("También con batería.").waitFor();
  await p.getByLabel("Usar en mis preguntas la IA mejorada").click();
  await hasta(() => prog.ajustes.mejora === true, "no guarda que quiere la IA mejorada");
  await p.getByRole("button", { name: "Repetir las cuentas" }).click();
  await p.getByText("Correcto. He repetido las cuentas y coinciden.").waitFor();
  await p.foto("programa-mesa", { fullPage: true });
  await p.getByRole("button", { name: "Parar" }).click();
  await dice(p, /^Parado\s+Pulsa «Empezar» cuando quieras\.\s+Trabajo cuando no usas el ordenador\. Puedes parar cuando quieras\.\s+Empezar\s+Tu celda está apagada\.\s+Ejercicios hoy\s+12\s+140 en total\s+Repasos hoy\s+3\s+22 en total\s+Tiempo hoy\s+1\sh\s30\smin\s+17 horas en total$/);
  // Un doble clic empieza y no para, y con el teclado el foco sigue en el botón.
  const paradas = () => prog.pedidos.filter(([, r]) => r === "/local/parar").length;
  const van = paradas();
  await p.getByRole("button", { name: "Empezar" }).dblclick();
  await dice(p, /^Trabajando/);
  await p.waitForFunction(() => !document.querySelector(".mando .boton").disabled);
  assert.equal(paradas(), van, "el segundo clic ha parado el trabajo");
  await p.getByRole("button", { name: "Parar" }).focus();
  await p.keyboard.press("Enter");
  await dice(p, /^Parado/);
  await p.waitForFunction(() => document.activeElement?.textContent === "Empezar");

  // Chat: encendido «Solo en mi ordenador», nada sale de aquí.
  await p.ir("preguntar");
  const sw = p.getByRole("switch", { name: "Solo en mi ordenador" });
  assert.equal(await sw.isChecked(), true);
  const antes = p.peticiones.length;
  await campo(p).fill("mi DNI es 12345678Z y es un secreto de casa");
  await enviar(p);
  await p.locator(".origen").waitFor({ timeout: 10000 });
  assert.match(await p.locator(".origen").innerText(), /Modelo base: Modelo de prueba E2B, de Creador de prueba, licencia Apache 2\.0; sin cambios[\s\S]*Contestó este ordenador/);
  for (const r of p.peticiones.slice(antes)) assert.equal(new URL(r.url()).origin, prog.url, `ha salido ${r.url()}`);
  await p.foto("programa-chat-mesa");
  // Al apagarlo se pregunta a la red, con aviso, y lo anterior no se envía.
  await sw.click({ force: true });
  await p.getByText("Tu pregunta saldrá de aquí y la leerá quien contesta.").waitFor();
  await campo(p).fill("ahora a la red");
  await enviar(p);
  await aceptar(p);
  await p.locator(".origen").nth(1).waitFor({ timeout: 20000 });
  const enviado = JSON.parse((await leidas()).at(-1));
  assert.deepEqual(enviado.mensajes.slice(1), [{ rol: "usuario", texto: "ahora a la red" }]);
  assert.doesNotMatch((await leidas()).join(), /secreto de casa/);

  await p.ir("comprobar");
  await p.getByLabel("Texto que quieres comprobar").fill("palabra ".repeat(60));
  await p.getByText("Palabras: 60.").waitFor();
  await p.getByRole("button", { name: "Buscar la marca" }).click();
  await p.getByRole("status").getByText("Lleva la marca de esta red.").waitFor();
  assert.match(await p.locator("main").innerText(), /no prueba quién escribió el texto/);
  // Dentro del programa no queda nada instalado que guarde un token viejo.
  assert.equal(await p.evaluate(async () => (await navigator.serviceWorker.getRegistrations()).length), 0);
  await p.cerrar();
});

/** Espera a que algo sea verdad en el programa de mentira: con el ordenador cargado, una petición tarda. */
const hasta = async (f, que) => {
  for (let i = 0; !(await f()); i++) {
    assert.ok(i < 100, que);
    await new Promise((r) => setTimeout(r, 50));
  }
};

/** Espera a que la pieza que manda en «Mi ordenador» diga eso. */
const dice = (p, que) => p.waitForFunction(({ fuente, banderas }) => new RegExp(fuente, banderas).test(document.querySelector(".mando")?.innerText.trim() ?? ""),
  { fuente: que.source, banderas: `${que.flags}i` }, { timeout: 8000 }).catch(async () => assert.match(await p.locator(".mando").innerText(), que));

test("programa: enseñar a la IA, con su aviso, su avance, la pausa y el borrado", async () => {
  const red = (await (await fetch(`${puertas[0]}/v1/red`)).json()).red;
  for (const [n, o] of [["movil", MOVIL], ["mesa", MESA]]) {
    const prog = await nuevoPrograma(dist, red);
    prog.ajustes.aviso_aceptado = "2026-12-29";
    const en = prog.estado.ensenar;
    const p = await abrir(o, `${prog.url}/`, [prog.url, ...puertas]);
    const caja = p.locator("#ensenar");
    const di = (que) => p.waitForFunction(({ fuente }) => new RegExp(fuente).test(document.querySelector("#ensenar")?.innerText.trim() ?? ""), { fuente: que.source }, { timeout: 8000 })
      .catch(async () => assert.match(await caja.innerText(), que));
    await di(/^Enseñar a la IA\s+Pulsa «Enseñar» cuando quieras\.\s+Tu tarjeta gráfica hace ejercicios[\s\S]*Enseñar$/);
    await p.foto(`ensenar-antes-${n}`, { fullPage: true });
    // Antes se lee el aviso. Sin aceptarlo no se pide nada.
    await caja.getByRole("button", { name: "Enseñar", exact: true }).click();
    await p.locator("dialog").waitFor();
    const aviso = await p.locator("dialog").innerText();
    for (const x of [/sin parar\. Gasta bastante luz/, /baja unos 27 GB/, /Nunca recibe preguntas de personas/, /puede que nunca valgan nada/, /públicos para siempre/, /Unsloth/, /mayores de 18/]) assert.match(aviso, x);
    await p.waitForTimeout(150);
    await p.foto(`ensenar-aviso-${n}`);
    await p.getByRole("button", { name: "Ahora no" }).click();
    assert.ok(!prog.pedidos.some(([, r]) => r.startsWith("/local/ensenar")), "ha empezado sin aceptar");
    await caja.getByRole("button", { name: "Enseñar", exact: true }).click();
    await p.getByRole("button", { name: "Entendido, enseñar" }).click();
    await di(/Bajo lo que hace falta\.\s+12 GB de 26,7 GB\. Faltan unos 12 minutos\.[\s\S]*Pausar\s+Parar[\s\S]*La tarjeta no se comparte/);
    assert.deepEqual(prog.pedidos.find(([, r]) => r === "/local/ensenar/empezar")[2], { acepta: "2026-12-30" });
    // La pieza que manda dice lo mismo y no ofrece ayudar a la vez.
    await dice(p, /^Enseñando\s+Este ordenador enseña a la IA\.\s+Mientras tanto no hace nada más\. Aquí debajo ves cómo va\.[\s\S]*Tu celda está encendida\./);
    assert.equal(await p.evaluate(() => getComputedStyle(document.querySelector(".mando-fase"), "::after").backgroundColor), "rgb(38, 201, 155)", "el punto no está en verde");
    assert.equal(await p.getByRole("button", { name: "Empezar" }).count(), 0);
    await p.foto(`ensenar-bajando-${n}`, { fullPage: true });
    Object.assign(en, { fase: "aprendiendo", progreso: null, bajado: 31.4e9, carrera: { id: "a", paso: 41, aportes: 12, dentro: 11, repasos: 3, fichas: 90210 }, total: { carreras: 2, dentro: 54, repasos: 9, fichas: 1290210 } });
    await di(/Aprende de lo que le ha salido bien\.[\s\S]*Aportes que ya cuentan\s+54\s+Entregados, por contar\s+1\s+Repasos a otros\s+9\s+Trozos de palabra aprendidos\s+1\.290\.210$/);
    await p.waitForTimeout(100);
    // La ficha de la IA: lo bajado para enseñar es lo mismo con lo que se contesta. Y mientras se enseña no habla de contestar.
    await despliega(p);
    const ficha = p.locator("details#p-la-ia");
    const enFicha = (que, no) => hasta(async () => que.test(await ficha.innerText()) && !no?.test(await ficha.innerText()), `la ficha no dice ${que}, o dice ${no}`);
    Object.assign(prog.estado.modelo, { bytes: 38e6, listo: false, en_disco: 22.4e9 });
    prog.estado.red.conectado = false;
    await enFicha(/En el disco\s+22,4 GB[\s\S]*Red\s+Conectado/, /Aún no está|Velocidad|Tareas a la vez|al trabajar/);
    // Con el modelo grande el programa no anuncia ninguna IA mejorada, y el ajuste no sale.
    const mejorada = () => p.getByText("Usar en mis preguntas la IA mejorada").count();
    assert.equal(await mejorada(), 1);
    prog.estado.funciones = prog.estado.funciones.filter((x) => x !== "mejora");
    await hasta(async () => !(await mejorada()), "el ajuste de la IA mejorada sigue ahí");
    await p.foto(`ensenar-aprendiendo-${n}`, { fullPage: true });
    const ingles = await abrir(o, `${prog.url}/`, [prog.url, ...puertas]);
    await ingles.locator("[lang=en]").first().click();
    await ingles.locator("details#p-la-ia").waitFor();
    await despliega(ingles);
    await hasta(async () => /On the disk\s+22\.4 GB[\s\S]*Network\s+Connected/.test(await ingles.locator("main").innerText()), "la ficha en inglés");
    await ingles.foto(`ensenar-aprendiendo-en-${n}`, { fullPage: true });
    assert.equal(await ingles.evaluate(() => document.documentElement.scrollWidth > innerWidth), false, "en inglés la página se sale por un lado");
    await ingles.cerrar();
    // Pausa y sigue; el foco no se pierde al cambiar los botones.
    await caja.getByRole("button", { name: "Pausar" }).click();
    await di(/En pausa\.\s+La tarjeta queda libre[\s\S]*Seguir\s+Parar/);
    await enFicha(/En el disco\s+22,4 GB[\s\S]*Velocidad[\s\S]*Tareas a la vez[\s\S]*Se conecta al trabajar/);
    await p.waitForFunction(() => document.activeElement?.closest("#ensenar") !== null, null, { timeout: 3000 });
    await caja.getByRole("button", { name: "Seguir" }).click();
    await di(/Pongo en marcha la IA en tu tarjeta\.\s+Tarda unos minutos\./);
    // Un fallo, en una frase y sin perder los botones.
    Object.assign(en, { fase: "error", error: "La mesa no contesta." });
    await di(/Hay un problema\.\s+La mesa no contesta\.\s+Lo vuelvo a intentar solo\.\s+Pausar\s+Parar/);
    await caja.getByRole("button", { name: "Parar" }).click();
    await di(/Paro\. Antes entrego lo que tengo hecho\.\s+Puede tardar un minuto y medio\./);
    assert.equal(await caja.getByRole("button").count(), 0, "mientras entrega no hay nada que pulsar");
    Object.assign(en, { fase: "parado", carrera: null, error: "" });
    await di(/Enseñar\s+Borrar lo bajado \(31,4 GB\)/);
    // La segunda vez no repite el aviso. Si el programa dice que no, se lee por qué.
    prog.noEnsena = { error: "parando", detalle: "Todavía estoy entregando lo de antes. Espera un momento y vuelve a pulsar." };
    await caja.getByRole("button", { name: "Enseñar", exact: true }).click();
    await di(/Todavía estoy entregando lo de antes\./);
    prog.noEnsena = null;
    await caja.getByRole("button", { name: /Borrar lo bajado/ }).click();
    await p.getByText("Tu cartera no se toca.").waitFor();
    await p.getByRole("button", { name: "Borrar", exact: true }).click();
    await hasta(() => en.bajado === 0, "no se ha borrado");
    await di(/Enseñar\s+Aportes que ya cuentan/);
    // Donde no se puede, el sitio del botón dice por qué.
    prog.estado.sistema = "windows";
    Object.assign(en, { puede: false, motivo: "Enseñar todavía es solo para ordenadores con Linux y una tarjeta gráfica de NVIDIA.", otra: "x" });
    await di(/Enseñar todavía es solo para ordenadores con Linux y una tarjeta gráfica de NVIDIA\.\s+Si tiene memoria bastante, sí puedes ayudar de la otra forma/);
    assert.equal(await caja.getByRole("button").count(), 0);
    await p.foto(`ensenar-windows-${n}`, { fullPage: true });
    assert.equal(await p.evaluate(() => document.documentElement.scrollWidth > innerWidth), false, "la página se sale por un lado");
    await p.cerrar();
  }
});

test("las IA: cuál contesta, cuáles aspiran, quién les enseña, qué nota sacaron y qué practican", async () => {
  await modos("normal", "normal");
  for (const [n, o] of [["movil", MOVIL], ["mesa", MESA]]) {
    const p = await abrir(o, `${puertas[0]}/#/ias`);
    await p.locator(".ia").first().waitFor();
    // Sin abrir nada: quién contesta, cuánto ha mejorado, en qué semana y cuántos le enseñan; y por dónde va cada una. La meta, una sola.
    await dira(p, /La que contesta ahora\s+Pequeña de prueba\s+Ha mejorado\s+\+2,4\s+aciertos de\scada\s100, como\spoco\s+Último examen\s+Semana 3\s+Le enseñan ahora\s+4\s+ordenadores\s+Enséñale tú/i);
    await dira(p, /La carrera por su sitio[\s\S]*Aciertos más que ella, de cada 100\. Como poco\.\s+Para ganar: 5\s+Grande de prueba\s+al menos 5,3\s+«De fuera»\s+sin examen/);
    assert.equal(await p.getByText(/Para ganar:/).filter({ visible: true }).count(), 1);
    /** Si la corredora ha pasado la raya. */
    const pasa = (nombre) => p.locator(".corredora", { hasText: nombre }).evaluate((e) => {
      const raya = e.querySelector(".pista").getBoundingClientRect().left + parseFloat(getComputedStyle(e.querySelector(".pista"), "::after").left);
      const r = e.querySelector(".pista b").getBoundingClientRect();
      return r.left + r.width / 2 > raya;
    });
    await p.locator(".corredora").last().scrollIntoViewIfNeeded(); // en el móvil la carrera va debajo, y echa a correr al llegar a ella
    await p.waitForTimeout(1700); // llegan a su sitio y se quedan quietas
    assert.deepEqual([await pasa("Grande de prueba"), await pasa("De fuera")], [true, false]);
    await desplegar(p);
    const texto = await p.locator("main").innerText();
    for (const x of [/La creó Creador de prueba, con licencia Apache-2\.0\./, /Le enseñan 4 ordenadores\. Van por el paso 41\./, /En el examen de la semana 3 contestó mejor que antes\. De cada 100 preguntas acertó al menos 2,4 más\./,
      /una tarjeta de NVIDIA de 16\sGB y 16\sGB de memoria/, /Grande de prueba[\s\S]*Quien reparte el trabajo dice que le enseña 1 ordenador, y que va por el paso 12\. Sin comprobar\.\s+En el examen de la semana 3 superó a la que contestaba\. De cada 100 preguntas acertó al menos 5,3 más\./,
      /Ahora no le enseña nadie\.\s+Todavía no tiene la nota de ningún examen\./, /solo da monedas las semanas en que supera a la que contesta\./, /La presentó la cartera 0x[0-9a-f]{6}…[0-9a-f]{6} el/,
      // Las condiciones, que antes no se decían: quien enseña esperaba un cambio que no llegaba.
      /Por 5 puntos\. Si es otro modelo, dos veces\.[\s\S]*dos semanas seguidas[\s\S]*seis de los nueve puestos[\s\S]*se anuncia \d+ \S+ antes[\s\S]*pasan unos \d+ \S+\./]) assert.match(texto, x);
    // Lo que escribe quien presenta una es texto, y solo texto.
    assert.equal(await p.locator(".ia h3 b").count(), 0);
    assert.match(texto, /«De fuera»/);
    const grande = p.locator(".ia", { hasText: "Grande de prueba" });
    assert.match(await grande.innerText(), /Qué practica\s+Cuentas con decimales\s+Leer una tabla en espiral/);
    // En internet no se le puede enseñar: se dice la orden. A la que contesta, desde la página de ayudar.
    assert.match(await grande.innerText(), /Enseñarle\s+Con el programa instalado[\s\S]*red ensena --a bbbbbbbbbbbb[\s\S]*\.deb[^\n]*«colmena»/);
    assert.equal(await p.getByRole("link", { name: "Enséñale tú" }).getAttribute("href"), "#/ayudar");
    assert.match(texto, /red aspirante presentar asp\.json/);
    assert.equal(await p.locator("input[type=file]").count(), 0);
    await p.foto(`ias-${n}`, { fullPage: true });
    await p.cerrar();
  }
  // La raya la manda la puerta. Y lo que ya estaba pintado no se rehace: lo abierto sigue abierto.
  const c = await nav.newContext({ ...MOVIL, serviceWorkers: "block" });
  const w = await c.newPage();
  await w.clock.install();
  let minimo = 8000;
  await w.route("**/v1/ias", async (r) => {
    const j = await (await r.fetch()).json();
    return r.fulfill({ json: { ...j, ias: j.ias.map((x) => (x.contesta ? x : { ...x, minimo })) } });
  });
  await w.goto(`${puertas[0]}/#/ias`);
  await dira(w, /Para ganar: 8/);
  const fila = w.locator(".corredora", { hasText: "Grande de prueba" });
  assert.equal(await fila.locator(".cifra-pista.gana").count(), 0, "con 5,3 no llega a 8");
  await fila.locator("summary").first().click();
  await fila.evaluate((e) => (e.marca = true));
  minimo = 5000;
  const otra = w.waitForResponse((r) => r.url().endsWith("/v1/ias"));
  await w.clock.runFor(31_000);
  await otra;
  await dira(w, /Para ganar: 5/);
  assert.deepEqual([await fila.evaluate((e) => [e.marca, e.open]), await fila.locator(".cifra-pista.gana").count()], [[true, true], 1]);
  await c.close();
  // Si ninguna puerta lo sabe, se dice. Sin red, que todavía no está abierta: no es una avería. En los dos casos, cómo fue la que ya pasó, dicho como prueba nuestra.
  const ejemplo = /Para ganar: 5\s+Semana 9\s+al menos 21,5\s+Semana 10\s+al menos 26,7\s+Fue en una red cerrada nuestra[\s\S]*ordenadores que alquilamos/;
  await modos("sin_estado", "sin_estado");
  const p = await abrir(MESA, `${puertas[0]}/#/ias`);
  await p.getByText("Ahora no contesta ningún servidor que lo sepa.").waitFor();
  assert.equal(await p.locator(".ia").count(), 0);
  await dira(p, ejemplo);
  await p.cerrar();
  await modos("normal", "normal");
  const x = await nav.newContext({ ...MOVIL, serviceWorkers: "block" });
  const s = await x.newPage();
  await s.route("**/v1/red", (r) => r.fulfill({ status: 404, json: { error: "sin_red" } }));
  await s.goto(`${puertas[0]}/#/ias`);
  await dira(s, /Todavía no hay ninguna red abierta\./);
  await dira(s, ejemplo);
  assert.doesNotMatch(await s.locator("main").innerText(), /no contesta ningún servidor/);
  await s.goto(`${puertas[0]}/#/ayudar`);
  await dira(s, /Todavía no publicado\s+Aparecerá aquí, con su código SHA-256\. La red todavía no está abierta\./);
  await x.close();
});

test("programa: elegir a qué IA se enseña, con lo que pide cada una, y presentar otra desde su fichero", async () => {
  const red = (await (await fetch(`${puertas[0]}/v1/red`)).json()).red;
  const prog = await nuevoPrograma(dist, red);
  prog.ajustes.aviso_aceptado = "2026-12-29";
  const en = prog.estado.ensenar;
  const no = "Tu tarjeta (RTX 4060 Ti) tiene 16 GB y para enseñar hace falta una de 24.";
  en.cuales = [["", "Pequeña de prueba", 2.7e9, 16, 15, true], ["b".repeat(64), "Grande de prueba", 22.4e9, 24, 31, false]].map(([id, nombre, bytes, tarjeta_gb, memoria_gb, puede]) => ({ id, nombre, bytes, pide: { tarjeta_gb, memoria_gb }, puede, motivo: puede ? "Puede." : no, ajena: false }));
  const p = await abrir(MESA, `${prog.url}/`, [prog.url, ...puertas]);
  const caja = p.locator("#ensenar");
  const lista = caja.getByLabel("A qué IA enseñas");
  await lista.waitFor();
  assert.deepEqual(await lista.locator("option").allInnerTexts(), ["La que contesta ahora: Pequeña de prueba", "Grande de prueba"]);
  assert.match(await caja.innerText(), /una tarjeta de NVIDIA de 16\sGB y 16\sGB de memoria\. Baja 2,7 GB\./);
  assert.doesNotMatch(await caja.innerText(), /solo da monedas/);
  await p.foto("elegir-ia", { fullPage: true });
  // La grande no cabe en esta tarjeta: se dice por qué, y a cuál sí puede enseñar. Con un botón se vuelve a esa.
  await lista.selectOption({ label: "Grande de prueba" });
  await hasta(async () => /Este ordenador no puede enseñar a la elegida\. A «Pequeña de prueba», sí\.\s+Tu tarjeta[\s\S]*hace falta una de 24\.[\s\S]*24\sGB y 32\sGB de memoria\. Baja 22,4 GB\. Enseñar a una que aspira solo da monedas/.test(await caja.innerText()), "no dice qué pide la grande");
  assert.deepEqual(prog.pedidos.findLast(([, r]) => r === "/local/ensenar/elegir")[2], { a: "b".repeat(64) });
  assert.equal(await caja.getByRole("button", { name: "Enseñar", exact: true }).isVisible(), false);
  await p.foto("elegir-ia-no-cabe", { fullPage: true });
  await caja.getByRole("button", { name: "Elegir la que sí puede" }).click();
  await hasta(async () => (await lista.inputValue()) === "", "no ha vuelto a la que sí puede");
  assert.deepEqual(prog.pedidos.findLast(([, r]) => r === "/local/ensenar/elegir")[2], { a: "" });
  await caja.getByRole("button", { name: "Enseñar", exact: true }).click();
  await p.getByRole("button", { name: "Entendido, enseñar" }).click();
  await hasta(async () => lista.isDisabled(), "se puede cambiar de IA mientras se enseña");
  Object.assign(en, { encendido: false, fase: "parado", progreso: null });
  // Desde la página de las IA se elige con un botón.
  en.cuales[1].puede = true;
  await caja.getByRole("link", { name: "Ver las IA que hay" }).click();
  const suya = p.locator(".ia", { hasText: "Grande de prueba" });
  await suya.locator("summary").first().click();
  const ensenarle = suya.getByRole("button", { name: "Enseñarle" });
  // Buscar su fichero puede tardar: se dice, y dos toques son una sola petición. Si falla, la razón sale junto al botón, y se puede volver a probar.
  const veces = () => prog.pedidos.filter(([, r]) => r === "/local/ensenar/elegir").length;
  const antes = veces();
  prog.tardaElegir = 900;
  const cuales = en.cuales.splice(1, 1);
  await ensenarle.click();
  await suya.getByText("Busco su fichero. Puede tardar un minuto.").waitFor();
  assert.equal(await ensenarle.isDisabled(), true);
  await ensenarle.click({ force: true }).catch(() => {});
  await suya.getByText("No encuentro ninguna aspirante que empiece por ahí.").waitFor();
  assert.deepEqual([veces() - antes, await ensenarle.isDisabled(), await p.getByText("Busco su fichero").count()], [1, false, 0]);
  en.cuales.push(...cuales);
  await ensenarle.click();
  await hasta(async () => (await lista.inputValue().catch(() => "")) === "b".repeat(64), "no ha elegido la que se ha pulsado");
  // Y se presenta otra desde su fichero.
  await p.ir("ias");
  await p.locator("#p-presentar > summary").click();
  await p.locator("input[type=file]").setInputFiles({ name: "asp.json", mimeType: "application/json", buffer: Buffer.from('{"nombre":"La mía"}') });
  await p.getByText("Presentada: La mía.").waitFor();
  assert.match(await p.locator("main").innerText(), /red mesa --abrir --aspirante dddddddddddd/);
  await p.foto("presentar-ia", { fullPage: true });
  await p.locator("input[type=file]").setInputFiles({ name: "foto.json", mimeType: "application/json", buffer: Buffer.from("no") });
  await p.getByText("Ese fichero no es el de una aspirante.").waitFor();
  assert.deepEqual(prog.pedidos.filter(([, r]) => r === "/local/aspirantes/presentar").map((x) => x[2].fichero), ['{"nombre":"La mía"}', "no"]);
  await p.cerrar();
});

test("programa: la página pregunta ella misma a las puertas con https, y dice que la red contesta", async () => {
  await modos("normal", "normal");
  const [clave, cert] = ["clave.pem", "cert.pem"].map((x) => join(carpeta, x));
  execFileSync("openssl", ["req", "-x509", "-newkey", "rsa:2048", "-nodes", "-keyout", clave, "-out", cert, "-subj", "/CN=localhost", "-days", "2"], { stdio: "ignore" });
  // La puerta de mentira, detrás de un https que solo pasa lo que le piden.
  const seguro = https.createServer({ key: readFileSync(clave), cert: readFileSync(cert) }, (q, r) => {
    const x = http.request(`${puertas[0]}${q.url}`, { method: q.method, headers: { ...q.headers, host: new URL(puertas[0]).host } }, (y) => (r.writeHead(y.statusCode, y.headers), y.pipe(r)));
    q.pipe(x);
  });
  programas.push({ cerrar: () => (seguro.closeAllConnections(), seguro.close()) });
  await new Promise((bien) => seguro.listen(0, "localhost", bien));
  const u = `https://localhost:${seguro.address().port}`;
  const red = { ...(await (await fetch(`${puertas[0]}/v1/red`)).json()).red, puertas: [u] };
  const prog = await nuevoPrograma(dist, red);
  const p = await abrir({ ...MESA, ignoreHTTPSErrors: true }, `${prog.url}/`, [prog.url, u, ...puertas]);
  await hasta(async () => /Conectado[\s\S]*1 de 1 servidores/.test(await p.locator("#linea").innerText()), "la línea de abajo no ve la puerta con https");
  assert.ok(p.peticiones.some((r) => r.url() === `${u}/v1/estado`), "no la ha preguntado la página");
  await p.cerrar();
});

test("programa: solo dice lo que es verdad cuando no se puede ayudar, y qué hacer", async () => {
  const red = (await (await fetch(`${puertas[0]}/v1/red`)).json()).red;
  const roto = { codigo: "cartera", texto: "No puedo abrir tu cartera: el fichero de la cartera está estropeado." };
  const sinTrabajar = ["chat", "ajustes", "recuperar", "salir"];
  for (const [nombre, laRed, cambio, si, no] of [
    ["sin-red", null, { funciones: [...sinTrabajar, "cartera"], monedas: null }, /^Parado\s+Este programa aún no trae ninguna red\.[\s\S]*Preguntar a la IA$/, /Empezar/],
    ["cartera-rota", red, { funciones: sinTrabajar, monedas: null, avisos: [roto] }, /^Problema\s+Hay que recuperar tu cartera\.\s+No puedo abrir tu cartera: el fichero de la cartera está estropeado\.\s+Recuperar con mis 12 palabras$/, /Empezar|ninguna red/],
    ["version-vieja", red, { encendido: true, fase: "error", motivo: "version", detalle: "Esta versión es antigua y la red ya no la admite.",
      actualizacion: { version: "0.2.0", bytes: 31e6, notas: "Arreglos.", estado: "disponible" } }, /^Problema\s+Hay que actualizar el programa\.\s+Esta versión es antigua y la red ya no la admite\.[\s\S]*Actualizar ahora\s+Parar\s+Tu celda está apagada\./, /Empezar|ninguna red/],
  ]) {
    const prog = await nuevoPrograma(dist, laRed);
    Object.assign(prog.estado, cambio);
    prog.ajustes.aviso_aceptado = "2026-12-29";
    for (const [n, o] of [["mesa", MESA], ["movil", { ...MOVIL, viewport: { width: 320, height: 700 } }]]) {
      const p = await abrir(o, `${prog.url}/`, [prog.url, ...puertas]);
      await dice(p, si);
      const t = await p.locator("main").innerText();
      assert.doesNotMatch(t, no, `${nombre}: habla de algo que no está`);
      assert.equal(t.match(/estropeado/g)?.length ?? 0, nombre === "cartera-rota" ? 1 : 0, "la misma razón, una sola vez");
      assert.ok((await p.evaluate(() => document.documentElement.scrollWidth)) <= o.viewport.width);
      assert.deepEqual(await p.evaluate(revisar), []);
      await p.foto(`programa-${nombre}-${n}`, { fullPage: true });
      if (n === "mesa" && nombre === "version-vieja") {
        await p.getByRole("button", { name: "Actualizar ahora" }).click();
        await hasta(() => prog.pedidos.some(([, r]) => r === "/local/actualizar"), "no pide actualizar");
        // Al reiniciarse deja de contestar: eso no es una avería, y nada de lo de antes sigue en la pantalla.
        prog.estado.actualizacion.estado = "lista";
        await p.getByText("Lista. El programa se reinicia solo. Si enseñas, antes entrega lo hecho.").waitFor();
        prog.cerrar();
        await dice(p, /^Sin contacto\s+El programa se está actualizando\.\s+La versión nueva se abre sola en otra ventana\. Si enseñabas, antes entrego lo hecho: puede tardar minuto y medio\./);
        assert.doesNotMatch(await p.locator("main").innerText(), /monedas|Ajustes/i);
        await p.cerrar();
        break;
      }
      await p.cerrar();
    }
  }
});

test("programa: de cada versión nueva dice quién responde, y se instala justo la que se pulsa", async () => {
  const red = (await (await fetch(`${puertas[0]}/v1/red`)).json()).red;
  const prog = await nuevoPrograma(dist, red);
  prog.ajustes.aviso_aceptado = "2026-12-29";
  const una = (version, aprueban, sha) => ({ version, bytes: 31e6, notas: `Notas de la ${version}.`, estado: "disponible", aprueban, sha256: sha.repeat(64) });
  const p = await abrir(MESA, `${prog.url}/`, [prog.url, ...puertas]);
  const paneles = p.locator(".novedad");
  const PUESTOS = /La han aprobado los nueve puestos de la red: seis firmas o más y un plazo de aviso público\./;
  const CLAVES = /La firma quien hizo este programa\. Los nueve puestos de la red no la han aprobado\./;
  // Los dos responden de la misma: una sola.
  prog.estado.actualizacion = { ...una("0.3.0", ["puestos", "claves"], "a"), de_casa: 9 };
  await p.getByText("La firma quien hizo este programa y la han aprobado los nueve puestos de la red. Entonces, 9 de los nueve eran todavía los que puso quien hizo este programa.").waitFor();
  assert.equal(await paneles.count(), 1);
  // Cada uno responde de una: se ven las dos, primero la de los puestos, y ninguna tapa a la otra.
  Object.assign(prog.estado, { actualizacion: una("0.3.0", ["puestos"], "a"), otra_version: una("9.9.9", ["claves"], "b") });
  await p.waitForFunction(() => document.querySelectorAll(".novedad").length === 2);
  assert.match(await paneles.nth(0).innerText(), /0\.3\.0/);
  assert.match(await paneles.nth(0).innerText(), PUESTOS);
  assert.match(await paneles.nth(1).innerText(), /9\.9\.9/);
  assert.match(await paneles.nth(1).innerText(), CLAVES);
  await p.foto("programa-dos-versiones-mesa", { fullPage: true });
  assert.ok(!prog.pedidos.some(([, r]) => r === "/local/actualizar"), "ha instalado algo sin que nadie lo pulse");
  for (const [i, sha] of [[1, "b"], [0, "a"]]) {
    await paneles.nth(i).getByRole("button", { name: "Actualizar ahora" }).click();
    await hasta(() => prog.pedidos.some(([, r, c]) => r === "/local/actualizar" && c.sha256 === sha.repeat(64)), `no pide la ${i}`);
  }
  // Un programa de antes no dice quién: solo las firmaban las claves.
  Object.assign(prog.estado, { actualizacion: { version: "0.2.0", bytes: 1, notas: "", estado: "disponible" }, otra_version: null });
  await p.waitForFunction(() => document.querySelectorAll(".novedad").length === 1);
  assert.match(await paneles.innerText(), CLAVES);
  await p.cerrar();
});

test("programa: recuperar la cartera con las 12 palabras, con teclado, pegando y sin dejar rastro", async () => {
  const red = (await (await fetch(`${puertas[0]}/v1/red`)).json()).red;
  for (const [n, o] of [["mesa", MESA], ["movil", MOVIL]]) {
    const prog = await nuevoPrograma(dist, red);
    const buenas = prog.otra.palabras;
    const pedidos = () => prog.pedidos.filter(([, r]) => r === "/local/cartera/recuperar").map((x) => x[2]);
    const p = await abrir(o, `${prog.url}/`, [prog.url, ...puertas]);
    const casilla = (i) => p.getByLabel(`Palabra ${i}`, { exact: true });
    const enCasillas = () => p.locator(".casillas input").evaluateAll((l) => l.map((e) => e.value));
    await p.locator("details#p-palabras > summary").click();
    await p.getByRole("link", { name: "Tengo otras 12 palabras" }).click();
    await p.getByRole("heading", { name: "Recuperar mi cartera" }).waitFor();
    // Ni corrector, ni traductor, ni sugerencias, ni lo que recuerde el navegador.
    for (const e of await p.locator(".casillas input").evaluateAll((l) => l.map((x) => ["autocomplete", "autocorrect", "autocapitalize", "spellcheck", "writingsuggestions", "translate"].map((a) => x.getAttribute(a)).join()))) {
      assert.equal(e, "off,off,none,false,false,no");
    }
    await p.foto(`programa-recuperar-${n}`, { fullPage: true });
    // Escritas a mano, el espacio pasa a la siguiente. La que no existe se marca al salir de ella.
    await casilla(1).focus();
    await p.keyboard.type("VOZ gata tren ");
    await p.locator('input[aria-invalid="true"]').waitFor();
    assert.deepEqual((await enCasillas()).slice(0, 4), ["voz", "gata", "tren", ""]);
    await p.getByText("La palabra 2 no existe. Mira cómo la apuntaste.").waitFor();
    assert.equal(await p.locator(".doce-celdas i").evaluateAll((l) => l.map((e) => e.className || "no").join(" ")), `si mal si${" no".repeat(9)}`); // una celda por palabra: cuántas van, nunca cuáles son
    await p.keyboard.press("Enter");
    await p.waitForFunction(() => document.activeElement.getAttribute("aria-label") === "Palabra 2"); // la que hay que arreglar
    await p.foto(`programa-recuperar-mala-${n}`, { fullPage: true });
    await casilla(2).fill("gato");
    await casilla(4).focus();
    await p.waitForFunction(() => !document.querySelector("input[aria-invalid]"));
    await p.getByRole("button", { name: "Seguir" }).click();
    await p.getByText("Faltan 9 palabras.").waitFor();
    // Intro pasa a la siguiente vacía sin protestar.
    await casilla(4).fill("mar");
    await p.keyboard.press("Enter");
    await p.waitForFunction(() => document.activeElement.getAttribute("aria-label") === "Palabra 5" && document.querySelector("#mal-palabras").hidden);
    // Pegadas, en columna y con números, valen desde cualquier casilla. En otro orden existen, pero no abren nada.
    await pegar(casilla(6), [...buenas.slice(1), buenas[0]].map((w, i) => `${i + 1}. ${w}`).join("\n"));
    await p.getByText("Todas existen, pero juntas no son de ninguna cartera.").waitFor();
    await pegar(casilla(6), buenas.map((w, i) => `${i + 1}. ${w}`).join("\n"));
    assert.deepEqual(await enCasillas(), buenas);
    // Se enseña cuál es y qué pasa con la que hay. Sin confirmar no se cambia nada.
    await p.getByRole("button", { name: "Seguir" }).click();
    await p.getByRole("heading", { name: "Esta es la cartera de esas palabras" }).waitFor();
    const t = await p.locator("main").innerText();
    assert.ok(t.replace(/\s/g, "").includes(prog.otra.cuenta), "no enseña la dirección entera");
    assert.match(t, /hay ahora otra cartera: 0xababab…ababab\. No se borra: se guarda aparte[\s\S]*Aún no has apuntado las 12 palabras de la que hay ahora/);
    assert.doesNotMatch(t, /gato/, "las palabras siguen a la vista");
    assert.ok(pedidos().every((x) => x.confirmo === undefined));
    await p.foto(`programa-recuperar-confirmar-${n}`, { fullPage: true });
    await p.getByRole("button", { name: "Cambiar las palabras" }).click();
    assert.deepEqual(await enCasillas(), buenas);
    await p.getByRole("button", { name: "Seguir" }).click();
    prog.noRecupera = { error: "a_medias", detalle: "x" };
    await p.getByRole("button", { name: "Usar esta cartera" }).click();
    await p.getByText("Tienes un pago o una recarga sin terminar.").waitFor();
    prog.noRecupera = null;
    await p.getByRole("button", { name: "Usar esta cartera" }).click();
    await p.getByText("Hecho. Este ordenador ya usa tu cartera.").waitFor();
    assert.match(await p.locator("main").innerText(), /«cartera-apartada-1\.json»[\s\S]*Verás tus monedas cuando empieces a ayudar/);
    assert.deepEqual(pedidos().at(-1), { palabras: buenas, confirmo: true });
    await p.foto(`programa-recuperar-hecho-${n}`, { fullPage: true });
    // De las palabras no queda nada: ni en la página, ni guardado, ni en una dirección, ni fuera del programa.
    assert.equal(await p.evaluate((w) => new RegExp(w.join("|"), "i").test(document.title + document.body.outerHTML + JSON.stringify({ ...localStorage, ...sessionStorage }) + location.href), buenas.filter((w) => w.length > 3)), false); // la cabecera no: lleva siempre el título de la portada, que dice «tu casa»
    for (const r of p.peticiones) if (/gato/.test(decodeURIComponent(r.url()) + (r.postData() ?? ""))) assert.equal(r.url(), `${prog.url}/local/cartera/recuperar`);
    await p.getByRole("button", { name: "Volver a Mi ordenador" }).click();
    await p.getByText("Dijiste que ya las tienes apuntadas.").waitFor();
    // Las de la cartera que ya hay no cambian nada. Y al salir se olvidan.
    await p.ir("recuperar");
    assert.deepEqual(await enCasillas(), Array(12).fill(""));
    await pegar(casilla(1), buenas.join(" "));
    const antes = pedidos().length;
    await p.getByRole("button", { name: "Seguir" }).click();
    await p.getByText("Es la cartera que ya usa este ordenador.").waitFor();
    assert.ok(pedidos().slice(antes).every((x) => !x.confirmo));
    await p.cerrar();
  }
  // En internet esta pantalla no existe.
  const w = await abrir(MESA, `${puertas[0]}/#/recuperar`);
  await w.getByRole("heading", { name: "Esta página no existe" }).waitFor();
  for (const p of ["constructor", "toString", "__proto__"]) { // las tiene cualquier objeto: dejaban la pantalla en blanco hasta recargar
    await w.goto(`${puertas[0]}/#/${p}`);
    await w.waitForFunction(() => document.querySelector("main h1")?.textContent === "Esta página no existe", null, { timeout: 5000 });
    await w.goto(`${puertas[0]}/#/estado`);
    await w.waitForFunction(() => document.querySelector("main h1")?.textContent !== "Esta página no existe", null, { timeout: 5000 });
  }
  assert.equal(await w.locator("input").count(), 0);
  await w.cerrar();
});

test("programa: comprobar que las 12 palabras abren la copia de las llaves, sin dejar rastro", async () => {
  const red = (await (await fetch(`${puertas[0]}/v1/red`)).json()).red;
  for (const [n, o] of [["mesa", MESA], ["movil", MOVIL]]) {
    const prog = await nuevoPrograma(dist, red);
    const p = await abrir(o, `${prog.url}/`, [prog.url, ...puertas]);
    const elegir = (nombre, texto) => p.locator("#fichero-copia").setInputFiles({ name: nombre, mimeType: "application/json", buffer: Buffer.from(texto) });
    const pegadas = (l) => pegar(p.getByLabel("Palabra 1", { exact: true }), l.join(" "));
    // Está recogido: a casi nadie le hace falta. El código se puede copiar entero.
    await p.locator("details#p-palabras > summary").click();
    await p.getByText("Llevo los servidores del proyecto").click();
    assert.match(await p.locator("main").innerText(), /Antes de darlo, apunta tus 12 palabras en papel\.[\s\S]*BBFK-HH91-[\s\S]*-CY89/);
    await p.foto(`programa-copia-codigo-${n}`, { fullPage: true });
    await p.getByRole("link", { name: "Comprobar una copia de llaves" }).click();
    await p.getByRole("heading", { name: "Comprobar una copia de llaves" }).waitFor();
    await elegir("foto.json", "{}");
    await p.getByText("Ese fichero no es una copia de las llaves, o está estropeado.").waitFor();
    await elegir("grande.json", " ".repeat(70_000));
    await p.getByText("Ese fichero no es una copia de las llaves.", { exact: true }).waitFor();
    await elegir("copia-llaves-2026-12-30.json", '{"paquetes":[1]}');
    await p.getByText("La cartera de este ordenador").waitFor();
    await p.foto(`programa-copia-palabras-${n}`, { fullPage: true });
    await p.getByRole("button", { name: "Comprobar", exact: true }).click();
    await p.getByText("Faltan 12 palabras.").waitFor();
    await pegadas(prog.otra.palabras);
    await p.getByRole("button", { name: "Comprobar", exact: true }).click();
    await p.getByText("Esas palabras son de otra cartera. Esta copia no se abre con ellas.").waitFor();
    await pegadas(prog.palabras);
    await p.getByRole("button", { name: "Comprobar", exact: true }).click();
    await p.getByRole("heading", { name: "Tus palabras abren las llaves de los nueve puestos" }).waitFor();
    const t = await p.locator("main").innerText();
    assert.match(t, /Mándanos esta huella\.[\s\S]*0a1b2c3d[\s\S]*nunca junto al fichero/);
    assert.doesNotMatch(t, /luna|gato/, "las palabras siguen a la vista");
    assert.equal(await p.locator(".casillas").count(), 0);
    assert.deepEqual(prohibidas(t, "es"), []);
    await p.mouse.move(2, 2); // el botón que sale queda justo debajo del ratón: se mide como está sin nadie encima
    assert.deepEqual(await p.evaluate(revisar), []);
    assert.ok((await p.evaluate(() => document.documentElement.scrollWidth)) <= o.viewport.width);
    await p.foto(`programa-copia-bien-${n}`, { fullPage: true });
    // Al entrar otra vez se empieza de cero.
    await p.getByRole("button", { name: "Volver a Mi ordenador" }).click();
    await p.getByRole("button", { name: "Empezar" }).waitFor();
    await p.ir("copia");
    await p.getByRole("button", { name: "Cancelar" }).waitFor();
    assert.equal(await p.locator(".casillas").count(), 0);
    await p.cerrar();
  }
});

test("programa: gastar monedas para pasar antes, solo si se enciende; en internet no sale", async () => {
  const red = (await (await fetch(`${puertas[0]}/v1/red`)).json()).red;
  const w = await abrir(MESA);
  await campo(w).waitFor();
  assert.equal(await w.getByRole("switch").count(), 0);
  assert.equal(await w.locator(".gastar").count(), 0);
  await despliega(w);
  assert.doesNotMatch(await w.locator("main").innerText(), /recargar|usar mis monedas|crédito/i);
  await w.cerrar();
  for (const [nombre, opciones] of [["mesa", MESA], ["movil", MOVIL]]) {
    const prog = await nuevoPrograma(dist, red);
    prog.cartera.saldo = "7000000000000000000";
    const p = await abrir(opciones, `${prog.url}/#/preguntar`, [prog.url, ...puertas]);
    const usar = p.getByRole("switch", { name: "Usar mis monedas para pasar antes" });
    const recargar = p.getByRole("button", { name: "Recargar", exact: true });
    const cuantas = (n) => p.getByRole("radio", { name: String(n), exact: true });
    const explica = p.getByText("Lo que se gasta en la IA se destruye entero: no va a nadie.");
    const pedidos = (r) => prog.pedidos.filter(([, x]) => x === `/local/cartera/${r}`).map((x) => x[2]);
    // Con «Solo en mi ordenador» no hay ninguna cola que adelantar.
    const solo = p.getByRole("switch", { name: "Solo en mi ordenador" });
    await solo.waitFor();
    await p.waitForTimeout(300);
    assert.equal(await usar.isVisible(), false);
    await solo.focus();
    await p.keyboard.press("Space");
    await usar.waitFor();
    assert.equal(await usar.isChecked(), false, "de fábrica, apagado");
    assert.equal(await recargar.count(), 0);

    // Se enciende con el teclado, el foco no se pierde y se dice claro para qué sirve y para qué no.
    await usar.focus();
    await p.keyboard.press("Space");
    await explica.waitFor();
    assert.equal(prog.ajustes.usar_monedas, true);
    assert.equal(await p.evaluate(() => document.activeElement?.id), "usar-monedas");
    const zona = await p.locator(".gastar").innerText();
    assert.match(zona, /Crédito\s*0[\s\S]*Tus monedas\s*7[\s\S]*La respuesta es la misma[\s\S]*Lo que preguntas, no\./);
    assert.deepEqual(prohibidas(zona, "es"), []);
    await p.foto(`programa-gastar-encendido-${nombre}`);

    // Recargar pide confirmación y ofrece solo lo que hay. Si se cancela no se pide nada.
    await recargar.focus();
    await p.keyboard.press("Enter");
    await p.locator("dialog").waitFor();
    assert.equal(await cuantas(20).isDisabled(), true, "no se ofrece lo que no hay");
    assert.match(await p.locator("dialog").innerText(), /Vas a pasar 1 moneda a tu crédito/);
    await cuantas(5).check();
    const ventana = await p.locator("dialog").innerText();
    assert.match(ventana, /5 monedas a tu crédito[\s\S]*no se puede deshacer/);
    assert.deepEqual(prohibidas(ventana, "es"), []);
    await p.foto(`programa-gastar-ventana-${nombre}`);
    await p.getByRole("button", { name: "Cancelar" }).click();
    assert.deepEqual(pedidos("recargar"), []);
    await recargar.click();
    await cuantas(5).check();
    await p.getByRole("button", { name: "Sí, recargar" }).click();
    await p.getByText("Recarga hecha.").waitFor();
    assert.deepEqual(pedidos("recargar"), [{ monedas: "5" }]);
    await p.waitForFunction(() => /Crédito\s*5/.test(document.querySelector(".gastar").innerText));
    prog.noRecarga = { error: "sin_saldo", detalle: "No tienes tantas monedas. Tienes 2." };
    await recargar.click();
    await p.getByRole("button", { name: "Sí, recargar" }).click();
    await p.getByText("No tienes tantas monedas. Tienes 2.").waitFor();

    // La pregunta se firma antes de salir, el vale lleva las fichas de verdad y se dice lo gastado.
    await campo(p).fill("esta pasa antes");
    await enviar(p);
    await aceptar(p);
    await p.getByText("Has gastado 0,04 de tus monedas.").waitFor({ timeout: 20000 });
    // Al preguntar se recoge la explicación, para dejar sitio a la respuesta, y se puede volver a abrir.
    assert.equal(await explica.isVisible(), false);
    await p.foto(`programa-gastar-charla-${nombre}`);
    await p.getByRole("button", { name: "Qué pasa con tus monedas" }).click();
    assert.equal(await explica.isVisible(), true);
    const [paga] = pedidos("paga");
    assert.deepEqual(pedidos("vale"), [{ id: paga.id, nodo: paga.nodo, fichas: 87 }]);
    assert.ok(red.contestadores.some((c) => c.nodo === paga.nodo));

    // Sin crédito, la misma pregunta va sin gastar y se explica.
    await modos("sin_credito", "sin_credito");
    await campo(p).fill("esta ya no");
    await enviar(p);
    await p.getByText("Esta pregunta ha ido sin gastar monedas. No te queda crédito bastante").waitFor({ timeout: 20000 });
    assert.equal(pedidos("vale").length, 1);
    await modos("normal", "normal");

    // Apagado, no se pide ninguna firma más.
    await usar.focus();
    await p.keyboard.press("Space");
    await recargar.waitFor({ state: "hidden" });
    assert.equal(await explica.isVisible(), false);
    const firmas = pedidos("paga").length;
    await campo(p).fill("sin monedas");
    await enviar(p);
    await p.locator(".origen").nth(2).waitFor({ timeout: 20000 });
    assert.equal(pedidos("paga").length, firmas);
    // Con tres respuestas largas, lo que se mueve es la conversación: el campo sigue a la vista, y la última respuesta también.
    const [campoAbajo, ultima, alto] = await p.evaluate(() => [document.querySelector(".redactor"), [...document.querySelectorAll(".origen")].pop()].map((x) => x.getBoundingClientRect().bottom).concat(innerHeight));
    assert.ok(campoAbajo <= alto, `el campo queda fuera: ${campoAbajo} de ${alto}`);
    assert.ok(ultima > 0 && ultima < campoAbajo, `la última respuesta no se ve: ${ultima}`);
    await p.foto(`programa-gastar-${nombre}`, { fullPage: true });
    await p.cerrar();
  }
});

test("palabras prohibidas, móvil estrecho y los dos idiomas en todas las páginas", async () => {
  await modos("normal", "normal");
  for (const ancho of [320, 390]) {
    const p = await abrir({ ...MOVIL, viewport: { width: ancho, height: 700 } });
    for (const idioma of ["es", "en"]) {
      for (const x of PAGINAS) {
        await p.ir(x);
        await p.waitForTimeout(x === "moneda" || x === "estado" ? 500 : 60);
        await desplegar(p); // lo plegado también se lee: no puede decir lo que no debe ni salirse
        const { texto, ancho: w, lang, h1 } = await p.evaluate(() => ({
          texto: document.body.innerText + document.title + [...document.querySelectorAll("[title],[aria-label],[placeholder]")].map((e) => ["title", "aria-label", "placeholder"].map((a) => e.getAttribute(a) ?? "").join(" ")).join(" "),
          ancho: document.documentElement.scrollWidth, lang: document.documentElement.lang, h1: document.querySelectorAll("h1").length,
        }));
        assert.equal(lang, idioma);
        assert.equal(h1, 1, `${x}: ${h1} títulos`);
        assert.ok(w <= ancho, `${x} en ${idioma} se sale a lo ancho: ${w} > ${ancho}`);
        assert.deepEqual(prohibidas(texto, idioma), [], `${x} (${idioma})`);
        if (["empresas", "comprobar"].includes(x)) assert.match(texto, /\.deb[^\n]*[«“]colmena[»”]/, `${x}: no dice la orden de Debian y Ubuntu`);
        if (idioma === "en" && !["preguntar"].includes(x)) assert.doesNotMatch(texto, /\b(ordenador|moneda|cuentas|pregunta)\b/i, `${x}: queda texto en español`);
      }
      await p.locator(".idioma").click();
    }
    await p.cerrar();
    // Lo mismo en las pantallas que solo están dentro del programa. Lo que cuenta el propio programa está en español.
    const prog = await nuevoPrograma(dist, (await (await fetch(`${puertas[0]}/v1/red`)).json()).red);
    const l = await abrir({ ...MOVIL, viewport: { width: ancho, height: 700 } }, `${prog.url}/`, [prog.url, ...puertas]);
    for (const idioma of ["es", "en"]) {
      for (const [x, aceptado] of [["ordenador", null], ["ordenador", "2026-12-29"], ["recuperar", null]]) {
        prog.ajustes.aviso_aceptado = aceptado;
        Object.assign(prog.estado.monedas, { pendientes: `1234567${"8".repeat(18)}`, recibidas: `98765${"4".repeat(18)}` }); // cifras largas: ni se parten ni se salen
        prog.cartera.credito = `12345${"6".repeat(18)}`;
        await l.ir("mas");
        await l.ir(x);
        await l.waitForTimeout(400);
        await desplegar(l);
        const { texto, ancho: w } = await l.evaluate(() => ({ texto: document.querySelector("main").innerText, ancho: document.documentElement.scrollWidth }));
        assert.ok(w <= ancho, `${x} en ${idioma} se sale a lo ancho: ${w} > ${ancho}`);
        assert.deepEqual(prohibidas(texto, idioma), [], `${x} (${idioma})`);
        if (idioma === "en") assert.doesNotMatch(texto, /\b(ordenador|moneda|cartera|pregunta|palabras)\b/i, `${x}: queda texto en español`);
        assert.equal(await l.locator("h1").count(), 1);
      }
      await l.locator(".idioma").click();
    }
    await l.cerrar();
  }
});

test("contraste, nombres y tamaños en los dos temas", async () => {
  await modos("normal", "normal");
  const prog = await nuevoPrograma(dist, (await (await fetch(`${puertas[0]}/v1/red`)).json()).red);
  const todos = [];
  for (const colorScheme of ["light", "dark"]) {
    for (const [n, o] of [["movil", MOVIL], ["mesa", MESA]]) {
      const p = await abrir({ ...o, colorScheme });
      const l = await abrir({ ...o, colorScheme }, `${prog.url}/#/ordenador`, [prog.url, ...puertas]);
      for (const [pag, x] of [...PAGINAS.map((x) => [p, x]), [l, "ordenador"], [l, "recuperar"], [l, "preguntar"]]) {
        await pag.ir(x);
        await pag.waitForTimeout(["moneda", "estado", "ordenador"].includes(x) ? 600 : 100);
        const malos = await pag.evaluate(revisar);
        todos.push(...malos.map((m) => `${x} ${n} ${colorScheme}: ${m}`));
        await pag.foto(`${pag === l ? "programa-" : ""}${x}-${n}-${colorScheme}`, { fullPage: x !== "preguntar" });
      }
      await p.cerrar();
      await l.cerrar();
    }
  }
  assert.deepEqual(todos, []);
});

test("sin errores en la consola, sin peticiones a otros sitios y con la política de seguridad puesta", async () => {
  assert.deepEqual(problemas, []);
  const html = readFileSync(join(dist, "index.html"), "utf8");
  assert.match(html, /http-equiv="Content-Security-Policy"/);
  assert.doesNotMatch(html, /<style|style="|onclick=|<script>(?!<)/);
  assert.equal(html.match(/<script /g).length, 4); // los dos huecos de datos, el tema y la página
});

/** Se ejecuta en la página: contraste de cada texto, botones con nombre y tamaño para el dedo. */
function revisar() {
  const malos = [];
  const lienzo = document.createElement("canvas").getContext("2d", { willReadFrequently: true });
  const rgba = (c) => {
    lienzo.clearRect(0, 0, 1, 1);
    lienzo.fillStyle = c;
    lienzo.fillRect(0, 0, 1, 1);
    const [r, g, b, a] = lienzo.getImageData(0, 0, 1, 1).data;
    return [r, g, b, a / 255];
  };
  const luz = ([r, g, b]) => [r, g, b].map((v) => ((v /= 255) <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4)).reduce((s, v, i) => s + v * [0.2126, 0.7152, 0.0722][i], 0);
  const fondo = (e) => {
    for (let x = e; x; x = x.parentElement) {
      const c = rgba(getComputedStyle(x).backgroundColor);
      if (c[3] > 0.99) return c;
    }
    return rgba(getComputedStyle(document.body).backgroundColor);
  };
  const w = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  while (w.nextNode()) {
    const e = w.currentNode.parentElement;
    if (!w.currentNode.data.trim() || e.closest(".solo-lector, [hidden], script, noscript, :disabled, svg")) continue;
    const s = getComputedStyle(e);
    if (s.visibility === "hidden" || !e.getClientRects().length) continue;
    const [a, b] = [luz(rgba(s.color)), luz(fondo(e))].sort((x, y) => y - x);
    const r = (a + 0.05) / (b + 0.05);
    const grande = parseFloat(s.fontSize) >= 24 || (parseFloat(s.fontSize) >= 18.66 && Number(s.fontWeight) >= 700);
    if (r < (grande ? 3 : 4.5)) malos.push(`contraste ${r.toFixed(2)} en «${w.currentNode.data.trim().slice(0, 40)}» (${s.color})`);
  }
  for (const e of document.querySelectorAll("button, a[href], input, select, textarea, summary")) {
    const c = e.getBoundingClientRect();
    if (!c.width || e.closest(".solo-lector")) continue;
    const nombre = (e.getAttribute("aria-label") || e.textContent || (e.labels?.length ? e.labels[0].textContent : "") || "").trim();
    if (!nombre) malos.push(`sin nombre: ${e.outerHTML.slice(0, 80)}`);
    const enTexto = e.tagName === "A" && getComputedStyle(e).display === "inline";
    if (!enTexto && (c.height < 24 || c.width < 24) && e.type !== "checkbox" && e.type !== "radio") malos.push(`pequeño (${Math.round(c.width)}×${Math.round(c.height)}): ${nombre.slice(0, 40)}`);
  }
  let antes = 0;
  for (const t of document.querySelectorAll("h1, h2, h3, h4")) {
    const n = Number(t.tagName[1]);
    if (antes && n > antes + 1) malos.push(`salto de título: ${t.textContent.slice(0, 40)}`);
    antes = n;
  }
  const ids = [...document.querySelectorAll("[id]")].map((e) => e.id);
  for (const i of ids) if (ids.indexOf(i) !== ids.lastIndexOf(i)) malos.push(`id repetido: ${i}`);
  return [...new Set(malos)];
}
