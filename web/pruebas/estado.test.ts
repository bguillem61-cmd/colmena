// La página Estado no repite nada que no cuadre: ni un servidor dos veces, ni más puestos ajenos de los que hay.
import assert from "node:assert/strict";
import { test } from "node:test";
import { ajenos, averias, ordenadores, porEnsenar, puestosDe } from "../src/paginas/estado.ts";
import { unicos } from "../src/red/puertas.ts";
import { leerRed } from "../src/red/tipos.ts";

const dice = (url: string, dir: string | null, puestos_ajenos?: unknown) => ({ url, ms: dir ? 5 : null, v: dir ? { puerta: { dir }, control: { puestos_ajenos } } : null });

test("un servidor que sale con su nombre y con su número cuenta una vez", () => {
  const l = [dice("https://1-2-3-4.sslip.io", "0xa"), dice("https://b.ejemplo", "0xb"), dice("https://1.2.3.4", "0xa"), dice("https://c.ejemplo", null), dice("https://5.6.7.8", null)];
  assert.deepEqual(unicos(l).map((x) => x.url), ["https://1-2-3-4.sslip.io", "https://b.ejemplo", "https://c.ejemplo", "https://5.6.7.8"]);
  assert.equal(unicos([{ url: "https://x.ejemplo", ms: 1, v: {} }, { url: "https://y.ejemplo", ms: 1, v: {} }]).length, 2, "los que no dicen quiénes son no se juntan");
  // Apagado del todo también es uno, no dos; y si falla solo el nombre, sale la dirección que sí contesta.
  const nombre = dice("https://1-2-3-4.sslip.io", null), numero = dice("https://1.2.3.4", null);
  assert.deepEqual(unicos([nombre, dice("https://b.ejemplo", "0xb"), numero]).map((x) => x.url), ["https://1-2-3-4.sslip.io", "https://b.ejemplo"]);
  assert.deepEqual(unicos([nombre, dice("https://1.2.3.4", "0xa")]).map((x) => [x.url, x.ms]), [["https://1.2.3.4", 5]]);
  assert.equal(unicos([dice("http://127.0.0.1:1", "0xa"), dice("http://127.0.0.1:2", "0xb")]).length, 2, "dos servidores en una misma máquina son dos");
});

test("puestos de fuera: el número más bajo que digan, y nada si no se entiende", () => {
  assert.equal(ajenos([dice("a", "0xa", 3), dice("b", "0xb", 0)]), 0);
  assert.equal(ajenos([dice("a", "0xa", 3), dice("b", null)]), 3);
  for (const x of [undefined, null, "3", 1000, -1, NaN]) assert.equal(ajenos([dice("a", "0xa", x)]), null);
});

test("cuánto de una semana es por enseñar: solo si la puerta lo dice bien", () => {
  const x = (ensenar: unknown, u: unknown = "13028319770589807291666") => porEnsenar({ epoca: 1, u, ensenar });
  assert.deepEqual(x({ u: "9790871841214807291666", cuentas: 3, fichas: 5823, mejora: 6500 }), { parte: 75.1, carteras: 3, mejora: 6.5 });
  assert.deepEqual(x({ u: "0", cuentas: 1, fichas: 40409 }), { parte: 0, carteras: 1, mejora: null });
  for (const y of [undefined, null, "todo", {}, { u: "1" }, { u: 5, cuentas: 1 }, { u: "-1", cuentas: 1 }, { u: "99999999999999999999999", cuentas: 1 }]) assert.equal(x(y), null);
  for (const u of [null, "", "0", "x", 7]) assert.equal(x({ u: "1", cuentas: 1 }, u), null);
  assert.equal(porEnsenar({ epoca: 1, ensenar: { u: "1", cuentas: 1 } }), null);
});

const dir = (n: number) => `0x${n.toString(16).padStart(40, "0")}`;
const red = leerRed({ perfil: { dia: 1800, rondas_turno: 200 }, cuentas_empresa: [dir(0xe1), ...Array.from({ length: 9 }, (_, i) => dir(0x901 + i))], puestos: Array.from({ length: 9 }, (_, i) => ({ dir: dir(0x901 + i), url: `https://a${i}.ejemplo` })) });
const cuenta = (puestos: unknown, aviso?: string) => ({ url: "x", ms: 5, v: { puestos, control: { aviso } } });
const lleno = (cambia: Record<number, object> = {}) => Array.from({ length: 9 }, (_, i) => ({ silla: i, dir: dir(0x901 + i), en_linea: true, empresa: true, desde_ms: 1000, caduca_ms: 2000, callado_desde_ms: 1500, ...cambia[i] }));
const deFuera = { dir: dir(0xf1), empresa: false, merito: true };

test("quién tiene cada puesto: lo dicen las puertas, y sin datos no se dice nada", () => {
  const p = puestosDe(red, [cuenta(lleno({ 4: deFuera }))]);
  assert.deepEqual(p[4], { dir: dir(0xf1), nuestro: false, enLinea: true, desde: 1000, hasta: 2000, callado: 1500, ganado: true });
  assert.deepEqual([p[3]!.nuestro, p[3]!.ganado, p.filter((x) => x.nuestro).length], [true, false, 8]);
  const nada = { dir: "", nuestro: null, enLinea: null, desde: null, hasta: null, callado: null, ganado: false };
  for (const l of [[], [{ url: "x", ms: null, v: null }], [cuenta(undefined)], [cuenta("nueve")], [cuenta([null, 3, { silla: 0 }, { silla: 0, dir: "Llama al 806" }, { silla: 12, dir: dir(1) }])]]) assert.deepEqual(puestosDe(red, l), Array(9).fill(nada));
  // Una puerta antigua solo dice la dirección: se sabe cuál es por la lista del primer día.
  const vieja = puestosDe(red, [cuenta([{ dir: dir(0x902).toUpperCase().replace("X", "x"), en_linea: false }])]);
  assert.deepEqual([vieja[1], vieja[0]], [{ ...nada, dir: dir(0x902), nuestro: true, enLinea: false }, nada]);
  // Una fecha imposible no se enseña.
  assert.equal(puestosDe(red, [cuenta(lleno({ 0: { caduca_ms: 1e300 } }))])[0]!.hasta, null);
});

test("si las puertas no dicen lo mismo de un puesto, no se presume de que sea de otra persona", () => {
  assert.equal(puestosDe(red, [cuenta(lleno({ 4: deFuera })), cuenta(lleno())])[4]!.nuestro, true);
  assert.equal(puestosDe(red, [cuenta(lleno({ 4: { ...deFuera, dir: dir(0xe1) } }))])[4]!.nuestro, true, "es una cuenta de la empresa, diga lo que diga la puerta");
  // Salvo que una de ellas no pueda leer la red pública: entonces habla de memoria y manda la otra.
  assert.equal(puestosDe(red, [cuenta(lleno({ 4: deFuera })), cuenta(lleno(), "No puedo leer la cadena")])[4]!.nuestro, false);
  // Basta con que una lo vea en línea.
  assert.equal(puestosDe(red, [cuenta(lleno({ 0: { en_linea: false } })), cuenta(lleno())])[0]!.enLinea, true);
});

test("la avería que ven varias puertas sale una vez, y sigue abierta si alguna lo dice", () => {
  const ve = (...incidencias: unknown[]) => ({ url: "x", ms: 5, v: { incidencias } });
  const min = 60_000;
  const p3 = (ms: number, fin_ms: number | null) => ({ ms, fin_ms, texto: "El puesto 3 de los que aprueban los pagos no contesta a esta entrada." });
  const una = averias([ve(p3(100 * min, 130 * min)), ve(p3(101 * min, null)), ve(p3(102 * min, 131 * min))]);
  assert.deepEqual(una.map((x) => [x.ms / min, x.fin_ms]), [[100, null]]);
  assert.deepEqual(averias([ve(p3(100 * min, 130 * min)), ve(p3(101 * min, 131 * min))]).map((x) => x.fin_ms! / min), [131]);
  assert.equal(averias([ve(p3(100 * min, 110 * min), p3(200 * min, null), { ms: 100 * min, texto: "Otra cosa" })]).length, 3);
  assert.deepEqual(averias([ve(null, { texto: "sin hora" }, { ms: -1 }), { url: "y", ms: null, v: null }]), []);
});

test("quien enseña a la IA también cuenta: antes la página decía cero con seis enseñando", () => {
  const x = (v: unknown) => ({ url: "x", ms: 5, v }) as Parameters<typeof ordenadores>[0][number];
  const l = [x({ ordenadores: { nuestros: 0, otros: 0 }, ensenan: { nuestros: 0, otros: 5, paso: 9 } }), x({ ordenadores: { nuestros: 1, otros: 2 }, ensenan: { nuestros: 0, otros: 6, paso: 10 } }), x(null)];
  assert.deepEqual(ordenadores(l, "ensenan"), { nuestros: 0, otros: 6 });
  assert.deepEqual(ordenadores(l), { nuestros: 1, otros: 2 });
  assert.equal(ordenadores([x({ ordenadores: { nuestros: 0, otros: 0 } }), x({ ensenan: { nuestros: "6", otros: 1 } })], "ensenan"), null, "una puerta anterior, o una que miente, no dice nada");
});
