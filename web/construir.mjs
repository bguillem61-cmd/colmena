// Construye dist/ a partir de src/ y publico/. Mismo contenido, mismos nombres: el resultado es
// siempre idéntico para el mismo código.
//
//   node construir.mjs                         para probar: sin red dentro, pregunta a quien la sirve
//   node construir.mjs --publicar [red.json]   para publicar: con la red dentro. Se niega si no hay red
//                                              (../cmd/red/red.json) o si a los textos legales les falta algo
import { createHash } from "node:crypto";
import { cpSync, existsSync, mkdirSync, readdirSync, readFileSync, renameSync, rmSync, writeFileSync } from "node:fs";
import { basename, join } from "node:path";
import { fileURLToPath } from "node:url";
import { build } from "esbuild";
import { faltas, fijar } from "./fijar-red.mjs";

const raiz = fileURLToPath(new URL(".", import.meta.url));
const destino = join(raiz, "dist");
const dist = join(raiz, `.dist-${process.pid}`); // se hace aparte y se cambia de golpe al final
const lee = (ruta) => JSON.parse(readFileSync(join(raiz, ruta), "utf8"));
const nombres = lee("../spec/nombres.json");
// El modelo de siempre es el que se despliega. De él salen los tamaños que dice la página cuando todavía no hay red.
const { nombre, creador, origen, licencia, bytes, memoria, especialistas } = lee(`../${lee("../despliegue/servidores.json").manifiesto}`).modelo;
const { es } = await import("./src/textos/es.ts");

const [publicar, rutaRed = join(raiz, "../cmd/red/red.json")] = process.argv.slice(2);
if (publicar && publicar !== "--publicar") {
  console.error("uso: node construir.mjs [--publicar [RUTA/red.json]]");
  process.exit(2);
}
let red = null;
if (publicar) {
  const mal = faltas(rutaRed);
  if (mal.length) {
    console.error(`No se puede publicar. dist/ se queda como estaba.\n- ${mal.join("\n- ")}`);
    process.exit(1);
  }
  red = JSON.parse(readFileSync(rutaRed, "utf8"));
}

// Los colores del tema oscuro se escriben una vez y valen para dos casos: cuando se eligen a mano y cuando los
// pide el dispositivo. Todavía hay navegadores que no saben juntar los dos en una sola regla.
const temaOscuro = {
  name: "tema-oscuro",
  setup(b) {
    b.onLoad({ filter: /estilo\.css$/ }, (a) => {
      const css = readFileSync(a.path, "utf8");
      const m = /\/\* @oscuro \*\/\s*:root\[data-tema="oscuro"\] (\{[^}]*\})\s*\/\* @fin \*\//.exec(css);
      if (!m) throw new Error("estilo.css ha perdido el bloque del tema oscuro");
      return { contents: css.replace(m[0], `${m[0]}\n@media (prefers-color-scheme: dark) { :root:not([data-tema="claro"]) ${m[1]} }`), loader: "css" };
    });
  },
};

const comun = {
  absWorkingDir: raiz,
  plugins: [temaOscuro],
  external: ["../letras/*"], // las sirve la propia página, junto a index.html
  bundle: true,
  minify: true,
  format: "iife",
  charset: "utf8",
  legalComments: "none",
  define: { NOMBRE: JSON.stringify(nombres.red), REQUISITOS: JSON.stringify(lee("../spec/requisitos.json").ias.map(({ nombre, usar, ensenar }) => ({ nombre, usar: usar.memoria, ensenar }))), MODELO: JSON.stringify({ modelo: { nombre, creador, origen, licencia, bytes, memoria, especialistas } }) },
  entryNames: "[name]",
  outdir: dist,
  write: false,
  logLevel: "warning",
};
const r = [
  ...(await build({ ...comun, entryPoints: { app: "src/inicio.ts" }, target: ["chrome90", "edge90", "firefox90", "safari15"] })).outputFiles,
  // El pequeño lo tienen que entender también los navegadores más viejos: es el que dice que hace falta uno más nuevo.
  ...(await build({ ...comun, entryPoints: { antes: "src/antes.ts" }, target: "es2015" })).outputFiles,
];

mkdirSync(join(dist, "assets"), { recursive: true });
cpSync(join(raiz, "publico"), dist, { recursive: true });
cpSync(join(raiz, "descargas.json"), join(dist, "descargas.json"));
// Cuántas claves firman las versiones nuevas sale del fichero con el que se construye el programa: si está
// vacío, la página dice «todavía no». Nada que no exista se afirma a mano.
const versiones = lee("../herramientas/versiones.json");
const hechos = lee("publico/hechos.json");
hechos.datos = { claves_version: versiones.fuentes.length ? versiones.claves.length : 0 };
writeFileSync(join(dist, "hechos.json"), `${JSON.stringify(hechos, null, 2)}\n`);
const salida = {};
for (const f of r) {
  // El nombre sale solo del contenido (el de esbuild depende también de las carpetas): así cualquiera
  // puede construirlo en su ordenador y comparar.
  const [, tipo] = /\.(css|js)$/.exec(f.path);
  const cual = basename(f.path, `.${tipo}`);
  const n = `assets/${cual}-${createHash("sha256").update(f.contents).digest("hex").slice(0, 12)}.${tipo}`;
  writeFileSync(join(dist, n), f.contents);
  salida[cual === "app" ? tipo.toUpperCase() : cual.toUpperCase()] = n;
}

const pon = (texto, v) => texto.replace(/\{\{(\w+)\}\}/g, (_, k) => {
  if (!(k in v)) throw new Error(`falta ${k}`);
  return v[k];
});
const html = pon(readFileSync(join(raiz, "src/index.html"), "utf8"), { NOMBRE: nombres.red, LEMA: es.lema, TITULO: es.portada.titulo, ...salida });
if (html.split('<script id="local" type="application/json">null</script>').length !== 2) throw new Error("index.html ha perdido el hueco del token (API_LOCAL.md)");
if (html.split('<script id="red" type="application/json">null</script>').length !== 2) throw new Error("index.html ha perdido el hueco de la red");
writeFileSync(join(dist, "index.html"), html);

writeFileSync(join(dist, "manifest.webmanifest"), `${JSON.stringify({
  name: nombres.red,
  short_name: nombres.red,
  description: es.lema,
  lang: "es",
  id: "./",
  start_url: "./",
  scope: "./",
  display: "standalone",
  background_color: "#eff3fa",
  theme_color: "#eff3fa",
  icons: [
    { src: "icono.svg", type: "image/svg+xml", sizes: "any" },
    { src: "icono-192.png", type: "image/png", sizes: "192x192" },
    { src: "icono-512.png", type: "image/png", sizes: "512x512" },
    { src: "icono-512-lleno.png", type: "image/png", sizes: "512x512", purpose: "maskable" },
  ],
}, null, 2)}\n`);

// Lo que se guarda para abrir sin conexión: todo menos las descargas, la configuración del sitio y dos imágenes que casi nadie ve: la que sale al
// compartir el enlace y el planeta dibujado, para quien no tiene WebGL.
const lista = ["./", ...readdirSync(dist, { recursive: true, withFileTypes: true })
  .filter((d) => d.isFile())
  .map((d) => `./${join(d.parentPath, d.name).slice(dist.length + 1).replaceAll("\\", "/")}`)
  .filter((n) => !["./index.html", "./descargas.json", "./config.json", "./tarjeta.jpg", "./dibujos/planeta.webp"].includes(n) && !n.endsWith(".txt"))
  .sort()];
const h = createHash("sha256");
for (const n of ["index.html", ...lista.slice(1)]) h.update(n).update(readFileSync(join(dist, n)));
writeFileSync(join(dist, "sw.js"), pon(readFileSync(join(raiz, "src/sw.js"), "utf8"), { VERSION: h.digest("hex").slice(0, 16), LISTA: JSON.stringify(lista) }));

if (red) console.log(fijar(dist, red));

const viejo = `${dist}-viejo`;
if (existsSync(destino)) renameSync(destino, viejo);
renameSync(dist, destino);
rmSync(viejo, { recursive: true, force: true });

const kb = (n) => `${(readFileSync(join(destino, n)).length / 1024).toFixed(0)} KB`;
console.log(`dist lista: ${salida.JS} ${kb(salida.JS)}, ${salida.CSS} ${kb(salida.CSS)}`);
