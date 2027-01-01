// Cada orden que enseña la página existe en el programa, con esas opciones, y la de las guías es la misma. Quien copia una orden que no existe no vuelve.
import assert from "node:assert/strict";
import { readdirSync, readFileSync, statSync } from "node:fs";
import { join } from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";

const raiz = fileURLToPath(new URL("../..", import.meta.url));
const lee = (ruta: string) => readFileSync(join(raiz, ruta), "utf8");
const todos = (d: string): string[] => readdirSync(join(raiz, d)).flatMap((f) => (statSync(join(raiz, d, f)).isDirectory() ? todos(`${d}/${f}`) : [`${d}/${f}`]));

interface Orden {
  donde: string;
  entera: string;
  orden: string;
  /** Lo que va detrás sin guiones: «poner servidor». Lo que pone cada uno (un fichero, un número) no cuenta. */
  detras: string[];
  opciones: string[];
}
/** Las que salen en la página: entre comillas, o dentro de una frase entre comillas de las que se leen. */
const ensenadas = (texto: string, donde: string): Orden[] => [/`((?:sudo )?(?:\.\/)?red [a-z][^`]*)`/g, /"((?:sudo )?(?:\.\/)?red [a-z][^"\n]*)"/g, /[«“]((?:sudo )?(?:\.\/)?red [a-z][^»”\n]*)[»”]/g]
  .flatMap((r) => [...texto.matchAll(r)].map((m) => m[1]!)).map((entera) => {
    const [orden, ...resto] = entera.replace(/^sudo /, "").replace(/^\.\//, "").slice(4).split(" ");
    const fin = resto.findIndex((x) => !/^[a-z]+$/.test(x));
    return { donde, entera, orden: orden!, detras: fin < 0 ? resto : resto.slice(0, fin), opciones: [...entera.matchAll(/ --([a-z-]+)/g)].map((m) => m[1]!) };
  });

const pagina = todos("web/src").filter((f) => f.endsWith(".ts") && !f.endsWith("legal.ts")).flatMap((f) => ensenadas(lee(f), f));
const programa = todos("cmd/red").filter((f) => f.endsWith(".go") && !f.endsWith("_test.go")).map(lee);
const queLaHace = (orden: string) => programa.find((x) => x.includes(`ordenes["${orden}"] = `));

test("cada orden que enseña la página existe en el programa, con esas opciones", () => {
  const vistas = new Set(pagina.map((x) => x.orden));
  for (const x of ["puente", "comprobar", "detectar", "contesta", "servicio", "ensena", "mesa", "aspirante"]) assert.ok(vistas.has(x), `no se ha mirado «red ${x}»`); // si no encuentra las que hay, esta prueba no mira nada
  for (const x of pagina) {
    const suyo = queLaHace(x.orden);
    assert.ok(suyo, `${x.donde}: «${x.entera}». No hay ninguna orden «${x.orden}»`);
    for (const d of x.detras) assert.ok(suyo.includes(`"${d}"`) || queLaHace(d), `${x.donde}: «${x.entera}». «${x.orden}» no entiende «${d}»`);
    for (const o of x.opciones) assert.ok(programa.some((y) => new RegExp(`\\.(?:String|Bool|Int|Int64|Uint|Float64|Duration|Var|Func|BoolFunc|StringVar|BoolVar|IntVar|TextVar)\\((?:[^,()]*, ?)?"${o}"`).test(y)), `${x.donde}: «${x.entera}». Nadie lee «--${o}»`);
  }
});

test("las de montar una entrada y contestar son las de sus guías", () => {
  const con = (orden: string, detras: string) => pagina.find((x) => x.orden === orden && x.detras.join(" ") === detras)!;
  for (const [x, guia] of [[con("servicio", "poner servidor"), "docs/montar-una-puerta.md"], [con("servicio", "ver"), "docs/montar-una-puerta.md"], [con("contesta", ""), "docs/contestar.md"]] as const) {
    const suya = lee(guia).split("\n").map((l) => l.trim().replace(/\s+#.*/, "")).find((l) => l.replace(/^sudo /, "").startsWith(`./red ${[x.orden, ...x.detras].join(" ")}`));
    assert.ok(suya, `${guia} no tiene «red ${x.orden} ${x.detras.join(" ")}»`);
    assert.deepEqual([...suya.matchAll(/ --([a-z-]+)/g)].map((m) => m[1]), x.opciones, `${guia} dice «${suya}» y la página, «${x.entera}»`);
  }
});
