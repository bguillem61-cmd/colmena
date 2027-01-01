// Un servidor que acepta la conexión y no contesta no hace esperar a nadie: se pinta con lo que dicen los demás. Y lo que llega torcido se queda fuera.
import assert from "node:assert/strict";
import { createServer, type Server } from "node:http";
import { after, before, test } from "node:test";
import { ajenos, averias, puestosDe } from "../src/paginas/estado.ts";
import type { Directorio } from "../src/red/directorio.ts";
import { type Ia, lasIas } from "../src/red/ias.ts";
import { alFinal, callada, json, tiempos } from "../src/red/pedir.ts";
import { type Leido, leerServidores } from "../src/red/puertas.ts";
import { leerRed } from "../src/red/tipos.ts";

const COLGADO = 900; // lo que se le espera en estas pruebas
const dicen = new Map<string, unknown>(); // lo que contesta cada uno a todo; "cuelga" = acepta y calla
const sitios: Record<string, string> = {};
const srvs: Server[] = [];

before(async () => {
  Object.assign(tiempos, { leer: COLGADO, callado: COLGADO });
  for (const n of ["a", "b", "c", "d"]) {
    const s = createServer((_, r) => {
      const v = dicen.get(n);
      if (v !== "cuelga") r.end(JSON.stringify(v ?? { puerta: { dir: n } }));
    });
    await new Promise<void>((bien) => s.listen(0, "127.0.0.1", bien));
    srvs.push(s);
    sitios[n] = `http://127.0.0.1:${(s.address() as { port: number }).port}`;
  }
});
after(() => srvs.forEach((s) => (s.closeAllConnections(), s.close())));

const red = (...n: string[]) => leerRed({ perfil: { dia: 1800, rondas_turno: 200 }, puertas: n.map((x) => sitios[x]) });
const de = (ajena: string | null, ...n: string[]): Directorio => ({ red: red(...n.filter((x) => x !== "d")), modelo: "", puertas: n.map((x) => sitios[x]!), reciente: true, ajena, contradice: false });
const quien = (l: Leido[]) => l.map((x) => x.v?.puerta?.dir ?? "calla");

test("«Estado» se pinta con lo que ya ha llegado, y al refrescar nadie desaparece mientras se le vuelve a preguntar", async () => {
  dicen.set("b", "cuelga");
  const t0 = Date.now();
  const van: [string[], number, number][] = [];
  const l = await leerServidores(de(null, "a", "b", "c"), (x, faltan) => van.push([quien(x), faltan, Date.now() - t0]));
  assert.deepEqual(quien(l), ["a", "calla", "c"]);
  assert.ok(Date.now() - t0 >= COLGADO - 50);
  const antes = van.filter((x) => x[1] === 1);
  assert.deepEqual(antes.at(-1)?.[0], ["a", "c"], "del que falta no se dice que no contesta: no se sabe");
  assert.ok(antes.at(-1)![2] < 500, `tarda ${antes.at(-1)![2]} ms`);
  assert.deepEqual(van.at(-1)?.slice(0, 2), [["a", "calla", "c"], 0], "la última vez ya está todo");
  // Al rato: los mismos tres desde el primer aviso, sin parpadeos.
  van.length = 0;
  await leerServidores(de(null, "a", "b", "c"), (x, faltan) => van.push([quien(x), faltan, 0]));
  assert.ok(van.length > 1 && van.every(([x, faltan]) => x.length === 3 && faltan === 0), JSON.stringify(van));
  dicen.delete("b");
  // Si al pintar se rompe algo, lo que se estaba leyendo sigue.
  const dice = console.error;
  console.error = () => {};
  const otra = await leerServidores(de(null, "a", "b", "c"), () => {
    throw new Error("roto a propósito");
  }).finally(() => (console.error = dice));
  assert.deepEqual(quien(otra), ["a", "b", "c"]);
});

test("si la que calla es la puerta que enseña la página, tampoco se la espera para mirar a las demás", async () => {
  dicen.set("d", "cuelga");
  tiempos.leer = tiempos.callado = 4000;
  const t0 = Date.now();
  let visto = 0;
  const l = await leerServidores(de("Vecinos", "d", "a", "c"), (x) => (visto ||= x.length === 2 ? Date.now() - t0 : 0));
  assert.deepEqual(quien(l), ["calla", "a", "c"]);
  assert.ok(visto > 0 && visto < 3000, `tarda ${visto} ms`);
  Object.assign(tiempos, { leer: COLGADO, callado: COLGADO });
  dicen.delete("d");
});

test("«Las IA» igual: sale lo que dice la primera y después se junta lo de las otras", async () => {
  const ia = (contesta: boolean) => ({ ias: [{ id: "a".repeat(64), nombre: "Una", contesta, pide: { tarjeta_gb: 16, memoria_gb: 15 } }] });
  dicen.set("a", ia(true));
  dicen.set("b", "cuelga");
  dicen.set("c", ia(true));
  const t0 = Date.now();
  const van: [Ia[], number, number][] = [];
  const l = await lasIas(de(null, "a", "b", "c"), (x, faltan) => van.push([x, faltan, Date.now() - t0]));
  assert.equal(l?.[0]?.contesta, true);
  assert.ok(van[0]![2] < 500 && van[0]![1] > 0 && van[0]![0].length === 1, JSON.stringify(van[0]));
  assert.equal(van.at(-1)![1], 0);
  dicen.clear();
});

test("a quien no contestó hace poco se le pregunta el último; un error también es contestar", async () => {
  dicen.set("b", "cuelga");
  await assert.rejects(json(`${sitios.b}/x`, 200));
  assert.deepEqual(alFinal([sitios.b!, sitios.a!, sitios.c!]), [sitios.a, sitios.c, sitios.b]);
  const para = new AbortController();
  dicen.set("c", "cuelga");
  setTimeout(() => para.abort(), 50);
  await assert.rejects(json(`${sitios.c}/x`, 5000, {}, para.signal));
  assert.equal(callada(sitios.c!), false, "lo ha parado la persona: no dice nada del servidor");
  dicen.clear();
  await json(`${sitios.b}/x`, 500);
  assert.equal(callada(sitios.b!), false, "ha vuelto");
});

test("un dato de otro tipo se queda fuera antes de que lo use nadie, y lo demás de esa puerta vale", async () => {
  const dir = (n: number) => `0x${n.toString(16).padStart(40, "0")}`;
  const raro = { toString: 1, valueOf: 1 }; // ni siquiera se puede pasar a texto
  const malo = {
    version: [1], ordenadores: { nuestros: "2", otros: 3 }, hoy: 7, contestadores: [{ nodo: dir(1), en_linea: "sí", espera_s: raro }, null], puertas: [raro, sitios.a],
    puestos: [{ silla: 0, dir: [dir(0x901)], en_linea: true }, { silla: 1, dir: dir(0x902), empresa: [false] }, 5], control: { puestos_ajenos: [3] },
    epocas: [{ epoca: 1, estado: raro, u: ["1"], ensenar: { u: 1, cuentas: 2 } }], incidencias: [{ ms: 5, texto: raro }], puerta: { dir: [1], responsable: raro }, de_otro_dia: [1],
  };
  dicen.set("a", malo);
  const [x] = await leerServidores(de(null, "a"));
  assert.deepEqual(x!.v.puestos, [{ silla: 0, dir: undefined, en_linea: true, visto_ms: undefined, empresa: undefined, desde_ms: undefined, caduca_ms: undefined, merito: undefined, callado_desde_ms: undefined },
    { silla: 1, dir: dir(0x902), en_linea: undefined, visto_ms: undefined, empresa: undefined, desde_ms: undefined, caduca_ms: undefined, merito: undefined, callado_desde_ms: undefined }]);
  assert.deepEqual([x!.v.version, x!.v.ordenadores.nuestros, x!.v.ordenadores.otros, x!.v.hoy, x!.v.puertas, x!.v.contestadores.length, x!.v.de_otro_dia], [undefined, undefined, 3, undefined, [sitios.a], 1, [1]]);
  const p = puestosDe(red("a"), [x!]);
  assert.deepEqual([p[0]!.dir, p[1]!.dir, p[1]!.nuestro], ["", dir(0x902), null]);
  assert.equal(ajenos([x!]), null);
  assert.equal(averias([x!]).length, 1);
  for (const nada of ["hola", 3, [1], null]) {
    dicen.set("a", nada);
    if (nada !== null) assert.deepEqual(quien(await leerServidores(de(null, "a"))), ["calla"], JSON.stringify(nada));
  }
  dicen.clear();
});
