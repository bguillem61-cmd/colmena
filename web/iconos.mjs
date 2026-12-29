// Dibuja los iconos de la web en publico/. Solo hace falta si cambia el dibujo: node iconos.mjs (necesita Go; los
// ficheros resultantes se guardan en el repositorio). Los grandes salen de interno/app/icono.go, como los del programa.
// El de la pestaña es este, plano: sus medidas caen en puntos enteros a 16, 32 y 64.
import { execFileSync } from "node:child_process";
import { copyFileSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";

const publico = fileURLToPath(new URL("publico/", import.meta.url));

/** Hexágono con un vértice arriba: medio es la mitad de su ancho y q el radio de las esquinas, que pone el trazo. */
function hexagono(medio, q, color) {
  const x = medio - q;
  const y = x / Math.sqrt(3);
  const p = [[0, -2 * y], [x, -y], [x, y], [0, 2 * y], [-x, y], [-x, -y]].map(([a, b]) => `${+(32 + a).toFixed(2)} ${+(32 + b).toFixed(2)}`);
  return `<path d="M${p.join("L")}z" fill="${color}" stroke="${color}" stroke-width="${2 * q}"/>`;
}

writeFileSync(join(publico, "icono.svg"), `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" stroke-linejoin="round">` +
  `<linearGradient id="a" x2="1" y2="1"><stop stop-color="#bf78f8"/><stop offset=".5" stop-color="#9d40e3"/><stop offset="1" stop-color="#7a2bc4"/></linearGradient>` +
  `${hexagono(28, 7, "url(#a)")}${hexagono(20, 3, "#230a48")}${hexagono(12, 3, "#efe2ff")}</svg>\n`);

const tmp = mkdtempSync(join(tmpdir(), "iconos-"));
execFileSync("go", ["run", "./herramientas/paquete", "iconos", tmp], { cwd: fileURLToPath(new URL("..", import.meta.url)), stdio: "inherit" });
for (const n of ["icono-180.png", "icono-192.png", "icono-512.png", "icono-512-lleno.png"]) copyFileSync(join(tmp, n), join(publico, n));
rmSync(tmp, { recursive: true });
