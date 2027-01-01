// «Las IA»: lo que cuentan las puertas de la que contesta y de las que aspiran a su sitio.
import assert from "node:assert/strict";
import { readdirSync, readFileSync } from "node:fs";
import { test } from "node:test";
import { fileURLToPath } from "node:url";
import { ponIdioma } from "../src/idioma.ts";
import type { EnsenarLocal } from "../src/local.ts";
import { elegida } from "../src/paginas/ensenar.ts";
import { deExamen, loQuePide, loQuePractica, quienFalta, quienLeEnsena } from "../src/paginas/ias.ts";
import { type Ia, juntar, leerIas } from "../src/red/ias.ts";
import { en } from "../src/textos/en.ts";
import { es } from "../src/textos/es.ts";

const de = (x: Partial<Record<keyof Ia, unknown>>) => ({ id: "a".repeat(64), nombre: "Una", pide: { tarjeta_gb: 16, memoria_gb: 15 }, modelo: {}, practica: {}, ...x });
const lee = (...l: unknown[]) => leerIas({ ias: l })!;

test("de lo que manda una puerta solo se usa lo que se entiende", () => {
  assert.equal(leerIas({ v: 1, ias: null }), null);
  assert.equal(leerIas("nada"), null);
  assert.deepEqual(lee(null, 3, de({ id: "corto" }), de({ nombre: "" }), de({ pide: null }), de({ pide: { tarjeta_gb: -1, memoria_gb: 15 } })), []);
  const [x] = lee(de({ nombre: `  A\n\u202eB${"c".repeat(200)}`, nota: { semana: 3, supera: 1e9, mejora: 1 }, ensenan: { cuentas: -4, paso: 1 }, practica: { spiral_matrix: [1], "<b>": [1] }, cuenta: "0x12", ms: "ayer" }));
  assert.ok(x!.nombre.startsWith("A Bccc") && x!.nombre.length === 80, x!.nombre);
  assert.deepEqual([x!.nota, x!.ensenan, x!.practica, x!.cuenta, x!.ms, x!.contesta], [null, null, ["spiral_matrix"], "", 0, false]);
  assert.equal(lee(...Array.from({ length: 900 }, (_, i) => de({ id: i.toString(16).padStart(64, "0") }))).length, 300);
});

test("si las puertas no dicen lo mismo, contesta la que diga la mayoría y no se presume de más", () => {
  const [a, b, c] = ["a", "b", "c"].map((x) => x.repeat(64));
  const buena = lee(de({ id: a, contesta: true, ensenan: { cuentas: 2, paso: 9 } }), de({ id: b, nota: { semana: 4, supera: 1200, mejora: 900 } }));
  const mala = lee(de({ id: c, nombre: "Cuela", contesta: true }), de({ id: b, nota: { semana: 4, supera: 90_000, mejora: 900 } }));
  const r = juntar([mala, buena, buena]);
  assert.deepEqual(r.map((x) => [x.id, x.contesta]), [[a, true], [b, false], [c, false]]);
  assert.equal(r[1]!.nota!.supera, 1200);
  assert.equal(juntar([mala, buena]).find((x) => x.id === b)!.nota!.supera, 1200, "a uno contra uno, la más baja");
  assert.equal(juntar([mala, buena]).filter((x) => x.contesta).length, 1);
  const dice = (paso: number, dice_su_mesa?: boolean) => lee(de({ ensenan: { cuentas: 900, paso, dice_su_mesa } }));
  assert.deepEqual(juntar([dice(99, true), dice(7), dice(80, true)])[0]!.ensenan, { cuentas: 900, paso: 7 }, "antes la puerta que lo ha comprobado que la que repite lo que dice una mesa");
  assert.deepEqual(juntar([dice(99, true)])[0]!.ensenan, { cuentas: 900, paso: 99, dice: true });
  assert.equal(juntar([lee(de({ id: b, nota: { semana: 5, supera: 0, mejora: 0 } })), buena])[1]!.nota!.semana, 5, "la última");
});

test("cada una dice cómo le fue en su último examen, en los dos idiomas", () => {
  const con = (contesta: boolean, nota: Ia["nota"]) => deExamen({ ...lee(de({}))[0]!, contesta, nota });
  ponIdioma("es");
  assert.equal(con(false, { semana: 3, supera: 5250, mejora: 0 }), "En el examen de la semana 3 superó a la que contestaba. De cada 100 preguntas acertó al menos 5,3 más.");
  assert.equal(con(false, { semana: 3, supera: 0, mejora: 4000 }), "En el examen de la semana 3 no superó a la que contestaba.");
  assert.equal(con(true, { semana: 3, supera: 0, mejora: 2400 }), "En el examen de la semana 3 contestó mejor que antes. De cada 100 preguntas acertó al menos 2,4 más.");
  assert.equal(con(true, null), "Todavía no tiene la nota de ningún examen.");
  assert.match(loQuePide({ tarjeta_gb: 24, memoria_gb: 31 }), /de 24\sGB y 32\sGB de memoria/);
  ponIdioma("en");
  assert.equal(con(false, { semana: 3, supera: 40, mejora: 0 }), "In the exam of week 3 it did not beat the one that was answering.");
  ponIdioma("es");
});

test("de una que aspira, quién le enseña se dice sin darlo por seguro: su mesa la pone cualquiera y puede inventarse las cuentas", () => {
  const con = (contesta: boolean, dice_su_mesa: boolean, cuentas = 5) => quienLeEnsena(lee(de({ contesta, ensenan: { cuentas, paso: 1, dice_su_mesa } }))[0]!);
  const duda = { es: "Quien reparte el trabajo dice que le enseñan 5 ordenadores, y que van por el paso 1. Sin comprobar.", en: "Whoever hands out the work says that 5 computers are teaching it, and that they are on step 1. Not checked." };
  const seguro = { es: "Le enseñan 5 ordenadores. Van por el paso 1.", en: "5 computers are teaching it. They are on step 1." };
  for (const i of ["es", "en"] as const) {
    ponIdioma(i);
    assert.deepEqual([con(false, false), con(false, true), con(true, true), con(true, false)], [duda[i], duda[i], duda[i], seguro[i]]);
  }
  ponIdioma("es");
  assert.equal(con(false, false, 1), "Quien reparte el trabajo dice que le enseña 1 ordenador, y que va por el paso 1. Sin comprobar.");
  assert.equal(quienLeEnsena(lee(de({}))[0]!), "Ahora no le enseña nadie.");
});

test("se dice cuándo le faltan examinadores que puedan abrirla, y no si alguna puerta sabe ya su nota", () => {
  const con = (examen: unknown, nota?: unknown) => lee(de({ examen, nota }));
  ponIdioma("es");
  assert.equal(quienFalta(con({ semana: 7, hay: 2 })[0]!), "Faltan examinadores que puedan abrirla. En el examen de la semana 7 hay 2 y hacen falta 3.");
  assert.equal(quienFalta(con({ semana: 7, hay: 1, cerrado: true })[0]!), "La semana 7 se quedó sin nota: faltaron examinadores que pudieran abrirla.");
  for (const malo of [undefined, null, 3, { semana: 7 }, { semana: 7, hay: 3 }, { semana: -1, hay: 0 }]) assert.equal(quienFalta(con(malo)[0]!), "");
  const falta = con({ semana: 7, hay: 2 });
  assert.deepEqual(juntar([falta, con(null), con({ semana: 7, hay: 1 })])[0]!.examen, { semana: 7, hay: 2, cerrado: false });
  assert.equal(juntar([falta, con(null, { semana: 7, supera: 0, mejora: 0 })])[0]!.examen, null);
  assert.equal(juntar([falta, con(null, { semana: 6, supera: 0, mejora: 0 })])[0]!.examen!.semana, 7);
});

test("lo que practican las que trae el programa, y lo que pueden llegar a practicar, tiene un nombre que se entiende", () => {
  const raiz = fileURLToPath(new URL("../../mejora/", import.meta.url));
  const suyas = readdirSync(`${raiz}datos/aspirantes`).flatMap((f) => Object.keys(JSON.parse(JSON.parse(readFileSync(`${raiz}datos/aspirantes/${f}`, "utf8")).tareas)));
  // Los niveles suben solos: puede tocar cualquiera de las del gimnasio que no estén reservadas para el examen ni vetadas (mejora/banco/gimnasio.py).
  const gimnasio = readFileSync(`${raiz}banco/gimnasio.py`, "utf8");
  const claves = (nombre: string, sangria: string) => [...(new RegExp(`^${nombre} = (\\{[\\s\\S]*?\\})$`, "m").exec(gimnasio)?.[1] ?? "").matchAll(new RegExp(`(?:^${sangria}|^\\{)"([a-z0-9_]+)":`, "gm"))].map((y) => y[1]!);
  const fuera = new Set([...claves("RESERVADAS", " {4}"), ...claves("VETADAS", " +")]);
  assert.ok(fuera.size >= 10, `solo leo ${[...fuera]}`);
  const todas = [...new Set([...suyas, ...["NIVELES", "SEGUNDA", "TERCERA"].flatMap((x) => claves(x, " {8}")).filter((x) => !fuera.has(x))])];
  assert.ok(todas.length >= 25, `solo leo ${todas}`);
  for (const t of [es, en]) assert.deepEqual(todas.filter((x) => !(x in t.ias.tareas)), []);
  assert.deepEqual(loQuePractica(lee(de({ practica: { decimal_arithmetic: [1], una_nueva: [2] } }))[0]!), ["Cuentas con decimales", "una nueva"]);
});

test("para enseñar se elige entre las que hay; sin elegir, la de la red", () => {
  const cuales = ["", "b".repeat(64)].map((id) => ({ id, nombre: id || "la de la red", bytes: 1, pide: { tarjeta_gb: 16, memoria_gb: 15 }, puede: true, motivo: "" }));
  const x = (a?: string) => elegida({ a, cuales } as unknown as EnsenarLocal)?.nombre;
  assert.deepEqual([x(), x(""), x("b".repeat(64)), x("ya no está")], ["la de la red", "la de la red", "b".repeat(64), "la de la red"]);
  assert.equal(elegida({ cuales: null } as unknown as EnsenarLocal), undefined);
});
