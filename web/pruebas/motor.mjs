// Con qué navegador se pasan las pruebas: NAVEGADOR=chromium (si no se dice nada), webkit (el de los iPhone y los Mac) o firefox.
// Lo que un motor no sepa hacer en una prueba se salta solo en ese motor, y siempre diciéndolo: nunca en silencio.
import { createRequire } from "node:module";
import { test as prueba } from "node:test";

const playwright = createRequire(import.meta.url)("playwright");
export const NAVEGADOR = process.env.NAVEGADOR || "chromium";
if (!["chromium", "webkit", "firefox"].includes(NAVEGADOR)) throw new Error(`NAVEGADOR=${NAVEGADOR}: puede ser chromium, webkit o firefox`);

let sinRed = 0; // cuántas veces se ha caído el proceso de red de este WebKit

/**
 * La de siempre. En WebKit para Linux, cuando un servidor corta a medias se cae a veces el proceso que lleva la red (es libsoup, que un iPhone o un Mac no
 * tienen) y se pierde lo que tuviera guardado la página. Si ha pasado eso se repite la prueba, tres veces como mucho, y se dice.
 */
export const test = NAVEGADOR !== "webkit" ? prueba : (nombre, hace) => prueba(nombre, async (t) => {
  for (let van = 1; ; van++) {
    const antes = sinRed;
    try {
      return await hace(t);
    } catch (e) {
      if (sinRed === antes || van === 3) throw e;
      t.diagnostic("SE REPITE en webkit: se ha caído su proceso de red");
    }
  }
});

/** args: los de Chromium, que los demás no entienden. */
export async function lanzar(args = []) {
  const nav = await playwright[NAVEGADOR].launch(NAVEGADOR === "chromium" ? { args } : {});
  const nuevo = nav.newContext.bind(nav);
  nav.newContext = async (o) => {
    const c = await nuevo(o);
    ARREGLA?.(c);
    // Lo que una prueba tenía interceptado y a medias al cerrar no es un fallo de la página: sin esto, lo que llega tarde tira el fichero entero.
    const cierra = c.close.bind(c);
    c.close = async (x) => {
      await Promise.all([c, ...c.pages()].map((y) => y.unrouteAll({ behavior: "ignoreErrors" }).catch(() => {})));
      return cierra(x);
    };
    return c;
  };
  return nav;
}

const ARREGLA = {
  webkit: (c) => c.on("requestfailed", (r) => /internal error/.test(r.failure()?.errorText ?? "") && sinRed++),
  // Al estrenar página, a la herramienta se le escapan a veces los avisos de Firefox y espera una carga que ya ha terminado. Entonces se abre otra vez.
  firefox: (c) => c.on("page", (p) => {
    const va = p.goto.bind(p);
    p.goto = (url, x) => va(url, { timeout: 8000, ...x }).catch(async (e) => {
      if (!(await p.evaluate(() => document.readyState === "complete"))) throw e;
      return p.reload();
    });
  }),
}[NAVEGADOR];

/**
 * Lo que dice cada motor en la consola cuando la prueba apaga un servidor o corta la conexión: no es un fallo de la página. Las dos últimas de WebKit son
 * otra cosa: no conoce interactive-widget (index.html), que sirve a los demás para que el teclado no tape el campo, y la herramienta mete un estilo en cada
 * foto, que la política de seguridad no deja. Que la página no meta ninguno se mira en los otros dos. Y en una máquina sin tarjeta gráfica, el dibujo por
 * programa de WebKit falla a veces y le quita el planeta a la página: lo que hace ella entonces se prueba en portada.mjs. Cualquier otra queja de WebGL es un fallo.
 */
export const SE_ESPERA = {
  chromium: /ERR_CONNECTION|ERR_EMPTY|ERR_FAILED|ERR_INTERNET|status of (402|404|409|429|503)/,
  webkit: /Could not connect to|connection was lost|reset by peer|due to access control checks|cancelled|WebKit encountered an internal error|appears to be offline|status of (402|404|409|429|503)|key "interactive-widget" not recognized|Refused to apply a stylesheet|^WebGL: INVALID_OPERATION: Error: 0x00000502, in .*Unexpected driver error\. *$|^WebGL: context lost\.\s*$/,
  firefox: /Cross-Origin Request Blocked|NetworkError|status of (402|404|409|429|503)/,
}[NAVEGADOR];

/** Lo que este motor no comprueba. motores: en los que sí se hace. t: la prueba. Devuelve si hay que saltarlo. */
export function salta(t, que, ...motores) {
  if (motores.includes(NAVEGADOR)) return false;
  t.diagnostic(`NO SE COMPRUEBA en ${NAVEGADOR}: ${que}`);
  return true;
}

/** Deja leer lo que se copia. Solo Chromium da ese permiso: en los demás se apunta dentro de la página. */
export async function dejaLeerLoCopiado(t, p) {
  if (!salta(t, "que lo copiado llegue al portapapeles del aparato", "chromium")) return p.context().grantPermissions(["clipboard-read", "clipboard-write"]);
  await p.evaluate(() => {
    let copiado = "";
    Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText: async (x) => void (copiado = String(x)), readText: async () => copiado } });
  });
}

/** Pega un texto en un campo como lo haría la persona. */
export const pegar = (campo, texto) => campo.evaluate((e, x) => {
  const d = new DataTransfer();
  d.setData("text", x);
  const pega = new ClipboardEvent("paste", { clipboardData: d, bubbles: true, cancelable: true });
  Object.defineProperty(pega, "clipboardData", { value: d }); // Firefox no hace caso al de arriba
  e.dispatchEvent(pega);
}, texto);
