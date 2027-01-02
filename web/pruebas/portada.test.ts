// Lo que promete la portada: cada cifra sale de un documento de este repositorio, el sueño se cuenta como sueño y nadie invita a poner dinero.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import { en } from "../src/textos/en.ts";
import { es } from "../src/textos/es.ts";

const doc = (n: string) => readFileSync(new URL(`../../docs/${n}`, import.meta.url), "utf8").replace(/\s+/g, " ");
const hojas = (x: unknown): string[] =>
  typeof x === "string" ? [x] : typeof x === "number" ? [String(x)] : typeof x === "function" ? [String(x("7", "8"))] : x && typeof x === "object" ? Object.values(x).flatMap(hojas) : [];

test("las cifras de la portada son las de los documentos", () => {
  const d = doc("problema-abierto.md");
  const [, minutos] = d.match(/La carrera más larga duró (\d+) minutos:/)!;
  const [, antes, despues] = d.match(/En 600 preguntas nuevas de lo practicado[^.]*: de (\d+,\d) a (\d+,\d)\./)!;
  const redondo = (x: string) => Math.round(Number(x.replace(",", ".")));
  const [, semanas] = d.match(/Pagó (\d+) semanas después de apagar el servidor de quien la creó/)!;
  const [, mejoras] = d.match(/mejoró la IA (dos|tres) veces sin que nadie hiciera nada/)!;
  for (const t of [es, en]) {
    const p = t.portada.pruebas;
    assert.deepEqual([p.antes, p.despues], [redondo(antes!), redondo(despues!)]);
    assert.ok(p.despuesDe.includes(minutos!), p.despuesDe);
    assert.ok(p.mejora.includes(`${p.antes}`) && p.mejora.includes(`${p.despues}`), p.mejora);
    assert.deepEqual(p.otras.map(([n]) => n), [Number(semanas), { dos: 2, tres: 3 }[mejoras as "dos"]]);
    // Y «Qué es», que cuenta lo mismo con decimales, no dice otras.
    const como = hojas(t.como).join(" ").replace(/(\d)\.(\d)/g, "$1,$2");
    for (const n of [antes, despues]) assert.ok(como.includes(n!), `«Qué es» no dice ${n}`);
  }
  assert.match(d, /una RTX 5090 en Corea y tres RTX 3090 en Polonia, Argentina y España/);
  for (const pais of ["Corea", "Polonia", "Argentina", "España"]) assert.ok(es.portada.pruebas.mejora.includes(pais), pais);
  for (const pais of ["Korea", "Poland", "Argentina", "Spain"]) assert.ok(en.portada.pruebas.mejora.includes(pais), pais);
});

test("junto a las cifras se dice de quién eran los ordenadores, y lo que falta", () => {
  assert.match(es.portada.pruebas.letra, /pruebas nuestras[\s\S]*ordenadores que alquilamos[\s\S]*semanas de pocos minutos[\s\S]*gente de verdad/);
  assert.match(en.portada.pruebas.letra, /tests of ours[\s\S]*computers we rented[\s\S]*weeks of a few minutes[\s\S]*real people/);
});

test("el sueño se llama sueño y nadie invita a poner dinero", () => {
  const [hoy, , sueno] = es.portada.camino.pasos;
  assert.deepEqual([hoy![0], sueno![0]], ["Hoy", "El sueño"]);
  assert.match(hoy![1]!, /pruebas/);
  assert.equal(en.portada.camino.pasos[2]![0], "The dream");
  // «La próxima gran IA» es una posibilidad, no un hecho.
  assert.match(es.portada.titulo, /puede/);
  assert.match(en.portada.titulo, /could|can|may/);
  const [e, i] = [hojas([es.portada, es.como]).join(" "), hojas([en.portada, en.como]).join(" ")];
  assert.doesNotMatch(e, /inviert|inversi[oó]n|inversor|rentab|ganancia|hazte rico|gana dinero|comprar? monedas|precio/i);
  assert.doesNotMatch(i, /\binvest|profit|returns?\b|get rich|make money|buy coins|price/i);
  // Donde se habla de la moneda por primera vez se dice que puede no valer nada.
  assert.match(es.portada.dudas.find(([q]) => /cripto/.test(q!))![1]!, /Puede que nunca valgan nada\./);
  assert.match(en.portada.dudas.find(([q]) => /crypto/.test(q!))![1]!, /may never be worth anything\./);
});

test("la parte en color está dentro del título", () => {
  for (const t of [es, en]) {
    assert.equal(t.portada.titulo.split(t.portada.palabra).length, 2, t.portada.titulo);
    assert.equal(t.portada.fichas.length, 4);
  }
});
