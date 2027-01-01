// Por qué puerta se pregunta. La elige quien pregunta, fuera de las que lleva quien contesta: por una suya, él sabría qué se pregunta y también desde dónde. Si solo queda alguna suya, antes se pide permiso.
import assert from "node:assert/strict";
import { type ChildProcess, execFileSync, spawn } from "node:child_process";
import { mkdtempSync, rmSync } from "node:fs";
import { createServer, type Server } from "node:http";
import type { AddressInfo } from "node:net";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { after, before, test } from "node:test";
import { type Equipo, leerAnuncio, porDonde } from "../src/red/contestadores.ts";
import { NoContesta, preguntar, tiempos } from "../src/red/preguntar.ts";
import { type Contestador, leerRed, type Red } from "../src/red/tipos.ts";

let carpeta = "";
let go: ChildProcess;
let puertas: string[] = [];
let red: Red;
const abiertos: Server[] = [];

/** Una puerta de otra persona: apunta las preguntas que le llegan y hace con ellas lo que se le diga. */
async function vecina(hace: (cuerpo: any, donde: string) => { estado: number; dice: object } | null) {
  const llegan: any[] = [];
  const s = createServer((q, r) => {
    let b = "";
    q.on("data", (x) => (b += x)).on("end", () => {
      const cuerpo = b ? JSON.parse(b) : null;
      if (q.method === "POST" && q.url === "/v1/preguntas") llegan.push(cuerpo);
      const x = hace(cuerpo, `${q.method} ${q.url}`);
      if (!x) return void q.socket.destroy();
      r.writeHead(x.estado, { "Content-Type": "application/json" }).end(JSON.stringify(x.dice));
    });
  });
  await new Promise<void>((bien) => s.listen(0, "127.0.0.1", bien));
  abiertos.push(s);
  return { url: `http://127.0.0.1:${(s.address() as AddressInfo).port}`, llegan };
}

const leidas = async () => (await (await fetch(`${puertas[0]}/prueba/leidas`)).json()).leidas.length as number;

before(async () => {
  carpeta = mkdtempSync(join(tmpdir(), "web-entrada-"));
  const bin = join(carpeta, "ayudante");
  execFileSync("go", ["build", "-o", bin, "./ayudante"], { cwd: new URL(".", import.meta.url).pathname, stdio: "inherit" });
  go = spawn(bin, ["puerta", "127.0.0.1:0,127.0.0.1:0"], { stdio: ["ignore", "pipe", "inherit"] });
  puertas = await new Promise<string[]>((bien) => go.stdout!.once("data", (b: Buffer) => bien(String(b).trim().split(" ").slice(3))));
  red = leerRed((await (await fetch(`${puertas[0]}/v1/red`)).json()).red);
  Object.assign(tiempos, { enviar: 1500, silencio: 700, sinTrozo: 1500, reencuentro: 3000, respiro: 20, cola: 5000 });
});
after(() => {
  go?.kill();
  for (const s of abiertos) s.close();
  if (carpeta) rmSync(carpeta, { recursive: true, force: true });
});

const caja = new Map<string, string>();
const conCaja = async (f: () => void | Promise<void>) => {
  (globalThis as any).localStorage = { getItem: (k: string) => caja.get(k) ?? null, setItem: (k: string, v: string) => void caja.set(k, v) };
  try {
    await f();
  } finally {
    caja.clear();
    delete (globalThis as any).localStorage;
  }
};

const equipo = (x: Partial<Equipo> = {}): Equipo => ({ ...red.contestadores[0]!, puertas: [], suyas: [], enLinea: true, ...x });
const P = [1, 2, 3, 4].map((n) => `https://p${n}.ejemplo${n}.org`);

test("se entra por una que no es suya; antes, la que enseña la página y la que sirvió la última vez", () => conCaja(() => {
  assert.deepEqual(porDonde(equipo({ suyas: [P[1]!] }), { puertas: P }, ""), { ajenas: [P[0], P[2], P[3]], suyas: [P[1]] });
  assert.deepEqual(porDonde(equipo({ suyas: ["https://otro-nombre.ejemplo2.org"] }), { puertas: P }, "").ajenas, [P[0], P[2], P[3]], "con otro nombre sigue siendo su servidor");
  caja.set("rv1.entrada", JSON.stringify(P[3]));
  assert.deepEqual(porDonde(equipo(), { puertas: P }, P[2]!).ajenas, [P[2], P[3], P[0], P[1]]);
  assert.deepEqual(porDonde(equipo({ suyas: [P[2]!, P[3]!] }), { puertas: P }, P[2]!).ajenas, [P[0], P[1]], "ni la de la página, si es suya");
  assert.deepEqual(porDonde(equipo({ suyas: P }), { puertas: P }, "").ajenas, []);
}));

test("quien contesta no elige la entrada: ni diciendo en cuáles espera, ni nombrando otras", () => conCaja(() => {
  assert.deepEqual(porDonde(equipo({ puertas: P.slice(0, 3) }), { puertas: P }, "").ajenas, P, "si se evitaran, todos entrarían por la cuarta");
  const nueva = "https://nadie.la-conoce.org";
  caja.set("rv1.soloDeEquipos", JSON.stringify([nueva]));
  assert.deepEqual(porDonde(equipo({ puertas: [P[0]!, nueva] }), { puertas: [...P, nueva] }, ""), { ajenas: P, suyas: [nueva] });
  assert.deepEqual(porDonde(equipo({ entradas: [P[1]!], suyas: [P[0]!] }), { puertas: P }, ""), { ajenas: [P[1]], suyas: [P[0]] }, "dentro del programa, lo que diga él");
}));

test("si las de otra gente no contestan, no se usa la suya sin permiso", async () => {
  const caida = await vecina(() => null);
  const vieja = await vecina(() => ({ estado: 503, dice: { error: "sin_equipos" } })); // un programa anterior, que no lleva preguntas a otra
  const pet = { mensajes: [{ rol: "usuario" as const, texto: "hola" }], max_fichas: 100, t_mil: 1000 };
  const por = () => ({ ajenas: [caida.url, vieja.url], suyas: [puertas[0]!] });
  const hacer = (dice: boolean) => {
    const pedidos: { quien: string; leidas: number }[] = [];
    let texto = "";
    return {
      pedidos,
      va: async () => ({
        r: await preguntar(pet, red.contestadores.slice(0, 1), por, {
          texto: (t) => (texto = t), estado: () => {},
          porLaSuya: async (e: Contestador) => (pedidos.push({ quien: e.responsable, leidas: await leidas() }), dice),
        }, new AbortController().signal), texto,
      }),
    };
  };
  const antes = await leidas();
  const no = hacer(false);
  await assert.rejects(no.va(), (e: any) => e instanceof NoContesta && e.motivo === "solo_suyas");
  assert.equal(no.pedidos.length, 1);
  assert.equal(await leidas(), antes, "sin permiso no llega nada a la suya");
  const si = hacer(true);
  const { r, texto } = await si.va();
  assert.deepEqual([r.puerta, texto.length > 20, si.pedidos[0]!.leidas], [puertas[0], true, antes], "el permiso se pide antes de mandarla");
  assert.ok(caida.llegan.length > 0 && vieja.llegan.length > 0);
});

test("a la puerta que no conoce a quien contesta se le enseña su anuncio", async () => {
  await fetch(`${puertas[0]}/prueba/anuncia`, { method: "POST", body: JSON.stringify({ Quien: "ana" }) });
  const dice = await (await fetch(`${puertas[0]}/v1/contestadores`)).json();
  const sobre = dice.contestadores.find((x: any) => x.sobre).sobre;
  let sabe = false;
  const nueva = await vecina((c, donde) => {
    if (donde === "POST /v1/contestadores") sabe = JSON.stringify(c.sobre) === JSON.stringify(sobre);
    return donde === "POST /v1/preguntas" && !sabe ? { estado: 404, dice: { error: "equipo_desconocido" } } : { estado: donde === "POST /v1/contestadores" ? 200 : 503, dice: { error: "sin_equipos" } };
  });
  const a = (await leerAnuncio(sobre, red))!;
  await assert.rejects(preguntar({ mensajes: [{ rol: "usuario", texto: "hola" }], max_fichas: 10, t_mil: 1000 }, [a], () => ({ ajenas: [nueva.url], suyas: [] }), { texto: () => {}, estado: () => {} }, new AbortController().signal), NoContesta);
  assert.ok(sabe);
  assert.equal(nueva.llegan[0].id, nueva.llegan[1].id, "la misma pregunta, otra vez");
});
