// En qué estado está la moneda y cuándo llegan las primeras: las mismas cuentas que hace el contrato (spec/CONTRATOS.md).
import assert from "node:assert/strict";
import { createServer } from "node:http";
import { test } from "node:test";
import { avance, esPrueba, type Estado, gasto, leerSituacion, pagoDe, proxima, semanaDe, situacion } from "../src/moneda.ts";
import { leerRed } from "../src/red/tipos.ts";

const DIA = 86_400;
const EMPIEZA = 1_800_000_000;
const TOPE = EMPIEZA + 365 * DIA;
const dir = (n: number) => `0x${n.toString(16).padStart(40, "0")}`;
const hacer = (contratos: object = {}, perfil: object = {}, mas: object = {}) => leerRed({
  perfil: { nombre: "definitivo", dia: DIA, rondas_turno: 200, ...perfil }, cadena_id: 31337, rpc: [],
  contratos: { moneda: dir(1), liquidador: dir(2), genesis: EMPIEZA, fin: 0, apertura_maxima: TOPE, ...contratos }, ...mas,
});
const red = hacer();

test("los estados de la moneda, al segundo", () => {
  const dia = (n: number) => EMPIEZA + n * DIA;
  const casos: [string, ReturnType<typeof situacion>, Estado, number][] = [
    ["sin red", situacion(null, null), "sin_crear", 0],
    ["sin contratos", situacion(hacer({ moneda: "" }), null), "sin_crear", 0],
    ["nace cerrada", situacion(red, TOPE, dia(0)), "cerrada", TOPE],
    ["un segundo antes de abrirse sola", situacion(red, TOPE, TOPE - 1), "cerrada", TOPE],
    ["se abre sola", situacion(red, TOPE, TOPE), "abierta", TOPE],
    ["adelantada", situacion(red, dia(107), dia(100)), "anunciada", dia(107)],
    ["un segundo antes de la fecha adelantada", situacion(red, dia(107), dia(107) - 1), "anunciada", dia(107)],
    ["abierta por la empresa", situacion(red, dia(107), dia(107)), "abierta", dia(107)],
    // Sin leer la cadena solo se dice lo seguro: la fecha nunca pasa de la de red.json.
    ["no se puede leer", situacion(red, null, dia(100)), "sin_leer", TOPE],
    ["no se puede leer, pero ya ha pasado el año", situacion(red, null, TOPE), "abierta", TOPE],
    ["quien contesta dice una fecha imposible", situacion(red, TOPE + 1, dia(100)), "sin_leer", TOPE],
    ["y otra que ni es una fecha", situacion(red, 2 ** 255, dia(100)), "sin_leer", TOPE],
    ["una de prueba que caduca no se abre nunca", situacion(hacer({ fin: dia(180), apertura_maxima: 0 }), 0, dia(100)), "caduca", dia(180)],
    ["una simulación nace abierta", situacion(hacer({ apertura_maxima: 0 }, { nombre: "local" }), 0, dia(1)), "abierta", 0],
  ];
  for (const [que, s, estado, fecha] of casos) assert.deepEqual(s, { estado, fecha }, que);
});

test("solo la red definitiva sin fecha de fin deja de avisar de que es una prueba", () => {
  assert.equal(esPrueba(red), false);
  for (const nombre of ["local", "ensayo-cerrado", "ensayo-publico", "", "otra"]) assert.equal(esPrueba(hacer({}, { nombre })), true, nombre);
  assert.equal(esPrueba(hacer({ fin: 1 })), true);
});

test("las primeras monedas, 40 días después de empezar; las demás, cada semana", () => {
  const dia = (n: number) => EMPIEZA + n * DIA;
  assert.deepEqual([pagoDe(red, 0), pagoDe(red, 1)], [dia(40), dia(47)]);
  assert.deepEqual([semanaDe(red, dia(-3)), semanaDe(red, dia(0)), semanaDe(red, dia(7) - 1), semanaDe(red, dia(7))], [0, 0, 0, 1]);
  // Con la cadena leída, la siguiente a la última pagada. Sin ella, la primera que aún no ha podido pagarse.
  assert.deepEqual([proxima(red, null, dia(60)), proxima(red, 4, dia(60))], [0, 5]);
  assert.deepEqual([12, 40, 40.1, 47, 48].map((d) => proxima(red, undefined, dia(d))), [0, 0, 1, 1, 2]);
  // Los tres plazos se llenan uno detrás de otro.
  assert.deepEqual([-1, 3.5, 7, 22, 38.5, 90].map((d) => avance(red, 0, dia(d))), [[0, 0, 0], [0.5, 0, 0], [1, 0, 0], [1, 0.5, 0], [1, 1, 0.5], [1, 1, 1]]);
  // En una prueba, lo mismo con días más cortos.
  assert.equal(pagoDe(hacer({}, { nombre: "ensayo-cerrado", dia: 12 }), 0), EMPIEZA + 480);
});

test("lo que se destruye depende de cómo esté la moneda al acabar la semana, como en el contrato", () => {
  const dia = (n: number) => EMPIEZA + n * DIA;
  const el = (d: number, apertura: number | null, r = red) => gasto(r, situacion(r, apertura, dia(d)), dia(d));
  assert.equal(el(10, TOPE), "todo");
  // Anunciada el día 100 para el 107: la semana 14 (días 98 a 105) acaba cerrada; la 15 acaba el 112, ya abierta.
  assert.deepEqual([el(104.9, dia(107)), el(105, dia(107)), el(107, dia(107))], ["todo", "parte", "parte"]);
  // Justo en la fecha cuenta como abierta.
  assert.equal(el(100, dia(105)), "parte");
  assert.equal(el(100, null), "no_se");
  assert.equal(el(1, 0, hacer({ fin: dia(180), apertura_maxima: 0 })), "todo");
});

test("la fecha se lee del contrato y se guarda un rato; si no se puede leer, se dice", async () => {
  let pedidas = 0;
  let responde = true;
  const hoy = Math.floor(Date.now() / 1000);
  const tope = hoy + 365 * DIA;
  const palabra = (n: number) => n.toString(16).padStart(64, "0");
  const srv = createServer(async (q, r) => {
    let c = "";
    for await (const x of q) c += x;
    pedidas++;
    if (!responde) return void r.writeHead(503).end();
    const dice: Record<string, string> = { "0xce184b21": `0x${palabra(tope - 1000)}`, "0xd8fb9c8c": `0x${palabra(1)}${palabra(6)}` };
    r.setHeader("Content-Type", "application/json");
    r.end(JSON.stringify(JSON.parse(c).map((x: any) => ({ id: x.id, result: x.method === "eth_chainId" ? "0x7a69" : dice[x.params[0].data] }))));
  });
  await new Promise<void>((bien) => srv.listen(0, "127.0.0.1", bien));
  const rpc = [`http://127.0.0.1:${(srv.address() as { port: number }).port}`];
  try {
    const mia = hacer({ genesis: hoy, apertura_maxima: tope }, {}, { rpc });
    // Tres partes de la página a la vez: una sola pregunta.
    const l = await Promise.all([leerSituacion(mia), leerSituacion(mia), leerSituacion(mia)]);
    assert.deepEqual(l, Array(3).fill({ estado: "anunciada", fecha: tope - 1000, ultima: 6 }));
    assert.equal(pedidas, 1);
    responde = false;
    assert.deepEqual(await leerSituacion(hacer({ moneda: dir(7), genesis: hoy, apertura_maxima: tope }, {}, { rpc })), { estado: "sin_leer", fecha: tope, ultima: undefined });
    assert.deepEqual(await leerSituacion(null), { estado: "sin_crear", fecha: 0 });
  } finally {
    srv.closeAllConnections();
    srv.close();
  }
});
