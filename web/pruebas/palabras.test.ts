// Los textos visibles: palabras prohibidas, frases cortas, traducción completa y sin perder datos.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import { fileURLToPath } from "node:url";
import { en } from "../src/textos/en.ts";
import { es } from "../src/textos/es.ts";
import { huecos, legal } from "../src/textos/legal.ts";
import { prohibidas } from "./palabras.mjs";

type Hoja = [ruta: string, texto: string];

/** Recorre todos los textos. Las funciones se llaman con datos de ejemplo. */
function hojas(v: unknown, ruta = ""): Hoja[] {
  if (typeof v === "string") return [[ruta, v]];
  if (typeof v === "function") {
    const ejemplos = ruta.endsWith("leido") || /cola$|dias$|minutos$|segundos$|cuandoLibre$|muyLarga$|horas$|aLaVezN$|puestoN$/.test(ruta) ? [[2, 3, 4]] : [["A", "B", "C", "D"], [1, 2, 3, 4]];
    return ejemplos.flatMap((a) => hojas((v as (...x: unknown[]) => unknown)(...a), ruta));
  }
  if (Array.isArray(v)) return v.flatMap((x, i) => hojas(x, `${ruta}[${i}]`));
  if (v && typeof v === "object") return Object.entries(v).flatMap(([k, x]) => hojas(x, ruta ? `${ruta}.${k}` : k));
  return [];
}

const hechos = JSON.parse(readFileSync(fileURLToPath(new URL("../publico/hechos.json", import.meta.url)), "utf8"));
const deHechos = (i: "es" | "en"): Hoja[] => {
  const r: Hoja[] = [];
  const ver = (v: any, ruta: string) => {
    if (!v || typeof v !== "object") return;
    if (typeof v.es === "string") {
      assert.equal(typeof v.en, "string", `hechos.json: falta el inglés en ${ruta}`);
      r.push([`hechos${ruta}`, v[i]]);
    } else for (const [k, x] of Object.entries(v)) ver(x, `${ruta}.${k}`);
  };
  ver(hechos, "");
  return r;
};

const todas = { es: [...hojas(es), ...hojas(legal.es, "legal"), ...deHechos("es")], en: [...hojas(en), ...hojas(legal.en, "legal"), ...deHechos("en")] };

test("ninguna palabra prohibida", () => {
  const malas = (["es", "en"] as const).flatMap((i) => todas[i].flatMap(([r, x]) => prohibidas(x, i).map((m) => `${i} ${r}: ${m}`)));
  assert.deepEqual(malas, []);
});

test("la lista de palabras funciona", () => {
  for (const [x, i] of [
    ["Gana dinero con tu ordenador", "es"], ["El precio subirá", "es"], ["Compra monedas", "es"], ["una inversión segura", "es"], ["se vende", "es"], ["tu nodo", "es"],
    ["hecho por Google", "es"], ["white paper", "en"], ["earn coins", "en"], ["it is sold", "en"], ["red sin dueño", "es"], ["es anónimo", "es"],
  ] as const) {
    assert.notDeepEqual(prohibidas(x, i), [], x);
  }
  for (const [x, i] of [["No se vende y no se puede enviar", "es"], ["Preventivo, inverso, comparar", "es"], ["it is not sold", "en"]] as const) assert.deepEqual(prohibidas(x, i), [], x);
});

test("frases cortas en español", () => {
  const largas = todas.es.flatMap(([r, x]) => {
    if (r.startsWith("preguntar.ejemplos") || r.includes("problema.cuerpo") || r === "portada.muestra.respuesta") return []; // la última la escribió la IA
    const max = r.startsWith("legal") ? 26 : 22;
    return x.split(/(?<=[.:;?!])\s+/).filter((f) => f.split(/\s+/).length > max).map((f) => `${r} (${f.split(/\s+/).length}): ${f}`);
  });
  assert.deepEqual(largas, []);
});

test("la traducción tiene las mismas piezas", () => {
  assert.deepEqual(hojas(en).map(([r]) => r), hojas(es).map(([r]) => r));
  assert.deepEqual(hojas(legal.en).map(([r]) => r), hojas(legal.es).map(([r]) => r));
  // Los números que dicen las dos lenguas son los mismos.
  const cifras = (x: string) => (x.replace(/(\d),(\d)/g, "$1.$2").match(/\d+(?:\.\d+)*/g) ?? []).sort().join(" ");
  const distintas = todas.es.flatMap(([r, x], i) => (cifras(x) === cifras(todas.en[i]![1]) ? [] : [`${r}: ${cifras(x)} / ${cifras(todas.en[i]![1])}`]));
  assert.deepEqual(distintas, []);
  // Nada en inglés que se haya quedado igual que en español, salvo nombres y símbolos.
  const iguales = todas.es.filter(([r, x], i) => x === todas.en[i]![1] && x.split(" ").length > 2 && r !== "mio.horas" && !/^portada\.muestra\.(pregunta|respuesta)$/.test(r)).map(([r, x]) => `${r}: ${x}`);
  assert.deepEqual(iguales, []);
});

test("los borradores legales se ven como borradores y no se escapa ningún hueco", () => {
  assert.equal(es.legal.borrador, "Borrador, pendiente de abogado");
  assert.equal(en.legal.borrador, "Draft, waiting for a lawyer");
  const abiertos = [...todas.es, ...todas.en].flatMap(([, x]) => x.match(/\[[^\]]*\]?/g) ?? []);
  assert.deepEqual(huecos().sort(), [...new Set(abiertos)].sort());
});

test("no se promete lo que no es verdad", () => {
  const juntos = (i: "es" | "en") => todas[i].map(([r, x]) => `${r}: ${x}`);
  const no = (i: "es" | "en", mal: RegExp) => assert.deepEqual(juntos(i).filter((x) => mal.test(x)), []);
  // Quien sirve la página podría cambiarla: nadie puede prometer que no se leerá nada.
  no("es", /no pueden? leerl[ao]|nunca (podrá|podrán) leer/i);
  no("en", /cannot read it/i);
  // El navegador y el programa hablan también con la red pública y con el sorteo: alguien más ve la dirección de internet.
  no("es", /^legal\.privacidad.*Nadie más\./);
  no("en", /^legal\.privacidad.*Nobody else\./);
  // La moneda es la definitiva: nada la llama de otra forma, y que caduca solo lo dicen las frases de una prueba. Nadie la borra.
  no("es", /ensayo|monedero|se borrar[áa]\b|paga gastos/i);
  no("en", /\btrial\b|wallet|will be erased|it pays network/i);
  for (const [i, caduca] of [["es", /dejar[áa]n? de funcionar/i], ["en", /will stop working(?! until)/i]] as const) {
    assert.deepEqual([...new Set(todas[i].filter(([, x]) => caduca.test(x)).map(([r]) => r))], ["moneda.estados.caduca.cuando"]);
  }
  // Lo que se puede hacer en cada estado no se mezcla: solo abierta se puede enviar, y solo cerrada puede la empresa cambiar la fecha.
  for (const [t, envia, adelanta] of [[es, /enviarla/i, /empresa puede/i], [en, /\bsend\b/i, /company can/i]] as const) {
    const e = Object.entries(t.moneda.estados);
    assert.deepEqual(e.filter(([, x]) => envia.test(x.si)).map(([k]) => k), ["abierta"]);
    assert.deepEqual(e.filter(([, x]) => adelanta.test(x.cuando("A", "B"))).map(([k]) => k), ["cerrada"]);
  }
  // Y lo que hay que saber antes de contar con ella se dice donde se decide: en Moneda, en Ayudar, antes de empezar y en los textos legales.
  for (const x of [es.moneda.sinValor + es.moneda.promesas, es.ayudar.recibesCifra.join(" ") + es.ayudar.recibes.flat().join(" "), es.mio.antes.puntos("A", "B", "C").join(" "),
    JSON.stringify(legal.es.aviso), JSON.stringify(legal.es.condiciones)]) assert.match(x, /nunca valgan? nada[\s\S]*No prometemos cambiarlas? por dinero/);
  for (const x of [es.moneda.contratosSinRevisar, JSON.stringify(legal.es.aviso)]) assert.match(x, /Nadie de fuera ha revisado sus contratos\. Si tienen un fallo, no se puede deshacer\./);
  // Lo que puede no existir todavía solo se afirma con su dato: hechos.json, «si».
  for (const c of hechos.control) if (/firmas/.test(c.hoy.es)) assert.deepEqual([c.si, /^Todavía no/.test(c.no.es)], ["claves", true]);
  assert.equal(hechos.datos, undefined, "«datos» lo pone la construcción, no una persona");
  // Y se dice dónde de verdad importa: antes de la primera pregunta, en «Cómo funciona» y en los textos legales.
  for (const x of [es.preguntar.primera.lee, es.preguntar.primera.cifrada, es.preguntar.primera.ajena(""), es.portada.dudas.join(" "), es.como.preguntas.join(" "), JSON.stringify(legal.es.privacidad)]) assert.match(x, /(si la cambiara|podría cambiarla)/i);
  for (const x of [en.preguntar.primera.lee, en.preguntar.primera.cifrada, en.preguntar.primera.ajena(""), en.portada.dudas.join(" "), en.como.preguntas.join(" ")]) assert.match(x, /(by changing it|could change (it|the page))/i);
  assert.match(es.moneda.ritmo, /empieza al 10\s% de su ritmo normal/);
  assert.match(es.moneda.pagos.alPrincipio, /primeras semanas.* sin pagar/i);
});
