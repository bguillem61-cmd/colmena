// Números y plazos que se enseñan: nunca de más y sin perder precisión.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import { duracion, fraseDe, monedas, ponIdioma, tamano } from "../src/idioma.ts";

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
  assert.equal(duracion(7 * 1800), "3 h 30 min");
  assert.equal(duracion(365 * 86400), "365 días");
  assert.equal(duracion(365 * 1800), "8 días");
  assert.equal(tamano(2_620_370_912), "2,6 GB");
  assert.equal(tamano(31_000_000), "31 MB");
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
