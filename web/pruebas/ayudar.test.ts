// «Ayudar»: qué puede hacer un ordenador. Las reglas son las del programa, y las cifras, las de las guías.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import { fileURLToPath } from "node:url";
import { pide } from "../src/modelo.ts";
import { deSerie, type Equipo, quePuede } from "../src/paginas/ayudar.ts";
import { leerModelo } from "../src/red/tipos.ts";
import { en } from "../src/textos/en.ts";
import { es } from "../src/textos/es.ts";

const lee = (ruta: string) => readFileSync(fileURLToPath(new URL(`../../${ruta}`, import.meta.url)), "utf8");
interface Requisitos {
  sistemas: Record<string, string>;
  ias: { nombre: string; usar: { memoria: number; o_tarjeta?: number; disco: number }; ensenar: { tarjeta: number; memoria: number; disco: number } }[];
  ensenar: { procesador: string; controlador: number };
}
const requisitos: Requisitos = JSON.parse(lee("spec/requisitos.json"));
(globalThis as any).REQUISITOS = requisitos.ias.map(({ nombre, usar, ensenar }) => ({ nombre, usar: usar.memoria, ensenar })); // lo que pone construir.mjs
const grande = leerModelo(JSON.parse(lee("spec/manifiestos/qwen3.6-35b-a3b.json")));
const chica = leerModelo(JSON.parse(lee("spec/manifiestos/qwen3.5-4b.json")));
const con = (m: typeof grande) => (sistema: Equipo["sistema"], memoria: Equipo["memoria"], tarjeta: Equipo["tarjeta"]) => {
  const x = quePuede({ sistema, memoria, tarjeta }, pide(m), deSerie(m));
  return [x.usa, x.examina, x.ensena, x.otra?.nombre ?? null, x.porque];
};
const GRANDE = "Qwen3.6 de 35.000 millones", CHICA = "Qwen3.5 de 4.000 millones";

test("con la IA grande en la red", () => {
  const va = con(grande);
  assert.deepEqual(va("linux", 32, 24), ["si", "si", "si", null, null]);
  assert.deepEqual(va("linux", 32, 16), ["si", "si", "no", CHICA, "tarjeta"], "a la grande no; a la pequeña, sí");
  assert.deepEqual(va("linux", 16, 24), ["si", "si", "no", CHICA, "memoria"], "con una tarjeta en la que cabe, examina con poca memoria");
  assert.deepEqual(va("linux", 8, 16), ["si", "no", "no", null, "tarjeta"]);
  // En Windows y en Mac no se enseña, tengan lo que tengan: se dice eso, y no que falta una tarjeta.
  assert.deepEqual(va("windows", 32, 24), ["si", "si", "no", null, "linux"]);
  assert.deepEqual(va("mac", 16, 0), ["si", "no", "no", null, "linux"]);
});

test("con la pequeña en la red: la examina cualquiera con 8 GB, y se enseña con una tarjeta de 16", () => {
  const va = con(chica);
  assert.deepEqual(va("windows", 8, 0), ["si", "si", "no", null, "linux"]);
  assert.deepEqual(va("linux", 16, 16), ["si", "si", "si", null, null]);
  assert.deepEqual(va("linux", 8, 24), ["si", "si", "no", null, "memoria"]);
  assert.deepEqual(va("linux", 32, 0), ["si", "si", "no", null, "tarjeta"]);
});

test("lo que aún no se ha dicho no se da por malo ni por bueno", () => {
  const va = con(grande);
  assert.deepEqual(va(null, null, null), ["falta", "falta", "falta", null, null]);
  assert.deepEqual(va("linux", null, null), ["falta", "falta", "falta", null, null]);
  assert.deepEqual(va("linux", 16, null), ["si", "falta", "no", null, "memoria"], "puede que tenga una tarjeta de 24");
  assert.deepEqual(va("mac", null, null), ["falta", "falta", "no", null, "linux"]);
  assert.deepEqual(con(chica)("linux", 16, null), ["si", "si", "falta", null, null]);
});

test("las cifras son las de la guía y las del programa", () => {
  const filas = [...lee("docs/ensenar.md").matchAll(/^\| La (grande|pequeña), [^|]*\| (\d+) GB \| (\d+) GB \| (\d+) GB \|/gm)].map((m) => [m[1], Number(m[2]), Number(m[3]), Number(m[4])]);
  const suyas = Object.fromEntries(deSerie(grande).map((x) => [x.nombre, [x.tarjeta, x.memoria + (x.memoria % 2), x.disco]]));
  assert.deepEqual(filas.map(([cual, tarjeta, memoria, disco]) => [cual, tarjeta, Number(memoria) + (Number(memoria) % 2), disco]), [["grande", ...suyas[GRANDE]!], ["pequeña", ...suyas[CHICA]!]]);
  // Y lo que pide usarlas, que la página saca del manifiesto, es lo de spec/requisitos.json.
  for (const [m, nombre] of [[grande, GRANDE], [chica, CHICA]] as const) {
    const suya = requisitos.ias.find((x) => x.nombre === nombre)!.usar;
    assert.deepEqual([pide(m).memoria, pide(m).tarjeta, pide(m).libres], [suya.memoria, suya.o_tarjeta ?? null, suya.disco]);
  }
  assert.deepEqual([deSerie(grande)[0]!.nombre, deSerie(chica)[0]!.nombre], [GRANDE, CHICA], "la primera, la de la red");
});

test("empieza solo a los 3 minutos y enchufado: es lo que trae el programa puesto", () => {
  assert.match(lee("interno/app/ajustes.go"), /SoloEnchufado: true, PausaEnUso: true, MinutosLibre: 3,/);
});

test("lo que se dice del sistema, del procesador y del controlador es lo de spec/requisitos.json", () => {
  const dice = es.ayudar.necesitas.join(" ").toLowerCase();
  for (const x of Object.values(requisitos.sistemas)) assert.ok(dice.includes(x.toLowerCase()), x);
  assert.ok(es.ayudar.ensenarAdemas.includes(requisitos.ensenar.procesador));
  for (const x of [es, en]) assert.match(x.ayudar.ensenarAdemas, new RegExp(`\\b${requisitos.ensenar.controlador}\\b`));
});
