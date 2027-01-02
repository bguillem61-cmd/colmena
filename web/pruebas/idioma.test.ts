// Números y plazos que se enseñan: nunca de más y sin perder precisión.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import { deAviso } from "../src/avisos.ts";
import { duracion, fraseDe, idiomaDe, monedas, pais, ponIdioma, tamano } from "../src/idioma.ts";
import { prohibidas } from "./palabras.mjs";

const e18 = 10n ** 18n;

test("monedas: exactas, recortadas hacia abajo y sin enseñar cero cuando hay algo", () => {
  ponIdioma("es");
  assert.equal(monedas(0n), "0");
  assert.equal(monedas(32n * 10n ** 17n), "3,2");
  assert.equal(monedas("3200000000000000000"), "3,2");
  assert.equal(monedas(19_990n * e18), "19.990");
  assert.equal(monedas(601448369230769230769200n), "601.448,36"); // recorta, no redondea hacia arriba
  assert.equal(monedas(1_000_000_000n * e18), "1.000.000.000");
  assert.equal(monedas(123456789n * e18 + 10n ** 16n * 5n), "123.456.789,05");
  assert.equal(monedas(1n), "<0,01");
  assert.equal(monedas(e18 - 1n), "0,99");
  ponIdioma("en");
  assert.equal(monedas(601448369230769230769200n), "601,448.36");
  assert.equal(monedas(1n), "<0.01");
  ponIdioma("es");
});

test("plazos y tamaños", () => {
  assert.equal(duracion(0), "0 segundos");
  assert.equal(duracion(1), "1 segundo");
  assert.equal(duracion(21), "21 segundos");
  assert.equal(duracion(600), "10 minutos");
  assert.equal(duracion(7 * 1800), "3\u00a0h\u00a030\u00a0min"); // no se parte entre el número y su unidad
  assert.equal(duracion(365 * 86400), "365 días");
  assert.equal(duracion(365 * 1800), "8 días");
  assert.equal(tamano(2_620_370_912), "2,6 GB");
  assert.equal(tamano(31_000_000), "31 MB");
});

test("los países salen con su nombre, también los de fuera de la Unión; uno que no existe, tal cual", () => {
  const ver = (...l: string[]) => l.map(pais);
  const dichos = ["MX", "GB", "US", "JP", "SG", "CH", "CO", "UA", "es"];
  ponIdioma("es");
  assert.deepEqual(ver(...dichos), ["México", "Reino Unido", "Estados Unidos", "Japón", "Singapur", "Suiza", "Colombia", "Ucrania", "España"]);
  assert.deepEqual(ver("XQ", "", "otro", "<b>"), ["XQ", "", "otro", "<b>"]);
  assert.equal(pais(["ES"] as unknown as string), "", "una lista no es un país");
  ponIdioma("en");
  assert.deepEqual(ver(...dichos), ["Mexico", "the United Kingdom", "the United States", "Japan", "Singapore", "Switzerland", "Colombia", "Ukraine", "Spain"]);
  // En un navegador que no los sepa quedan los escritos.
  const suyo = Intl.DisplayNames;
  (Intl as any).DisplayNames = undefined;
  assert.deepEqual(ver("FR", "MX"), ["France", "MX"]);
  (Intl as any).DisplayNames = suyo;
  ponIdioma("es");
});

test("la primera vez, el idioma del aparato: español también para quien lee catalán, gallego o euskera; los demás, inglés", () => {
  for (const [prefiere, sale] of [[["es-ES"], "es"], [["es-MX", "en"], "es"], [["ca"], "es"], [["gl-ES"], "es"], [["eu"], "es"], [["en-GB", "es"], "en"], [["fr-FR"], "en"], [["fr", "es", "en"], "es"], [["de", "en", "es"], "en"], [["est"], "en"], [[], "en"]] as const) {
    assert.equal(idiomaDe(prefiere), sale, prefiere.join());
  }
});

test("todo lo que avisa el programa se dice en inglés, con sus datos; lo que no se conozca sale como venga", () => {
  const go = readFileSync(new URL("../../interno/app/rutas.go", import.meta.url), "utf8");
  const codigos = [...go.matchAll(/Aviso\{"(\w+)", (?:fmt\.Sprintf\()?"?([^"]*)/g)].map((x) => [x[1]!, x[2]!]);
  assert.ok(codigos.length >= 7, String(codigos));
  const lleno: Record<string, string> = {
    poca_memoria: "Este ordenador tiene 5,8 GB de memoria.", version_antigua: "versiones anteriores a la 1.4.2. Tú decides", nodo: "El reloj de este ordenador va 3 minutos atrasado.",
    cartera_cambiada: "antes era 0xabcdef…123456 y ahora es 0x000111…654321. ¿No has sido tú?",
  };
  ponIdioma("en");
  for (const [codigo, texto] of codigos) {
    const dicho = deAviso({ codigo: codigo!, texto: lleno[codigo!] ?? texto! });
    assert.doesNotMatch(dicho, /[ñ¿áéíóú]|\b(?:de|que|ordenador|memoria|cartera)\b/, `${codigo}: ${dicho}`);
    assert.deepEqual(prohibidas(dicho, "en"), []);
    for (const dato of (lleno[codigo!] ?? "").match(/\d+\.\d+\.\d+|0x\w+…\w+|5,8/g) ?? []) assert.ok(dicho.includes(dato.replace(",", ".")), `${codigo}: falta ${dato}`);
  }
  assert.match(deAviso({ codigo: "nodo", texto: "En los últimos turnos no ha dado tiempo a terminar ninguna tarea." }), /no time to finish/);
  assert.equal(deAviso({ codigo: "constructor", texto: "Uno nuevo." }), "Uno nuevo.");
  ponIdioma("es");
  assert.equal(deAviso({ codigo: "cartera", texto: "No puedo abrir tu cartera: no está." }), "No puedo abrir tu cartera: no está.");
});

test("un código que llega de fuera solo enseña una frase de la lista", () => {
  assert.equal(fraseDe({ llena: "Hay cola." }, "llena"), "Hay cola.");
  for (const x of ["Llama al 806", "toString", "constructor", "__proto__", 3, null, undefined]) assert.equal(fraseDe({ llena: "Hay cola." }, x), "");
});

test("el nombre del modelo que enseña Empresas es el que entiende el puente (nombreCorto en cmd/red/puente.go)", async () => {
  const { nombreCorto } = await import("../src/paginas/textos.ts");
  for (const [n, corto] of [["gemma-4-e2b", "gemma-4-e2b-it"], ["prueba-qwen3-0.6b", "qwen3-0.6b"]] as const) {
    const m = JSON.parse(readFileSync(new URL(`../../cmd/red/manifiestos/${n}.json`, import.meta.url), "utf8"));
    assert.equal(nombreCorto(m.modelo.nombre), corto);
  }
  assert.equal(nombreCorto(" ¡Modelo  nº 1.5 — B! (nota)"), "modelo-n-1.5-b");
});
