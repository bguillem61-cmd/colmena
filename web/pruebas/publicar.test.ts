// La construcción que se publica se niega si a los textos legales les falta algo o si no hay red. Y lo que la
// página afirma de las firmas sale de herramientas/versiones.json, no de una frase escrita a mano.
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { cpSync, existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, symlinkSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { after, before, test } from "node:test";
import { fileURLToPath } from "node:url";
import { huecos } from "../src/textos/legal.ts";

const web = fileURLToPath(new URL("..", import.meta.url));
let copia = ""; // una copia del proyecto, para poder rellenar los huecos sin tocar nada
const red = {
  v: 1, perfil: { nombre: "definitivo", dia: 86400, rondas_turno: 200, aviso: "", min_nodos_pago: 3 }, cadena_id: 42161, rpc: ["https://rpc.ejemplo"],
  contratos: { liquidador: `0x${"22".repeat(20)}` }, puestos: [], puertas: ["https://a.ejemplo", "https://b.ejemplo"],
  contestadores: [{ nodo: `0x${"11".repeat(20)}`, clave_x: "A".repeat(43), responsable: "Empresa </script> de prueba", contacto: "hola@a.ejemplo", pais: "ES" }],
};

before(() => {
  copia = mkdtempSync(join(tmpdir(), "web-publicar-"));
  for (const x of ["spec/nombres.json", "spec/requisitos.json", "spec/manifiestos", "herramientas/versiones.json", "despliegue/servidores.json"]) cpSync(join(web, "..", x), join(copia, x), { recursive: true });
  for (const x of ["src", "publico", "construir.mjs", "fijar-red.mjs", "descargas.json", "package.json", "tsconfig.json"]) cpSync(join(web, x), join(copia, "web", x), { recursive: true });
  symlinkSync(join(web, "node_modules"), join(copia, "web/node_modules"));
  mkdirSync(join(copia, "cmd/red"), { recursive: true });
});
after(() => rmSync(copia, { recursive: true, force: true }));

const pon = (ruta: string, v: unknown) => writeFileSync(join(copia, ruta), typeof v === "string" ? v : JSON.stringify(v));
const lee = (ruta: string) => readFileSync(join(copia, "web/dist", ruta), "utf8");
const orden = (...a: string[]) => {
  const r = spawnSync("node", a, { cwd: join(copia, "web"), encoding: "utf8" });
  return { bien: r.status === 0, dice: r.stdout + r.stderr };
};
const construir = (...a: string[]) => orden("construir.mjs", ...a);
const rellenar = () => pon("web/src/textos/legal.ts", readFileSync(join(copia, "web/src/textos/legal.ts"), "utf8").replace(/\[[A-ZÁÉÍÓÚÑ ,-]+\]/g, "relleno"));

test("con huecos legales o sin red no se publica, y dist no se toca", () => {
  pon("cmd/red/red.json", { sin_red: true });
  const r = construir("--publicar");
  assert.equal(r.bien, false);
  for (const x of [...huecos(), "todavía no hay red"]) assert.ok(r.dice.includes(x), `no avisa de ${x}`);
  assert.equal(existsSync(join(copia, "web/dist")), false);
  assert.equal(construir("--publicarr").bien, false, "una opción mal escrita no puede acabar en una página sin red");
  // La otra forma, la que usa GitHub: tampoco sale con huecos, haya red o no.
  for (const x of [{ sin_red: true }, red]) {
    pon("cmd/red/red.json", x);
    const f = orden("fijar-red.mjs", "../cmd/red/red.json");
    assert.ok(!f.bien && f.dice.includes("[EMPRESA]"), f.dice);
  }
});

test("cada cosa que le falta a la red impide publicar", () => {
  rellenar();
  for (const [cambio, frase] of [
    [{ perfil: { ...red.perfil, nombre: "local" } }, /simulación/],
    [{ perfil: { ...red.perfil, nombre: "ensayo-cerrado" } }, /prueba cerrada/],
    [{ cuentas_admitidas: [`0x${"11".repeat(20)}`] }, /solo admite/],
    [{ puertas: [] }, /https/],
    [{ puertas: ["https://a.ejemplo", "http://b.ejemplo"] }, /https/],
    [{ contestadores: [{ ...red.contestadores[0], responsable: "" }] }, /quién responde/],
    [{ contestadores: [{ ...red.contestadores[0], contacto: " " }] }, /quién responde/],
    [{ contestadores: [{ ...red.contestadores[0], clave_x: "AAAA" }] }, /clave/],
  ] as const) {
    pon("cmd/red/red.json", { ...red, ...cambio });
    const r = construir("--publicar");
    assert.equal(r.bien, false, JSON.stringify(cambio));
    assert.match(r.dice, frase);
  }
  rmSync(join(copia, "cmd/red/red.json"));
  assert.equal(construir("--publicar").bien, false, "sin red.json");
});

test("una red en la que nadie contesta puesto a dedo también se publica: elige quien pregunta", () => {
  rellenar();
  pon("cmd/red/red.json", { ...red, contestadores: [] });
  const r = construir("--publicar");
  assert.ok(r.bien, r.dice);
  assert.match(r.dice, /2 puertas y 0 equipos que contestan: elige quien pregunta/);
  assert.ok(lee("index.html").includes('"contestadores":[]'));
});

test("con todo en su sitio, la red va dentro de la página y las firmas siguen a versiones.json", () => {
  rellenar();
  pon("cmd/red/red.json", red);
  pon("herramientas/versiones.json", { claves: [], fuentes: [] });
  assert.equal(construir().bien, true);
  const version = /VERSION = "([0-9a-f]{16})"/;
  const antes = version.exec(lee("sw.js"))![1];
  assert.match(lee("index.html"), /<script id="red" type="application\/json">null<\/script>/);
  assert.equal(JSON.parse(lee("hechos.json")).datos.claves_version, 0, "sin claves de versión, la página dice que no las hay");
  const f = orden("fijar-red.mjs", "../cmd/red/red.json");
  assert.match(f.dice, /2 puertas y 1 equipos/);
  assert.ok(lee("index.html").includes('"puertas":["https://a.ejemplo","https://b.ejemplo"]'));

  pon("herramientas/versiones.json", { claves: ["a", "b", "c"].map((x) => x.repeat(64)), fuentes: ["https://a.ejemplo/version.json"] });
  const r = construir("--publicar");
  assert.ok(r.bien, r.dice);
  const html = lee("index.html");
  assert.deepEqual(JSON.parse(/<script id="red" type="application\/json">(.*?)<\/script>/.exec(html)![1]!), red);
  assert.equal(html.match(/<script /g)!.length, 4);
  assert.equal(html.split('<script id="local" type="application/json">null</script>').length, 2, "el programa ya no encuentra dónde poner su clave");
  assert.notEqual(version.exec(lee("sw.js"))![1], antes, "los navegadores guardarían la página de antes");
  assert.equal(JSON.parse(lee("hechos.json")).datos.claves_version, 3);
});
