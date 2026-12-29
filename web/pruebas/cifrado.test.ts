// La web y el programa cifran igual, en los dos sentidos: aquí JavaScript, enfrente Go.
import assert from "node:assert/strict";
import { type ChildProcessWithoutNullStreams, execFileSync, spawn } from "node:child_process";
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { createInterface, type Interface } from "node:readline";
import { after, before, test } from "node:test";
import { aB64, aHex, alAzar, aTexto, deB64, deTexto } from "../src/red/bytes.ts";
import { abrir, cerrar, Flujo, nuevaClaveDePrueba } from "../src/red/cifrado.ts";

const aqui = new URL(".", import.meta.url).pathname;
let carpeta = "";
let go: ChildProcessWithoutNullStreams;
let lineas: AsyncIterator<string>;
let lector: Interface;

async function pedir(o: Record<string, unknown>): Promise<Record<string, any>> {
  go.stdin.write(JSON.stringify(o) + "\n");
  const r = await lineas.next();
  assert.equal(r.done, false, "el ayudante de Go se ha cerrado");
  return JSON.parse(r.value as string);
}

before(() => {
  carpeta = mkdtempSync(join(tmpdir(), "web-ayudante-"));
  const bin = join(carpeta, "ayudante");
  execFileSync("go", ["build", "-o", bin, "./ayudante"], { cwd: aqui, stdio: "inherit" });
  go = spawn(bin, [], { stdio: ["pipe", "pipe", "inherit"] }) as unknown as ChildProcessWithoutNullStreams;
  lector = createInterface({ input: go.stdout });
  lineas = lector[Symbol.asyncIterator]();
});

after(() => {
  lector?.close();
  go?.stdin.end();
  if (carpeta) rmSync(carpeta, { recursive: true, force: true });
});

const id = () => aHex(alAzar(32));
const respuesta = ['{"t":"Son "}', '{"t":"las cinco. ¿Vale? 😀"}', '{"t":""}', '{"fin":"eog","modelo":"m","fichas":7}'];

test("JavaScript pregunta y Go contesta", async () => {
  for (const texto of ["¿Qué hora es en Vic?", "x", "ñ".repeat(20000)]) {
    const k = await pedir({ o: "clave" });
    const i = id();
    const c = await cerrar(k.publica, i, deTexto(texto));
    const r = await pedir({ o: "abrir", privada: k.privada, id: i, enc: aB64(c.enc), ct: aB64(c.ct), respuesta });
    assert.equal(r.error, undefined);
    assert.equal(r.texto, texto);
    const f = await Flujo.nuevo(c.exportar, i, r.sal);
    const leido: string[] = [];
    for (const [n, t] of (r.trozos as string[]).entries()) {
      leido.push(aTexto(await f.abrir(deB64(t), n === r.trozos.length - 1)));
    }
    assert.deepEqual(leido, respuesta);
    assert.equal(f.terminado, true);
    await assert.rejects(f.abrir(deB64(r.trozos[0]), false));
  }
});

test("Go pregunta y JavaScript contesta", async () => {
  const k = await nuevaClaveDePrueba();
  const i = id();
  const p = await pedir({ o: "cerrar", publica: aB64(k.publica), id: i, texto: "Adiós, ¿cuánto falta?" });
  assert.equal(p.error, undefined);
  const a = await abrir(k.privada, i, deB64(p.enc), deB64(p.ct));
  assert.equal(aTexto(a.texto), "Adiós, ¿cuánto falta?");
  const sal = aHex(alAzar(16));
  const f = await Flujo.nuevo(a.exportar, i, sal);
  const trozos: string[] = [];
  // Más de 256 trozos: el contador pasa de un byte a otro.
  const largos = [...Array.from({ length: 300 }, (_, n) => `{"t":"${n} "}`), respuesta[3]!];
  for (const [n, t] of largos.entries()) trozos.push(aB64(await f.cerrar(deTexto(t), n === largos.length - 1)));
  const r = await pedir({ o: "leer", id: i, sal, trozos });
  assert.equal(r.error, undefined);
  assert.deepEqual(r.respuesta, largos);
});

test("nadie más puede abrirla y nada se puede cambiar", async () => {
  const k = await pedir({ o: "clave" });
  const otra = await pedir({ o: "clave" });
  const i = id();
  const c = await cerrar(k.publica, i, deTexto("secreto"));
  const base = { o: "abrir", privada: k.privada, id: i, enc: aB64(c.enc), ct: aB64(c.ct), respuesta };
  assert.ok((await pedir({ ...base, privada: otra.privada })).error, "la abre otra clave");
  assert.ok((await pedir({ ...base, id: id() })).error, "vale con otro número de pregunta");
  const roto = c.ct.slice();
  roto[0]! ^= 1;
  assert.ok((await pedir({ ...base, ct: aB64(roto) })).error, "acepta un texto cambiado");

  const r = await pedir(base);
  const nuevo = () => Flujo.nuevo(c.exportar, i, r.sal);
  await assert.rejects((await nuevo()).abrir(deB64(r.trozos[1]), false), "acepta trozos fuera de orden");
  await assert.rejects((await nuevo()).abrir(deB64(r.trozos[0]), true), "acepta un final falso");
  const sal2 = await Flujo.nuevo(c.exportar, i, "0".repeat(32));
  await assert.rejects(sal2.abrir(deB64(r.trozos[0]), false), "acepta otra sal");
  await assert.rejects(Flujo.nuevo(c.exportar, i, "corta"));
});

test("base64url igual que el estricto de Go", () => {
  for (let n = 0; n < 70; n++) {
    const b = alAzar(n);
    assert.equal(aB64(b), Buffer.from(b).toString("base64url"));
    assert.deepEqual(deB64(aB64(b)), b);
  }
  for (const malo of ["A", "AB=", "A+", "AB", "a b", "ABCDE"]) assert.throws(() => deB64(malo), malo);
});
