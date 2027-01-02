// La pregunta llega entera aunque fallen puertas. Enfrente hay puertas de mentira en Go que cifran
// de verdad con interno/cifrado (pruebas/ayudante/puerta.go).
import assert from "node:assert/strict";
import { type ChildProcess, execFileSync, spawn } from "node:child_process";
import { mkdtempSync, rmSync } from "node:fs";
import { createServer } from "node:http";
import type { AddressInfo } from "node:net";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { after, before, test } from "node:test";
import { type Estado, NoContesta, ordenar, type Pagador, preguntar, sospechosas, tiempos } from "../src/red/preguntar.ts";
import { Fallo } from "../src/red/pedir.ts";
import { LectorSSE } from "../src/red/sse.ts";
import { leerRed, type Red } from "../src/red/tipos.ts";

const aqui = new URL(".", import.meta.url).pathname;
let carpeta = "";
let go: ChildProcess;
let puertas: string[] = [];
let red: Red;

const modos = async (...m: string[]) => {
  const r = await fetch(`${puertas[0]}/prueba/modo`, { method: "POST", body: JSON.stringify({ Modos: m }) });
  assert.equal(r.status, 200);
};
const leidas = async () => (await (await fetch(`${puertas[0]}/prueba/leidas`)).json()).leidas as string[];

before(async () => {
  carpeta = mkdtempSync(join(tmpdir(), "web-puerta-"));
  const bin = join(carpeta, "ayudante");
  execFileSync("go", ["build", "-o", bin, "./ayudante"], { cwd: aqui, stdio: "inherit" });
  go = spawn(bin, ["puerta", "127.0.0.1:0,127.0.0.1:0"], { stdio: ["ignore", "pipe", "inherit"] });
  puertas = await new Promise<string[]>((bien) => {
    go.stdout!.once("data", (b: Buffer) => bien(String(b).trim().split(" ").slice(3)));
  });
  red = leerRed((await (await fetch(`${puertas[0]}/v1/red`)).json()).red);
  Object.assign(tiempos, { enviar: 1500, silencio: 700, sinTrozo: 1500, reencuentro: 3000, respiro: 20, cola: 5000 });
});

after(() => {
  go?.kill();
  if (carpeta) rmSync(carpeta, { recursive: true, force: true });
});

const pet = (texto: string) => ({ mensajes: [{ rol: "usuario" as const, texto }], max_fichas: 1024, t_mil: 1000 });

async function hacer(texto: string, equipos = red.contestadores.slice(0, 2), lista = puertas, para = new AbortController()) {
  const estados: Estado["tipo"][] = [];
  const textos: string[] = [];
  const r = await preguntar(pet(texto), equipos, lista, {
    texto: (t) => textos.push(t),
    estado: (e) => void (estados.at(-1) !== e.tipo && estados.push(e.tipo)),
  }, para.signal);
  return { r, estados, textos, final: textos.at(-1) ?? "" };
}

// --- Pagar para pasar antes. Quien firma es el programa; aquí, uno de mentira que apunta lo que le piden. ---

function conPagador(falla?: string) {
  const firmadas: string[] = [];
  const vales: { id: string; nodo: string; fichas: number }[] = [];
  const pagador: Pagador = {
    paga: async (id, nodo) => {
      if (falla) throw new Fallo(429, "limite_diario", falla);
      firmadas.push(`${id} ${nodo}`);
      return { cuenta: "0xcuenta", firma: "0xfirma" };
    },
    vale: async (id, nodo, fichas) => void vales.push({ id, nodo, fichas }),
  };
  const pagado: number[] = [];
  const sinPagar: string[] = [];
  return {
    firmadas, vales, pagado, sinPagar,
    async pregunta(texto: string, para = new AbortController()) {
      let t = "";
      const r = await preguntar(pet(texto), red.contestadores.slice(0, 1), puertas, {
        texto: (x) => (t = x), estado: () => {}, pagado: (n) => pagado.push(n), sinPagar: (codigo, delPrograma) => sinPagar.push(delPrograma ?? codigo),
      }, para.signal, pagador);
      return { r, texto: t };
    },
  };
}
const pagadas = async () => (await (await fetch(`${puertas[0]}/prueba/leidas`)).json()).pagadas as string[];
const unRato = () => new Promise((b) => setTimeout(b, 30));

const ENTERA = /^Claro\. Aquí tienes[\s\S]*lo escribo más formal\.$/;

test("respuesta normal, en trozos y con el origen", async () => {
  await modos("normal", "normal");
  const { r, final, textos } = await hacer("hola uno");
  assert.match(final, ENTERA);
  assert.ok(textos.length > 10);
  assert.equal(r.fin, "eog");
  assert.equal(r.modelo, red.manifiesto);
  assert.equal(r.fichas, 87);
  assert.ok((await leidas()).some((x) => x.includes("hola uno")));
});

test("todas las averías de una puerta acaban igual: la respuesta entera", async () => {
  for (const m of ["corta", "calla", "caida", "apagada", "altera", "reinicia", "espera", "lento"]) {
    for (const par of [[m, "normal"], ["normal", m]]) {
      if (m === "lento") tiempos.silencio = 2000;
      await modos(par[0]!, par[1]!);
      const { final, r } = await hacer(`avería ${par.join(" ")}`);
      assert.match(final, /Claro\. Aquí tienes[\s\S]*lo escribo más formal\.$/, par.join(" "));
      assert.equal(final.split("Claro. Aquí").length, 2, `${par.join(" ")}: repite texto`);
      assert.equal(r.fin, "eog");
      tiempos.silencio = 700;
    }
  }
});

test("la puerta colgada retrasa una sola vez: la pregunta siguiente entra por la otra", async () => {
  let llegan = 0;
  const colgada = createServer(() => void llegan++); // acepta y no contesta
  await new Promise<void>((bien) => colgada.listen(0, "127.0.0.1", bien));
  const url = `http://127.0.0.1:${(colgada.address() as AddressInfo).port}`;
  const normal = tiempos.aceptar;
  tiempos.aceptar = 400; // una pregunta corta no gasta los doce segundos de una larga
  const va = async (texto: string) => {
    const t0 = Date.now();
    let primera = 0;
    const r = await preguntar(pet(texto), red.contestadores.slice(0, 1), () => ({ ajenas: [url, ...puertas], suyas: [] }), { texto: () => void (primera ||= Date.now() - t0), estado: () => {} }, new AbortController().signal);
    return { fin: r.fin, primera };
  };
  try {
    await modos("normal", "normal");
    const a = await va("con una colgada");
    assert.ok(a.fin === "eog" && a.primera >= 400 && a.primera < 1400, `tarda ${a.primera} ms`);
    assert.equal(llegan, 1);
    const b = await va("y otra más");
    assert.ok(b.fin === "eog" && b.primera < 300, `tarda ${b.primera} ms`);
    assert.equal(llegan, 1, "se le ha vuelto a preguntar la primera");
  } finally {
    tiempos.aceptar = normal;
    colgada.closeAllConnections();
    colgada.close();
  }
});

test("si una puerta ocupa el número de la pregunta en las demás, se cierra con otro y no se le vuelve a dar la primera", async () => {
  const ocupadas = async () => (await (await fetch(`${puertas[0]}/prueba/leidas`)).json()).ocupadas as number;
  for (const m of ["ocupa", "estropea"]) {
    await modos(m, "normal");
    sospechosas.clear();
    const antes = await ocupadas();
    let despues = 0;
    for (let k = 0; despues < 4; k++) { // hasta que una haya pasado antes por ella, y cuatro más
      assert.ok(k < 40);
      const { final, r } = await hacer(`${m} ${k}`);
      assert.match(final, ENTERA, m);
      assert.equal(r.fin, "eog");
      if (sospechosas.size) despues++;
    }
    assert.equal(await ocupadas(), antes + 1, "desde entonces va la última");
    assert.deepEqual([...sospechosas.keys()], [puertas[0]]);
  }
  sospechosas.clear();
  await modos("normal", "normal");
});

test("si el equipo empieza de nuevo por otra puerta, no se mezclan dos respuestas", async () => {
  await modos("corta", "reinicia");
  // Se repite hasta que la primera puerta sea la que corta: el orden depende del número de la pregunta.
  for (let k = 0; k < 8; k++) {
    await modos("corta", "reinicia");
    const { final, textos } = await hacer(`reinicio ${k}`);
    assert.match(final, /lo escribo más formal\.$/);
    assert.equal(final.split("Claro. Aquí").length, 2);
    if (final.startsWith("(segunda ejecución)") && textos.includes("")) return;
  }
  assert.fail("no se ha llegado a ver un reinicio a medias");
});

test("cola: espera y sigue", async () => {
  await modos("cola", "cola");
  const { final, estados } = await hacer("con cola");
  assert.ok(estados.includes("cola"));
  assert.match(final, ENTERA);
});

test("sin equipos y sin puertas: lo dice y no se queda colgado", async () => {
  await modos("sin_equipos", "sin_equipos");
  const t0 = Date.now();
  await assert.rejects(hacer("x"), (e: unknown) => e instanceof NoContesta && e.motivo === "sin_equipos");
  assert.ok(Date.now() - t0 < 2000);
  await modos("caida", "caida");
  await assert.rejects(hacer("x"), (e: unknown) => e instanceof NoContesta && e.motivo === "sin_conexion");
  await assert.rejects(hacer("x", red.contestadores.slice(0, 2), ["http://127.0.0.1:9"]), (e: unknown) => e instanceof NoContesta && e.motivo === "sin_conexion");
  await assert.rejects(hacer("x", []), (e: unknown) => e instanceof NoContesta && e.motivo === "sin_equipos");
  await modos("normal", "normal");
});

test("nunca se cifra para dos responsables a la vez", async () => {
  await assert.rejects(hacer("x", red.contestadores), /varios responsables/);
});

test("parar corta enseguida", async () => {
  await modos("lento", "lento");
  const c = new AbortController();
  setTimeout(() => c.abort(), 300);
  const t0 = Date.now();
  await assert.rejects(hacer("x", undefined, undefined, c), (e: unknown) => (e as Error).name === "AbortError");
  assert.ok(Date.now() - t0 < 1000);
  await modos("normal", "normal");
});

test("pagada: lleva la firma y al acabar se firma el vale por las fichas de verdad", async () => {
  await modos("normal", "normal");
  const p = conPagador();
  const { r, texto } = await p.pregunta("pago uno");
  await unRato();
  assert.match(texto, ENTERA);
  assert.deepEqual(p.firmadas, [`${r.id} ${red.contestadores[0]!.nodo}`]);
  assert.ok((await pagadas()).includes(`${r.id} 0xcuenta 0xfirma`));
  assert.deepEqual(p.vales, [{ id: r.id, nodo: red.contestadores[0]!.nodo, fichas: 87 }]);
  assert.deepEqual([p.pagado, p.sinPagar], [[87], []]);
});

test("si una puerta no deja pagar o el programa no firma, la misma pregunta va sin pagar y dice por qué", async () => {
  await modos("sin_credito", "sin_credito");
  const p = conPagador();
  const { texto } = await p.pregunta("sin crédito");
  await unRato();
  assert.match(texto, ENTERA);
  assert.deepEqual([p.vales, p.pagado], [[], []]);
  assert.deepEqual(p.sinPagar, ["sin_credito"]); // el código: la frase la pone la página
  await modos("normal", "normal");
  const q = conPagador("Hoy ya has usado tus monedas en 20 preguntas.");
  const antes = (await pagadas()).length;
  assert.match((await q.pregunta("límite")).texto, ENTERA);
  assert.equal((await pagadas()).length, antes);
  assert.deepEqual([q.vales, q.sinPagar], [[], ["Hoy ya has usado tus monedas en 20 preguntas."]]);
});

test("si se para a mitad se paga solo lo leído, y nada si no se leyó nada", async () => {
  await modos("lento", "lento");
  tiempos.silencio = 2000;
  const p = conPagador();
  const c = new AbortController();
  setTimeout(() => c.abort(), 1600);
  await assert.rejects(p.pregunta("a medias", c), (e: unknown) => (e as Error).name === "AbortError");
  await unRato();
  assert.equal(p.vales.length, 1);
  assert.ok(p.vales[0]!.fichas > 0 && p.vales[0]!.fichas < 60, String(p.vales[0]!.fichas));
  const q = conPagador();
  const d = new AbortController();
  d.abort();
  await assert.rejects(q.pregunta("nada", d));
  await unRato();
  assert.deepEqual(q.vales, []);
  tiempos.silencio = 700;
  await modos("normal", "normal");
});

test("un equipo que dice más fichas de las que caben en su texto no cobra de más", async () => {
  await modos("infla", "infla");
  const p = conPagador();
  const { texto } = await p.pregunta("infla");
  await unRato();
  assert.equal(p.vales[0]!.fichas, new TextEncoder().encode(texto).length + 4);
  assert.ok(p.vales[0]!.fichas < 400);
  await modos("normal", "normal");
});

test("aunque caiga una puerta a mitad, se firma un solo vale", async () => {
  await modos("corta", "normal");
  const p = conPagador();
  const { texto } = await p.pregunta("corte pagado");
  await unRato();
  assert.match(texto, ENTERA);
  assert.equal(p.vales.length, 1);
  assert.equal(p.vales[0]!.fichas, 87);
  await modos("normal", "normal");
});

test("orden de puertas igual que en Go", async () => {
  const s = execFileSync("go", ["run", "./ayudante", "orden", "ab".repeat(32), "https://a.ejemplo/", "https://b.ejemplo", "https://c.ejemplo"], { cwd: aqui });
  assert.deepEqual(await ordenar("ab".repeat(32), ["https://a.ejemplo", "https://b.ejemplo", "https://c.ejemplo"]), String(s).trim().split(" "));
});

test("lector de eventos con cortes en cualquier sitio", () => {
  const todo = ": hola\r\n\r\nid: 3\r\nevent: trozo\r\ndata: {\"a\":1}\r\n\r\nevent: x\ndata: uno\ndata: dos\n\n: sigo\n\ndata: solo\n\nevent: nada\n\n";
  const esperado = [
    { tipo: ":", datos: "hola" }, { tipo: "trozo", datos: '{"a":1}' }, { tipo: "x", datos: "uno\ndos" },
    { tipo: ":", datos: "sigo" }, { tipo: "message", datos: "solo" },
  ];
  for (let n = 1; n <= todo.length; n++) {
    const l = new LectorSSE();
    const r = [];
    for (let i = 0; i < todo.length; i += n) r.push(...l.poner(todo.slice(i, i + n)));
    assert.deepEqual(r, esperado, `cortes de ${n}`);
  }
});

test("un evento que no acaba nunca no llena la memoria", () => {
  assert.throws(() => new LectorSSE().poner(`data: ${"x".repeat(600_000)}`), /largo/);
  const l = new LectorSSE();
  assert.throws(() => {
    for (let i = 0; i < 100; i++) l.poner(`data: ${"x".repeat(9000)}\n`);
  }, /largo/);
  // Muchos eventos seguidos, cada uno corriente, sí valen.
  const m = new LectorSSE();
  for (let i = 0; i < 100; i++) assert.equal(m.poner(`data: ${"x".repeat(9000)}\n\n`).length, 1);
});
