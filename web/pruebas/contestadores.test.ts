// Cualquiera puede anunciarse para contestar. La página comprueba cada anuncio: una puerta puede callarse a uno, pero no inventarlo, ni
// cambiarle la clave, ni hacerlo pasar por otro. Los anuncios los firma Go (pruebas/ayudante/puerta.go).
import assert from "node:assert/strict";
import { type ChildProcess, execFileSync, spawn } from "node:child_process";
import { mkdtempSync, readFileSync, rmSync } from "node:fs";
import { createServer } from "node:http";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { after, before, test } from "node:test";
import { secp256k1 } from "@noble/curves/secp256k1.js";
import { keccak_256 } from "@noble/hashes/sha3.js";
import { contexto, type Turno } from "../src/charla.ts";
import { aB64, aHex, deTexto, sha256Hex } from "../src/red/bytes.ts";
import { CONFUNDIBLES } from "../src/red/confundibles.ts";
import { aQuien, CABEN, huellas, juntar, leerAnuncio, quienes, quienFirmo } from "../src/red/contestadores.ts";
import { callada, jsonLargo } from "../src/red/pedir.ts";
import { preguntar } from "../src/red/preguntar.ts";
import { leerRed, puertaBuena, type Red, servidorDe, variadas } from "../src/red/tipos.ts";

let carpeta = "";
let go: ChildProcess;
let puertas: string[] = [];
let red: Red;
let dice: any;

before(async () => {
  carpeta = mkdtempSync(join(tmpdir(), "web-anuncios-"));
  const bin = join(carpeta, "ayudante");
  execFileSync("go", ["build", "-o", bin, "./ayudante"], { cwd: new URL(".", import.meta.url).pathname, stdio: "inherit" });
  go = spawn(bin, ["puerta", "127.0.0.1:0,127.0.0.1:0"], { stdio: ["ignore", "pipe", "inherit"] });
  puertas = await new Promise<string[]>((bien) => go.stdout!.once("data", (b: Buffer) => bien(String(b).trim().split(" ").slice(3))));
  red = leerRed((await (await fetch(`${puertas[0]}/v1/red`)).json()).red);
  await fetch(`${puertas[0]}/prueba/anuncia`, { method: "POST", body: JSON.stringify({ Quien: "ana" }) });
  dice = await (await fetch(`${puertas[0]}/v1/contestadores`)).json();
});
after(() => {
  go?.kill();
  if (carpeta) rmSync(carpeta, { recursive: true, force: true });
});

test("solo vale el anuncio que firma el propio equipo, y mientras dura", async () => {
  const [bueno, ajeno, tocado, parecido] = dice.contestadores.slice(1).map((x: any) => x.sobre);
  const a = await leerAnuncio(bueno, red);
  assert.equal(a?.responsable, "Taller de Ana");
  assert.equal(a?.nodo, dice.contestadores[1].nodo);
  assert.equal(await leerAnuncio(ajeno, red), null, "lo firma otro");
  assert.equal(await leerAnuncio(tocado, red), null, "le han cambiado la clave");
  assert.equal((await leerAnuncio(parecido, red))?.responsable, "TALLER de Aná");
  assert.equal(await leerAnuncio(bueno, red, Date.now() + 24 * 3600_000), null, "ha caducado");
  assert.equal(await leerAnuncio(bueno, red, Date.now() - 3600_000), null, "es de mañana");
  assert.equal(await leerAnuncio(bueno, { ...red, contratos: { ...red.contratos, liquidador: `0x${"99".repeat(20)}` } }), null, "es de otra red");
  assert.equal(await leerAnuncio({ ...bueno, t: "silla" }, red), null);
  for (const malo of [null, {}, { t: "contestador" }, { t: "contestador", c: "!!", f: bueno.f }, { ...bueno, f: "0x00" }, { ...bueno, f: `${bueno.f.slice(0, -2)}05` }]) assert.equal(await leerAnuncio(malo, red), null);
  // Una firma tiene una gemela que también daría la dirección: solo vale una de las dos, como en Go.
  const n = 0xfffffffffffffffffffffffffffffffebaaedce6af48a03bbfd25e8cd0364141n;
  const s = (n - BigInt(`0x${bueno.f.slice(66, 130)}`)).toString(16).padStart(64, "0");
  assert.equal(quienFirmo("x", bueno.f.slice(0, 66) + s + (bueno.f.endsWith("1b") ? "1c" : "1b")), null);
});

test("los falsos no se cuelan, dos que se llaman casi igual salen marcados y una puerta que miente no hace veterano a nadie", async () => {
  const l = await juntar(red, [{ puerta: puertas[0]!, v: dice }, { puerta: puertas[1]!, v: { contestadores: dice.contestadores.slice(0, 2).map((x: any) => ({ ...x, desde_ms: 1 })) } }]);
  assert.deepEqual(l.map((r) => [r.nombre, r.deRed, r.enLinea, r.parecido]), [["Responsable de prueba", true, true, false], ["Otra entidad de prueba", true, false, false],
    ["Taller de Ana", false, true, true], ["TALLER de Aná", false, true, true]]);
  const ana = l[2]!;
  assert.equal(ana.equipos.length, 1);
  assert.deepEqual([...ana.equipos[0]!.puertas].sort(), [...puertas].sort());
  assert.match(ana.codigo, /^0x[0-9a-f]{10}…[0-9a-f]{10}$/);
  assert.ok(Date.now() - ana.desde < 4 * 3600_000, "una dice 1970 y la otra, tres horas: se cree la segunda más antigua");
  const elegida = await juntar(red, [{ puerta: puertas[0]!, v: dice }], Date.now(), ana.id);
  assert.deepEqual(elegida.slice(2).map((r) => [r.nombre, r.parecido]), [["Taller de Ana", false], ["TALLER de Aná", true]], "a la que ya eligió la persona, no");
});

test("un ladrón con el mismo nombre no sale antes que la de verdad ni sin marca, y a ella no se le quita la antigüedad", async () => {
  const dia = 86400_000;
  const ana = await inventar("Taller de Ana", Date.now() - 10 * dia);
  const ladron = await inventar("Taller de Ana", 1);
  const buenas = [1, 2, 3, 4, 5].map((i) => ({ puerta: `https://buena${i}.example`, v: { contestadores: [ana] } }));
  const malas = [1, 2, 3].map((i) => ({ puerta: `https://p${i}.mala.example`, v: { contestadores: [{ ...ana, desde_ms: Date.now() }, ladron] } })); // tres nombres, un solo servidor
  const l = (await juntar(red, [...malas, ...buenas])).filter((r) => !r.deRed);
  assert.deepEqual(l.map((r) => r.equipos[0]!.nodo), [ana.nodo, ladron.nodo]);
  assert.deepEqual(l.map((r) => r.parecido), [true, true]);
  assert.deepEqual(l.map((r) => Math.round((Date.now() - r.desde) / dia)), [10, Math.round(Date.now() / dia)], "del ladrón no se sabe");
});

test("nombres que se leen igual: o no se admiten o se marcan, como en Go", async () => {
  const deGo = readFileSync(new URL("../../interno/contestadores/confundibles.txt", import.meta.url), "utf8").split("\n").filter((x) => x && !x.startsWith("#"));
  assert.deepEqual(CONFUNDIBLES.trim().split("\n"), deGo, "vuelve a pasar herramientas/confundibles.py");
  for (const [a, b] of [["Palsea", "PaIsea"], ["Palsea", "Pa1sea"], ["Palsea", "Pa|sea"], ["Colmena", "Co\u13deMENA"], ["Caja", "\u0421\u0430\u0458\u0430"], ["Clínica", "Clínıca"], ["Marco", "rnarco"], ["Wanda", "VVanda"], ["Prueba, S. L.", "PRUÉBA sl"], ["\u0392\u0391\u03a1", "\u03b2\u03b1\u03c1"]] as const) {
    const [x, y] = [huellas(a), huellas(b)];
    assert.ok(x[0] === y[0] || x[1] === y[1], `${a} ${b}: ${x} ${y}`);
  }
  assert.ok(!huellas("Taller de Ana").some((h) => huellas("Taller de Eva").includes(h)));
  for (const n of ["Palsea\u3164", "\u1160Palsea", "Taller\uffa0de Ana", "Pal\ufe0fsea", "Pal\u034fsea", "\u2800Palsea", "Pal\u200bsea"]) assert.equal(await leerAnuncio((await inventar(n, 1)).sobre, red), null, JSON.stringify(n));
  assert.ok(await leerAnuncio((await inventar("PaIsea", 1)).sobre, red));
});

test("muchas direcciones de un servidor cuentan como una, y a una lista larga se la espera mientras llega deprisa", async () => {
  assert.equal(puertaBuena("https://malo.example/1"), null);
  assert.equal(puertaBuena("https://bueno.example/"), "https://bueno.example");
  assert.deepEqual(["https://a.malo.example:8443", "https://b.malo.example", "https://1-2-3-4.sslip.io", "https://1.2.3.9", "https://x.1.2.3.7.nip.io", "http://127.0.0.1:81"].map(servidorDe), ["malo.example", "malo.example", "1.2.3", "1.2.3", "1.2.3", "127.0.0.1:81"]);
  for (let i = 0; i < 20; i++) {
    const l = variadas([...Array.from({ length: 200 }, (_, n) => `https://p${n}.malo.example`), "https://una.example", "https://dos.example"]);
    assert.ok(l.indexOf("https://una.example") < 3 && l.indexOf("https://dos.example") < 3);
    assert.equal(l.length, 202);
  }
  const s = createServer((q, r) => { // 40 KB cada 100 ms durante dos segundos, o un byte
    r.writeHead(200);
    r.write("[");
    let n = 0;
    const t = setInterval(() => (n++ < 20 ? r.write(" ".repeat(q.url === "/deprisa" ? 40_000 : 1)) : (clearInterval(t), r.end("]"))), 100);
    r.on("close", () => clearInterval(t));
  });
  await new Promise<void>((b) => s.listen(0, "127.0.0.1", b));
  const u = `http://127.0.0.1:${(s.address() as any).port}`;
  assert.deepEqual(await jsonLargo(`${u}/deprisa`, 700, 5000), []);
  await assert.rejects(jsonLargo(`${u}/deprisa`, 700, 1200), "nunca más que el total");
  const ini = Date.now();
  await assert.rejects(jsonLargo(`${u}/despacio`, 700, 5000));
  assert.ok(Date.now() - ini < 2200, "con cuentagotas no se le espera");
  s.close();
});

test("si la puerta esconde a uno, basta con que otra lo enseñe; una de antes solo habla de los de red.json", async () => {
  const l = await juntar(red, [{ puerta: puertas[0]!, v: { contestadores: [] } }, { puerta: puertas[1]!, v: dice }]);
  assert.ok(l.some((r) => r.nombre === "Taller de Ana"));
  const v = await (await fetch(`${puertas[0]}/v1/estado`)).json();
  assert.deepEqual((await juntar(red, [{ puerta: puertas[0]!, v }])).map((r) => r.enLinea), [true, false]);
  assert.equal((await juntar(red, [])).length, 2, "sin puertas quedan los de red.json");
});

/** Un equipo recién inventado, con su firma buena, como lo enseñaría una puerta. */
async function inventar(nombre: string, desde: number, mas: object = {}): Promise<any> {
  const k = secp256k1.utils.randomSecretKey();
  const nodo = `0x${aHex(keccak_256(secp256k1.getPublicKey(k, false).slice(1)).slice(12))}`;
  const b = deTexto(JSON.stringify({ v: 1, red: red.contratos.liquidador, nodo, clave_x: red.contestadores[0]!.clave_x, responsable: nombre, contacto: "x@example.org", pais: "FR", ms: Date.now(), ...mas }));
  const m = deTexto(`rv1/contestador\n${await sha256Hex(b)}`);
  const s = secp256k1.sign(keccak_256(new Uint8Array([...deTexto(`\x19Ethereum Signed Message:\n${m.length}`), ...m])), k, { prehash: false, format: "recovered" });
  return { nodo, en_linea: true, desde_ms: desde, sobre: { t: "contestador", c: aB64(b), f: `0x${aHex(s.slice(1))}${(27 + s[0]!).toString(16)}` } };
}

test("una puerta llena de falsos no tapa a los que enseñan las demás ni a quien ya se eligió", async () => {
  const mala = "https://mala.example.org";
  const basura = Array.from({ length: 600 }, (_, i) => ({ nodo: "0x00", en_linea: true, desde_ms: 1, sobre: { t: "contestador", c: aB64(deTexto(`{"n":${i}}`)), f: `0x${"11".repeat(65)}` } }));
  assert.ok((await juntar(red, [{ puerta: mala, v: { contestadores: basura } }, { puerta: puertas[0]!, v: dice }])).some((r) => r.nombre === "Taller de Ana"));
  // Con la firma buena y diciendo que llevan años, tampoco llenan lo primero que se ve.
  const muchos = await Promise.all(Array.from({ length: 80 }, (_, i) => inventar(`Equipo ${i}`, 1)));
  const l = await juntar(red, [{ puerta: mala, v: { contestadores: muchos } }, { puerta: puertas[0]!, v: dice }]);
  assert.equal(l.filter((r) => r.nombre.startsWith("Equipo ")).length, 80);
  assert.ok(l.findIndex((r) => r.nombre === "Taller de Ana") < 6 && CABEN > 6, "por turnos entre las puertas");
  // En una red con más equipos de los que se pueden comprobar de una vez, el elegido se comprueba siempre.
  const suyo = await inventar("El de siempre", 5);
  const larga = [{ puerta: mala, v: { contestadores: [...basura.slice(0, 400), suyo] } }];
  assert.ok(!(await juntar(red, larga)).some((r) => r.nombre === "El de siempre"));
  assert.ok((await juntar(red, larga, Date.now(), `${suyo.nodo}-FR`)).some((r) => r.nombre === "El de siempre"));
});

test("nunca se pasa a otro sin que la persona lo diga", async () => {
  const hay = await juntar(red, [{ puerta: puertas[0]!, v: dice }]);
  const ana = hay.find((r) => r.nombre === "Taller de Ana")!;
  const elegido = { id: ana.id, nombre: ana.nombre, contacto: ana.contacto, pais: ana.pais };
  assert.equal(aQuien({ hay, elegido: null })?.nombre, "Responsable de prueba", "sin elegir, el primero que trae la red");
  assert.equal(aQuien({ hay, elegido })?.id, ana.id);
  assert.equal(aQuien({ hay: hay.filter((r) => r !== ana), elegido }), null, "se ha ido: hay que elegir");
  assert.equal(aQuien({ hay: hay.map((r) => ({ ...r, contacto: "otro" })), elegido }), null, "ha cambiado de contacto: ya no es lo que se aceptó");
  assert.equal(aQuien({ hay: hay.filter((r) => !r.deRed), elegido: null }), null, "la red no trae a nadie: hay que elegir");
  // Lo que se habló con uno no se le cuenta a otro.
  const turno = (pregunta: string, quien?: string, aqui = false) => ({ pregunta, respuesta: "sí", aqui, quien }) as Turno;
  const textos = (quien?: string, aqui = false) => contexto([turno("a uno", "Uno"), turno("a ana", ana.id), turno("en casa", undefined, true)], "nueva", aqui, quien).mensajes.map((m) => m.texto).filter((x) => /^(a |en |nueva)/.test(x));
  assert.deepEqual(textos(ana.id), ["a ana", "nueva"]);
  assert.deepEqual(textos("Uno"), ["a uno", "nueva"]);
  assert.deepEqual(textos(undefined, true), ["a uno", "a ana", "en casa", "nueva"], "aquí no sale nada");
});

test("manda lo último que eligió la persona, aunque sea en otra pestaña", async () => {
  const caja = new Map<string, string>();
  (globalThis as any).localStorage = { getItem: (k: string) => caja.get(k) ?? null, setItem: (k: string, v: string) => void caja.set(k, v) };
  const d = { red, modelo: "", puertas, reciente: true, ajena: null, contradice: false };
  const l = await quienes(d, true);
  assert.equal(aQuien(l)?.nombre, "Responsable de prueba");
  const ana = l.hay.find((r) => r.nombre === "Taller de Ana")!;
  caja.set("rv1.responsable", JSON.stringify({ id: ana.id, nombre: ana.nombre, contacto: ana.contacto, pais: ana.pais }));
  assert.equal(aQuien(await quienes(d))?.nombre, "Taller de Ana", "sin esperar a que pase el minuto");
  caja.delete("rv1.responsable");
  assert.equal(aQuien(await quienes(d))?.nombre, "Responsable de prueba");
  delete (globalThis as any).localStorage;
});

test("se pregunta de verdad a quien no está en red.json", async () => {
  const ana = (await juntar(red, [{ puerta: puertas[0]!, v: dice }])).find((r) => r.nombre === "Taller de Ana")!;
  let texto = "";
  const r = await preguntar({ mensajes: [{ rol: "usuario", texto: "hola" }], max_fichas: 100, t_mil: 1000 }, ana.equipos, ana.equipos[0]!.puertas,
    { texto: (t) => (texto = t), estado: () => {} }, new AbortController().signal);
  assert.equal(r.equipo.nodo, dice.contestadores[1].nodo);
  assert.ok(texto.length > 20);
});

test("una puerta que no contesta no hace esperar a nadie, y a quien ya se eligió no se le da por perdido sin oír a las que tardan", async () => {
  const caja = new Map<string, string>();
  (globalThis as any).localStorage = { getItem: (k: string) => caja.get(k) ?? null, setItem: (k: string, v: string) => void caja.set(k, v) };
  const suyo = await inventar("La de siempre", 5);
  const conocido = { nodo: red.contestadores[0]!.nodo, en_linea: true };
  const tarda: Record<string, number> = { a: 0, b: 0, lenta: 900, colgada: Infinity }; // milisegundos
  const sabe: Record<string, unknown[]> = { a: [conocido], b: [conocido], lenta: [conocido, suyo], colgada: [] };
  const abiertos = await Promise.all(Object.keys(tarda).map(async (n) => {
    const s = createServer((_, r) => void (tarda[n] !== Infinity && setTimeout(() => r.end(JSON.stringify({ contestadores: sabe[n] })), tarda[n])));
    await new Promise<void>((bien) => s.listen(0, "127.0.0.1", bien));
    return [n, s, `http://127.0.0.1:${(s.address() as any).port}`] as const;
  }));
  const u = Object.fromEntries(abiertos.map(([n, , url]) => [n, url]));
  const de = (...n: string[]) => ({ red: { ...red, puertas: n.map((x) => u[x]!) }, modelo: "", puertas: n.map((x) => u[x]!), reciente: true, ajena: null, contradice: false });
  const mide = async (forzar: boolean, ...n: string[]) => {
    const t0 = Date.now();
    const l = await quienes(de(...n), forzar);
    return { quien: aQuien(l)?.nombre, puertas: l.puertas, ms: Date.now() - t0 };
  };
  const ahora = Date.now;
  try {
    const x = await mide(true, "colgada", "a", "b");
    assert.deepEqual([x.quien, x.ms < 700], ["Responsable de prueba", true], `tarda ${x.ms} ms`);
    assert.deepEqual([callada(u.colgada!), callada(u.a!)], [true, false], "y desde ahora se le pregunta la última");
    // Al cabo de un rato escribiendo, aunque ahora no conteste ninguna, vale lo último que se supo.
    Date.now = () => ahora() + 5 * 60_000;
    tarda.a = tarda.b = Infinity;
    const y = await mide(false, "colgada", "a", "b");
    assert.deepEqual([y.quien, y.ms < 1200], ["Responsable de prueba", true], `tarda ${y.ms} ms`);
    tarda.a = tarda.b = 0;
    // Solo la conoce la que tarda: se la espera antes de decir que ya no está.
    Date.now = () => ahora() + 20 * 60_000;
    caja.set("rv1.responsable", JSON.stringify({ id: `${suyo.nodo}-FR`, nombre: "La de siempre", contacto: "x@example.org", pais: "FR" }));
    const z = await mide(true, "a", "lenta", "b");
    assert.equal(z.quien, "La de siempre");
    assert.ok(z.ms >= 850 && z.ms < 2000, `tarda ${z.ms} ms`);
    assert.equal(z.puertas, 3);
    // No llegar a ninguna no es lo mismo que que no conteste nadie.
    caja.clear();
    for (const [, s] of abiertos) s.closeAllConnections(), s.close();
    assert.equal((await mide(true, "a", "b")).puertas, 0);
  } finally {
    Date.now = ahora;
    delete (globalThis as any).localStorage;
    for (const [, s] of abiertos) s.closeAllConnections(), s.close();
  }
});

test("un anuncio con una lista donde va un texto se queda fuera, y los demás siguen saliendo", async () => {
  const bueno = await inventar("Uno bueno", 1);
  const raro = { toString: 1, valueOf: 1 };
  const torcidos = [{ ...bueno, nodo: [bueno.nodo] }, { nodo: raro, sobre: { t: "contestador", c: raro, f: raro } }, { nodo: bueno.nodo, sobre: { ...bueno.sobre, c: [bueno.sobre.c] } }, null, 7, { sobre: [1] }];
  const l = await juntar(red, [{ puerta: puertas[0]!, v: { contestadores: [...torcidos, bueno] } }, { puerta: puertas[1]!, v: { contestadores: raro } }, { puerta: puertas[1]!, v: raro }]);
  assert.deepEqual(l.filter((r) => !r.deRed).map((r) => r.nombre), ["Uno bueno"]);
  // Firmado de verdad por él, pero con el país y la clave en una lista: antes salía, y la página se rompía al escribir su país.
  for (const mas of [{ pais: ["FR"] }, { clave_x: [...red.contestadores[0]!.clave_x] }, { contacto: ["x@example.org"] }, { responsable: raro }]) {
    const x = await inventar("Otro", 1, mas);
    assert.equal(await leerAnuncio(x.sobre, red), null, JSON.stringify(mas));
  }
});
