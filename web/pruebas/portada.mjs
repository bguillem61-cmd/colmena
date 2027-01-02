// La portada en un navegador de verdad: el planeta (con WebGL y sin él), que nada se salga ni se tape en ningún ancho, lo que mide cada pantalla y la
// ventana de la primera pregunta con mucha gente. Las puertas son las de mentira de ayudante/puerta.go.
//
// node construir.mjs && NODE_PATH=/opt/node-tools/node_modules node --test pruebas/portada.mjs
import assert from "node:assert/strict";
import { execFileSync, spawn } from "node:child_process";
import { cpSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { after, before } from "node:test";
import { fileURLToPath } from "node:url";
import { lanzar, NAVEGADOR, salta, SE_ESPERA, test } from "./motor.mjs";
import { programa } from "./programa.mjs";

const aqui = fileURLToPath(new URL(".", import.meta.url));
const FOTOS = process.env.FOTOS;
const MOVIL = { viewport: { width: 390, height: 664 }, isMobile: true, hasTouch: true, deviceScaleFactor: 1, locale: "es-ES" };
const MESA = { viewport: { width: 1280, height: 860 }, deviceScaleFactor: 1, locale: "es-ES" };
const PANTALLAS = ["", "#/como", "#/ayudar", "#/ias", "#/estado", "#/moneda", "#/empresas", "#/comprobar", "#/privacidad", "#/aviso", "#/condiciones", "#/mas"];

let carpeta, dist, go, puertas, nav, red, hayGL;
const problemas = [];

before(async () => {
  carpeta = mkdtempSync(join(tmpdir(), "web-portada-"));
  dist = join(carpeta, "dist");
  cpSync(join(aqui, "../dist"), dist, { recursive: true });
  const f = join(dist, "index.html");
  writeFileSync(f, readFileSync(f, "utf8").replace(/(<script id="red" type="application\/json">)[^<]*/, "$1null")); // sin la red de verdad dentro
  const bin = join(carpeta, "ayudante");
  execFileSync("go", ["build", "-o", bin, "./ayudante"], { cwd: aqui, stdio: "inherit" });
  go = spawn(bin, ["puerta", "127.0.0.1:0,127.0.0.1:0"], { stdio: ["ignore", "pipe", "inherit"], env: { ...process.env, RAIZ_WEB: dist } });
  puertas = await new Promise((bien) => go.stdout.once("data", (b) => bien(String(b).trim().split(" ").slice(3))));
  red = (await (await fetch(`${puertas[0]}/v1/red`)).json()).red;
  nav = await lanzar(["--use-angle=swiftshader", "--enable-unsafe-swiftshader", "--ignore-gpu-blocklist"]); // WebGL hecho por el procesador
  const p = await nav.newPage();
  hayGL = await p.evaluate(() => document.createElement("canvas").getContext("webgl") !== null);
  await p.close();
  assert.ok(hayGL || NAVEGADOR === "firefox", "falta WebGL: no se probaría el planeta"); // Firefox sin pantalla lo tiene o no según la máquina
});
after(async () => {
  await nav?.close();
  go?.kill();
  rmSync(carpeta, { recursive: true, force: true });
});

const manda = async (que, cuerpo) => assert.equal((await fetch(`${puertas[0]}/prueba/${que}`, { method: "POST", body: JSON.stringify(cuerpo) })).status, 200);
const anuncia = (quien) => manda("anuncia", { Quien: quien });

/** o.sinGL: un aparato que no sabe hacer el planeta. o.lento: uno que tarda eso en cada imagen. o.ruta: qué pantalla. o.antes: lo que se prepara antes de abrir. */
async function abrir(opciones, o = {}) {
  const c = await nav.newContext({ serviceWorkers: "block", ...opciones });
  const p = await c.newPage();
  p.on("pageerror", (e) => SE_ESPERA.test(e.message) || problemas.push(e.stack)); // WebKit cuenta así que no llega a un servidor
  await p.addInitScript(({ sinGL, lento }) => {
    window.cuadros = 0; // cuántas veces se ha dibujado algo
    window.pasos = []; // y cuánto ha pasado entre una y otra
    let antes = 0;
    const pide = window.requestAnimationFrame.bind(window);
    window.requestAnimationFrame = (f) => pide((t) => {
      const hace = (t) => {
        if (t > antes) window.pasos.push(t - antes);
        antes = t;
        window.cuadros++;
        f(t);
      };
      if (lento) setTimeout(() => hace(performance.now()), lento);
      else hace(t);
    });
    if (sinGL) {
      const de = HTMLCanvasElement.prototype.getContext;
      HTMLCanvasElement.prototype.getContext = function (x, ...y) { return /webgl/.test(x) ? null : de.call(this, x, ...y); };
    }
  }, { sinGL: Boolean(o.sinGL), lento: o.lento ?? 0 });
  await o.antes?.(p);
  await p.goto(o.ruta?.startsWith("http") ? o.ruta : `${puertas[0]}/${o.ruta ?? ""}`);
  p.cerrar = () => c.close();
  p.foto = (n, x = {}) => (FOTOS ? p.screenshot({ path: join(FOTOS, `${n}.png`), ...x }) : null);
  return p;
}
const seMueve = async (p) => {
  await p.waitForTimeout(250);
  const a = await p.evaluate(() => window.cuadros);
  await p.waitForTimeout(600);
  return (await p.evaluate(() => window.cuadros)) - a > 2;
};
/** Tiene que moverse. Si esta máquina lo dibuja a tirones, la página lo deja quieto, que es lo que toca: entonces se dice y devuelve false. */
const debeMoverse = async (t, p, siNo) => {
  if (await seMueve(p)) return true;
  const medio = await p.evaluate(() => window.pasos.slice(1, 60).sort((a, b) => a - b)[Math.min(30, window.pasos.length >> 1)]);
  if (medio > 45 && salta(t, `que el planeta se mueva: esta máquina tarda ${Math.round(medio)} ms en cada imagen`)) return false;
  assert.fail(siNo);
};
const cuenta = (p) => p.locator(".cuantas");
const MIA = /^Con la tuya, (\d+)\. Así se vería\.$/;

test("el planeta gira, se para, se mueve con el dedo y se enciende donde se toca; la cuenta es la de verdad", async (t) => {
  if (!hayGL && salta(t, "el planeta con WebGL, que no hay en esta máquina; su dibujo, sí")) return;
  for (const o of [MESA, MOVIL]) {
    const p = await abrir(o);
    await cuenta(p).getByText("de 492 celdas encendidas").waitFor();
    const hay = Number((await cuenta(p).innerText()).match(/^(\d+)\s/)[1]);
    assert.ok(hay > 0);
    assert.equal(await p.locator(".planeta.dibujado").count(), 0, "no usa WebGL");
    await p.locator(".planeta canvas").scrollIntoViewIfNeeded();
    await p.waitForTimeout(2500); // lo que tarda la página en decidir si aquí va a tirones
    if (!(await debeMoverse(t, p, "no gira"))) {
      await p.cerrar();
      continue;
    }
    // Quien quiera pararlo, puede.
    const pausa = p.getByRole("button", { name: "Parar el planeta" });
    await pausa.scrollIntoViewIfNeeded();
    await pausa.click();
    assert.equal(await pausa.getAttribute("aria-pressed"), "true");
    assert.equal(await seMueve(p), false, "sigue girando después de pararlo");
    // Arrastrar lo mueve y no enciende nada. Tocar enciende esa.
    const sitio = await p.locator(".hueco").evaluate((e) => { const c = e.getBoundingClientRect(); return [c.left + c.width / 2, c.top + c.height / 2]; });
    const antes = await p.evaluate(() => window.cuadros);
    await p.mouse.move(...sitio);
    await p.mouse.down();
    await p.mouse.move(sitio[0] + 60, sitio[1], { steps: 4 });
    await p.mouse.up();
    await p.waitForFunction((a) => window.cuadros > a, antes, { timeout: 2000 }); // se mueve al arrastrar
    assert.equal(await p.locator(".la-tuya").innerText(), "");
    await p.mouse.click(...sitio);
    await p.waitForFunction((r) => new RegExp(r).test(document.querySelector(".la-tuya").innerText), MIA.source);
    assert.equal(Number((await p.locator(".la-tuya").innerText()).match(MIA)[1]), hay + 1);
    // Es una muestra: la cuenta no cambia, y lo siguiente es hacerlo de verdad.
    assert.match(await cuenta(p).innerText(), new RegExp(`^${hay}\\s`));
    assert.equal(await p.getByRole("button", { name: "Enciende la tuya" }).isVisible(), false);
    assert.equal(await p.getByRole("link", { name: "Hazlo de verdad" }).getAttribute("href"), "#/ayudar");
    await pausa.click();
    await debeMoverse(t, p, "no vuelve a girar");
    // El planeta entero, desde la tuya, y dicho que es el sueño. Lo de verdad no cambia, y se vuelve a ello.
    const claras = () => p.evaluate(() => { // cuánto del planeta brilla, contado en el propio dibujo
      const c = document.querySelector(".planeta canvas"), d = document.createElement("canvas");
      [d.width, d.height] = [160, Math.round((160 * c.height) / c.width)];
      return new Promise((bien) => requestAnimationFrame(() => {
        const x = d.getContext("2d");
        x.drawImage(c, 0, 0, d.width, d.height);
        const q = x.getImageData(0, 0, d.width, d.height).data;
        let n = 0, hay = 0;
        for (let i = 0; i < q.length; i += 4) if (q[i + 3] > 200) (hay++, q[i] + q[i + 2] > 300 && n++);
        bien(n / hay);
      }));
    });
    await p.locator(".planeta canvas").scrollIntoViewIfNeeded();
    const pocas = await claras();
    await p.getByRole("button", { name: "Enciéndelas todas" }).click();
    await p.getByText(`Ese es el sueño. Hoy van ${hay}.`, { exact: true }).waitFor();
    await p.waitForTimeout(3200);
    // La que sube no se lee en voz alta: cambiaría decenas de veces. Quien escucha oye la última, que va aparte.
    assert.deepEqual(await cuenta(p).evaluate((e) => [...e.children].map((x) => [x.textContent, x.getAttribute("aria-hidden"), x.className])), [["492", "true", ""], ["492", null, "solo-lector"], ["casas a la vez", null, ""]]);
    const muchas = await claras();
    assert.ok(muchas > 0.5 && muchas > 2 * pocas, `no se enciende entero: de ${pocas} a ${muchas}`);
    await p.foto(`planeta-lleno-${o === MOVIL ? "movil" : "mesa"}`);
    await p.getByRole("button", { name: "Volver a hoy" }).click();
    await p.getByText(MIA).waitFor();
    assert.match(await cuenta(p).innerText(), new RegExp(`^${hay}\\s+de 492 celdas encendidas$`));
    await p.waitForTimeout(3200);
    assert.ok((await claras()) < muchas / 2, "no vuelve a como está hoy");
    // Fuera de la vista no gasta nada.
    await p.evaluate(() => scrollTo(0, document.documentElement.scrollHeight));
    await p.waitForTimeout(2200); // lo que tardan en subir las cifras
    assert.equal(await seMueve(p), false, "gira aunque no se vea");
    await p.cerrar();
  }
});

test("el planeta tiene su sitio: no tapa nada ni se sale, y todo lo de al lado empieza en la misma línea", async () => {
  for (const [width, height] of [[360, 640], [390, 664], [768, 1024], [960, 700], [1024, 768], [1280, 860], [1440, 900], [1920, 1080]]) {
    const p = await abrir({ viewport: { width, height }, isMobile: width < 768, hasTouch: width < 768, deviceScaleFactor: 1, locale: "es-ES" }, { sinGL: true });
    await cuenta(p).getByText("de 492 celdas encendidas").waitFor();
    const c = await p.evaluate(() => Object.fromEntries([".zona", ".hueco", ".planeta", ".zona h1", ".caja textarea", ".enviar", ".ideas", ".franja-planeta", ".cuantas strong"].map((q) => {
      const r = document.querySelector(q).getBoundingClientRect();
      return [q, { l: Math.round(r.left), r: Math.round(r.right), t: Math.round(r.top), b: Math.round(r.bottom) }];
    })));
    const dice = `a ${width}: ${JSON.stringify(c)}`;
    const [z, h, g, f] = [c[".zona"], c[".hueco"], c[".planeta"], c[".franja-planeta"]];
    if (width >= 960) assert.ok(h.l >= c[".enviar"].r && h.t < c[".caja textarea"].t, `en mesa va a la derecha, ${dice}`);
    else assert.ok(h.t >= c[".ideas"].b, `en el móvil va debajo, ${dice}`);
    assert.ok(h.b <= f.t && h.l >= z.l && h.r <= z.r && h.b - h.t > 200, `entre lo escrito y su franja, ${dice}`);
    assert.ok(Math.abs(g.l - h.l) < 3 && Math.abs(g.t - h.t) < 3 && Math.abs(g.b - h.b) < 3, `el dibujo, justo en su sitio, ${dice}`);
    assert.deepEqual([...new Set([".zona h1", ".caja textarea", ".ideas", ".cuantas strong"].map((q) => c[q].l))].length, 1, `la misma línea a la izquierda, ${dice}`);
    assert.ok(f.l >= z.l && f.r <= z.r && f.r - f.l >= z.r - z.l - 2, `la franja, de lado a lado, ${dice}`);
    await p.cerrar();
  }
});

test("donde se dibuja a tirones el planeta se queda quieto solo, no vuelve a empezar y se puede encender la tuya", async (t) => {
  if (!hayGL && salta(t, "el planeta con WebGL en un aparato lento")) return;
  const p = await abrir(MESA, { lento: 110 });
  const pausa = p.locator(".pausa");
  await pausa.waitFor();
  await pausa.waitFor({ state: "hidden", timeout: 20000 });
  assert.equal(await seMueve(p), false, "sigue dibujando");
  await p.getByRole("button", { name: "Enciende la tuya" }).click();
  await p.getByText(MIA).waitFor();
  await p.waitForTimeout(1500);
  assert.equal(await seMueve(p), false, "al encender una vuelve a dibujar sin parar");
  await p.evaluate(() => (location.hash = "#/moneda"));
  await p.getByRole("heading", { level: 1 }).waitFor();
  await p.evaluate(() => (location.hash = "#/preguntar"));
  await p.locator(".planeta canvas").waitFor();
  assert.equal(await pausa.isVisible(), false);
  await p.waitForTimeout(1000);
  assert.equal(await seMueve(p), false, "al volver empieza otra vez");
  await p.cerrar();
});

test("a quien pide menos movimiento no se le mueve nada, y puede encender la suya", async () => {
  const p = await abrir({ ...MESA, reducedMotion: "reduce" });
  await cuenta(p).getByText("de 492 celdas encendidas").waitFor();
  assert.equal(await seMueve(p), false);
  await p.getByRole("button", { name: "Enciende la tuya" }).click();
  await p.getByText(MIA).waitFor();
  // Lo de abajo está entero sin esperar a que se baje: ni frases apagadas ni cifras a cero.
  assert.match(await p.locator(".pruebas").innerText(), /52[\s\S]*76[\s\S]*11[\s\S]*2/);
  assert.deepEqual(await p.evaluate(() => [...document.querySelectorAll(".aparece, .cien path")].filter((e) => getComputedStyle(e).opacity !== "1").map((e) => e.getAttribute("class"))), []);
  await p.waitForFunction(() => !document.getAnimations().some((a) => a.playState === "running"), null, { timeout: 3000 }); // ninguna sigue
  await p.cerrar();
});

test("donde no hay WebGL sale el dibujo del planeta y todo lo demás funciona igual", async () => {
  for (const [n, o] of [["movil", MOVIL], ["mesa", MESA]]) {
    const p = await abrir(o, { sinGL: true });
    const dibujo = p.locator(".planeta.dibujado img");
    await dibujo.scrollIntoViewIfNeeded();
    await p.waitForFunction(() => document.querySelector(".planeta.dibujado img")?.naturalWidth > 0);
    await p.getByRole("button", { name: "Enciende la tuya" }).click();
    await p.getByText(MIA).waitFor();
    for (const x of ["Parar el planeta", "Enciéndelas todas"]) assert.equal(await p.getByRole("button", { name: x }).count(), 0, `«${x}» no haría nada`);
    await p.foto(`planeta-dibujado-${n}`);
    await p.cerrar();
  }
});

test("si el aparato le quita el dibujo a medias queda el fijo, sin botones que no harían nada y sin hablarle más", async (t) => {
  if (!hayGL && salta(t, "que a un planeta con WebGL se lo quiten a medias")) return;
  const p = await abrir(MOVIL);
  await p.getByRole("button", { name: "Parar el planeta" }).waitFor();
  await p.evaluate(() => {
    const de = document.querySelector(".planeta canvas").getContext("webgl");
    window.despues = [];
    for (const k of ["bindBuffer", "bufferData", "bufferSubData", "drawArrays", "useProgram", "viewport"]) {
      const hace = WebGLRenderingContext.prototype[k];
      WebGLRenderingContext.prototype[k] = function (...x) {
        if (this.isContextLost()) window.despues.push(k);
        return hace.apply(this, x);
      };
    }
    de.getExtension("WEBGL_lose_context").loseContext();
  });
  await p.waitForFunction(() => document.querySelector(".planeta.dibujado img")?.complete);
  await p.evaluate(() => void (window.despues.length = 0)); // entre que se pierde y la página se entera cabe una imagen más: no hace nada
  for (const x of ["Parar el planeta", "Enciéndelas todas"]) assert.equal(await p.getByRole("button", { name: x }).count(), 0, `«${x}» no haría nada`);
  await p.getByRole("button", { name: "Enciende la tuya" }).click();
  await p.getByText(MIA).waitFor();
  assert.equal(await p.getByRole("button", { name: "Enciéndelas todas" }).count(), 0);
  assert.deepEqual(await p.evaluate(() => window.despues), []);
  await p.cerrar();
});

test("lo de abajo se enciende al llegar, con sus números enteros, y los botones llevan a su sitio", async () => {
  const p = await abrir(MOVIL);
  await p.locator(".pruebas .hecho.grande").scrollIntoViewIfNeeded();
  await p.waitForFunction(() => [...document.querySelectorAll(".medida-grande strong > [aria-hidden]")].map((e) => e.textContent).join() === "52,76");
  for (const e of await p.locator(".logros .hecho").all()) await e.scrollIntoViewIfNeeded(); // la tarjeta es más alta que la pantalla: se baja por ella
  await p.waitForFunction(() => [...document.querySelectorAll(".hecho > strong")].map((e) => e.textContent).join() === "11,2");
  // Quien escucha la página oye la cifra entera, no la que va subiendo.
  assert.deepEqual(await p.locator(".medida-grande .solo-lector").allInnerTexts(), ["52 aciertos de cada 100", "76 aciertos de cada 100"]);
  await p.getByRole("button", { name: "Preguntarle algo" }).click();
  await p.waitForFunction(() => document.activeElement?.id === "pregunta");
  await p.waitForFunction(() => { const c = document.querySelector("#pregunta").getBoundingClientRect(); return c.top >= 0 && c.bottom <= innerHeight; }, null, { timeout: 3000 }); // queda a la vista
  for (const [nombre, a] of [["Quiero ayudar", "#/ayudar"], ["La historia entera", "#/como"], ["Quién está detrás", "#/aviso"], ["Privacidad", "#/privacidad"]]) assert.equal(await p.locator("main").getByRole("link", { name: nombre }).first().getAttribute("href"), a);
  await p.cerrar();
});

/** Lo que se sale por un lado, lo que se corta y los botones que se pisan. Se mira dentro de la página. */
const repasar = () => {
  const ancho = document.documentElement.clientWidth;
  const mal = [];
  const nombre = (e) => `${e.tagName.toLowerCase()}.${String(e.className?.baseVal ?? e.className).trim().split(/\s+/).join(".")} «${e.textContent.trim().slice(0, 36)}»`;
  const seVe = (e) => e.checkVisibility?.({ opacityProperty: true, visibilityProperty: true }) ?? e.offsetParent !== null;
  if (document.documentElement.scrollWidth > ancho) mal.push(`la página mide ${document.documentElement.scrollWidth} de ancho`);
  // Lo que solo es para quien escucha la página (recortado entero) no se ve: no se mira.
  const recortado = (e) => { for (let x = e; x; x = x.parentElement) { const s = getComputedStyle(x); if (/^inset\((50|100)%/.test(s.clipPath) || /^rect\((0px|1px)/.test(s.clip)) return true; } return false; };
  const baja = (e) => { for (let x = e.parentElement; x; x = x.parentElement) if (/auto|scroll/.test(getComputedStyle(x).overflowX) && x.scrollWidth > x.clientWidth) return true; return false; };
  for (const e of document.querySelectorAll("h1, h2, h3, p, li, a, button, input, textarea, select, summary, dt, dd, td, th, label, strong, small")) {
    if (!seVe(e) || e.closest(".solo-lector, [aria-hidden=true], dialog:not([open])") || recortado(e)) continue;
    const c = e.getBoundingClientRect();
    if (c.width && (c.right > ancho + 1 || c.left < -1) && !baja(e)) mal.push(`se sale: ${nombre(e)}`);
    // Un texto más ancho que su caja, y la caja lo corta.
    if (e.scrollWidth > e.clientWidth + 2 && getComputedStyle(e).overflowX === "hidden" && getComputedStyle(e).textOverflow !== "ellipsis") mal.push(`se corta: ${nombre(e)}`);
  }
  const fijo = (e) => { for (let x = e; x; x = x.parentElement) if (/fixed|sticky/.test(getComputedStyle(x).position)) return true; return false; };
  const pulsan = [...document.querySelectorAll("a[href], button, input:not([type=file]), textarea, select, summary")].filter((e) => seVe(e) && !e.closest(".solo-lector, dialog:not([open])") && !fijo(e) && e.id !== "saltar");
  const cajas = pulsan.map((e) => [...e.getClientRects()]);
  for (let i = 0; i < pulsan.length; i++) for (let j = i + 1; j < pulsan.length; j++) {
    if (pulsan[i].contains(pulsan[j]) || pulsan[j].contains(pulsan[i]) || pulsan[i].closest("label") && pulsan[i].closest("label") === pulsan[j].closest("label")) continue;
    if (cajas[i].some((a) => cajas[j].some((b) => Math.min(a.right, b.right) - Math.max(a.left, b.left) > 2 && Math.min(a.bottom, b.bottom) - Math.max(a.top, b.top) > 2))) mal.push(`se pisan: ${nombre(pulsan[i])} y ${nombre(pulsan[j])}`);
  }
  return [...new Set(mal)];
};

const ANCHOS = [[320, 568], [360, 640], [390, 664], [768, 1024], [960, 600], [1024, 768], [1280, 720], [1920, 1080]];
for (const lang of ["es-ES", "en-GB"]) {
  test(`en ${lang}, nada se sale ni se pisa a ningún ancho, y en la portada se pregunta sin bajar`, async () => {
    await anuncia("dos");
    try {
      await Promise.all([0, 1, 2, 3].map(async (k) => {
        for (const [width, height] of ANCHOS.filter((_, i) => i % 4 === k)) {
          const p = await abrir({ viewport: { width, height }, isMobile: width < 768, hasTouch: width < 768, deviceScaleFactor: 1, reducedMotion: "reduce", locale: lang }, { sinGL: true });
          for (const r of PANTALLAS) {
            await p.evaluate((h) => (location.hash = h || "#/preguntar"), r);
            await p.waitForFunction((h) => location.hash === (h || "#/preguntar") && document.querySelector("main")?.innerText.trim().length > 40, r);
            await p.waitForTimeout(r ? 180 : 500);
            assert.deepEqual(await p.evaluate(repasar), [], `${width} de ancho, «${r || "portada"}», ${lang}`);
            if (r) {
              await p.evaluate(() => { for (const x of document.querySelectorAll("main details")) x.open = true; }); // y con todo abierto
              assert.deepEqual(await p.evaluate(repasar), [], `${width} de ancho, «${r}» con todo abierto, ${lang}`);
              if (lang === "en-GB") assert.doesNotMatch(await p.locator("main").innerText(), /millones/, `«${r}»: queda un «millones»`);
              continue;
            }
            // El título y el botón de preguntar, sin bajar: también en un móvil pequeño.
            const [titulo, boton, alto] = await p.evaluate(() => [document.querySelector("h1").getBoundingClientRect().top, document.querySelector(".enviar").getBoundingClientRect().bottom, innerHeight - (document.querySelector(".barra-movil")?.offsetHeight ?? 0)]);
            assert.ok(titulo >= 0 && boton <= alto, `a ${width}×${height} el botón acaba en ${Math.round(boton)} y se ve hasta ${alto}`);
          }
          await p.cerrar();
        }
      }));
    } finally {
      await anuncia("");
    }
  });
}

// Lo que mide como mucho cada pantalla del programa en un móvil de 390, con todo plegado como sale de entrada.
const MAXIMO_DENTRO = { "#/ordenador": 2750, "#/preguntar": 1450, "#/recuperar": 830 };
for (const lang of ["es-ES", "en-GB"]) {
  test(`en el programa, en ${lang}, nada se sale ni se pisa a ningún ancho`, async () => {
    const prog = await programa(dist, red);
    prog.ajustes.aviso_aceptado = "2026-12-29";
    prog.cartera.palabras_apuntadas = false;
    try {
      for (const [width, height] of [[320, 568], [360, 640], [390, 664], [768, 1024], [960, 600], [1024, 768], [1280, 720], [1920, 1080]]) {
        const p = await abrir({ viewport: { width, height }, isMobile: width < 768, hasTouch: width < 768, deviceScaleFactor: 1, reducedMotion: "reduce", locale: lang }, { sinGL: true, ruta: `${prog.url}/` });
        for (const r of ["#/ordenador", "#/preguntar", "#/ias", "#/estado", "#/recuperar", "#/copia", "#/mas"]) {
          await p.evaluate((h) => (location.hash = h), r);
          await p.waitForFunction((h) => location.hash === h && document.querySelector("main")?.innerText.trim().length > 40, r);
          await p.waitForTimeout(250);
          assert.deepEqual(await p.evaluate(repasar), [], `${width} de ancho, «${r}», ${lang}`);
          if (width === 390 && MAXIMO_DENTRO[r]) {
            const alto = await p.evaluate(() => document.querySelector("main").getBoundingClientRect().height);
            assert.ok(alto <= MAXIMO_DENTRO[r] * 1.02, `«${r}» en ${lang} mide ${Math.round(alto)} y el tope es ${MAXIMO_DENTRO[r]}`);
          }
          await p.evaluate(() => { for (const x of document.querySelectorAll("main details")) x.open = true; }); // y con todo abierto
          assert.deepEqual(await p.evaluate(repasar), [], `${width} de ancho, «${r}» con todo abierto, ${lang}`);
          if (lang === "en-GB") assert.doesNotMatch(await p.locator("main").innerText(), /millones/, `«${r}»: queda un «millones»`);
        }
        await p.cerrar();
      }
    } finally {
      prog.cerrar();
    }
  });
}

test("con la letra grande, como la pone quien ve poco, todo sigue a mano", async (t) => {
  if (salta(t, "la página con la letra del navegador más grande", "chromium")) return;
  // Es el tamaño de letra del navegador, no el zum: las medidas de la página van con él. El doble en un ordenador; una vez y media en un móvil.
  await anuncia("dos");
  try {
    for (const [width, height, letra] of [[390, 664, 24], [1280, 720, 32]]) {
      const p = await abrir({ viewport: { width, height }, isMobile: width < 768, hasTouch: width < 768, deviceScaleFactor: 1, locale: "es-ES" }, { sinGL: true });
      await (await p.context().newCDPSession(p)).send("Page.setFontSizes", { fontSizes: { standard: letra, fixed: letra } });
      await p.reload();
      assert.equal(await p.evaluate(() => getComputedStyle(document.documentElement).fontSize), `${letra}px`);
      for (const r of PANTALLAS) {
        await p.evaluate((h) => (location.hash = h || "#/preguntar"), r);
        await p.waitForFunction((h) => location.hash === (h || "#/preguntar") && document.querySelector("main")?.innerText.trim().length > 40, r);
        await p.waitForTimeout(350);
        assert.deepEqual(await p.evaluate(repasar), [], `${width} de ancho, «${r || "portada"}», letra de ${letra}`);
        await p.foto(`grande-${width}-${r.slice(2) || "portada"}`, { fullPage: true });
      }
      await p.cerrar();
    }
  } finally {
    await anuncia("");
  }
});

test("ninguna pantalla vuelve a crecer sin que nadie se dé cuenta", async () => {
  // En un móvil de 390 de ancho, con todo plegado como sale de entrada, y en los dos idiomas.
  const MAXIMO = { "": 5700, "#/como": 3530, "#/ayudar": 2000, "#/ias": 1265, "#/estado": 2100, "#/moneda": 2185, "#/empresas": 1640, "#/comprobar": 1355, "#/mas": 616 };
  for (const locale of ["es-ES", "en-GB"]) {
    const p = await abrir({ ...MOVIL, locale, userAgent: "Mozilla/5.0 (Linux; Android 14) AppleWebKit/537.36 Chrome/140 Mobile Safari/537.36" }, { sinGL: true }); // dice que es un móvil: «Ayudar» pone ahí un botón que en un ordenador no sale
    for (const [r, max] of Object.entries(MAXIMO)) {
      await p.evaluate((h) => (location.hash = h || "#/preguntar"), r);
      await p.waitForTimeout(900);
      const alto = await p.evaluate(() => document.querySelector("main").getBoundingClientRect().height);
      assert.ok(alto <= max * 1.02, `«${r || "portada"}» en ${locale} mide ${Math.round(alto)} y el tope es ${max}`); // cada motor, y cada sistema, mide las letras un poco distinto
    }
    // «Ayudar» crece al contestar: con lo que más dice, tampoco pasa de ahí.
    await p.evaluate(() => (location.hash = "#/ayudar"));
    for (const [k, v] of [["sistema", "linux"], ["memoria", "32"], ["tarjeta", "24"]]) await p.locator(`input[name=${k}][value="${v}"]`).check();
    await p.waitForTimeout(300);
    const alto = await p.evaluate(() => document.querySelector("main").getBoundingClientRect().height);
    assert.ok(alto <= 2160, `«Ayudar» contestada, en ${locale}, mide ${Math.round(alto)}`);
    await p.cerrar();
  }
});

test("la ventana de la primera pregunta: con una persona, con dos, con seis y con treinta", async () => {
  await manda("moneda", { Moneda: "nacida" }); // sin nadie puesto de antemano: solo los que se ofrecen
  try {
    for (const [cuantos, salen] of [[1, 1], [2, 2], [6, 6], [40, 30]]) {
      await anuncia(String(cuantos));
      for (const [n, o] of [["pequeno", { ...MOVIL, viewport: { width: 320, height: 568 } }], ["movil", MOVIL], ["mesa", { ...MESA, viewport: { width: 1280, height: 720 } }]]) {
        const p = await abrir(o, { sinGL: true });
        await p.locator("#pregunta").fill("hola");
        await p.locator(".enviar").click();
        const d = p.locator("dialog");
        await d.waitFor();
        assert.equal(await d.locator("input[type=radio]").count(), salen);
        // Con una sola no hay nada que elegir; con varias, no se elige por la persona.
        assert.equal(await d.locator("input[type=radio]:checked").count(), cuantos === 1 ? 1 : 0);
        // Quién te lee y qué no poner se ve sin bajar, y los botones están siempre a mano.
        const ve = await d.evaluate((e) => {
          const pie = e.querySelector(".botones").getBoundingClientRect();
          const dentro = (x) => { const c = x.getBoundingClientRect(); return c.top >= 0 && c.bottom <= pie.top + 1; };
          return [dentro(e.querySelector(".ojo")), pie.bottom <= innerHeight && pie.top > 0, e.scrollWidth <= e.clientWidth];
        });
        assert.deepEqual(ve, [true, true, true], `${cuantos} personas, ${n}`);
        assert.deepEqual(await p.evaluate(repasar), [], `${cuantos} personas, ${n}`);
        await p.foto(`ventana-${cuantos}-${n}`);
        await p.cerrar();
      }
    }
  } finally {
    await anuncia("");
    await manda("moneda", { Moneda: "cerrada" });
  }
});

test("recién nacida, sin nadie todavía: se dice, y la primera celda puede ser la tuya", async () => {
  await manda("moneda", { Moneda: "nacida" });
  await anuncia("ninguno");
  try {
    const p = await abrir(MOVIL, { antes: (q) => q.route("**/v1/estado", async (r) => { const j = await (await r.fetch()).json(); await r.fulfill({ json: { ...j, ordenadores: { nuestros: 0, otros: 0 }, ensenan: null } }); }) });
    await p.getByText("Ahora no contesta nadie.").waitFor();
    await p.locator(".muestra summary").click();
    assert.match(await p.locator(".muestra").innerText(), /respuesta de verdad/i);
    await p.getByText("Todavía no hay ninguna encendida. La primera puede ser la tuya.").waitFor();
    await p.getByRole("button", { name: "Enciende la tuya" }).click();
    await p.getByText("La primera, la tuya. Así se vería.").waitFor();
    assert.deepEqual(await p.evaluate(repasar), []);
    await p.foto("recien-nacida-movil", { fullPage: true });
    await p.cerrar();
  } finally {
    await anuncia("");
    await manda("moneda", { Moneda: "cerrada" });
  }
});

test("en el programa: la celda de este ordenador se enciende al trabajar, se mueve un rato y se queda quieta; la portada no sale", async (t) => {
  const prog = await programa(dist, red);
  try {
    prog.ajustes.aviso_aceptado = "2026-12-29";
    const p = await abrir(MESA, { ruta: `${prog.url}/` });
    await p.getByText("Tu celda está apagada.").waitFor();
    await p.getByRole("button", { name: "Empezar" }).click();
    await p.getByText("Tu celda está encendida.").waitFor();
    if (hayGL || !salta(t, "que la celda se mueva al encenderse, que pide WebGL")) await debeMoverse(t, p, "no se mueve al encenderse");
    await p.emulateMedia({ reducedMotion: "reduce" });
    assert.equal(await seMueve(p), false, "se mueve aunque se pida que no");
    await p.emulateMedia({ reducedMotion: "no-preference" });
    await p.waitForTimeout(12_500);
    assert.equal(await seMueve(p), false, "sigue gastando en dibujos mientras trabaja");
    await p.getByRole("button", { name: "Parar", exact: true }).click();
    await p.getByText("Tu celda está apagada.").waitFor();
    await p.evaluate(() => (location.hash = "#/preguntar"));
    await p.locator("#pregunta").waitFor();
    assert.equal(await p.locator(".planeta, .sueno").count(), 0, "dentro del programa sale la portada de la web");
    await p.cerrar();
  } finally {
    prog.cerrar();
  }
});

test("ningún fallo suelto en todo el rato", () => assert.deepEqual(problemas, []));
