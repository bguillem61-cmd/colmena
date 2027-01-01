// Escribe dentro de la página ya construida la red a la que pregunta, con las claves de los equipos que
// contestan. Desde entonces la página no se fía de la lista que dé quien la sirve: si dice otra cosa, no pregunta.
//
//   npm run build && node fijar-red.mjs ../cmd/red/red.json [carpeta dist]
//
// «node construir.mjs --publicar» lo hace solo. Las dos formas se niegan si a los textos legales les falta algo.
import { createHash } from "node:crypto";
import { readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { deB64 } from "./src/red/bytes.ts";
import { leerRed } from "./src/red/tipos.ts";
import { huecos } from "./src/textos/legal.ts";

const HUECO = /<script id="red" type="application\/json">[^<]*<\/script>/;

/** Falla, con la razón, si esa red no se puede enseñar al público. */
export function comprobarRed(red) {
  if (red.sin_red) throw new Error("todavía no hay red");
  const r = leerRed(red); // falla si está incompleto
  if (!["ensayo-publico", "definitivo"].includes(r.perfil.nombre)) throw new Error("esa red es una simulación o una prueba cerrada: no se publica");
  if (red.cuentas_admitidas?.length) throw new Error("esa red solo admite a unas cuentas: no se publica");
  if (!r.puertas.length || r.puertas.length !== red.puertas.length || r.puertas.some((u) => !u.startsWith("https://"))) throw new Error("todas las puertas deben empezar por https:// y no repetirse");
  if (r.contestadores.length !== red.contestadores.length || r.contestadores.some((c) => deB64(c.clave_x).length !== 32)) throw new Error("a algún equipo que contesta le falta la clave");
  if (r.contestadores.some((c) => !c.responsable.trim() || !c.contacto.trim() || !c.pais.trim())) throw new Error("falta decir quién responde de algún equipo que contesta, su contacto o su país");
  return r;
}

/** Todo lo que falta para publicar la página con esa red. conRed falso: todavía no hay, y solo cuentan los textos. */
export function faltas(ruta, conRed = true) {
  const l = huecos().map((x) => `textos legales: falta ${x}`);
  try {
    if (conRed) comprobarRed(JSON.parse(readFileSync(ruta, "utf8")));
  } catch (e) {
    l.push(`${ruta}: ${e.message}`);
  }
  return l;
}

/** Pone la red dentro de la página de esa carpeta. */
export function fijar(dist, red) {
  const r = comprobarRed(red);
  const html = readFileSync(join(dist, "index.html"), "utf8");
  if (html.split(HUECO).length !== 2) throw new Error("index.html ha perdido el hueco de la red");
  const texto = JSON.stringify(red).replaceAll("<", "\\u003c");
  writeFileSync(join(dist, "index.html"), html.replace(HUECO, () => `<script id="red" type="application/json">${texto}</script>`));
  // Otra versión: si no, los navegadores guardarían para abrir sin conexión la página de antes.
  const sw = readFileSync(join(dist, "sw.js"), "utf8");
  writeFileSync(join(dist, "sw.js"), sw.replace(/(?<=VERSION = ")[0-9a-f]{16}/, (v) => createHash("sha256").update(v + texto).digest("hex").slice(0, 16)));
  // Sin ninguno puesto a dedo, quien pregunta elige entre los que se ofrezcan.
  const quienes = r.contestadores.length ? `, de ${[...new Set(r.contestadores.map((c) => c.responsable))].join(", ")}` : ": elige quien pregunta";
  return `red puesta dentro de la página: ${r.puertas.length} puertas y ${r.contestadores.length} equipos que contestan${quienes}`;
}

if (process.argv[1]?.endsWith("fijar-red.mjs")) {
  const [ruta, dist = fileURLToPath(new URL("dist", import.meta.url))] = process.argv.slice(2);
  if (!ruta) {
    console.error("uso: node fijar-red.mjs RUTA/red.json [carpeta dist]");
    process.exit(2);
  }
  const red = JSON.parse(readFileSync(ruta, "utf8"));
  const mal = faltas(ruta, !red.sin_red);
  if (mal.length) {
    console.error(`No se puede publicar.\n- ${mal.join("\n- ")}`);
    process.exit(1);
  }
  console.log(red.sin_red ? "Ese red.json dice que todavía no hay red. No se cambia nada." : fijar(dist, red));
}
