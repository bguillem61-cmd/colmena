// La página por dentro, en un navegador de verdad: qué pasa mientras se espera, al repetir y cuando algo se rompe. Las puertas son las de mentira de
// ayudante/puerta.go. Lo que se ve de cada pantalla está en pagina.mjs.
//
// node construir.mjs && NODE_PATH=/opt/node-tools/node_modules node --test pruebas/pagina-dentro.mjs      NAVEGADOR=webkit o firefox, con otro motor
import assert from "node:assert/strict";
import { execFileSync, spawn } from "node:child_process";
import { cpSync, mkdtempSync, readdirSync, readFileSync, renameSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { after, before } from "node:test";
import { fileURLToPath } from "node:url";
import { lanzar, salta, SE_ESPERA, test } from "./motor.mjs";
import { programa } from "./programa.mjs";

const aqui = fileURLToPath(new URL(".", import.meta.url));
const MOVIL = { viewport: { width: 390, height: 664 }, isMobile: true, hasTouch: true, deviceScaleFactor: 1, locale: "es-ES" };
const MESA = { viewport: { width: 1280, height: 860 }, deviceScaleFactor: 1, locale: "es-ES" };

let carpeta, dist, go, puertas, nav;
const problemas = [];

before(async () => {
  carpeta = mkdtempSync(join(tmpdir(), "web-dentro-"));
  dist = join(carpeta, "dist");
  cpSync(join(aqui, "../dist"), dist, { recursive: true });
  const f = join(dist, "index.html");
  writeFileSync(f, readFileSync(f, "utf8").replace(/(<script id="red" type="application\/json">)[^<]*/, "$1null")); // sin la red de verdad dentro
  const bin = join(carpeta, "ayudante");
  execFileSync("go", ["build", "-o", bin, "./ayudante"], { cwd: aqui, stdio: "inherit" });
  go = spawn(bin, ["puerta", "127.0.0.1:0,127.0.0.1:0"], { stdio: ["ignore", "pipe", "inherit"], env: { ...process.env, RAIZ_WEB: dist } });
  puertas = await new Promise((bien) => go.stdout.once("data", (b) => bien(String(b).trim().split(" ").slice(3))));
  nav = await lanzar();
});
after(async () => {
  await nav?.close();
  go?.kill();
  rmSync(carpeta, { recursive: true, force: true });
});

const manda = async (que, cuerpo) => assert.equal((await fetch(`${puertas[0]}/prueba/${que}`, { method: "POST", body: JSON.stringify(cuerpo) })).status, 200);
const modos = (...m) => manda("modo", { Modos: m });

/** antes: lo que hay que preparar antes de que la página pida nada. */
async function abrir(opciones, ruta = "", antes = null) {
  const c = await nav.newContext({ serviceWorkers: "block", ...opciones });
  const p = await c.newPage();
  p.posts = [];
  p.on("pageerror", (e) => SE_ESPERA.test(e.message) || problemas.push(e.stack)); // WebKit cuenta así que no llega a un servidor
  p.on("request", (r) => r.method() === "POST" && r.url().endsWith("/v1/preguntas") && p.posts.push({ url: r.url(), ms: Date.now() }));
  await p.addInitScript(() => {
    // Cuándo cambia el botón y qué se dice encima del campo, con su hora.
    window.visto = [];
    new MutationObserver(() => {
      const x = `${document.querySelector(".enviar")?.dataset.modo ?? ""}|${document.querySelector(".linea-estado")?.textContent ?? ""}`;
      if (window.visto[window.visto.length - 1]?.[1] !== x) window.visto.push([performance.now(), x]);
    }).observe(document, { subtree: true, childList: true, characterData: true, attributes: true, attributeFilter: ["data-modo"] });
  });
  await antes?.(p);
  await p.goto(ruta.startsWith("http") ? ruta : `${puertas[0]}/${ruta}`);
  p.cerrar = () => c.close();
  return p;
}
const campo = (p) => p.locator("#pregunta");
const boton = (p) => p.locator(".enviar");
const turno = (p, n) => p.locator(".turno").nth(n);
const reintentar = (p) => p.getByRole("button", { name: "Reintentar" });
const aceptar = (p) => p.getByRole("button", { name: /^Enviar/ }).click();
const preguntar = async (p, texto) => (await campo(p).fill(texto), await boton(p).click());
const acabada = (p, n) => turno(p, n).locator(".origen").waitFor({ timeout: 20000 });
/** Con el aviso ya aceptado y una respuesta buena. */
async function conUna(opciones) {
  await modos("normal", "normal");
  const p = await abrir(opciones);
  await preguntar(p, "la primera");
  await aceptar(p);
  await acabada(p, 0);
  return p;
}
/** Lo que tarda en pasar algo desde que se pulsa, medido dentro de la página. */
const alPulsar = async (p, texto, que) => {
  await campo(p).fill(texto);
  return p.evaluate(async (que) => {
    window.visto = [];
    const t0 = performance.now();
    document.querySelector(".enviar").click();
    for (;;) {
      const x = window.visto.find(([, y]) => new RegExp(que).test(y));
      if (x) return x[0] - t0;
      if (performance.now() - t0 > 20000) return Infinity;
      await new Promise((b) => setTimeout(b, 5));
    }
  }, que);
};

test("con un servidor colgado: se dice al pulsar, la pregunta sale y «Estado» se pinta, sin esperarlo", async () => {
  await modos("normal", "colgada");
  const p = await abrir(MESA);
  await p.clock.install();
  let ms = await alPulsar(p, "con una puerta colgada", "^parar\\|Busco quién contesta");
  assert.ok(ms < 300, `tarda ${ms} ms en decir algo`);
  await aceptar(p);
  await acabada(p, 0);
  // Al cabo de un minuto largo hay que volver a mirar quién contesta: ni se nota.
  await p.clock.fastForward(100_000);
  const t0 = Date.now();
  ms = await alPulsar(p, "otra, un rato después", "^parar\\|Busco quién contesta");
  assert.ok(ms < 300, `tarda ${ms} ms en decir algo`);
  await acabada(p, 1);
  assert.equal(p.posts.length, 2);
  assert.ok(p.posts[1].ms - t0 < 2000, `sale a los ${p.posts[1].ms - t0} ms`);
  assert.ok(p.posts.every((x) => x.url.startsWith(puertas[0])), "ha entrado por la colgada");
  await p.cerrar();
  const t1 = Date.now();
  const q = await abrir(MESA, "#/estado");
  await q.getByText(/Leído a\slas/).waitFor({ timeout: 15000 });
  assert.ok(Date.now() - t1 < 2000, `«Estado» tarda ${Date.now() - t1} ms`);
  await q.cerrar();
  await modos("normal", "normal");
});

test("dos toques seguidos en «Preguntar» mandan una sola vez y no la paran; «Parar» mientras se prepara deja la pregunta en el campo", async () => {
  for (const o of [MESA, MOVIL]) {
    const p = await conUna(o);
    await campo(p).fill("dos toques");
    await boton(p).dblclick();
    await acabada(p, 1);
    assert.equal(p.posts.length, 2);
    assert.doesNotMatch(await turno(p, 1).innerText(), /Has parado/);
    // Ahora, parar antes de que salga: el directorio tarda.
    await p.clock.install();
    await p.clock.fastForward(4000_000); // hay que leerlo todo otra vez
    await modos("normal", "colgada");
    await p.route("**/v1/red", (r) => setTimeout(() => void r.continue().catch(() => {}), 3000));
    await campo(p).fill("me arrepiento");
    await boton(p).click();
    await p.getByText("Busco quién contesta…").waitFor();
    await new Promise((b) => setTimeout(b, 400)); // ya no es un doble toque
    await boton(p).click();
    await p.getByText("No se ha enviado. Lo que has escrito sigue aquí.").waitFor();
    assert.equal(await campo(p).inputValue(), "me arrepiento");
    assert.deepEqual([await boton(p).getAttribute("data-modo"), await p.locator(".turno").count(), p.posts.length], ["enviar", 2, 2]);
    await p.cerrar();
    await modos("normal", "normal");
  }
});

test("«Reintentar» no quita nada: ni con dos toques, ni si te echas atrás, ni si tampoco sale", async () => {
  const p = await conUna(MESA);
  await preguntar(p, "la segunda");
  await acabada(p, 1);
  await modos("sin_equipos", "sin_equipos");
  await preguntar(p, "la que falla");
  await p.getByText("Ahora no hay ordenadores libres. Tu pregunta sigue aquí.").waitFor();
  const preguntas = () => p.locator(".turno .pregunta p").allInnerTexts();
  // Falla otra vez, con dos toques: sigue todo, y una sola vez.
  await reintentar(p).dblclick();
  await p.waitForFunction(() => document.querySelector(".enviar").dataset.modo === "enviar");
  await p.getByText("Ahora no hay ordenadores libres. Tu pregunta sigue aquí.").waitFor();
  assert.deepEqual(await preguntas(), ["la primera", "la segunda", "la que falla"]);
  // Sale la ventana y se cierra: la pregunta vuelve al campo, y el botón, a valer.
  await p.evaluate(() => localStorage.removeItem("rv1.aviso"));
  await reintentar(p).click();
  await p.getByRole("button", { name: "Seguir escribiendo" }).click();
  await p.getByText("No se ha enviado. Lo que has escrito sigue aquí.").waitFor();
  assert.equal(await campo(p).inputValue(), "la que falla");
  assert.deepEqual(await preguntas(), ["la primera", "la segunda", "la que falla"]);
  // Lo que se esté escribiendo no se toca.
  await campo(p).fill("otra cosa a medias");
  await reintentar(p).click();
  await p.getByRole("button", { name: "Seguir escribiendo" }).click();
  await p.getByText("No se ha enviado. Lo que has escrito sigue aquí.").waitFor();
  assert.equal(await campo(p).inputValue(), "otra cosa a medias");
  await modos("normal", "normal");
  await reintentar(p).click();
  await aceptar(p);
  await acabada(p, 2);
  assert.deepEqual(await preguntas(), ["la primera", "la segunda", "la que falla"]);
  assert.equal(await campo(p).inputValue(), "otra cosa a medias");
  assert.equal(await reintentar(p).count(), 0);
  // La pregunta repetida no lleva detrás su propio fallo.
  const leidas = (await (await fetch(`${puertas[0]}/prueba/leidas`)).json()).leidas;
  assert.deepEqual(JSON.parse(leidas.at(-1)).mensajes.filter((m) => m.rol === "usuario").map((m) => m.texto), ["la primera", "la segunda", "la que falla"]);
  await p.cerrar();
});

test("lo que ya se había leído de una respuesta a medias no se pierde hasta que llega otra", async () => {
  const p = await conUna(MESA);
  await modos("corta", "sin_equipos"); // da nueve trozos y se apaga
  await preguntar(p, "a medias");
  await p.getByText("La respuesta se quedó a medias.").waitFor({ timeout: 60000 });
  const leido = await turno(p, 1).locator(".texto").innerText();
  assert.ok(leido.length > 20, leido);
  await modos("sin_equipos", "sin_equipos");
  await reintentar(p).click();
  await p.getByText("He vuelto a preguntar y tampoco ha salido. Sigue aquí lo que ya había llegado.").waitFor({ timeout: 20000 });
  await p.getByText("Ahora no hay ordenadores libres. Tu pregunta sigue aquí.").waitFor();
  assert.equal(await turno(p, 1).locator(".texto").innerText(), leido);
  // Parar a mitad del tercer intento la deja como estaba.
  await modos("cola", "cola");
  await reintentar(p).click();
  await p.getByText("Hay cola. Te toca en unos 2 segundos.").waitFor();
  assert.equal(await turno(p, 1).locator(".texto").innerText(), leido, "mientras espera, sigue a la vista");
  await boton(p).click();
  await reintentar(p).waitFor();
  assert.equal(await turno(p, 1).locator(".texto").innerText(), leido);
  await modos("normal", "normal");
  await reintentar(p).click();
  await p.waitForFunction(() => /más formal\.$/.test(document.querySelectorAll(".turno .texto")[1].innerText.trim()), null, { timeout: 20000 });
  assert.deepEqual([await p.locator(".turno").count(), await reintentar(p).count(), await p.locator(".nota.mal").count()], [2, 0, 0]);
  await p.cerrar();
});

test("los turnos acabados no se tocan, y quien escucha oye cada respuesta una vez y entera", async () => {
  const p = await conUna(MESA);
  assert.equal(await p.locator(".mensajes").getAttribute("aria-live"), "off");
  await p.evaluate(() => {
    window.primera = document.querySelector(".turno");
    window.oido = [];
    const voz = document.querySelector(".zona > [aria-live=polite].solo-lector");
    new MutationObserver((l) => l.forEach((m) => m.addedNodes.forEach((n) => window.oido.push(n.textContent)))).observe(voz, { childList: true, subtree: true, characterData: true });
  });
  await preguntar(p, "la segunda");
  await turno(p, 1).locator(".texto p").first().waitFor();
  await p.evaluate(() => { // mientras llega, alguien selecciona un trozo de la primera
    document.activeElement.blur();
    getSelection().selectAllChildren(window.primera.querySelector(".texto li"));
    window.elegido = getSelection().toString();
  });
  await acabada(p, 1);
  const r = await p.evaluate(() => ({ misma: document.querySelector(".turno") === window.primera, elegido: getSelection().toString() === window.elegido && window.elegido.length > 5, oido: window.oido }));
  assert.deepEqual([r.misma, r.elegido, r.oido.length], [true, true, 1]);
  assert.match(r.oido[0], /^Claro\. Aquí tienes[\s\S]*más formal\.$/);
  // Un fallo también se oye.
  await modos("sin_equipos", "sin_equipos");
  await preguntar(p, "la que falla");
  await p.locator(".nota.mal[role=alert]").waitFor();
  await p.cerrar();
  await modos("normal", "normal");
});

test("si algo se rompe antes de enviar, se dice, el botón vuelve y se puede preguntar otra vez", async () => {
  await modos("normal", "normal");
  for (const o of [MESA, MOVIL]) {
    const p = await abrir(o);
    await p.evaluate(() => {
      const de = HTMLDialogElement.prototype;
      const bien = de.showModal;
      de.showModal = () => {
        de.showModal = bien;
        throw new Error("roto a propósito");
      };
    });
    await preguntar(p, "no te rompas");
    await p.getByText("Algo ha fallado en esta página. Tu pregunta sigue aquí: prueba otra vez.").waitFor();
    assert.deepEqual([await boton(p).getAttribute("data-modo"), await boton(p).isDisabled(), await campo(p).inputValue()], ["enviar", false, "no te rompas"]);
    await boton(p).click();
    await aceptar(p);
    await acabada(p, 0);
    await p.cerrar();
  }
});

test("un servidor que manda datos torcidos no cuelga nada: «Estado» se pinta y se puede preguntar", async () => {
  await modos("normal", "normal");
  const c = await abrir(MESA);
  const raro = { toString: 1, valueOf: 1 };
  await c.route(`${puertas[1]}/v1/estado`, async (r) => {
    const j = await (await r.fetch()).json();
    return r.fulfill({ json: { ...j, version: [1], puestos: [{ silla: 0, dir: [j.puestos[0].dir], en_linea: raro }], incidencias: [{ ms: 5, texto: raro }], epocas: [{ epoca: 1, estado: raro }], contestadores: [{ nodo: [1], en_linea: true }, null] } });
  });
  await c.route(`${puertas[1]}/v1/contestadores`, (r) => r.fulfill({ json: { contestadores: [{ nodo: raro, sobre: { t: "contestador", c: raro, f: [1] } }, 7], puertas: [raro] }, headers: { "Access-Control-Allow-Origin": "*" } }));
  await c.reload();
  await preguntar(c, "con datos torcidos");
  await aceptar(c);
  await acabada(c, 0);
  await c.evaluate(() => (location.hash = "#/estado"));
  await c.getByText(/Leído a\slas/).waitFor({ timeout: 5000 });
  await c.cerrar();
});

test("tres frases distintas cuando no se puede: sin red, sin nadie y sin servidores", async () => {
  await modos("normal", "normal");
  /** Aunque la portada tape el campo, lo que se manda por él se contesta igual. */
  const porCodigo = (p) => p.evaluate(() => {
    const c = document.getElementById("pregunta");
    c.value = "¿hay alguien?";
    c.dispatchEvent(new Event("input"));
    document.querySelector(".enviar").click();
  });
  for (const [ruta, responde, frase] of [
    ["**/v1/red", { status: 404, json: { error: "sin_red" } }, "Todavía no hay ninguna red abierta a la que preguntar."],
    ["**/v1/red", null, "No llego a los servidores de la red. Mira tu conexión."], // ni a quien enseña la página: no se sabe si hay red
    ["**/v1/contestadores", { json: { contestadores: [] } }, "Hay red, pero ahora no contesta nadie. Prueba dentro de un rato."],
  ]) {
    const p = await abrir(MESA, "", async (p) => {
      await p.route(ruta, (r) => (responde ? r.fulfill(responde) : r.abort()));
      if (ruta.endsWith("red")) return;
      await p.route("**/v1/red", async (r) => {
        const j = await (await r.fetch()).json();
        return r.fulfill({ json: { ...j, red: { ...j.red, contestadores: [] } } });
      });
    });
    await p.waitForTimeout(300);
    await porCodigo(p);
    await p.locator(".turno .nota.mal", { hasText: frase }).waitFor();
    assert.equal(await p.locator("dialog").count(), 0);
    // Y en ninguna pantalla se dice que la red, o su moneda, no existen si lo que pasa es que no se llega.
    if (!responde) for (const x of ["estado", "moneda", "ias"]) {
      await p.evaluate((x) => (location.hash = `#/${x}`), x);
      await p.locator("main").getByText("No llego al servidor de esta página.").first().waitFor();
      assert.doesNotMatch(await p.locator("body").innerText(), /ninguna red abierta|sin abrir|sin crear|moneda creada|No existe ninguna/, x);
    }
    await p.cerrar();
  }
  const p = await abrir(MESA);
  await p.waitForTimeout(300);
  await modos("apagada", "apagada");
  await p.clock.install();
  await p.clock.fastForward(11 * 60_000); // lo que se supo al abrir ya no vale
  await porCodigo(p);
  await p.locator(".turno .nota.mal", { hasText: "No llego a los servidores de la red. Mira tu conexión." }).waitFor({ timeout: 15000 });
  await modos("normal", "normal");
  await reintentar(p).click();
  await aceptar(p);
  await acabada(p, 0);
  await p.cerrar();
});

test("si vuelve la conexión y el navegador no avisa, la página se entera sola", async () => {
  const p = await abrir(MOVIL, "", (p) => p.addInitScript(() => {
    let hay = false;
    Object.defineProperty(Navigator.prototype, "onLine", { get: () => hay });
    window.vuelve = () => (hay = true);
  }));
  const franja = p.locator("#franja", { hasText: "No tienes conexión." });
  await franja.waitFor();
  await p.locator(".no-se-puede", { hasText: "No tienes conexión." }).waitFor();
  await p.evaluate(() => window.vuelve());
  await campo(p).waitFor({ timeout: 8000 });
  assert.equal(await franja.count(), 0);
  await p.cerrar();
});

test("quién te lee no se contradice al cambiar de persona, y elegir a otro manda la pregunta", async () => {
  await modos("normal", "normal");
  await manda("anuncia", { Quien: "ana" });
  for (const o of [MESA, MOVIL]) {
    const p = await abrir(o);
    await preguntar(p, "a la de siempre");
    await p.locator("dialog").waitFor();
    if (await p.locator("dialog input[type=radio]").count()) await p.locator("dialog").getByText("Responsable de prueba").first().click();
    await aceptar(p);
    await acabada(p, 0);
    const lee = () => p.locator(o === MESA ? ".lado" : ".quien-lee").innerText();
    assert.match(await lee(), /Responsable de prueba/);
    await modos("sin_equipos", "sin_equipos");
    await preguntar(p, "que la conteste otra");
    await p.getByRole("button", { name: "Elegir a otro" }).waitFor();
    await modos("normal", "normal");
    await p.getByRole("button", { name: "Elegir a otro" }).click();
    await p.locator("dialog").getByText("Taller de Ana").first().click();
    assert.match(await p.locator("dialog .botones .principal").innerText(), /Enviar al de «Taller de Ana»/); // la pregunta sale al pulsarlo: se dice
    await p.locator("dialog .botones .principal").click();
    await acabada(p, 1);
    assert.match(await turno(p, 1).locator(".origen").innerText(), /Taller de Ana/);
    assert.match(await lee(), /Taller de Ana/);
    assert.doesNotMatch(await lee(), /Responsable de prueba/);
    // Y al revés, sin preguntar nada: solo se cambia de persona.
    await p.getByRole("button", { name: /Taller de Ana/ }).first().click();
    await p.locator("dialog").getByText("Responsable de prueba").first().click();
    await p.locator("dialog .botones .principal").click();
    await p.waitForFunction((s) => /Responsable de prueba/.test(document.querySelector(s).innerText), o === MESA ? ".lado" : ".quien-lee");
    assert.doesNotMatch(await lee(), /Taller de Ana/);
    await p.cerrar();
  }
  await manda("anuncia", { Quien: "" });
});

test("en un navegador de 2021 se pregunta con Intro y todas las pantallas salen", async () => {
  await modos("normal", "normal");
  const p = await abrir(MESA, "", (p) => p.addInitScript(() => {
    for (const [de, ...l] of [[Object, "hasOwn", "groupBy"], [Array.prototype, "at", "findLast", "findLastIndex", "toSorted", "toReversed", "toSpliced", "with"], [String.prototype, "at", "isWellFormed"],
      [HTMLFormElement.prototype, "requestSubmit"], [HTMLDialogElement.prototype, "showModal"], [AbortSignal, "timeout", "any"], [AbortSignal.prototype, "throwIfAborted"], [Crypto.prototype, "randomUUID"],
      [URL, "canParse"], [Promise, "withResolvers"], [window, "structuredClone", "requestIdleCallback"]]) for (const x of l) delete de[x];
  }));
  await campo(p).fill("¿funciona aquí?");
  await campo(p).press("Enter");
  await aceptar(p);
  await acabada(p, 0);
  for (const x of ["ayudar", "estado", "moneda", "mas", "ias", "como", "empresas", "comprobar", "privacidad", "aviso", "condiciones"]) {
    await p.evaluate((x) => (location.hash = `#/${x}`), x);
    await p.waitForFunction(() => document.querySelector("main h1") && !document.querySelector("main .cargando"), null, { timeout: 15000 });
  }
  await p.cerrar();
});

test("si el fichero grande tarda, no llega o no se entiende, se lee qué pasa y hay un botón para volver a cargar", async () => {
  await modos("normal", "normal");
  for (const hace of [(r) => r.abort(), (r) => r.fulfill({ contentType: "text/javascript", body: "let x = ;" })]) {
    const p = await abrir(MOVIL, "", async (p) => {
      p.removeAllListeners("pageerror"); // aquí el fallo es a propósito
      await p.route("**/assets/app-*.js", hace);
    });
    for (const x of ["Hace falta un navegador de 2021 o posterior", "You need a browser from 2021 or later"]) await p.getByText(x).waitFor();
    await p.getByRole("button", { name: "Recargar · Reload" }).waitFor();
    await p.unroute("**/assets/app-*.js");
    await p.getByRole("button", { name: "Recargar · Reload" }).click();
    await campo(p).waitFor();
    assert.equal(await p.locator(".cargando-pagina").count(), 0);
    await p.cerrar();
  }
  let suelta;
  const llega = new Promise((bien) => (suelta = bien));
  const abre = abrir(MOVIL, "", (p) => p.route("**/assets/app-*.js", (r) => void llega.then(() => r.continue())).then(() => (globalThis.lenta = p)));
  await new Promise((b) => setTimeout(b, 1500));
  assert.match(await globalThis.lenta.locator("main").innerText(), /^Cargando…/);
  assert.equal(await globalThis.lenta.getByRole("button", { name: "Recargar · Reload" }).count(), 0, "mientras llega no hay nada que recargar");
  suelta();
  const p = await abre;
  await campo(p).waitFor();
  await p.cerrar();
});

test("una respuesta que el navegador no sabe pintar se lee como texto corriente, y se puede seguir preguntando", async () => {
  const prog = await programa(dist);
  prog.respuesta = "El 15 % de 240 es $0{,}15 \\times 240 = 36$.\n\nSon **36**.";
  const p = await abrir(MESA, `${prog.url}/#/preguntar`);
  await preguntar(p, "¿cuánto es el 15 % de 240?");
  await acabada(p, 0);
  assert.equal(await turno(p, 0).locator(".texto").innerText(), "El 15 % de 240 es 0,15 × 240 = 36.\n\nSon 36.");
  // Como en Safari 15, que no entendía una de las búsquedas: fallaba al llegar un «$».
  await p.evaluate(() => {
    const bien = String.prototype.split;
    String.prototype.split = function (x, ...y) {
      if (x instanceof RegExp && x.source.includes("```")) throw new SyntaxError("Invalid regular expression: invalid group specifier name");
      return bien.call(this, x, ...y);
    };
  });
  await preguntar(p, "¿y el 20 %?");
  await acabada(p, 1);
  assert.equal(await turno(p, 1).locator(".texto").innerText(), "El 15 % de 240 es $0{,}15 \\times 240 = 36$.\n\nSon **36**.");
  await preguntar(p, "¿y el 30 %?");
  await acabada(p, 2);
  await p.cerrar();
  prog.cerrar();
});

test("al volver con un servidor colgado, las letras y los dibujos salen de la copia sin esperarlo; la página sí se le pide", async (t) => {
  await modos("normal", "normal");
  const pide = [];
  const p = await abrir({ ...MOVIL, serviceWorkers: "allow" }, "", (p) => p.context().on("request", (r) => r.serviceWorker() && pide.push(new URL(r.url()).pathname)));
  await p.waitForFunction(() => navigator.serviceWorker.controller !== null);
  pide.length = 0;
  await modos("colgada", "colgada");
  await p.reload({ waitUntil: "commit" });
  await p.waitForFunction(() => {
    const e = document.querySelector('main img[src^="dibujos/"]:not([src*="planeta"])'); // ese no se guarda: solo lo ve quien no tiene WebGL
    e?.scrollIntoView();
    return e?.complete && e.naturalWidth > 0;
  });
  const tardan = await p.evaluate(() => performance.getEntriesByType("resource").filter((x) => /\/(letras|dibujos)\//.test(x.name)).map((x) => [x.name, Math.round(x.duration)]));
  assert.ok(tardan.length > 1 && tardan.every(([, ms]) => ms < 2000), JSON.stringify(tardan));
  if (!salta(t, "qué pide por dentro el servicio que guarda la copia", "chromium")) {
    assert.ok(pide.includes("/"), "la página no se pide: no se vería la nueva");
    assert.deepEqual(pide.filter((x) => /^\/(assets|letras|dibujos|icono|manifest)/.test(x)), [], "se piden otra vez");
  }
  await modos("normal", "normal");
  await p.cerrar();
});

test("«hay una versión nueva» sale solo si la que tienes abierta es otra, y actualizar con algo escrito pregunta antes", async () => {
  await modos("normal", "normal");
  /** Publica otra: cambia de nombre el fichero grande y, con él, lo que lo nombra. La copia para abrir sin conexión (sw.js) va aparte. */
  const cambiar = (f, hace) => writeFileSync(join(dist, f), hace(readFileSync(join(dist, f), "utf8")));
  const publicar = (n) => {
    const viejo = readdirSync(join(dist, "assets")).find((x) => x.startsWith("app-") && x.endsWith(".js"));
    renameSync(join(dist, "assets", viejo), join(dist, "assets", `app-version${n}.js`));
    cambiar("index.html", (x) => x.replaceAll(viejo, `app-version${n}.js`));
  };
  const renovar = async (p, n) => {
    cambiar("sw.js", (x) => x.replace(/app-\w+\.js/g, `app-version${n}.js`).replace(/const VERSION = "[^"]*"/, `const VERSION = "${n}"`));
    await p.evaluate(async () => void (await (await navigator.serviceWorker.getRegistration()).update()));
  };
  const renovada = (p, n) => p.waitForFunction(async (n) => (await caches.keys()).join() === `pagina-${n}`, String(n), { timeout: 15000 });
  const aviso = (p) => p.locator("#franja", { hasText: "Hay una versión nueva de esta página." });
  const p = await abrir({ ...MESA, serviceWorkers: "allow" });
  await p.waitForFunction(() => navigator.serviceWorker.controller !== null);
  // Vuelve después de un cambio: la página que se abre ya es la nueva, y la copia se renueva detrás.
  publicar(2);
  await p.reload();
  assert.equal(await p.locator('script[src="assets/app-version2.js"]').count(), 1);
  await renovar(p, 2);
  await renovada(p, 2);
  await p.waitForTimeout(3600); // mira al momento y otra vez a los tres segundos (version.ts)
  assert.equal(await aviso(p).count(), 0, "ya la tiene");
  // Cambia con ella abierta: ahora sí.
  await campo(p).fill("algo a medias");
  publicar(3);
  await renovar(p, 3);
  await aviso(p).waitFor({ timeout: 15000 });
  await p.getByRole("button", { name: "Actualizar", exact: true }).click();
  await p.locator("dialog", { hasText: "No se guarda en ningún sitio" }).waitFor();
  await p.getByRole("button", { name: "Ahora no" }).click();
  assert.equal(await campo(p).inputValue(), "algo a medias");
  await p.getByRole("button", { name: "Actualizar", exact: true }).click();
  await p.getByRole("button", { name: "Actualizar y borrarla" }).click();
  await p.locator('script[src="assets/app-version3.js"]').waitFor({ state: "attached" });
  await p.waitForTimeout(500);
  assert.equal(await aviso(p).count(), 0);
  await p.cerrar();
});

test("en inglés no queda ningún aviso en español: se escriben al pintar, no al guardarlos", async () => {
  await modos("normal", "normal");
  const sinRed = (p) => p.route("**/v1/red", (r) => r.fulfill({ status: 404, json: { error: "sin_red" } }));
  const p = await abrir(MESA, "", sinRed);
  await p.evaluate(() => { // se manda sin red: el aviso queda en el turno
    const c = document.getElementById("pregunta");
    c.value = "¿hola?";
    c.dispatchEvent(new Event("input"));
    document.querySelector(".enviar").click();
  });
  await p.locator(".turno .nota.mal", { hasText: "Todavía no hay ninguna red abierta" }).waitFor();
  await p.locator("button.idioma").click();
  await p.locator(".turno .nota.mal", { hasText: "There is no open network to ask yet." }).waitFor();
  assert.doesNotMatch(await p.locator("main").innerText(), /Todavía|ninguna|Reintentar/);
  await p.cerrar();
  // Y quien entra con el navegador en otra lengua la lee en inglés, hasta que elija.
  for (const [locale, titulo] of [["fr-FR", "en"], ["ca-ES", "es"], ["es-AR", "es"]]) {
    const q = await abrir({ ...MOVIL, locale });
    assert.equal(await q.evaluate(() => document.documentElement.lang), titulo, locale);
    await q.cerrar();
  }
});

test("ningún fallo suelto en todo el rato", () => assert.deepEqual(problemas, []));
