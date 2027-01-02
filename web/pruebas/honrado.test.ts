// Lo que enseña «Estado» de muchos servidores: uno solo no puede hinchar una cifra ni inventarse una semana.
import assert from "node:assert/strict";
import { test } from "node:test";
import { cifra, confirmado, type Leido, semanasDe } from "../src/red/puertas.ts";

const dice = (n: number | string, v: unknown): Leido => ({ url: `https://s${n}.ejemplo${n}`, ms: 5, v, cuando: 1 });
const hoy = (...l: unknown[]) => l.map((preguntas, i) => dice(i, { hoy: { preguntas } }));
const de = (l: Leido[]) => cifra(l, (v) => v.hoy?.preguntas);

test("una cifra es la más alta a la que llegan al menos dos servidores", () => {
  assert.equal(de(hoy(14, 14, 14)), 14, "los honrados dicen lo mismo");
  assert.equal(de(hoy(14, 1e9, 13, 12)), 14, "uno solo no la hincha");
  assert.equal(de(hoy(14, 0, 13)), 13, "ni la baja");
  assert.equal(de(hoy(1e9, 14)), 14, "con dos no se sabe quién miente: no se presume de más");
  assert.equal(de(hoy(14)), 14);
  assert.equal(de(hoy(undefined, null, "9", -1, NaN, 1e300)), null, "sin datos, nunca un cero");
  assert.equal(de([...hoy(14, 13), { ...dice(9, null), ms: null }]), 13);
  // Varias direcciones de un mismo servidor hablan una vez.
  const mala = (n: string) => ({ ...dice(0, { hoy: { preguntas: 1e9 } }), url: `https://${n}.mala.example` });
  assert.equal(de([mala("a"), mala("b"), mala("c"), ...hoy(14, 13)]), 14);
});

test("las cifras que tienen que cuadrar entre sí salen del mismo servidor", () => {
  const l = [[0, 900], [2, 4], [2, 5], [1, 1]].map(([nuestros, otros], i) => dice(i, { ordenadores: { nuestros, otros } }));
  assert.deepEqual(confirmado(l, (v) => v.ordenadores, (x: { nuestros: number; otros: number }) => x.nuestros + x.otros), { nuestros: 2, otros: 5 });
});

const sem = (epoca: number, estado: string, cuentas = 3, mas = {}) => ({ epoca, estado, cuentas, tareas: 10, ms: 1000 + epoca, ...mas });
const con = (...l: unknown[][]) => l.map((epocas, i) => dice(i, { epocas }));

test("de cada semana, lo que digan más servidores; la que se inventa uno no sale", () => {
  const bien = [sem(3, "abierta"), sem(2, "ventana"), sem(1, "pagada")];
  const mal = [sem(99, "pagada", 1e6), sem(3, "pagada", 1e6), sem(2, "pagada", 900), sem(1, "pagada", 900), ...Array.from({ length: 16 }, (_, i) => sem(40 + i, "pagada"))];
  const ver = (l: Leido[]) => semanasDe(l).map((x) => [x.epoca, x.estado, x.cuentas]);
  const buenas = [[3, "abierta", 3], [2, "ventana", 3], [1, "pagada", 3]];
  assert.deepEqual(ver(con(mal, bien, bien)), buenas);
  assert.deepEqual(ver(con(mal, bien)), buenas, "uno contra uno, lo que presume menos");
  assert.deepEqual(ver(con([sem(2, "Llama al 806", 1)], [sem(2, "espera")])), [[2, "espera", 3]]);
  assert.deepEqual(ver(con(bien)), buenas);
  assert.deepEqual(ver([...con(bien), dice(7, {}), dice(8, { epocas: [] }), dice(9, null)]), buenas, "uno que no lo sabe no cuenta");
  assert.deepEqual(ver(con([sem(1, "pagada"), sem(1, "pagada", 50)], [sem(1, "pagada")])), [[1, "pagada", 3]], "la misma dos veces es una");
  assert.deepEqual(semanasDe([]), []);
});

test("los servidores ven la misma semana a horas distintas: eso no los pone en desacuerdo, y lo pagado sale entero de uno", () => {
  const ensenar = { u: "5", cuentas: 2, fichas: 9, mejora: 0, aspirante: { id: "a", u: "3", cuentas: 1, fichas: 4, mejora: 7 } };
  const [x] = semanasDe(con([sem(1, "pagada", 3, { ms: 500, u: "9", ensenar })], [sem(1, "pagada", 3, { ms: 100, u: "9", ensenar: { ...ensenar } })], [sem(1, "pagada", 3, { ms: 9, u: "9", ensenar })], [sem(1, "pagada", 900, { ms: 1e15, u: "1" })]));
  assert.deepEqual([x.ms, x.u, x.ensenar, x.cuentas], [100, "9", ensenar, 3]);
});
