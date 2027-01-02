// La página promete los navegadores de 2021 (construir.mjs). esbuild traduce lo que se escribe de otra manera, pero no las funciones que les faltan ni
// las búsquedas que no entienden: eso no falla al abrir, sino a mitad de una respuesta. Aquí se mira lo ya construido.
import assert from "node:assert/strict";
import { readdirSync, readFileSync } from "node:fs";
import { test } from "node:test";

const assets = new URL("../dist/assets/", import.meta.url);
const js = readdirSync(assets).filter((n) => n.endsWith(".js")).map((n) => readFileSync(new URL(n, assets), "utf8")).join("\n");

/** Lo que no está en alguno de ellos, y desde cuándo lo tiene Safari. */
const NO: [que: string, busca: RegExp][] = [
  ["mirar hacia atrás en una búsqueda (16.4)", /\(\?<[=!]/],
  ["la marca v de una búsqueda (17)", /(?:^|[=(,:[!&|?{};])\/(?![*/])(?:[^\\/[\n]|\\.|\[(?:[^\]\\\n]|\\.)*\])+\/[dgimsuy]*v[dgimsuy]*(?=[.,;)\]}\s])/],
  ["requestSubmit (16)", /\.requestSubmit\b/],
  ["Object.hasOwn (15.4)", /\bObject\.hasOwn\b/],
  ["structuredClone (15.4)", /\bstructuredClone\b/],
  ["findLast (15.4)", /\.findLast(?:Index)?\(/],
  ["toSorted y los de su familia (16)", /\.to(?:Sorted|Reversed|Spliced)\(/],
  ["groupBy (17.4)", /\b(?:Object|Map)\.groupBy\b/],
  ["Promise.withResolvers (17.4)", /\.withResolvers\b/],
  ["Array.fromAsync (16.4)", /\bfromAsync\b/],
  ["URL.canParse (17)", /\.canParse\b/],
  ["AbortSignal.timeout y any (16 y 17.4)", /\bAbortSignal\.(?:timeout|any)\b/],
  ["throwIfAborted (15.4)", /\.throwIfAborted\b/],
  ["crypto.randomUUID (15.4)", /\.randomUUID\b/],
  ["isWellFormed (16.4)", /\.(?:is|to)WellFormed\b/],
  ["requestIdleCallback (no lo tiene)", /\brequestIdleCallback\b/],
  ["checkVisibility (17.4)", /\.checkVisibility\b/],
  ["popover (17)", /\.(?:showPopover|togglePopover)\b/],
  ["los iteradores con map y filter (18.4)", /\.(?:values|keys|entries)\(\)\.(?:map|filter|toArray|some|find|reduce|flatMap|forEach|every|take|drop)\(/],
];

test("lo construido no usa nada que no entiendan los navegadores que promete", () => {
  assert.ok(js.length > 100_000, "falta construir: node construir.mjs");
  for (const [que, busca] of NO) {
    const m = busca.exec(js);
    assert.equal(m && js.slice(Math.max(0, m.index - 60), m.index + 60), null, que);
  }
  // Lo único que se añade a mano va en antiguos.ts.
  assert.match(js, /Array\.prototype\.at\|\|/);
  // El pequeño es el que avisa a los navegadores más viejos: lo tienen que entender.
  const antes = readdirSync(assets).filter((n) => n.startsWith("antes-")).map((n) => readFileSync(new URL(n, assets), "utf8"));
  assert.equal(antes.length, 1);
  assert.doesNotMatch(antes[0]!, /\?\.[\w([]|\?\?|\basync\b/);
});

test("la prueba reconoce lo que busca", () => {
  const malo = ["/(?<!a)b/", "x=/[\\p{L}--[a]]/v;", "f.requestSubmit()", "Object.hasOwn(a,b)", "structuredClone(a)", "a.findLastIndex(b)", "a.toSorted()", "Object.groupBy(a,b)", "Promise.withResolvers()", "Array.fromAsync(a)", "URL.canParse(a)", "AbortSignal.timeout(1)",
    "s.throwIfAborted()", "crypto.randomUUID()", "s.isWellFormed()", "requestIdleCallback(a)", "e.checkVisibility()", "e.showPopover()", "m.values().map(a)"];
  for (const [i, [que, busca]] of NO.entries()) assert.match(malo[i]!, busca, que);
  for (const bueno of ["/(?<dia>\\d)/u", "a=b/c,v;d=1/v", "https://x/v.a", "[...m.values()].map(a)"]) for (const [que, busca] of NO) assert.doesNotMatch(bueno, busca, `${que}: ${bueno}`);
});
