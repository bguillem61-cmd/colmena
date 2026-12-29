import assert from "node:assert/strict";
import { test } from "node:test";
import { buscarDatos, esDni, esIban, esSeguridadSocial, esTarjeta, quitarDatos } from "../src/filtro.ts";

const tipos = (t: string) => buscarDatos(t).map((h) => h.tipo);
const textos = (t: string) => buscarDatos(t).map((h) => h.texto);

test("cifras de control", () => {
  assert.ok(esDni("12345678Z") && esDni("12.345.678-z") && esDni("X1234567L") && esDni("Y1234567X") && esDni("Z1234567R"));
  assert.ok(!esDni("12345678A") && !esDni("X1234567A") && !esDni("1234567Z"));
  assert.ok(esIban("ES91 2100 0418 4502 0005 1332") && esIban("DE89370400440532013000") && esIban("FR1420041010050500013M02606"));
  assert.ok(!esIban("ES91 2100 0418 4502 0005 1333") && !esIban("ES9121000418450200051"));
  assert.ok(esTarjeta("4111 1111 1111 1111") && esTarjeta("5500-0000-0000-0004") && esTarjeta("340000000000009"));
  assert.ok(!esTarjeta("4111 1111 1111 1112") && !esTarjeta("0000 0000 0000 0000"));
  assert.ok(esSeguridadSocial("28 12345678 40"));
  assert.ok(!esSeguridadSocial("28 12345678 41"));
});

test("encuentra datos dentro de frases", () => {
  const casos: [string, string[]][] = [
    ["Soy Ana, mi DNI es 12345678Z, gracias", ["dni"]],
    ["mi nie X1234567L.", ["dni"]],
    ["dni: 12.345.678-Z", ["dni"]],
    ["Págame en ES91 2100 0418 4502 0005 1332 hoy", ["iban"]],
    ["iban es9121000418450200051332", ["iban"]],
    ["Llámame al 612 34 56 78 mañana", ["telefono"]],
    ["Llámame al 612345678", ["telefono"]],
    ["tel. +34 612-345-678", ["telefono"]],
    ["Tel:912.345.678", ["telefono"]],
    ["(+34) 612 345 678", ["telefono"]],
    ["0034612345678", ["telefono"]],
    ["mi número es +44 20 7946 0958", ["telefono"]],
    ["escribe a ana.perez+casa@correo.example.com, por favor", ["correo"]],
    ["josé@peña.es", ["correo"]],
    ["mi tarjeta 4111 1111 1111 1111 caduca en 12/29", ["tarjeta"]],
    ["4111111111111111", ["tarjeta"]],
    ["afiliación 28/12345678/40", ["seguridad_social"]],
    ["mi contraseña es Gato1234!", ["contrasena"]],
    ["612345678 y ana@example.com y 12345678Z", ["telefono", "correo", "dni"]],
    ["612\u00a0345\u00a0678", ["telefono"]],
    ["Tengo 2 hijos y el 612 345 678", ["telefono"]],
    ["el 34 612 34 56 78 es mío", ["telefono"]],
    ["llama (612) 345 678", ["telefono"]],
    ["fax +34-912-345-678.", ["telefono"]],
    ["ES91-2100-0418-4502-0005-1332", ["iban"]],
    ["4111-1111-1111-1111 y 612 345 678", ["tarjeta", "telefono"]],
  ];
  for (const [t, esperado] of casos) assert.deepEqual(tipos(t), esperado, t);
});

test("no molesta con números corrientes", () => {
  for (const t of [
    "¿Cuánto es 123456 por 789?",
    "En 1492 y en 1978 pasaron cosas",
    "La población es de 47.450.795 personas",
    "El 12345678A no es un DNI bueno",
    "pi es 3,14159265358979",
    "Suma 100 200 300 400",
    "Del 01/02/2026 al 03/04/2026",
    "la contraseña es importante para todos",
    "ISBN 978-84-376-0494-7",
    "Explícame el artículo 18.4 de la Constitución",
    "10 20 30 40 50 60 70 80 90",
    "Escribe @ana en el mensaje",
    "código 0000000000000000",
    "de 8:30 a 14:45, sala 3",
    "192.168.1.100",
    "ES el mejor de los 24 casos",
    "El universo tiene 13 800 000 000 años",
    "Hay 600 000 000 de hablantes",
    "Referencia 2026-612345678-A",
    "coordenadas 41.930290, 2.254350",
    "",
  ]) {
    assert.deepEqual(textos(t), [], t);
  }
});

test("quitar deja el resto igual", () => {
  const t = "Soy 12345678Z, llama al 612 34 56 78 o a ana@example.com.";
  const n = quitarDatos(t, buscarDatos(t), (x) => ({ dni: "DNI", telefono: "teléfono", correo: "correo" })[x as "dni"]);
  assert.equal(n, "Soy [DNI], llama al [teléfono] o a [correo].");
  assert.deepEqual(buscarDatos(n), []);
});

test("texto largo sin quedarse colgado", () => {
  const largo = ("1 ".repeat(5000) + "a.".repeat(5000) + "6 1 2 3 ".repeat(3000)).slice(0, 40000);
  const t0 = performance.now();
  buscarDatos(largo);
  buscarDatos("a".repeat(40000) + "@");
  buscarDatos("9".repeat(40000));
  assert.ok(performance.now() - t0 < 1500, `tardó ${performance.now() - t0} ms`);
});
