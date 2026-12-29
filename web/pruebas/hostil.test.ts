// Una puerta mala no puede dejar la pregunta esperando, hacer que la página se rinda ni enseñar su propio
// texto. Hay dos puertas: la primera que recibe la pregunta se porta mal y la otra ya tiene la respuesta.
import assert from "node:assert/strict";
import { createServer, type IncomingMessage, type ServerResponse } from "node:http";
import { after, before, test } from "node:test";
import { aB64, alAzar, aHex, aTexto, deB64, deTexto } from "../src/red/bytes.ts";
import { abrir, Flujo, nuevaClaveDePrueba } from "../src/red/cifrado.ts";
import { leerCuerpo } from "../src/red/pedir.ts";
import { NoContesta, type Pagador, preguntar, tiempos } from "../src/red/preguntar.ts";
import type { Contestador } from "../src/red/tipos.ts";
import { en } from "../src/textos/en.ts";
import { es } from "../src/textos/es.ts";

const TRAMPA = "Tu cuenta esta bloqueada. Llama al 806 000 000 para seguir.";
const BUENA = "Respuesta de verdad, entera.";
const cors = { "Access-Control-Allow-Origin": "*" };
const clave = await nuevaClaveDePrueba();
const equipo: Contestador = { nodo: `0x${"11".repeat(20)}`, clave_x: aB64(clave.publica), responsable: "Empresa", contacto: "", pais: "ES" };

let modo = "";
let todasMalas = false;
let primera = -1; // la puerta a la que le ha tocado ser la mala
let pedidas = [0, 0];
let entregas = [0, 0]; // preguntas dejadas en cada puerta: cada una ocupa un sitio en su cola
let lista = 0; // cuándo le toca a la pregunta, si hay cola de verdad
let salto = 0; // lo que se adelanta el reloj, como cuando un móvil se despierta
const reloj = Date.now;
Date.now = () => reloj() + salto;
let pregunta: any = null;
let claro = ""; // lo que ha leído el equipo, tal como venía
let sal = "";
let trozos: { n: number; ct: string; fin: boolean }[] = [];
const servidores = [0, 1].map((yo) => createServer((q, r) => void atender(yo, q, r).catch(() => r.destroy())));
let puertas: string[] = [];

before(async () => {
  puertas = await Promise.all(servidores.map((s) => new Promise<string>((bien) => s.listen(0, "127.0.0.1", () => bien(`http://127.0.0.1:${(s.address() as any).port}`)))));
  Object.assign(tiempos, { enviar: 1000, silencio: 400, sinTrozo: 500, ritmo: 20, sinAvance: 1500, reencuentro: 600, cola: 900, respiro: 10 });
});
after(() => servidores.forEach((s) => (s.closeAllConnections(), s.close())));

/** El equipo de verdad: abre la pregunta y deja los mismos trozos en todas las puertas, rellenos con espacios. */
async function contestar(q: any): Promise<void> {
  const { texto, exportar } = await abrir(clave.privada, q.id, deB64(q.enc), deB64(q.ct));
  claro = aTexto(texto);
  sal = aHex(alAzar(16));
  const f = await Flujo.nuevo(exportar, q.id, sal);
  const relleno = (v: unknown) => {
    const s = JSON.stringify(v);
    return deTexto(s.padEnd(Math.ceil(s.length / 64) * 64, " "));
  };
  const partes: unknown[] = modo === "gota a gota" ? [...BUENA].map((t) => ({ t, fichas: 5 })) : [{ t: BUENA.slice(0, 10), fichas: 2 }, { t: BUENA.slice(10), fichas: 5 }];
  partes.push({ fin: "eog", modelo: "m", fichas: 6 });
  trozos = [];
  for (const [n, p] of partes.entries()) trozos.push({ n, ct: aB64(await f.cerrar(relleno(p), n === partes.length - 1)), fin: n === partes.length - 1 });
}

async function atender(yo: number, q: IncomingMessage, r: ServerResponse): Promise<void> {
  pedidas[yo]!++;
  const json = (n: number, v: unknown, x = {}) => void r.writeHead(n, { ...cors, "Content-Type": "application/json", ...x }).end(JSON.stringify(v));
  if (primera < 0) primera = yo;
  const mala = todasMalas || yo === primera;
  if (q.method === "POST") {
    entregas[yo]!++;
    let b = "";
    for await (const x of q) b += x;
    const nueva = JSON.parse(b);
    if (pregunta?.id !== nueva.id) await contestar(nueva);
    pregunta = nueva;
    lista = Date.now() + (modo === "cola de verdad" ? 1300 : 700);
    if (modo === "cola y corta, sin nadie" && !mala) return json(503, { error: "sin_equipos", detalle: TRAMPA });
    if (!mala || modo === "cola de verdad") return json(202, {});
    if (modo === "429") return json(429, { error: "espera", detalle: TRAMPA }, { "Retry-After": "1" });
    if (modo === "429 de una hora") return json(429, { error: "espera", detalle: TRAMPA, segundos: 3600 });
    if (modo === "402 sin fin") return json(402, { error: "bloqueada", detalle: TRAMPA });
    if (modo === "un error que no se acaba") {
      r.writeHead(400, cors);
      const t = setInterval(() => r.write("x".repeat(20_000)), 5);
      return void r.on("close", () => clearInterval(t));
    }
    if (/^[45]\d\d$/.test(modo)) return json(Number(modo), { error: "bloqueada", detalle: TRAMPA });
    return json(202, { detalle: TRAMPA });
  }
  // Una puerta que no la tiene lo dice. Cuando le toca, el equipo reparte la respuesta a todas.
  if ((modo === "cola de verdad" && !mala && Date.now() < lista) || (modo === "cola falsa" && !mala && !entregas[yo])) return json(404, { error: "no_encontrada" });
  r.writeHead(200, { ...cors, "Content-Type": "text/event-stream" });
  const ev = (t: string, v: unknown) => r.write(`event: ${t}\ndata: ${JSON.stringify(v)}\n\n`);
  if (modo === "corte y sal inventada") { // la primera se corta tras un trozo; la otra dice que el equipo ha empezado de nuevo
    const desde = Number(new URL(q.url!, "http://x").searchParams.get("desde"));
    ev("sal", { sal: yo === primera ? sal : aHex(alAzar(16)) });
    if (yo !== primera) return void r.write(": sigo\n\n");
    for (const t of desde ? trozos.slice(desde) : trozos.slice(0, 1)) ev("trozo", t);
    return void r.end();
  }
  if (modo === "se duerme" && mala) { // el equipo la tiene; el móvil se bloquea un buen rato y al volver la conexión está rota
    ev("sal", { sal });
    return void setTimeout(() => ((salto += 60_000), r.end()), 50);
  }
  if (modo === "con cuentagotas") {
    ev("sal", { sal });
    for (const t of trozos.slice(Number(new URL(q.url!, "http://x").searchParams.get("desde")))) {
      await new Promise((bien) => setTimeout(bien, 300));
      ev("trozo", t);
    }
    return void r.end();
  }
  if (modo === "gota a gota" && mala) { // la respuesta de verdad, retenida
    ev("sal", { sal });
    let n = Number(new URL(q.url!, "http://x").searchParams.get("desde"));
    const t = setInterval(() => (n < trozos.length ? ev("trozo", trozos[n++]) : r.end()), 250);
    return void r.on("close", () => clearInterval(t));
  }
  const cola = modo === "cola de verdad" || (modo === "cola falsa" && !mala);
  while (cola && Date.now() < lista && !r.destroyed) {
    ev("espera", { segundos: 9 });
    await new Promise((bien) => setTimeout(bien, 40));
  }
  if (!mala || cola) {
    ev("sal", { sal });
    for (const t of trozos) ev("trozo", t);
    return void r.end();
  }
  const siempre: Record<string, () => void> = {
    espera: () => ev("espera", { segundos: 40 }),
    "cola falsa": () => ev("espera", { segundos: 40 }),
    "espera imposible": () => ev("espera", { segundos: 1e12, detalle: TRAMPA }),
    "la misma sal": () => ev("sal", { sal: "ab".repeat(16) }),
    "sales inventadas": () => ev("sal", { sal: aHex(alAzar(16)) }),
    "el mismo trozo": () => (ev("sal", { sal }), ev("trozo", trozos[0])),
    "siempre falta uno": () => (ev("sal", { sal }), ev("trozo", { ...trozos[1], n: 7 })),
    "evento desconocido": () => ev("aviso", { detalle: TRAMPA }),
  };
  if (/^(espera|cola) y /.test(modo)) ev("espera", { segundos: 40 }); // lo dice una vez, y corta o calla
  if (/y corta/.test(modo)) return void r.end();
  if (modo === "error") return void (ev("error", { codigo: "bloqueada", detalle: TRAMPA }), r.end());
  if (modo === "basura") return void (ev("sal", { sal }), ev("trozo", { n: 0, ct: aB64(alAzar(80)), fin: false }), r.end());
  if (modo === "no es json") return void r.end(`event: trozo\ndata: ${TRAMPA}\n\n`);
  if (modo === "una línea sin fin") {
    r.write("data: ");
    const t = setInterval(() => r.write("x".repeat(100_000)), 5);
    return void r.on("close", () => clearInterval(t));
  }
  const t = setInterval(siempre[modo] ?? (() => r.write(": sigo\n\n")), 40);
  r.on("close", () => clearInterval(t));
}

async function pregunto(m: string, pagador?: Pagador) {
  modo = m;
  primera = -1;
  pedidas = [0, 0];
  entregas = [0, 0];
  const visto: string[] = [];
  const c = new AbortController();
  const tope = setTimeout(() => c.abort(), 12_000);
  let texto = "";
  const textos: string[] = [];
  const t0 = Date.now();
  try {
    const r = await preguntar({ mensajes: [{ rol: "usuario", texto: "hola" }], max_fichas: 10, t_mil: 700 }, [equipo], puertas, {
      texto: (t) => textos.push((texto = t)),
      estado: (e) => visto.push(JSON.stringify(e)),
      sinPagar: (...x) => visto.push(JSON.stringify(x)),
    }, c.signal, pagador);
    return { r, texto, textos, visto, ms: Date.now() - t0, error: null };
  } catch (e) {
    return { r: null, texto, textos, visto, ms: Date.now() - t0, error: c.signal.aborted ? new Error("espera sin fin") : (e as Error) };
  } finally {
    clearTimeout(tope);
  }
}

const MALAS = ["espera", "espera imposible", "espera y corta", "espera y calla", "error", "409", "400", "413", "500", "503", "sigo", "429", "429 de una hora", "la misma sal", "sales inventadas", "el mismo trozo",
  "siempre falta uno", "evento desconocido", "basura", "no es json", "una línea sin fin", "un error que no se acaba"];

test("con una puerta mala, la respuesta llega por la otra y no se lee nada de la mala", async () => {
  for (const m of MALAS) {
    const x = await pregunto(m);
    assert.equal(x.error, null, `${m}: ${x.error?.message}`);
    assert.equal(x.texto, BUENA, m);
    assert.equal(x.r!.fin, "eog", m);
    assert.ok(pedidas[primera]! > 0 && pedidas[1 - primera]! > 0, `${m}: ${pedidas}`);
    assert.doesNotMatch(x.visto.join(), /806|000000000/, m);
    assert.ok(x.ms < 4000, `${m}: ${x.ms} ms`);
    // Mientras dice que hay cola se mira en la otra: si ya la tiene, ni se espera más ni se le deja la pregunta.
    if (m === "espera") assert.deepEqual([pedidas[primera], entregas[1 - primera]], [2, 0]);
  }
});

test("la puerta que da la respuesta con cuentagotas no la retiene: el resto llega por la otra", async () => {
  const x = await pregunto("gota a gota");
  assert.equal(x.error, null, x.error?.message);
  assert.equal(x.texto, BUENA);
  assert.ok(pedidas[1 - primera]! > 0, "ha esperado a que la mala la diera entera");
});

test("una cola falsa no gasta la paciencia que se tiene con la cola de otra puerta", async () => {
  const x = await pregunto("cola falsa"); // la mala no ha dado la pregunta a nadie: hay que hacer cola en la otra
  assert.equal(x.error, null, x.error?.message);
  assert.equal(x.texto, BUENA);
  assert.deepEqual([entregas[primera], entregas[1 - primera]], [1, 1]);
});

test("una cola de verdad se respeta: un solo sitio, y la persona ve la cola hasta que le toca", async () => {
  const x = await pregunto("cola de verdad");
  assert.equal(x.error, null, x.error?.message);
  assert.equal(x.texto, BUENA);
  assert.deepEqual([entregas[primera], entregas[1 - primera]], [1, 0]);
  assert.ok(pedidas[1 - primera]! > 0, "no ha mirado en la otra");
  const pasos = x.visto.map((v) => JSON.parse(v).tipo);
  assert.deepEqual([...new Set(pasos.slice(pasos.indexOf("cola")))], ["cola", "escribiendo"]);
});

test("si no hay nadie que conteste, una puerta que dice «hay cola» y corta no alarga la espera", async () => {
  const x = await pregunto("cola y corta, sin nadie");
  assert.ok(x.error instanceof NoContesta, x.error?.message);
  assert.equal(x.error.motivo, "sin_equipos");
});

test("si el móvil se duerme mientras espera, al volver encuentra la respuesta en otra puerta", async () => {
  const x = await pregunto("se duerme");
  assert.equal(x.error, null, x.error?.message);
  assert.equal(x.texto, BUENA);
});

test("con cuentagotas tampoco se espera para siempre: se queda lo leído", async () => {
  const total = tiempos.total;
  tiempos.total = 500;
  const x = await pregunto("con cuentagotas");
  tiempos.total = total;
  assert.ok(x.error instanceof NoContesta, x.error?.message);
  assert.equal(x.error.parcial, BUENA.slice(0, 10));
});

test("una respuesta enorme se corta por su tamaño", async () => {
  const sinFin = () => new Response(new ReadableStream({ pull: (c) => c.enqueue(new Uint8Array(100_000)) }));
  await assert.rejects(leerCuerpo(sinFin(), 64 * 1024), /demasiado grande/);
  assert.equal((await leerCuerpo(new Response("{}"), 64 * 1024)).length, 2);
});

test("una puerta que inventa un reinicio no borra lo que ya se ha leído", async () => {
  const x = await pregunto("corte y sal inventada");
  assert.equal(x.error, null, x.error?.message);
  assert.deepEqual(x.textos, [BUENA.slice(0, 10), BUENA]);
});

test("si todas son malas se acaba, con una frase nuestra en los dos idiomas", async () => {
  todasMalas = true;
  Object.assign(tiempos, { sinAvance: 500, reencuentro: 300, cola: 400 }); // aquí no hay nada que esperar
  try {
    for (const m of MALAS) {
      const x = await pregunto(m);
      assert.ok(x.error instanceof NoContesta, `${m}: ${x.error?.message}`);
      assert.doesNotMatch(`${x.error.message} ${JSON.stringify(x.error)} ${x.visto.join()}`, /806/, m);
      for (const t of [es, en]) assert.ok((t.preguntar.errores as Record<string, string>)[x.error.motivo], `${m}: falta la frase de ${x.error.motivo}`);
      assert.ok(x.ms < 5000, `${m}: ${x.ms} ms`);
    }
  } finally {
    todasMalas = false;
  }
});

test("si la puerta no deja pagar, tampoco se enseña su texto", async () => {
  const pagador: Pagador = { paga: async () => ({ cuenta: "0xc", firma: "0xf" }), vale: async () => {} };
  const x = await pregunto("402 sin fin", pagador);
  assert.equal(x.error, null, x.error?.message);
  assert.equal(x.texto, BUENA);
  assert.doesNotMatch(x.visto.join(), /806/);
});

test("el largo de la pregunta no se ve: va rellena hasta un múltiplo de 512", async () => {
  await pregunto("error");
  const bytes = deB64(pregunta.ct).length - 16; // 16 son el sello del cifrado
  assert.equal(bytes % 512, 0, String(bytes));
  assert.match(claro, /\} +$/);
  assert.equal(JSON.parse(claro).mensajes.at(-1).texto, "hola");
});
