// La copia de la página para abrirla sin conexión (src/sw.js): qué se borra al cambiar de versión. Cómo se abre con ella está en pagina.mjs.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import { runInNewContext } from "node:vm";

/** Enciende una versión con esas copias guardadas, por orden. Devuelve las que quedan. */
async function enciende(version: string, guardadas: string[]): Promise<string[]> {
  const hay = [...guardadas];
  const oye: Record<string, (e: unknown) => void> = {};
  const fuente = readFileSync(new URL("../src/sw.js", import.meta.url), "utf8").replace("{{VERSION}}", version).replace("{{LISTA}}", '["./"]');
  runInNewContext(fuente, {
    URL,
    self: { addEventListener: (que: string, f: (e: unknown) => void) => (oye[que] = f), location: { href: "https://red.example/sw.js" }, clients: { claim: async () => {} } },
    caches: { keys: async () => [...hay], delete: async (n: string) => hay.splice(hay.indexOf(n), 1).length > 0 },
  });
  let hecho: unknown;
  oye.activate!({ waitUntil: (p: unknown) => (hecho = p) });
  await hecho;
  return hay;
}

test("al encenderse, una versión borra las copias de antes, pero no la de otra más nueva que ya se ha guardado", async () => {
  assert.deepEqual(await enciende("2", ["pagina-1", "pagina-2"]), ["pagina-2"]);
  assert.deepEqual(await enciende("3", ["pagina-0", "pagina-1", "pagina-3"]), ["pagina-3"]);
  assert.deepEqual(await enciende("2", ["pagina-1", "pagina-2", "pagina-3"]), ["pagina-2", "pagina-3"], "la nueva se queda sin nada guardado");
  assert.deepEqual(await enciende("2", ["de-otro", "pagina-1", "pagina-2"]), ["de-otro", "pagina-2"], "borra lo que no es suyo");
});
