// Arranque: cabecera, navegación, idioma, funcionamiento sin conexión y cambio de página.
import "./estilo.css";
import "./antiguos.ts";
import { h, vaciar } from "./dom.ts";
import { icono, marca, rotulo } from "./iconos.ts";
import { fecha, idioma, t } from "./idioma.ts";
import { empezarLinea, repintarLinea } from "./linea.ts";
import { local } from "./local.ts";
import { esPrueba } from "./moneda.ts";
import { paginaAyudar } from "./paginas/ayudar.ts";
import { paginaEstado } from "./paginas/estado.ts";
import { paginaIas } from "./paginas/ias.ts";
import { paginaMoneda } from "./paginas/moneda.ts";
import { paginaOrdenador } from "./paginas/ordenador.ts";
import { paginaPreguntar } from "./paginas/preguntar.ts";
import { paginaCopia } from "./paginas/copia.ts";
import { paginaRecuperar } from "./paginas/recuperar.ts";
import { cambiarIdioma, paginaComo, paginaComprobar, paginaEmpresas, paginaLegal, paginaMas, paginaNoExiste } from "./paginas/textos.ts";
import { directorio } from "./red/directorio.ts";
import type { Red } from "./red/tipos.ts";
import { type Pagina, paginaActual } from "./ruta.ts";
import { elegirTema, temaActual } from "./tema.ts";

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
const principales: Nombre[] = local ? ["ordenador", "preguntar", "estado", "moneda"] : ["preguntar", "ayudar", "estado", "moneda"];
const segundas: Nombre[] = ["ias", "como", "empresas", "comprobar"];
const legales: Nombre[] = ["privacidad", "aviso", "condiciones"];

const cabeza = document.getElementById("cabeza")!;
const abajo = document.getElementById("abajo")!;
const pie = document.getElementById("pie")!;
const franja = document.getElementById("franja")!;
const main = document.getElementById("contenido")!;
let salir: (() => void) | null = null;
let actual = "";
let hayNueva = false;
let prueba: Red | null = null; // la red, si no es la de verdad: se avisa en todas las páginas

function enlace(p: Nombre, clase = "", conIcono = false): Node {
  const esta = p === actual || (p === "ordenador" && (actual === "recuperar" || actual === "copia")) || (p === "mas" && conIcono && [...segundas, ...legales].includes(actual as Nombre));
  return h("li", null, h("a", { href: `#/${p}`, clase, "aria-current": esta ? "page" : null }, conIcono && icono(p), h("span", null, t.paginas[p])));
}

function botonTema(): HTMLButtonElement {
  const poner = () => {
    const oscuro = temaActual() === "oscuro";
    vaciar(b, icono(oscuro ? "luna" : "sol"), h("span", { clase: "solo-lector" }, oscuro ? t.temaClaro : t.temaOscuro));
    b.title = oscuro ? t.temaClaro : t.temaOscuro;
  };
  const b = h("button", { type: "button", clase: "solo-icono", onclick: () => (elegirTema(temaActual() === "oscuro" ? "claro" : "oscuro"), poner()) });
  poner();
  return b;
}

const logo = () => h("a", { href: `#/${inicial}`, clase: "logo", "aria-label": NOMBRE }, marca(), rotulo(NOMBRE));

function pintarMarco(): void {
  document.documentElement.lang = t.codigo;
  vaciar(cabeza, h("div", null,
    logo(),
    h("span", { clase: `cinta ${prueba ? "prueba" : ""}` }, prueba ? t.prueba : t.version),
    h("nav", { "aria-label": t.menu }, h("ul", null, principales.map((p) => enlace(p)), segundas.map((p) => enlace(p)))),
    h("div", { clase: "a-la-derecha" },
      !local && h("a", { href: "#/ayudar", clase: "boton menudo principal descargar" }, t.descargarPrograma),
      h("button", { type: "button", clase: "idioma", lang: idioma === "es" ? "en" : "es", title: t.otroIdiomaAyuda, onclick: cambiarIdioma }, icono("globo"), h("span", null, t.otroIdioma)),
      botonTema())));
  vaciar(abajo, h("nav", { "aria-label": t.menu }, h("ul", null, [...principales, "mas" as Nombre].map((p) => enlace(p, "", true)))));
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

function pintarFranja(): void {
  const sin = navigator.onLine === false && !local;
  const p = t.porQuePrueba;
  franja.hidden = !sin && !hayNueva && !prueba;
  vaciar(franja,
    prueba && h("p", null, h("strong", null, `${t.prueba}.`), " ", prueba.perfil.nombre === "local" ? p.local : p.nuestra, prueba.contratos.fin > 0 && ` ${p.caduca(fecha(prueba.contratos.fin * 1000))}`),
    sin ? t.sinConexion : hayNueva && [t.versionNueva, h("button", { type: "button", clase: "boton menudo", onclick: () => location.reload() }, t.actualizarPagina)]);
}

function cambiar(foco: boolean): void {
  const p = paginaActual() || inicial;
  salir?.();
  salir = null;
  actual = p;
  pintarMarco();
  main.className = "";
  main.textContent = "";
  const pagina = paginas[p as Pagina] ?? paginaNoExiste;
  const nombre = (t.paginas as Record<string, string>)[p] ?? t.noExiste.titulo;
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
// En el móvil, con el teclado abierto se esconde la barra de abajo. Vuelve un poco después de salir del
// campo: si volviera en el acto, todo se movería entre poner el dedo y levantarlo, y se perdería el toque.
let vuelve = 0;
const escribiendo = (si: boolean) => document.body.classList.toggle("escribiendo", si);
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
  if (!d || !esPrueba(d.red)) return;
  prueba = d.red;
  const cinta = cabeza.querySelector(".cinta")!;
  cinta.className = "cinta prueba"; // sin rehacer la cabecera, que quizá alguien esté usando
  cinta.textContent = t.prueba;
  pintarFranja();
});
matchMedia("(prefers-color-scheme: dark)").addEventListener("change", pintarMarco);

// Sin conexión la página se abre igual. Dentro del programa no hace falta, y guardaría un token viejo.
if ("serviceWorker" in navigator) {
  if (local) void navigator.serviceWorker.getRegistrations().then((l) => l.forEach((r) => void r.unregister()), () => {});
  else if (isSecureContext) {
    const habia = navigator.serviceWorker.controller !== null;
    navigator.serviceWorker.addEventListener("controllerchange", () => {
      if (!habia) return;
      hayNueva = true;
      pintarFranja();
    });
    addEventListener("load", () => void navigator.serviceWorker.register("sw.js").catch(() => {}));
  }
}
