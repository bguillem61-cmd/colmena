// La página se basta sola: la puede enseñar cualquier puerta sin pedir nada a un sitio nuestro. Todo lo que carga está en su carpeta y no
// nombra ninguna dirección de fuera, salvo las de esta lista. Las puertas y los puntos de acceso a la cadena salen de la red, no de aquí.
// pagina.mjs lo comprueba además en un navegador, petición a petición.
import assert from "node:assert/strict";
import { existsSync, readdirSync, readFileSync } from "node:fs";
import { extname, join } from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";

const dist = fileURLToPath(new URL("../dist", import.meta.url));
const lee = (n: string) => readFileSync(join(dist, n), "utf8");
const todos = readdirSync(dist, { recursive: true, withFileTypes: true }).filter((d) => d.isFile()).map((d) => join(d.parentPath, d.name).slice(dist.length + 1));

const PERMITIDAS: [RegExp, string][] = [
  [/^http:\/\/www\.w3\.org\/2000\/svg$/, "el nombre de un formato: nadie lo visita"],
  [/^http:\/\/(127\.0\.0\.1|localhost):?(7789\/v1(\/chat\/completions)?)?$/, "este mismo ordenador"],
  [/^https:\/\/arbiscan\.io\/$/, "un enlace para quien quiera ver los contratos; no es nuestro"],
  [/^https:\/\/huggingface\.co\/Qwen\/(Qwen3\.5-4B|Qwen3\.6-35B-A3B)$/, "de dónde salen los modelos base; no son nuestros"],
  [new RegExp("^https://github\\.com/bguillem61-cmd/colmena/tree/experimentos/resultados-2$"), "los exámenes publicados: un enlace para quien quiera mirarlos"],
];

test("no nombra ninguna dirección de fuera que no sepamos", () => {
  const malas = todos.filter((n) => [".html", ".js", ".css", ".json", ".webmanifest", ".svg"].includes(extname(n))).flatMap((n) =>
    [...lee(n).matchAll(/(?:https?|wss?):\/\/[\w.:/%-]+/g)].map((m) => m[0]).filter((u) => !PERMITIDAS.some(([r]) => r.test(u))).map((u) => `${n}: ${u}`));
  assert.deepEqual(malas, []);
});

test("todo lo que carga está en su misma carpeta", () => {
  const html = lee("index.html");
  const pide = [...html.matchAll(/(?:src|href)="([^"#]+)"/g)].map((m) => m[1]!);
  const css = todos.filter((n) => n.endsWith(".css")).flatMap((n) => [...lee(n).matchAll(/url\(([^)]+)\)/g)].map((m) => m[1]!.replace(/["']/g, "")).filter((u) => !u.startsWith("data:")).map((u) => join("assets", u)));
  const manifiesto = JSON.parse(lee("manifest.webmanifest")).icons.map((x: { src: string }) => x.src);
  const guarda = JSON.parse(/const LISTA = (\[.*?\]);/.exec(lee("sw.js"))![1]!).filter((x: string) => x !== "./");
  assert.ok(pide.length > 6 && css.length > 1 && manifiesto.length > 2 && guarda.length > 10, "la prueba ha dejado de mirar algo");
  assert.deepEqual([...pide, ...css, ...manifiesto, ...guarda].filter((u) => /^(\w+:|\/)/.test(u) || !existsSync(join(dist, u))), []);
  // Y el navegador tampoco dejaría: guiones, estilos, letras e imágenes, solo de aquí.
  assert.match(html, /default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self';/);
});
