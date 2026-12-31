// «Enseñar a la IA»: qué se dice y qué se puede pulsar en cada momento.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import { fileURLToPath } from "node:url";
import { ponIdioma } from "../src/idioma.ts";
import type { EnsenarLocal, EstadoLocal } from "../src/local.ts";
import { AVISO_ENSENAR, vistaEnsenar } from "../src/paginas/ensenar.ts";
import { vista } from "../src/paginas/ordenador.ts";
import { en } from "../src/textos/en.ts";
import { es } from "../src/textos/es.ts";

const nada = { carreras: 0, dentro: 0, repasos: 0, fichas: 0 };
const con = (x: Partial<EnsenarLocal>, mas: Partial<EstadoLocal> = {}): EstadoLocal => ({
  funciones: ["trabajar", "ensenar"], sistema: "linux", fase: "parado", motivo: null, encendido: false, red: null, ...mas,
  ensenar: { puede: true, motivo: "Puede.", otra: "", con_memoria: false, encendido: false, pausado: false, aviso_aceptado: null, bajado: 0, fase: "parado", detalle: "", progreso: null, carrera: null, total: nada, error: "", ...x },
});
// Las fases que puede dar el programa: interno/ensenar/estado.go.
const FASES = [...readFileSync(fileURLToPath(new URL("../../interno/ensenar/estado.go", import.meta.url)), "utf8").matchAll(/^\t[A-Z]\w+ += "(\w+)"/gm)].map((x) => x[1]!);

test("cada fase del programa tiene su frase en los dos idiomas", () => {
  assert.ok(FASES.length >= 14, `solo leo ${FASES}`);
  assert.deepEqual([...FASES].sort(), Object.keys(es.mio.ensenar.fases).sort());
  assert.deepEqual(Object.keys(en.mio.ensenar.fases), Object.keys(es.mio.ensenar.fases));
  assert.deepEqual(Object.keys(en.mio.ensenar.despues), Object.keys(es.mio.ensenar.despues));
  assert.equal(es.mio.ensenar.antes.puntos.length, en.mio.ensenar.antes.puntos.length);
  assert.match(AVISO_ENSENAR, /^\d{4}-\d\d-\d\d$/);
});

test("mientras se enseña siempre se puede parar, y nunca se ofrece ayudar a la vez", () => {
  for (const idioma of ["es", "en"] as const) {
    ponIdioma(idioma);
    for (const fase of FASES) for (const pausado of [true, false]) for (const carrera of [null, { id: "a", paso: 3, aportes: 5, dentro: 4, repasos: 1, fichas: 9 }]) {
      const e = con({ encendido: true, pausado, fase, carrera, error: fase === "error" ? "Se ha roto." : "" });
      const v = vistaEnsenar(e)!;
      const caso = JSON.stringify({ idioma, fase, v });
      assert.ok(v.titular, caso);
      if (fase !== "parando") assert.ok(v.botones.includes("parar") && !v.botones.includes("empezar") && !v.botones.includes("borrar"), caso);
      else assert.deepEqual(v.botones, [], caso);
      assert.equal(v.botones.includes("seguir"), fase === "pausado", caso);
      assert.equal(vista(e, null).boton, null, "no se puede ayudar de otra forma mientras se enseña");
    }
  }
  ponIdioma("es");
});

test("donde no se puede, se dice por qué y qué otra cosa se puede hacer", () => {
  for (const sistema of ["windows", "mac"]) {
    const v = vistaEnsenar(con({ puede: false, motivo: "x", otra: "y" }, { sistema }))!;
    assert.equal(v.titular, "Enseñar todavía es solo para ordenadores con Linux y una tarjeta gráfica de NVIDIA.");
    assert.deepEqual(v.botones, []);
    assert.match(v.texto.join(" "), /examinando a la IA/);
  }
  const v = vistaEnsenar(con({ puede: false, motivo: "Tu tarjeta (RTX 3050) tiene 8 GB y hacen falta 12 o más." }))!;
  assert.deepEqual([v.titular, v.detalle, v.botones], ["Este ordenador no puede enseñar.", "Tu tarjeta (RTX 3050) tiene 8 GB y hacen falta 12 o más.", []]);
  // Si ya se bajó algo, se puede borrar aunque ahora no pueda.
  assert.deepEqual(vistaEnsenar(con({ puede: false, motivo: "x", bajado: 31e9 }))!.botones, ["borrar"]);
  assert.equal(vistaEnsenar({ ...con({}), ensenar: null }), null);
  assert.equal(vistaEnsenar({ ...con({}), funciones: ["trabajar"] }), null);
});

test("lo que se cuenta sale del registro público, y los fallos van en una frase", () => {
  assert.deepEqual(vistaEnsenar(con({}))!.cuenta, []);
  const v = vistaEnsenar(con({ encendido: true, fase: "escribiendo", carrera: { id: "a", paso: 3, aportes: 5, dentro: 4, repasos: 1, fichas: 9 }, total: { carreras: 2, dentro: 1204, repasos: 31, fichas: 5_400_000 } }))!;
  assert.deepEqual(v.cuenta, [["Aportes que ya cuentan", "1.204"], ["Entregados, por contar", "1"], ["Repasos a otros", "31"], ["Trozos de palabra aprendidos", "5.400.000"]]);
  assert.match(vistaEnsenar(con({ encendido: true, fase: "bajando", progreso: { hechos: 12e9, total: 26.7e9, quedan_s: 720 } }))!.texto.join(" "), /^12 GB de 26,7 GB\. Faltan unos 12 minutos\. Si se corta/);
  const dudosa = (no_paga?: string) => vistaEnsenar(con({ encendido: true, fase: "aprendiendo", carrera: { id: "a", paso: 3, aportes: 5, dentro: 4, repasos: 1, fichas: 9, no_paga } }))!.texto.join(" ");
  assert.match(dudosa("no la ha abierto ninguno de los nueve puestos"), /puede que no se den monedas/);
  assert.doesNotMatch(dudosa(), /puede que no se den monedas/);
  const mal = vistaEnsenar(con({ error: "El motor no ve tu tarjeta." }))!;
  assert.deepEqual([mal.mal, mal.detalle, mal.botones], [true, "El motor no ve tu tarjeta.", ["empezar"]]);
  assert.equal(vistaEnsenar(con({ encendido: true, fase: "esperando" }))!.titular, "Ahora no hay ningún entrenamiento en marcha.");
  const carrera = { id: "a", paso: 3, aportes: 0, dentro: 0, repasos: 0, fichas: 0 };
  assert.equal(vistaEnsenar(con({ encendido: true, fase: "esperando", detalle: "turno", carrera }))!.titular, "Espero mi turno para empezar.");
  assert.equal(vistaEnsenar(con({ encendido: true, fase: "esperando", carrera }))!.titular, "Espero a los demás para dar el paso.");
});
