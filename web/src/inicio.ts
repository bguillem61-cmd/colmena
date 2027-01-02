// Arranque: cabecera, navegación, idioma, funcionamiento sin conexión y cambio de página.
import "./estilo.css";
import "./antiguos.ts";
import { dialogo } from "./dialogo.ts";
import { h, vaciar } from "./dom.ts";
import { icono, marca, rotulo } from "./iconos.ts";
import { idioma, t } from "./idioma.ts";
import { empezarLinea, repintarLinea } from "./linea.ts";
import { local } from "./local.ts";
import { ensayo } from "./momento.ts";
import { leerDescargas, paginaAyudar } from "./paginas/ayudar.ts";
import { paginaEstado } from "./paginas/estado.ts";
import { paginaIas } from "./paginas/ias.ts";
import { paginaMoneda } from "./paginas/moneda.ts";
import { paginaOrdenador } from "./paginas/ordenador.ts";
import { hayConversacion, paginaPreguntar } from "./paginas/preguntar.ts";
import { paginaCopia } from "./paginas/copia.ts";
import { paginaRecuperar } from "./paginas/recuperar.ts";
import { paginaComo } from "./paginas/como.ts";
import { cambiarIdioma, paginaComprobar, paginaEmpresas, paginaLegal, paginaMas, paginaNoExiste } from "./paginas/textos.ts";
import { directorio } from "./red/directorio.ts";
import { json } from "./red/pedir.ts";
import type { Red } from "./red/tipos.ts";
import { type Pagina, paginaActual } from "./ruta.ts";
import { elegirTema, temaActual } from "./tema.ts";
import { alRenovarse } from "./version.ts";

declare const NOMBRE: string; // de spec/nombres.json, al construir

const paginas: Partial<Record<Pagina, (raiz: HTMLElement) => () => void>> = {
  preguntar: paginaPreguntar,
  ayudar: paginaAyudar,
  estado: paginaEstado,
  moneda: paginaMoneda,
  ias: paginaIas,
  como: paginaComo,
  empresas: paginaEmpresas,
  comprobar: paginaComprobar,
  privacidad: paginaLegal("privacidad"),
  aviso: paginaLegal("aviso"),
  condiciones: paginaLegal("condiciones"),
  mas: paginaMas,
  ...(local ? { ordenador: paginaOrdenador, recuperar: paginaRecuperar, copia: paginaCopia } : {}),
};
const inicial: Pagina = local ? "ordenador" : "preguntar";
type Nombre = keyof typeof t.paginas;
const principales: Nombre[] = local ? ["ordenador", "preguntar", "ias", "estado", "moneda"] : ["preguntar", "como", "ayudar", "ias", "estado", "moneda"];
const segundas: Nombre[] = local ? ["como", "empresas", "comprobar"] : ["empresas", "comprobar"];
const legales: Nombre[] = ["privacidad", "aviso", "condiciones"];
/** En el móvil caben cinco: lo demás está en «Más». */
const enMovil: Nombre[] = [...((local ? ["ordenador", "preguntar", "estado", "moneda"] : ["preguntar", "como", "ayudar", "estado"]) as Nombre[]), "mas"];

const cabeza = document.getElementById("cabeza")!;
const abajo = document.getElementById("abajo")!;
const pie = document.getElementById("pie")!;
const franja = document.getElementById("franja")!;
const main = document.getElementById("contenido")!;
let salir: (() => void) | null = null;
let actual = "";
let hayNueva = false;
let hayPrograma = false; // si hay algún instalador que bajar
let prueba: Red | null = null; // la red, si no es la de verdad: se avisa en todas las páginas

function enlace(p: Nombre, clase = "", conIcono = false): Node {
  const esta = p === actual || (p === "ordenador" && (actual === "recuperar" || actual === "copia")) || (p === "mas" && conIcono && !enMovil.includes(actual as Nombre) && actual in t.paginas && actual !== "recuperar" && actual !== "copia");
  return h("li", null, h("a", { href: `#/${p}`, clase, "aria-current": esta ? "page" : null }, conIcono && icono(p), h("span", null, t.paginas[p])));
}

let ponerBotonTema = (): void => {};
addEventListener("tema", () => ponerBotonTema());
function botonTema(): HTMLButtonElement {
  const poner = (ponerBotonTema = () => {
    const oscuro = temaActual() === "oscuro";
    vaciar(b, icono(oscuro ? "luna" : "sol"), h("span", { clase: "solo-lector" }, oscuro ? t.temaClaro : t.temaOscuro));
    b.title = oscuro ? t.temaClaro : t.temaOscuro;
  });
  const b = h("button", { type: "button", clase: "solo-icono", onclick: () => elegirTema(temaActual() === "oscuro" ? "claro" : "oscuro") });
  poner();
  return b;
}

const logo = () => h("a", { href: `#/${inicial}`, clase: "logo", "aria-label": NOMBRE }, marca(), rotulo(NOMBRE));

function pintarMarco(): void {
  document.documentElement.lang = t.codigo;
  vaciar(cabeza, h("div", null,
    logo(),
    !prueba && h("span", { clase: "cinta" }, t.version), // en una de prueba lo dice la franja
    h("nav", { "aria-label": t.menu }, h("ul", null, principales.map((p) => enlace(p)), local && enlace("mas"))), // en el programa, lo de leer está en «Más»
    h("div", { clase: "a-la-derecha" },
      !local && h("a", { href: "#/ayudar", clase: "boton menudo principal descargar", hidden: !hayPrograma }, t.descargarPrograma),
      h("button", { type: "button", clase: "idioma", lang: idioma === "es" ? "en" : "es", title: t.otroIdiomaAyuda, onclick: cambiarIdioma }, icono("globo"), h("span", null, t.otroIdioma)),
      botonTema())));
  vaciar(abajo, h("nav", { "aria-label": t.menu }, h("ul", null, enMovil.map((p) => enlace(p, "", true)))));
  const grupo = (titulo: string, l: Nombre[]) => h("div", null, h("h2", null, titulo), h("ul", null, l.map((p) => enlace(p))));
  vaciar(pie, h("div", null,
    h("div", null, logo(), h("p", { clase: "lema" }, t.lema, ".")),
    grupo(t.pie.usar, principales), grupo(t.pie.saber, segundas), grupo(t.pie.legal, legales),
    h("p", { clase: "letra-pequena" }, t.pie.nota)));
  repintarLinea();
  const saltar = document.getElementById("saltar")!;
  saltar.textContent = t.saltar;
  pintarFranja();
}

/** La página nueva borra la conversación, que no se guarda en ningún sitio: antes se avisa. */
async function actualizar(): Promise<void> {
  const a = t.preguntar.alRecargar;
  if (!hayConversacion() || (await dialogo<boolean>(a.titulo, () => [h("p", null, a.texto)], [{ texto: a.no, valor: false }, { texto: a.si, valor: true, clase: "principal" }]))) location.reload();
}

function pintarFranja(): void {
  const sin = navigator.onLine === false && !local;
  const de = ensayo(prueba);
  // en «Moneda», que no valen nada ya lo dice el titular
  const cual = de && (de === "prueba" && (actual === "moneda" || (!local && (actual === "preguntar" || actual === "como"))) ? t.enPruebas : t.porQuePrueba[de]);
  franja.hidden = !sin && !hayNueva && !prueba;
  vaciar(franja,
    cual && h("p", null, h("strong", null, `${cual[0]}:`), " ", cual[1]),
    sin ? t.sinConexion : hayNueva && [t.versionNueva, h("button", { type: "button", clase: "boton menudo", onclick: () => void actualizar() }, t.actualizarPagina)]);
}

function cambiar(foco: boolean): void {
  const p = paginaActual() || inicial;
  salir?.();
  salir = null;
  actual = p;
  pintarMarco();
  main.className = "";
  main.textContent = "";
  // «constructor» y otras palabras las tiene cualquier objeto: no son páginas, y dejaban la pantalla en blanco.
  const suya = <T>(o: object): T | undefined => (Object.prototype.hasOwnProperty.call(o, p) ? (o as Record<string, T>)[p] : undefined);
  const pagina = suya<typeof paginaNoExiste>(paginas) ?? paginaNoExiste;
  const nombre = suya<string>(t.paginas) ?? t.noExiste.titulo;
  document.title = p === inicial ? `${NOMBRE} · ${t.lema}` : `${nombre} · ${NOMBRE}`;
  salir = pagina(main);
  if (foco) {
    scrollTo(0, 0);
    main.querySelector<HTMLElement>("h1")?.focus({ preventScroll: true });
  }
}

document.getElementById("saltar")!.addEventListener("click", (e) => {
  e.preventDefault(); // «#contenido» cambiaría de página
  main.focus();
  main.scrollIntoView();
});
addEventListener("hashchange", () => cambiar(true));
addEventListener("idioma", () => cambiar(false));
addEventListener("online", pintarFranja);
addEventListener("offline", pintarFranja);
// Por si el navegador no avisa de que ha vuelto la conexión (le pasa a Firefox en las pruebas, si la página se abrió sin ella): se mira, que no cuesta nada.
let conexion = navigator.onLine;
for (const x of ["online", "offline"]) addEventListener(x, () => (conexion = navigator.onLine));
setInterval(() => navigator.onLine !== conexion && dispatchEvent(new Event(navigator.onLine ? "online" : "offline")), 2000);
// En el móvil, con el teclado abierto se esconde la barra de abajo. Vuelve un poco después de salir del
// campo: si volviera en el acto, todo se movería entre poner el dedo y levantarlo, y se perdería el toque.
let vuelve = 0;
const escribiendo = (si: boolean) => {
  // Con una conversación abierta, la barra que vuelve alarga la página: quien estaba abajo del todo sigue abajo, con sus botones a la vista.
  const r = document.documentElement;
  const abajo = r.scrollHeight - r.clientHeight - r.scrollTop < 8 && document.querySelector(".turno");
  document.body.classList.toggle("escribiendo", si);
  if (!si && abajo) r.scrollTop = r.scrollHeight;
};
addEventListener("focusin", (e) => {
  if (!(e.target instanceof HTMLTextAreaElement) || !matchMedia("(pointer: coarse)").matches) return;
  clearTimeout(vuelve);
  escribiendo(true);
});
addEventListener("focusout", () => {
  clearTimeout(vuelve);
  vuelve = window.setTimeout(() => escribiendo(false), 250);
});

cambiar(false);
empezarLinea();
void directorio().then((d) => {
  if (!d || !ensayo(d.red)) return;
  prueba = d.red;
  cabeza.querySelector(".cinta")?.remove(); // sin rehacer la cabecera, que quizá alguien esté usando
  pintarFranja();
});
if (!local) void json("descargas.json").then((v) => {
  hayPrograma = leerDescargas(v).archivos.length > 0;
  cabeza.querySelector(".descargar")?.toggleAttribute("hidden", !hayPrograma);
}, () => {});
matchMedia("(prefers-color-scheme: dark)").addEventListener("change", pintarMarco);

// Sin conexión la página se abre igual. Dentro del programa no hace falta, y guardaría un token viejo.
if ("serviceWorker" in navigator) {
  if (local) void navigator.serviceWorker.getRegistrations().then((l) => l.forEach((r) => void r.unregister()), () => {});
  else if (isSecureContext) {
    let habia = navigator.serviceWorker.controller !== null;
    navigator.serviceWorker.addEventListener("controllerchange", () => {
      if (habia) alRenovarse(() => {
        hayNueva = true;
        pintarFranja();
      });
      habia = true; // la primera vez solo es que ya hay copia
    });
    addEventListener("load", () => void navigator.serviceWorker.register("sw.js").catch(() => {}));
  }
}
