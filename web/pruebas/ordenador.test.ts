// «Mi ordenador»: qué se dice y qué se puede pulsar en cada momento. El contrato es API_LOCAL.md.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import { fileURLToPath } from "node:url";
import { ponIdioma } from "../src/idioma.ts";
import type { AjustesLocal, EstadoLocal } from "../src/local.ts";
import { type Vista, vista } from "../src/paginas/ordenador.ts";
import { trozos } from "../src/doce.ts";
import { en } from "../src/textos/en.ts";
import { es } from "../src/textos/es.ts";

const red = { perfil: "ensayo-publico", aviso: "", conectado: false, puerta: null, turno: null };
const ajustes = (x: Partial<AjustesLocal> = {}): AjustesLocal => ({
  arranque: false, solo_enchufado: true, pausa_en_uso: true, minutos_libre: 3, despierto: true, huecos: 1, huecos_max: 1, aviso_aceptado: "2026-12-29", no_disponibles: [], ...x,
});
const texto = (v: Vista) => [v.titular, v.detalle, ...v.texto].filter(Boolean).join(" ");
const contrato = readFileSync(fileURLToPath(new URL("../API_LOCAL.md", import.meta.url)), "utf8");
const tabla = [...contrato.matchAll(/^\| `(\w+)` \| (`\w+`) \| ([^|]*) \| ([^|]*)\|$/gm)].map((x) => ({ fase: x[1]!, motivo: x[2]!.replaceAll("`", ""), ahora: x[3]!.trim(), despues: x[4]!.trim() }))
  .filter((x) => x.fase !== "fase"); // la cabecera

test("la tabla del contrato y los textos dicen lo mismo", () => {
  assert.ok(tabla.length >= 20, `solo leo ${tabla.length} filas`);
  assert.deepEqual(tabla.map((x) => (x.motivo === "null" ? "parado" : x.motivo)).sort(), Object.keys(es.mio.frases).sort());
  for (const { fase, motivo, ahora, despues } of tabla) {
    assert.ok(es.mio.fases[fase], fase);
    if (motivo === "null") assert.equal(ahora, es.mio.frases.parado);
    else assert.deepEqual([ahora, despues], [es.mio.frases[motivo], es.mio.despues[motivo] ?? ""], motivo);
  }
  assert.deepEqual(Object.keys(en.mio.frases), Object.keys(es.mio.frases));
  assert.deepEqual(Object.keys(en.mio.despues), Object.keys(es.mio.despues));
});

test("donde no cabe la IA de la red se dice antes de aceptar nada, y no se invita a empezar", () => {
  const porque = "este ordenador tiene 16,9 GB de memoria y el modelo necesita un equipo con al menos 26,1 GB";
  for (const idioma of ["es", "en"] as const) {
    ponIdioma(idioma);
    const m = (idioma === "es" ? es : en).mio;
    for (const a of [null, ajustes({ aviso_aceptado: null }), ajustes()]) {
      const e: EstadoLocal = { funciones: ["ajustes", "recuperar", "trabajar"], fase: "parado", motivo: null, detalle: null, encendido: false, red: { ...red, no_cabe: porque }, avisos: [] };
      const v = vista(e, a);
      assert.deepEqual([v.titular, v.boton, v.otro], [m.noCabe, "preguntar", null]);
      assert.equal(v.detalle, idioma === "es" ? `Este${porque.slice(4)}.` : "", "lo que escribe el programa está en español");
      assert.ok(!texto(v).includes(m.primera.titular));
      // Si cabe, todo como siempre.
      assert.equal(vista({ ...e, red }, a).boton, "empezar");
    }
  }
  ponIdioma("es");
});

test("solo se habla de «Empezar» si está el botón, y de que no hay red si no la hay", () => {
  for (const idioma of ["es", "en"] as const) {
    ponIdioma(idioma);
    const boton = idioma === "es" ? /Empezar/ : /“Start”/;
    const sinRed = (idioma === "es" ? es : en).mio.sinRed;
    for (const trabajar of [true, false]) for (const conRed of [true, false]) for (const encendido of [true, false]) for (const rota of [true, false]) {
      for (const a of [null, ajustes(), ajustes({ aviso_aceptado: null })]) for (const { fase, motivo } of [...tabla, { fase: "error", motivo: "raro" }]) {
        const e: EstadoLocal = {
          funciones: ["ajustes", "recuperar", ...(trabajar ? ["trabajar"] : [])], fase, motivo: motivo === "null" ? null : motivo, detalle: null, encendido,
          red: conRed ? red : null, avisos: rota ? [{ codigo: "cartera", texto: "No puedo abrir tu cartera." }] : [],
        };
        const v = vista(e, a);
        const caso = JSON.stringify({ idioma, trabajar, conRed, encendido, rota, fase, motivo, v });
        assert.ok(v.titular, caso);
        if (boton.test(texto(v))) assert.equal(v.boton, "empezar", caso);
        if (v.titular === sinRed) assert.equal(conRed, false, caso);
        assert.ok(trabajar || ![v.boton, v.otro].some((b) => b && ["empezar", "parar", "otraVez", "seguirYa"].includes(b)), caso);
        assert.notEqual(v.boton ?? "ninguno", v.otro ?? "nada", caso);
        if (trabajar && encendido && fase !== "parado") assert.ok([v.boton, v.otro].includes("parar"), `no se puede parar: ${caso}`);
      }
    }
  }
  ponIdioma("es");
  // Sin saber si hay red (un programa más antiguo no lo dice), no se afirma que no la haya.
  assert.notEqual(vista({ funciones: [], fase: "parado" }, null).titular, es.mio.sinRed);
});

test("cuándo trabaja sale de los ajustes, y la misma razón no se dice dos veces", () => {
  const parado: EstadoLocal = { funciones: ["trabajar"], fase: "parado", motivo: null, red };
  for (const [uso, luz, dice] of [[true, true, /^Trabajo cuando no usas el ordenador y está enchufado\./], [true, false, /^Trabajo cuando no usas el ordenador\./], [false, true, /siempre que esté enchufado/], [false, false, /también con batería/]] as const) {
    assert.match(vista(parado, ajustes({ pausa_en_uso: uso, solo_enchufado: luz })).texto[0]!, dice);
  }
  const mal = (motivo: string, detalle: string, x: Partial<EstadoLocal> = {}) => vista({ funciones: ["trabajar", "actualizar"], encendido: true, fase: "error", motivo, detalle, red, ...x }, ajustes());
  assert.equal(texto(mal("motor", "La IA no arranca en este ordenador: falta una pieza.")), "La IA no arranca en este ordenador. Falta una pieza. Lo vuelvo a intentar solo.");
  assert.equal(texto(mal("descarga", "No puedo bajar la IA. Lo vuelvo a intentar solo; mira si hay conexión a internet.")), "No puedo bajar la IA. Lo vuelvo a intentar solo; mira si hay conexión a internet.");
  assert.equal(texto(mal("version", "Esta versión es antigua y la red ya no la admite.")), "Hay que actualizar el programa. Esta versión es antigua y la red ya no la admite.");
  assert.equal(texto(mal("turno", "Espero el próximo turno.", { fase: "espera", sigue_en_s: 120 })), "Espero el próximo turno. Sigo en 2 minutos.");
  // Actualizar es el botón grande solo si esta copia sabe hacerlo y hay qué instalar.
  const actualizacion = { version: "0.2.0", bytes: 1, notas: "", estado: "disponible" };
  assert.equal(mal("version", "").boton, "parar");
  assert.deepEqual([mal("version", "", { actualizacion }).boton, mal("version", "", { actualizacion }).otro], ["actualizar", "parar"]);
  assert.equal(mal("version", "", { actualizacion, funciones: ["trabajar"] }).boton, "parar");
});

test("unas palabras pegadas se entienden en columna, con números y con mayúsculas", () => {
  assert.deepEqual(trozos("1. Casa\n2) mesa,  3 río\t"), ["casa", "mesa", "río"]);
  assert.deepEqual(trozos("  "), []);
});
