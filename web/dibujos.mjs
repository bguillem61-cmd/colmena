// Rehace las dos imágenes que salen del planeta de la portada (src/planeta.ts): publico/dibujos/planeta.webp, para quien no tiene WebGL, y
// publico/tarjeta.jpg, la que aparece al compartir el enlace. Solo hace falta si cambia el planeta o el titular.
//
//   NODE_PATH=/opt/node-tools/node_modules node dibujos.mjs        (necesita Playwright)
import { readFileSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";
import { fileURLToPath } from "node:url";
import { build } from "esbuild";
import { es } from "./src/textos/es.ts";

const { chromium } = createRequire(import.meta.url)("playwright");
const aqui = fileURLToPath(new URL(".", import.meta.url));
const { outputFiles } = await build({
  stdin: { contents: 'import { planeta } from "./src/planeta.ts"; globalThis.hazPlaneta = (r, n) => { const p = planeta((a, b) => ({ x: a / 2, y: b / 2, r }), () => {}); document.body.append(p.nodo); p.poner(n); };', resolveDir: aqui, loader: "ts" },
  bundle: true, write: false, format: "iife", target: "es2020",
});
const nav = await chromium.launch({ args: ["--use-angle=swiftshader", "--enable-unsafe-swiftshader", "--ignore-gpu-blocklist"] });
/** Una página con ese estilo y el planeta girando un rato. */
async function escena(width, height, estilo, dentro, radio, encendidas) {
  const p = await nav.newPage({ viewport: { width, height }, deviceScaleFactor: 1 });
  await p.setContent(`<style>html,body{margin:0;overflow:hidden}canvas{width:100%;height:100%;display:block}${estilo}</style>${dentro}`);
  await p.addScriptTag({ content: outputFiles[0].text });
  await p.evaluate(([r, n]) => globalThis.hazPlaneta(r, n), [radio, encendidas]);
  await p.waitForTimeout(3500);
  return p;
}

// Dentro de la esfera, opaco; fuera, tan transparente como oscuro: así los resplandores se ven bien sobre cualquier fondo.
const a = await escena(820, 820, "body{background:#000}.planeta{width:820px;height:820px}", "", 365, 84);
const foto = (await a.screenshot()).toString("base64");
const webp = await a.evaluate(async (foto) => {
  const i = new Image();
  i.src = `data:image/png;base64,${foto}`;
  await i.decode();
  const c = Object.assign(document.createElement("canvas"), { width: 680, height: 680 }), x = c.getContext("2d");
  x.drawImage(i, 0, 0, 680, 680);
  const d = x.getImageData(0, 0, 680, 680);
  for (let k = 0; k < d.data.length; k += 4) {
    const n = k / 4, r = Math.hypot((n % 680) - 339.5, Math.floor(n / 680) - 339.5);
    const brillo = Math.max(d.data[k], d.data[k + 1], d.data[k + 2]) / 255, dentro = Math.min(1, Math.max(0, (365 * (680 / 820) - r) / 2 + 0.5));
    const t = Math.max(dentro, brillo < 0.012 ? 0 : brillo);
    for (let j = 0; j < 3; j++) d.data[k + j] = t ? Math.min(255, d.data[k + j] / t) : 0;
    d.data[k + 3] = t * 255;
  }
  x.putImageData(d, 0, 0);
  return c.toDataURL("image/webp", 0.72).split(",")[1];
}, foto);
writeFileSync(`${aqui}publico/dibujos/planeta.webp`, Buffer.from(webp, "base64"));

const letra = (n) => `data:font/woff2;base64,${readFileSync(`${aqui}publico/letras/${n}.woff2`).toString("base64")}`;
const [antes, despues] = es.portada.titulo.split(es.portada.palabra);
const b = await escena(1200, 630, `@font-face{font-family:T;src:url(${letra("eudoxus-500")})}@font-face{font-family:L;src:url(${letra("geist")})}
body{width:1200px;height:630px;background:radial-gradient(42% 74% at 76% 46%,rgb(146 56 224/30%),rgb(146 56 224/0%)),radial-gradient(75% 80% at 50% 0,#381b5b,rgb(56 27 91/0%) 75%),linear-gradient(#1c1036,#130a25)}
.planeta{position:absolute;right:-40px;top:-5px;width:640px;height:640px}
h1{position:absolute;left:64px;top:118px;width:560px;margin:0;color:#f6f1ff;font:500 82px/1.04 T;letter-spacing:-.035em;word-spacing:.06em}b{font-weight:500;color:#c98bff}
p{position:absolute;left:66px;top:424px;width:600px;margin:0;color:#d8cbf3;font:400 28px/1.4 L}`,
`<h1>${antes}<b>${es.portada.palabra}</b>${despues}</h1><p>Código abierto. La enseñan ordenadores<br>de cualquier parte del mundo.</p>`, 268, 74);
await b.screenshot({ path: `${aqui}publico/tarjeta.jpg`, type: "jpeg", quality: 88 });
await nav.close();
console.log("hechas: publico/dibujos/planeta.webp y publico/tarjeta.jpg");
