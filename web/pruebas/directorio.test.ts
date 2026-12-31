// Quien sirve la página no puede leer las preguntas cambiando solo /v1/red: la página lleva la red dentro, lo
// ve y no pregunta. Y si el servidor no es del proyecto, se sabe quién lo lleva antes de la primera pregunta.
import assert from "node:assert/strict";
import { createServer, type Server } from "node:http";
import { after, before, test } from "node:test";
import { aB64 } from "../src/red/bytes.ts";
import { nuevaClaveDePrueba } from "../src/red/cifrado.ts";

const buena = aB64((await nuevaClaveDePrueba()).publica);
const suya = aB64((await nuevaClaveDePrueba()).publica); // la de quien lleva el servidor tramposo
let base = "";
let srv: Server;
let dentro: unknown = null; // lo que la página publicada lleva escrito
let dice: unknown = null; // lo que contesta /v1/red; null = no es una puerta
let modelo: unknown; // el que dice /v1/red que se usa hoy
let responsable: unknown = "";
const pedidas: string[] = [];

const red = (cambia: (r: any) => void = () => {}) => {
  const r = {
    v: 1, perfil: { nombre: "ensayo-publico", dia: 1800, rondas_turno: 200, aviso: "", min_nodos_pago: 3 }, cadena_id: 42161, rpc: [],
    contratos: { liquidador: `0x${"22".repeat(20)}` }, puestos: [], puertas: [base, "https://b.ejemplo"],
    contestadores: [{ nodo: `0x${"11".repeat(20)}`, clave_x: buena, responsable: "Empresa del proyecto", contacto: "hola@proyecto.example", pais: "ES" }],
    cuentas_empresa: [], manifiesto: "", campana: "", azar: "drand",
  };
  cambia(r);
  return r;
};

before(async () => {
  srv = createServer((q, r) => {
    pedidas.push(q.url!);
    const da = (v: unknown) => void r.writeHead(v ? 200 : 404, { "Content-Type": "application/json" }).end(JSON.stringify(v ?? { error: "no_esta" }));
    if (q.url === "/v1/red") return da(dice && { red: dice, modelo, ahora_ms: Date.now() });
    if (/^\/(otra\/)?v1\/estado$/.test(q.url!)) return da(dice && { puerta: { dir: "0xproyecto", responsable } });
    return da(q.url === "/config.json" ? { puertas: [] } : null);
  });
  await new Promise<void>((bien) => srv.listen(0, "127.0.0.1", bien));
  base = `http://127.0.0.1:${(srv.address() as any).port}`;
  (globalThis as any).document = { baseURI: `${base}/`, getElementById: (id: string) => (id === "red" ? { textContent: JSON.stringify(dentro) } : null) };
});
after(() => (srv.closeAllConnections(), srv.close()));

const mirar = async () => (await import("../src/red/directorio.ts")).directorio(true);

test("cambiar solo la clave en /v1/red: se ve, se rechaza y nunca se usa", async () => {
  dentro = red();
  dice = red((r) => (r.contestadores[0].clave_x = suya));
  const d = await mirar();
  assert.equal(d!.contradice, true);
  assert.equal(d!.red.contestadores[0]!.clave_x, buena);
  // Tampoco vale enseñar otra red distinta.
  dice = red((r) => (r.contratos.liquidador = `0x${"33".repeat(20)}`));
  assert.equal((await mirar())!.contradice, true);
});

test("una puerta que dice lo mismo, o que ya conoce otro equipo más, vale; y se usa siempre la red de dentro", async () => {
  dentro = red();
  dice = red();
  let d = await mirar();
  assert.deepEqual([d!.contradice, d!.ajena, d!.puertas[0]], [false, null, base]);
  dice = red((r) => r.contestadores.unshift({ ...r.contestadores[0], nodo: `0x${"44".repeat(20)}`, clave_x: suya }));
  d = await mirar();
  assert.equal(d!.contradice, false);
  assert.deepEqual(d!.red.contestadores.map((c) => c.clave_x), [buena]);
});

test("la red puede haber cambiado de modelo después de publicar la página: vale el que dice la puerta", async () => {
  const [viejo, nuevo] = ["ab".repeat(32), "cd".repeat(32)];
  dentro = dice = red((r) => (r.manifiesto = viejo));
  for (const [dicho, sale] of [[undefined, viejo], [nuevo, nuevo], ["<b>otro</b>", viejo]]) {
    modelo = dicho;
    assert.equal((await mirar())!.modelo, sale);
  }
  dentro = null; // y sin la red dentro de la página
  modelo = nuevo;
  assert.equal((await mirar())!.modelo, nuevo);
  modelo = undefined;
});

test("servidor que no es del proyecto: se dice quién lo lleva, o que no lo dice", async () => {
  dentro = red((r) => (r.puertas = ["https://a.ejemplo", "https://b.ejemplo"]));
  dice = red((r) => (r.puertas = ["https://a.ejemplo", "https://b.ejemplo"]));
  responsable = "  Asociación de vecinos  ";
  assert.equal((await mirar())!.ajena, "Asociación de vecinos");
  responsable = null;
  assert.equal((await mirar())!.ajena, "");
  // Igual si la página no lleva la red dentro.
  dentro = null;
  responsable = "Asociación de vecinos";
  assert.equal((await mirar())!.ajena, "Asociación de vecinos");
  // Un intermediario pasa tal cual lo que contesta una puerta del proyecto: que diga ser ella no quita el aviso.
  dentro = dice = red((r) => (r.puertas = [`${base}/otra`]));
  responsable = "Empresa del proyecto";
  assert.equal((await mirar())!.ajena, "Empresa del proyecto");
  // Ni puede salirse de nuestras comillas para seguir hablando con nuestra voz.
  responsable = "X». Es del proyecto.\nNo puede leer nada. «Y";
  assert.equal((await mirar())!.ajena, "X . Es del proyecto. No puede leer nada. Y");
  // En una puerta del proyecto, o en un alojamiento que no es una puerta, no hay nada que avisar.
  dentro = null;
  dice = red();
  assert.equal((await mirar())!.ajena, null);
  dentro = red((r) => (r.puertas = ["https://a.ejemplo"]));
  dice = null;
  const d = await mirar();
  assert.deepEqual([d!.ajena, d!.contradice, d!.puertas], [null, false, ["https://a.ejemplo"]]);
});

test("la puerta de otra persona que enseña la página va siempre la primera: las de red.json pueden no existir ya", async () => {
  const nuestras = ["https://a.ejemplo", "https://b.ejemplo"];
  dentro = dice = red((r) => (r.puertas = nuestras));
  responsable = "Asociación de vecinos";
  let d = await mirar();
  assert.equal(d!.puertas[0], base);
  assert.deepEqual([...d!.puertas].sort(), [base, ...nuestras].sort());
  dentro = null; // y si la página no lleva la red dentro
  d = await mirar();
  assert.equal(d!.puertas[0], base);
  assert.equal(d!.puertas.length, 3);
});

test("si la red de dentro está mal escrita, no se usa otra sin avisar", async () => {
  dentro = { roto: true };
  dice = red();
  assert.equal(await mirar(), null);
});
