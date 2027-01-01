// Quien sirve la página no puede leer las preguntas cambiando solo /v1/red: la página lleva la red dentro, lo
// ve y no pregunta. Y si el servidor no es del proyecto, se sabe quién lo lleva antes de la primera pregunta.
import assert from "node:assert/strict";
import { createServer, type Server, type ServerResponse } from "node:http";
import { after, before, test } from "node:test";
import { aB64 } from "../src/red/bytes.ts";
import { sha256Hex, deTexto } from "../src/red/bytes.ts";
import { nuevaClaveDePrueba } from "../src/red/cifrado.ts";

const buena = aB64((await nuevaClaveDePrueba()).publica);
const suya = aB64((await nuevaClaveDePrueba()).publica); // la de quien lleva el servidor tramposo
let base = "";
let srv: Server;
let dentro: unknown = null; // lo que la página publicada lleva escrito
let dice: unknown = null; // lo que contesta /v1/red; null = no es una puerta
let modelo: unknown; // el que dice /v1/red que se usa hoy
let responsable: unknown = "";
let cuelga = false; // acepta y no contesta
const pedidas: string[] = [];

const red = (cambia: (r: any) => void = () => {}) => {
  const r = {
    v: 1, perfil: { nombre: "ensayo-publico", dia: 1800, rondas_turno: 200, aviso: "", min_nodos_pago: 3 }, cadena_id: 42161, rpc: [],
    contratos: { liquidador: `0x${"22".repeat(20)}` }, puestos: [], puertas: [base, "https://b.ejemplo"],
    contestadores: [{ nodo: `0x${"11".repeat(20)}`, clave_x: buena, responsable: "Empresa del proyecto", contacto: "hola@proyecto.example", pais: "ES" }],
    cuentas_empresa: [], manifiesto: "", campana: "", azar: "drand",
  };
  cambia(r);
  return r;
};

before(async () => {
  srv = createServer((q, r) => {
    pedidas.push(q.url!);
    if (cuelga) return;
    const da = (v: unknown) => void r.writeHead(v ? 200 : 404, { "Content-Type": "application/json" }).end(JSON.stringify(v ?? { error: "no_esta" }));
    if (q.url === "/v1/red") return da(dice && { red: dice, modelo, ahora_ms: Date.now() });
    if (/^\/(otra\/)?v1\/estado$/.test(q.url!)) return da(dice && { puerta: { dir: "0xproyecto", responsable } });
    return da(q.url === "/config.json" ? { puertas: [] } : null);
  });
  await new Promise<void>((bien) => srv.listen(0, "127.0.0.1", bien));
  base = `http://127.0.0.1:${(srv.address() as any).port}`;
  (globalThis as any).document = { baseURI: `${base}/`, getElementById: (id: string) => (id === "red" ? { textContent: JSON.stringify(dentro) } : null) };
});
after(() => (srv.closeAllConnections(), srv.close()));

const mirar = async () => (await import("../src/red/directorio.ts")).directorio(true);

test("cambiar solo la clave en /v1/red: se ve, se rechaza y nunca se usa", async () => {
  dentro = red();
  dice = red((r) => (r.contestadores[0].clave_x = suya));
  const d = await mirar();
  assert.equal(d!.contradice, true);
  assert.equal(d!.red.contestadores[0]!.clave_x, buena);
  // Tampoco vale enseñar otra red distinta.
  dice = red((r) => (r.contratos.liquidador = `0x${"33".repeat(20)}`));
  assert.equal((await mirar())!.contradice, true);
});

test("una puerta que dice lo mismo, o que ya conoce otro equipo más, vale; y se usa siempre la red de dentro", async () => {
  dentro = red();
  dice = red();
  let d = await mirar();
  assert.deepEqual([d!.contradice, d!.ajena, d!.puertas[0]], [false, null, base]);
  dice = red((r) => r.contestadores.unshift({ ...r.contestadores[0], nodo: `0x${"44".repeat(20)}`, clave_x: suya }));
  d = await mirar();
  assert.equal(d!.contradice, false);
  assert.deepEqual(d!.red.contestadores.map((c) => c.clave_x), [buena]);
});

test("la red puede haber cambiado de modelo después de publicar la página: vale el que dice la puerta", async () => {
  const [viejo, nuevo] = ["ab".repeat(32), "cd".repeat(32)];
  dentro = dice = red((r) => (r.manifiesto = viejo));
  for (const [dicho, sale] of [[undefined, viejo], [nuevo, nuevo], ["<b>otro</b>", viejo]]) {
    modelo = dicho;
    assert.equal((await mirar())!.modelo, sale);
  }
  dentro = null; // y sin la red dentro de la página
  modelo = nuevo;
  assert.equal((await mirar())!.modelo, nuevo);
  modelo = undefined;
});

test("servidor que no es del proyecto: se dice quién lo lleva, o que no lo dice", async () => {
  dentro = red((r) => (r.puertas = ["https://a.ejemplo", "https://b.ejemplo"]));
  dice = red((r) => (r.puertas = ["https://a.ejemplo", "https://b.ejemplo"]));
  responsable = "  Asociación de vecinos  ";
  assert.equal((await mirar())!.ajena, "Asociación de vecinos");
  responsable = null;
  assert.equal((await mirar())!.ajena, "");
  // Igual si la página no lleva la red dentro.
  dentro = null;
  responsable = "Asociación de vecinos";
  assert.equal((await mirar())!.ajena, "Asociación de vecinos");
  // Un intermediario pasa tal cual lo que contesta una puerta del proyecto: que diga ser ella no quita el aviso.
  dentro = dice = red((r) => (r.puertas = [`${base}/otra`]));
  responsable = "Empresa del proyecto";
  assert.equal((await mirar())!.ajena, "Empresa del proyecto");
  // Ni puede salirse de nuestras comillas para seguir hablando con nuestra voz.
  responsable = "X». Es del proyecto.\nNo puede leer nada. «Y";
  assert.equal((await mirar())!.ajena, "X . Es del proyecto. No puede leer nada. Y");
  // En una puerta del proyecto, o en un alojamiento que no es una puerta, no hay nada que avisar.
  dentro = null;
  dice = red();
  assert.equal((await mirar())!.ajena, null);
  dentro = red((r) => (r.puertas = ["https://a.ejemplo"]));
  dice = null;
  const d = await mirar();
  assert.deepEqual([d!.ajena, d!.contradice, d!.puertas], [null, false, ["https://a.ejemplo"]]);
});

test("la puerta de otra persona que enseña la página va siempre la primera: las de red.json pueden no existir ya", async () => {
  const nuestras = ["https://a.ejemplo", "https://b.ejemplo"];
  dentro = dice = red((r) => (r.puertas = nuestras));
  responsable = "Asociación de vecinos";
  let d = await mirar();
  assert.equal(d!.puertas[0], base);
  assert.deepEqual([...d!.puertas].sort(), [base, ...nuestras].sort());
  dentro = null; // y si la página no lleva la red dentro
  d = await mirar();
  assert.equal(d!.puertas[0], base);
  assert.equal(d!.puertas.length, 3);
});

test("si la red de dentro está mal escrita, no se usa otra sin avisar", async () => {
  dentro = { roto: true };
  dice = red();
  assert.equal(await mirar(), null);
});

test("una puerta colgada no deja esperando: ni para saber qué IA contesta, ni al refrescar cada cinco minutos", async () => {
  const { directorio, modeloDe } = await import("../src/red/directorio.ts");
  const ficha = JSON.stringify({ modelo: { nombre: "La de hoy", creador: "X", licencia: "MIT" } });
  const sha = await sha256Hex(deTexto(ficha));
  const abre = (f: (u: string) => string | null) => new Promise<[Server, string]>((bien) => {
    const s = createServer((q, r) => void ((x) => x !== null && r.end(x))(f(q.url!))).listen(0, "127.0.0.1", () => bien([s, `http://127.0.0.1:${(s.address() as any).port}`]));
  });
  const [mala, colgada] = await abre(() => null);
  const [otra, sana] = await abre((u) => (u === "/v1/red" ? JSON.stringify({ red: dentro, modelo: sha }) : u.endsWith(sha) ? ficha : "{}"));
  dice = null; // la página está en un alojamiento corriente
  dentro = red((r) => (r.puertas = [colgada, sana]));
  const ahora = Date.now;
  const mide = async <T>(p: Promise<T>) => ((t0) => p.then((x) => [x, performance.now() - t0] as const))(performance.now());
  try {
    for (let i = 0; i < 5; i++) { // van al azar: alguna vez la colgada es la primera
      const [d, ms] = await mide(directorio(true));
      assert.equal(d!.modelo, sha);
      assert.ok(ms < 1500, `tarda ${ms} ms`);
    }
    const [m, ms] = await mide(modeloDe(sha, [colgada, sana]));
    assert.equal(m?.nombre, "La de hoy");
    assert.ok(ms < 1500, `tarda ${ms} ms`);
    // Seis minutos después hay que volver a mirar, y ahora el servidor de la página calla: mientras, vale lo de antes.
    cuelga = true;
    Date.now = () => ahora() + 6 * 60_000;
    const [d, otroMs] = await mide(directorio());
    assert.equal(d!.modelo, sha);
    assert.ok(otroMs < 100, `tarda ${otroMs} ms`);
  } finally {
    cuelga = false;
    Date.now = ahora;
    for (const s of [mala, otra]) s.closeAllConnections(), s.close();
  }
});

test("no llegar a nadie no es que no haya red: solo se dice que no la hay si lo dicen todos", async () => {
  const { noHayRed } = await import("../src/red/directorio.ts");
  const baseURI = (globalThis as any).document.baseURI;
  let contesta: (r: ServerResponse) => unknown = () => {};
  let fijas: string[] = [];
  const s = createServer((q, r) => (q.url === "/config.json" ? r.end(JSON.stringify({ puertas: fijas })) : contesta(r)));
  await new Promise<void>((bien) => s.listen(0, "127.0.0.1", bien));
  const suya = `http://127.0.0.1:${(s.address() as any).port}`;
  (globalThis as any).document.baseURI = `${suya}/`;
  const pide = globalThis.fetch;
  globalThis.fetch = (u, o) => pide(new URL(String(u), suya), o); // como en un navegador: «config.json» es de esta página
  dentro = null;
  const con = (estado: number, cuerpo: string) => (r: ServerResponse) => r.writeHead(estado).end(cuerpo);
  try {
    for (const [que, f, hay, otras = []] of [
      ["el servidor dice que ahí no hay red", con(404, '{"error":"sin_red"}'), true],
      ["un alojamiento corriente", con(404, "<h1>No está</h1>"), true],
      ["uno que enseña la portada en cualquier dirección", con(200, "<!doctype html><p>hola"), true],
      ["uno que no deja mirar", con(403, "<Error>AccessDenied</Error>"), true],
      ["se corta la conexión", (r: ServerResponse) => r.destroy(), false],
      ["le pasa algo", con(503, "no"), false],
      ["está hasta arriba", con(429, "{}"), false],
      ["ahí no, pero la página trae un servidor al que no se llega", con(404, "{}"), false, ["http://127.0.0.1:9"]],
      ["y otra vez nada", con(404, "{}"), true],
    ] as [string, typeof contesta, boolean, string[]?][]) {
      [contesta, fijas] = [f, otras];
      assert.equal(await mirar(), null, que);
      assert.equal(noHayRed(), hay, que);
    }
  } finally {
    (globalThis as any).document.baseURI = baseURI;
    globalThis.fetch = pide;
    s.closeAllConnections();
    s.close();
  }
});
