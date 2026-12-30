// Sin quien empezó la red, la página que enseña cualquier puerta funciona con ella sola, y no se queda esperando a las que ya no existen.
import assert from "node:assert/strict";
import { createServer, type Server } from "node:http";
import { after, before, test } from "node:test";
import type { Directorio } from "../src/red/directorio.ts";
import { leerServidores } from "../src/red/puertas.ts";
import { leerRed } from "../src/red/tipos.ts";

const pedidas: string[] = []; // a qué servidor se ha preguntado
const dicen = new Map<string, object | null>(); // lo que cuenta cada uno; null = no contesta
const sitios: Record<string, string> = {};
const srvs: Server[] = [];

before(async () => {
  for (const n of ["empresa1", "empresa2", "ajena", "otra"]) {
    const s = createServer((q, r) => {
      pedidas.push(n);
      const v = q.url === "/v1/estado" ? dicen.get(n) : null;
      return v ? void r.end(JSON.stringify({ puerta: { dir: n }, ...v })) : void r.destroy();
    });
    await new Promise<void>((bien) => s.listen(0, "127.0.0.1", bien));
    srvs.push(s);
    sitios[n] = `http://127.0.0.1:${(s.address() as { port: number }).port}`;
  }
});
after(() => srvs.forEach((s) => (s.closeAllConnections(), s.close())));

const dir = (ajena: string | null, ...puertas: string[]): Directorio => ({
  red: leerRed({ perfil: { dia: 1800, rondas_turno: 200 }, puertas: [sitios.empresa1, sitios.empresa2] }), modelo: "", puertas: puertas.map((p) => sitios[p]!), reciente: true, ajena, contradice: false,
});
async function mirar(d: Directorio, estados: Record<string, object | null>) {
  dicen.clear();
  for (const [k, v] of Object.entries(estados)) dicen.set(k, v);
  pedidas.length = 0;
  const l = await leerServidores(d);
  return { bien: l.filter((x) => x.v).map((x) => x.v.puerta.dir), total: l.length, pedidas: [...pedidas].sort() };
}

test("la enseña una puerta de otra persona: contesta ella, y a las nuestras solo mientras ella diga que siguen ahí", async () => {
  const d = dir("Asociación de vecinos", "ajena", "empresa1", "empresa2");
  assert.deepEqual(await mirar(d, { ajena: { puertas: [sitios.otra] } }), { bien: ["ajena"], total: 1, pedidas: ["ajena"] });
  assert.deepEqual(await mirar(d, { ajena: { puertas: [sitios.empresa2] }, empresa1: {}, empresa2: {} }), { bien: ["ajena", "empresa2"], total: 2, pedidas: ["ajena", "empresa2"] });
  // Un programa anterior no dice cuáles contestan, y lo que no se entiende no manda a ningún sitio.
  assert.deepEqual((await mirar(d, { ajena: {}, empresa1: {} })).bien, ["ajena", "empresa1"]);
  assert.deepEqual((await mirar(d, { ajena: { puertas: ["javascript:alert(1)", null, 7, sitios.otra] }, otra: {} })).pedidas, ["ajena"]);
  // Si deja de contestar, se prueba con las demás.
  assert.deepEqual((await mirar(d, { empresa2: {} })).bien, ["empresa2"]);
});

test("en una de las nuestras se mira a todas, y si no queda ninguna, a las otras que se conozcan", async () => {
  const d = dir(null, "empresa1", "empresa2", "otra");
  assert.deepEqual(await mirar(d, { empresa1: {}, otra: {} }), { bien: ["empresa1"], total: 2, pedidas: ["empresa1", "empresa2"] });
  assert.deepEqual((await mirar(d, { otra: {} })).bien, ["otra"]);
});
