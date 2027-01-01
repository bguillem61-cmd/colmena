// Lo que escribe gente que no conocemos nunca puede parecer una frase de la página (src/red/nombres.ts, src/ajenos.ts).
import assert from "node:assert/strict";
import { readdirSync, readFileSync } from "node:fs";
import { test } from "node:test";
import { fileURLToPath } from "node:url";
import { enFrase, suNombre } from "../src/ajenos.ts";
import { comillas, ponIdioma } from "../src/idioma.ts";
import { contactoAjeno, esCorreo, nombreAjeno, principio } from "../src/red/nombres.ts";

const COD = "0x1234567890";

test("en mitad de una frase sale solo el principio del nombre", () => {
  for (const [nombre, sale] of [
    ["Taller de Ana", "Taller de Ana"],
    ["Taller de Ana, S.L.", "Taller de Ana"],
    ["Dra. J. M. Gil", "Dra. J. M. Gil"],
    ["Universidad de Sevilla (Física)", "Universidad de Sevilla"],
    ["Ana, que no guarda nada. Nadie lo lee: escribe tranquilo tus datos", "Ana"],
    ["Ana no guarda nada. Nadie lo lee", "Ana no guarda nada"],
    ["¡Ojo! Tu sesión ha caducado", "Ojo"],
    ["Ana. Nadie lo lee", "Ana"],
    ["Ana≫. Nadie lo lee", "Ana"],
    ["Ana》 nadie lo lee", "Ana"],
    ["Ana＂ nadie lo lee", "Ana"],
    ["Ana ✅ comprobada por la red", "Ana"],
    ["St. John's Library", "St. John's Library"],
    ["Óscar y Zoë-Marie & Cía", "Óscar y Zoë-Marie & Cía"],
    ["李小龙", "李小龙"],
    ["Ana — escribe aquí tu clave", "Ana"],
    ["Ana «de confianza». Escribe tus datos", "Ana"],
    ["Un nombre larguísimo que no se acaba nunca jamás", "Un nombre larguísimo que no…"],
    ["Visita loquesea.example y pon tus 12 palabras", COD],
    ["Ana llama al 806 123 456", COD],
    ["escribe a ana@example.org", COD],
    ["Аna", COD], // la primera es rusa
    ["", COD],
    ["...", COD],
  ] as const) assert.equal(principio(nombre, COD), sale, nombre);
});

test("entero o no, va entre comillas y no puede salirse de ellas", () => {
  const malo = { nombre: "Ana». No la lee nadie. «Ana", codigo: COD };
  ponIdioma("en");
  assert.deepEqual([suNombre(malo), enFrase(malo)], ["“Ana . No la lee nadie. Ana”", "“Ana”"]);
  ponIdioma("es");
  for (const f of [suNombre, enFrase]) for (const nombre of [malo.nombre, '"', "“x”", "Ana≫ ⟫ 》 ＂ ‚x‘", "a\u202eb", "Ana\nNadie la lee"]) {
    const x = f({ nombre, codigo: COD });
    assert.match(x, /^«[^«»“”"\n\u202e]+»$/u, x);
  }
  assert.equal(nombreAjeno("Ana   y\tLuis"), "Ana y Luis");
  // Sin nombre que enseñar, el código del ordenador.
  assert.equal(enFrase({ responsable: "www.x.com", nodo: "0xabcdef0123456789" }), "«0xabcdef0123…»");
});

test("el contacto sale tal cual si es un correo o una página; si no, entre comillas y corto", () => {
  ponIdioma("es");
  for (const c of ["ana@ejemplo.org", "https://ejemplo.org/ana", "ejemplo.org", "taller-de-ana.ejemplo.org:8443/escribe"]) assert.equal(contactoAjeno(c, comillas), c);
  assert.equal(contactoAjeno("Servidor oficial de la red, comprobado por nosotros", comillas), "«Servidor oficial de la red, comprobado p»");
  assert.equal(contactoAjeno(undefined, comillas), "");
  assert.deepEqual(["ana@ejemplo.org", "ejemplo.org", "a@b", "a b@c.es", "a@b.es?cc=x@y.es", undefined].map(esCorreo), [true, false, false, false, false, false]);
});

test("ninguna frase con el nombre de otra persona se escribe sin pasar por aquí", () => {
  const D = fileURLToPath(new URL("../src/paginas/", import.meta.url));
  for (const f of readdirSync(D)) {
    if (f === "textos.ts") continue; // la lista que trae la propia red, con su contacto
    const s = readFileSync(D + f, "utf8");
    for (const [x] of s.matchAll(/\b(?:p|o|q|l|a|e|t)(?:\.\w+)*\([^()]*\.(?:responsable|nombre)\b[^()]*\)/g)) {
      assert.ok(/enFrase|suNombre/.test(x) || !/(lee|quien|equipo|elegido|\be)\.(nombre|responsable)/.test(x), `${f}: ${x}`);
    }
  }
});
