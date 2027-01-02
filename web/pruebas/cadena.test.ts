import assert from "node:assert/strict";
import { createServer } from "node:http";
import { test } from "node:test";
import { cuentasDe, leerApertura, SELECTOR, tenedores } from "../src/red/cadena.ts";
import { leerRed } from "../src/red/tipos.ts";

/** keccak256 pequeño, solo para comprobar que los selectores escritos a mano son los buenos. */
function keccak256(datos: Uint8Array): string {
  const M = (1n << 64n) - 1n;
  const rot = (x: bigint, n: number) => (n ? ((x << BigInt(n)) | (x >> BigInt(64 - n))) & M : x);
  const p = new Uint8Array(Math.ceil((datos.length + 1) / 136) * 136);
  p.set(datos);
  p[datos.length]! |= 1;
  p[p.length - 1]! |= 0x80;
  const a = new Array<bigint>(25).fill(0n);
  const v = new DataView(p.buffer);
  for (let o = 0; o < p.length; o += 136) {
    for (let i = 0; i < 17; i++) a[i]! ^= v.getBigUint64(o + i * 8, true);
    let r = 1;
    for (let ronda = 0; ronda < 24; ronda++) {
      const c = [0, 1, 2, 3, 4].map((x) => a[x]! ^ a[x + 5]! ^ a[x + 10]! ^ a[x + 15]! ^ a[x + 20]!);
      for (let i = 0; i < 25; i++) a[i]! ^= c[(i + 4) % 5]! ^ rot(c[(i + 1) % 5]!, 1);
      let [x, y] = [1, 0];
      let actual = a[1]!;
      for (let t = 0; t < 24; t++) {
        [x, y] = [y, (2 * x + 3 * y) % 5];
        const i = x + 5 * y;
        [actual, a[i]] = [a[i]!, rot(actual, (((t + 1) * (t + 2)) / 2) % 64)];
      }
      for (let j = 0; j < 25; j += 5) {
        const f = a.slice(j, j + 5);
        for (let i = 0; i < 5; i++) a[j + i] = f[i]! ^ (~f[(i + 1) % 5]! & M & f[(i + 2) % 5]!);
      }
      for (let j = 0; j < 7; j++) {
        r = ((r << 1) ^ ((r >> 7) * 0x171)) & 0x1ff;
        if (r & 2) a[0]! ^= 1n << ((1n << BigInt(j)) - 1n);
      }
    }
  }
  const s = new DataView(new ArrayBuffer(32));
  for (let i = 0; i < 4; i++) s.setBigUint64(i * 8, a[i]!, true);
  return Buffer.from(s.buffer).toString("hex");
}

test("selectores de los contratos", () => {
  const e = new TextEncoder();
  assert.equal(keccak256(e.encode("")), "c5d2460186f7233c927e7db2dcc703c0e500b653ca82273b7bfad8045d85a470");
  assert.equal(keccak256(e.encode("transfer(address,uint256)")).slice(0, 8), "a9059cbb");
  for (const [f, sel] of Object.entries(SELECTOR)) assert.equal(keccak256(e.encode(f)).slice(0, 8), sel, f);
});

test("cuentas de un resumen", () => {
  const a = `0x${"a".repeat(40)}`;
  const b = `0x${"b".repeat(40)}`;
  const t = `rv1/resumen e=1 red=0x u=1 uso=0 meta=1\nr ${"1".repeat(64)} ${a} ${a} 3 10\nd ${"2".repeat(64)} ${b} ${b} 3 5\np ${a} 10 170 0\np ${b} 5 85 0\n`;
  assert.deepEqual(cuentasDe(t), [a, b]);
  assert.deepEqual(cuentasDe("<html>p 0x</html>"), []);
});

test("quién tiene monedas: se pregunta a los puestos de hoy, no solo a los del primer día", async () => {
  const a = `0x${"a".repeat(40)}`;
  const pedidas: string[] = [];
  let sillas: unknown = null;
  const srv = createServer((q, r) => {
    pedidas.push(q.url!);
    if (q.url === "/v1/sillas" && sillas) return void r.end(JSON.stringify({ sillas }));
    if (q.url === "/nuevo/v1/epocas/0/resumen") return void r.end(`p ${a} 10 170 0\n`);
    if (/^\/viejo/.test(q.url!)) return void r.destroy(); // ya no hay nadie
    r.writeHead(404).end();
  });
  await new Promise<void>((bien) => srv.listen(0, "127.0.0.1", bien));
  const base = `http://127.0.0.1:${(srv.address() as { port: number }).port}`;
  const red = leerRed({ perfil: { dia: 1800, rondas_turno: 200 }, puertas: [base], puestos: Array.from({ length: 9 }, () => ({ url: `${base}/viejo` })) });
  sillas = [{ silla: 0, url: `${base}/nuevo` }, { silla: 1, url: "http://10.0.0.1/interna" }, { silla: 2, url: "javascript:alert(1)" }, null];
  assert.deepEqual(await tenedores(red, 0, null), { hasta: 0, cuentas: [a], faltan: 0 });
  assert.ok(!pedidas.some((x) => x.includes("interna")));
  // Una puerta antigua no lo dice: valen los del primer día, y si no contestan se dice que falta.
  sillas = null;
  pedidas.length = 0;
  assert.deepEqual(await tenedores(red, 2, null), { hasta: -1, cuentas: [], faltan: 3 });
  assert.ok(pedidas.filter((x) => x.startsWith("/viejo")).length <= 3, "al que no contesta no se le vuelve a preguntar");
  srv.closeAllConnections();
  srv.close();
});

test("un punto de acceso colgado no hace esperar, y una semana imposible es que no se sabe", async () => {
  const palabra = (n: bigint) => n.toString(16).padStart(64, "0");
  let ultima = 41n;
  const abre = (contesta: boolean) => new Promise<[string, () => void]>((bien) => {
    const s = createServer(async (q, r) => {
      let b = "";
      for await (const x of q) b += x;
      if (!contesta) return;
      r.end(JSON.stringify(JSON.parse(b).map(({ id }: { id: number }) => ({ id, result: id === 0 ? "0x7a69" : `0x${id === 1 ? palabra(1_800_000_000n) : palabra(1n) + palabra(ultima)}` })).reverse()));
    }).listen(0, "127.0.0.1", () => bien([`http://127.0.0.1:${(s.address() as { port: number }).port}`, () => (s.closeAllConnections(), s.close())]));
  });
  const [colgado, cierra] = await abre(false);
  const [sano, cierraSano] = await abre(true);
  const red = leerRed({ perfil: { dia: 1800, rondas_turno: 200 }, cadena_id: 31337, rpc: [colgado, sano], contratos: { moneda: `0x${"1".repeat(40)}`, liquidador: `0x${"2".repeat(40)}` } });
  const t0 = Date.now();
  try {
    assert.deepEqual(await leerApertura(red), { apertura: 1_800_000_000, ultima: 41 });
    assert.ok(Date.now() - t0 < 3000, `tarda ${Date.now() - t0} ms`);
    ultima = (1n << 255n) - 1n;
    assert.equal((await leerApertura(red)).ultima, undefined);
  } finally {
    cierra();
    cierraSano();
  }
});
