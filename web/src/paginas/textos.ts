// Páginas de lectura: Empresas, Comprobar un texto, Legales y Más.
import { deIA } from "../ajenos.ts";
import { h, ponTexto, s, vaciar } from "../dom.ts";
import { guia } from "../guias.ts";
import { dibujo3d, icono } from "../iconos.ts";
import { fechaIso, idioma, numero, pais, ponIdioma, t } from "../idioma.ts";
import { local, pedirLocal, verLocal, type EstadoLocal } from "../local.ts";
import { modeloDeHoy, modeloNormal, pide } from "../modelo.ts";
import { leerSituacion } from "../moneda.ts";
import { cabecera, flecha, frases, orden, plegado, sello } from "../piezas.ts";
import { directorio, noHayRed } from "../red/directorio.ts";
import { lasIas } from "../red/ias.ts";
import { Fallo } from "../red/pedir.ts";
import type { Modelo } from "../red/tipos.ts";
import { elegirTema, temaActual } from "../tema.ts";
import { legal } from "../textos/legal.ts";
import { alLlegar } from "../vida.ts";

declare const NOMBRE: string; // de spec/nombres.json, al construir

type Contenido = Parameters<typeof h>[2];

/** El paquete .deb no puede llamar «red» a la orden: en Debian y Ubuntu ya hay otro programa con ese nombre. */
const enDebian = () => h("p", { clase: "tenue" }, t.ordenDeb(NOMBRE.toLowerCase()));

/** Lista con un icono delante de cada frase. */
export const conIconos = (l: Contenido[], ic: string | string[], clase = "") =>
  h("ul", { clase: `puntos ${clase}`.trim() }, l.map((x, i) => h("li", null, icono(typeof ic === "string" ? ic : ic[i]!), h("span", null, x))));

export const conTitulo = (l: string[][]) => l.map(([a, b]) => h("li", null, h("h3", null, a), h("p", null, b)));

/** Nombre a un lado y explicación al otro, una por renglón. */
export const renglones = (l: [string, Contenido][]) => h("dl", { clase: "renglones" }, l.map(([a, b]) => h("div", null, h("dt", null, a), h("dd", null, b))));

/** De dónde sale el modelo, en una frase. */
export function fraseModelo(m: Modelo | null): string {
  const o = t.preguntar.origen;
  return m ? `${o.base(m.nombre, m.origen, m.licencia)}; ${m.parche ? o.conParche([m.parche.nombre, m.parche.etiqueta].filter(Boolean).join(" ")) : o.sinCambios}.` : o.desconocido;
}

// --- Cómo funciona ---

/** El camino de un ejercicio. Cada caja lleva el número del paso que la explica. */
export function dibujo(): Node {
  const d = t.como.d;
  const caja = (n: number, x: number, y: number, w: number, alto: number, clase: string, ...dentro: (Node | Node[])[]) =>
    s("g", { clase: `caja-dibujo ${clase}`, transform: `translate(${x} ${y})` }, s("rect", { width: w, height: alto }), s("text", { x: 9, y: 18, clase: "numero" }, n), dentro);
  const texto = (x: number, y: number, q: string, clase = "") => s("text", { x, y, clase, "text-anchor": "middle" }, q);
  const trazo = (x: number, y: number, p: string, clase = "") => s("path", { d: p, clase, transform: `translate(${x} ${y})` });
  const via = (p: string) => s("path", { d: p, clase: "flecha", "marker-end": "url(#punta)" });
  const pantalla = "M-23-17H23V13H-23zM-9 21H9M0 13V21";
  const celda = "M0-13L11.3-6.5V6.5L0 13-11.3 6.5V-6.5z";
  return h("figure", { clase: "dibujo" }, s(
    "svg",
    { viewBox: "0 0 264 426", role: "img", "aria-label": t.como.dibujo },
    s("defs", null, s("marker", { id: "punta", viewBox: "0 0 8 8", refX: 8, refY: 4, markerWidth: 7, markerHeight: 7, orient: "auto" }, s("path", { d: "M0 0L8 4L0 8z", clase: "punta-flecha" }))),
    caja(1, 32, 1, 200, 60, "sorteo", trazo(48, 30, "M0-17L15-8.5V8.5L0 17-15 8.5V-8.5zM-15-8.5L0 0 15-8.5M0 0V17"), trazo(48, 30, "M0-8.5h0M-11.2-2h0M-3.8 10.6h0M3.8 2.2h0M7.5 4.3h0M11.2 6.4h0", "puntos-dado"), texto(130, 35, d.sorteo)),
    via("M132 61V77H60V95"), via("M132 77H204V95"),
    caja(2, 1, 96, 118, 104, "", trazo(59, 41, pantalla), trazo(59, 41, "M-15-9H5M-15-2H13M-15 5H-2", "fuerte"), texto(59, 88, d.resuelve)),
    caja(3, 145, 96, 118, 104, "", trazo(59, 41, pantalla), trazo(59, 41, "M-9-2L-2 5 10-8", "fuerte"), texto(59, 88, d.repasa)),
    via("M119 148H144"),
    via("M60 200V216H132V234"), s("path", { d: "M204 200V216H132", clase: "flecha" }),
    caja(4, 1, 235, 262, 104, "", Array.from({ length: 9 }, (_, i) => trazo(27 + i * 26, 38, celda, i < 6 ? "llena" : "")), texto(131, 74, d.puestos), texto(131, 91, d.seis, "menor")),
    via("M132 339V365"),
    caja(5, 32, 366, 200, 59, "publico", trazo(48, 29.5, "M-13-17H13V17H-13z"), trazo(48, 29.5, "M-7-9H7M-7-3H7M-7 3H7M-7 9H2", "fuerte"), texto(130, 34, d.publica)),
  ));
}

// --- Piezas de documentación ---

/** Índice de la página, a un lado en pantallas anchas. Marca lo que se está leyendo. Devuelve cómo dejar de mirarlo. */
function conIndice(raiz: HTMLElement, partes: HTMLElement[], clase = "pila"): () => void {
  const titulos = partes.map((p) => p.querySelector("h2")!);
  const hacia = (x: HTMLElement) => h("a", {
    href: location.hash,
    onclick: (e: Event) => {
      e.preventDefault(); // la dirección es la página: aquí solo se baja hasta el apartado
      x.scrollIntoView();
      x.focus({ preventScroll: true });
    },
  }, x.textContent);
  for (const x of titulos) x.tabIndex = -1;
  const enlaces = titulos.map(hacia);
  const mirar = () => {
    const pasados = titulos.filter((x) => x.getBoundingClientRect().top < innerHeight * 0.35).length;
    const alFinal = innerHeight + scrollY > document.documentElement.scrollHeight - 4;
    const cual = alFinal && scrollY > 0 ? titulos.length - 1 : Math.max(0, pasados - 1);
    enlaces.forEach((a, i) => (i === cual ? a.setAttribute("aria-current", "true") : a.removeAttribute("aria-current")));
  };
  // En el móvil no cabe a un lado: va arriba, plegado.
  raiz.append(h("details", { clase: "panel indice-plegado" }, h("summary", null, icono("documento"), h("span", { clase: "crece" }, t.enEstaPagina)), h("ol", { clase: "sin-punto" }, titulos.map((x) => h("li", null, hacia(x))))),
    h("div", { clase: "con-indice" }, h("div", { clase }, partes),
    h("nav", { clase: "en-pagina panel", "aria-label": t.enEstaPagina }, h("p", null, t.enEstaPagina), h("ul", { clase: "apartados" }, enlaces.map((a) => h("li", null, a))))));
  addEventListener("scroll", mirar, { passive: true });
  mirar();
  return () => removeEventListener("scroll", mirar);
}

/** Código y, encima, dónde va. Lo que cada uno tiene que cambiar está escrito EN-MAYÚSCULAS y se resalta. */
function codigo(donde: string | Node, texto: string): HTMLElement {
  const o = orden(texto);
  vaciar(o.querySelector("code")!, texto.split(/([A-Z]+(?:-[A-Z]+)+)/).map((x, i) => (i % 2 ? h("mark", null, x) : x)));
  return h("div", { clase: "va-en" }, typeof donde === "string" ? h("p", null, donde) : donde, o);
}

// --- Empresas ---

/** El nombre que pide el puente en «model». Es el mismo que calcula nombreCorto en cmd/red/puente.go. */
export const nombreCorto = (nombre: string): string => nombre.split("(")[0]!.toLowerCase().replace(/[^a-z0-9.]+/g, "-").replace(/^-+|-+$/g, "");

/** Los dos caminos de una pregunta: con «--local» no sale del servidor; sin él, sale y la puede leer otro. En cada parada, una celda. Las líneas son adorno: lo dice el texto. */
function caminos(): HTMLElement {
  const e = t.empresas;
  const nodo = h("section", { clase: "panel caminos" }, h("h2", null, e.caminosTitulo),
    h("div", { clase: "ruta" }, h("p", null, icono("codigo"), h("strong", null, e.miPrograma)), h("i", { "aria-hidden": "true" }), h("p", { clase: "puente" }, icono("enchufe"), h("strong", null, e.tuPuente)),
      s("svg", { viewBox: "0 0 100 100", preserveAspectRatio: "none", "aria-hidden": "true" }, s("path", { d: "M0 50H50V25H100M50 50V75H100" })), // en mesa; en el móvil, la línea baja por la izquierda
      h("ul", { clase: "sin-punto" }, e.caminos.map(([como, quien, sale], i) => h("li", { clase: i ? "fuera" : "dentro" }, icono(i ? "ojo" : "candado"), h("div", null, h("small", null, como), h("strong", null, quien), h("p", null, sale)))))));
  alLlegar(nodo, () => nodo.classList.add("visto"));
  return nodo;
}

export function paginaEmpresas(raiz: HTMLElement): () => void {
  const e = t.empresas;
  const tres = h("div");
  const prueba = h("div");
  const pideLocal = h("p", { clase: "tenue" });
  const medidas = (m: Modelo) => ponTexto(pideLocal, e.pideLocal(pide(m).memoria, pide(m).baja));
  medidas(modeloNormal());
  const poner = (modelo: string) => {
    vaciar(tres, codigo(h("h2", null, e.tresTitulo), `base_url = "http://127.0.0.1:7789/v1"\napi_key  = "${e.claveAqui}"\nmodel    = "${modelo}"`), dibujo3d("pregunta"));
    vaciar(prueba, codigo(e.terminal, `curl http://127.0.0.1:7789/v1/chat/completions \\
  -H "Authorization: Bearer ${e.claveAqui}" \\
  -H "Content-Type: application/json" \\
  -d '{
    "model": "${modelo}",
    "messages": [
      {"role": "user", "content": "${e.ejemploPregunta}"}
    ],
    "stream": true
  }'`));
  };
  poner(e.modeloAqui);
  void directorio().then(modeloDeHoy).then((m) => {
    if (!m) return;
    poner(nombreCorto(m.nombre));
    if (m.bytes) medidas(m);
  });
  const paso = (i: number, ...c: Contenido[]) => h("li", null, h("h3", null, e.pasos[i]![0]), e.pasos[i]![1] && h("p", null, e.pasos[i]![1]), c);
  raiz.append(
    cabecera(e.titulo, e.entrada),
    h("div", { clase: "por-zonas empresas" },
      h("section", { clase: "cosmos esq tres-lineas" }, tres, h("div", { clase: "sin-contrato", role: "note" }, icono("aviso"), h("p", null, h("strong", null, e.avisoTitulo), " ", e.aviso))),
      h("section", { clase: "panel" }, h("h2", null, e.pasosTitulo), h("ol", { clase: "zonas" },
        paso(0, flecha("#/ayudar", t.descargarPrograma)), paso(1, pideLocal, orden("red puente --local"), h("p", { clase: "letra-menuda" }, e.conDeb(NOMBRE.toLowerCase()))), paso(2))),
      caminos()),
    h("div", { clase: "plegados en-dos" },
      plegado("curl", e.prueba, e.pruebaConclusion, { ic: "enviar" }, prueba),
      plegado("que-sabe", e.haceTitulo, e.haceConclusion, { ic: "bien" },
        h("div", { clase: "partido" }, h("div", null, h("h3", null, e.funcionaTitulo), conIconos(e.funciona, "bien", "bien")), h("div", null, h("h3", null, e.noTitulo), conIconos(e.no, "mal", "mal")))),
      plegado("si-va-mal", e.erroresTitulo, e.erroresConclusion, { ic: "aviso", clase: "errores" }, renglones(e.errores as [string, string][])),
      plegado("tu-servidor", e.servidorTitulo, e.servidorConclusion, { ic: "nube" }, h("p", null, e.servidor),
        codigo(e.terminal, `sudo ./red servicio poner servidor --responsable "${e.tuNombre}"`), h("p", null, e.servidorSigue), codigo(e.servidorVer, "sudo ./red servicio ver"), guia("montar-una-puerta.md", e.servidorGuia)),
      plegado("cuentas", e.cuentasTitulo, e.cuentasConclusion, { ic: "lupa" }, h("p", null, e.cuentas), codigo(e.tuOrdenador, "red comprobar --epoca 0"), h("p", { clase: "tenue" }, e.cuentasUltimo))));
  return () => {};
}

// --- Comprobar un texto ---

/** Una frase cualquiera en la que se encienden las palabras que llevan la marca, una detrás de otra; encima, qué es eso. Es adorno: la marca de verdad no se ve. */
function textoConMarca(): HTMLElement {
  const frase = h("p", { clase: "con-marca" }, t.comprobar.muestra.map((x, i) => {
    if (i % 2 === 0) return x;
    const e = h("i", null, x);
    e.style.setProperty("--n", String(i));
    return e;
  }));
  alLlegar(frase, () => frase.classList.add("visto"));
  return h("div", { clase: "cosmos esq texto-luz", "aria-hidden": "true" }, h("div", null, sello(t.comprobar.ejemplo), frase), dibujo3d("examen"));
}

export function paginaComprobar(raiz: HTMLElement): () => void {
  const c = t.comprobar;
  const diras = h("section", { clase: "panel diras" }, h("h2", null, c.dirasTitulo),
    h("ul", { clase: "zonas" },
      h("li", { clase: "bien" }, icono("bien"), h("h3", null, c.si), h("p", null, c.siNota)),
      h("li", null, icono("info"), h("h3", null, c.no), h("p", null, c.noNota)),
      h("li", null, icono("aviso"), h("h3", null, c.noPrueba), h("p", null, c.noPruebaNota))),
    h("p", { clase: "pie-de-panel" }, c.corto));
  const zonas = h("div", { clase: "por-zonas comprobar" }, textoConMarca(), diras);
  const mas = h("div", { clase: "plegados en-dos", hidden: true });
  raiz.append(cabecera(c.titulo, c.entrada), zonas, mas);
  const web = () => {
    zonas.insertBefore(h("section", { clase: "panel" }, h("h2", null, c.comoTitulo), h("ol", { clase: "zonas" }, conTitulo(c.pasos)), h("div", { clase: "cuerpo" }, h("a", { href: "#/ayudar", clase: "boton principal gordo" }, c.ver))), diras);
    vaciar(mas,
      plegado("con-orden", c.ordenTitulo, h("code", null, "red detectar texto.txt"), { ic: "codigo" }, h("p", null, c.conPrograma), codigo(t.empresas.tuOrdenador, "red detectar texto.txt"), enDebian()),
      plegado("por-que-no", c.porQueTitulo, c.porQueConclusion, { ic: "info" }, h("p", null, c.porQue)));
    mas.hidden = false;
  };
  if (!local) {
    web();
    return () => {};
  }
  void verLocal<EstadoLocal>("estado").then((e) => (e.funciones?.includes("detectar") ? void zonas.insertBefore(buscador(), diras) : web()), web);
  return () => {};
}

/** Dentro del programa: se pega el texto y él mismo busca la marca. */
function buscador(): Node {
  const c = t.comprobar;
  const campo = h("textarea", { id: "texto", rows: 10, placeholder: c.pista, maxlength: 200000 });
  const cuantas = h("span", { clase: "tenue" });
  const sale = h("div", { role: "status" });
  const boton = h("button", { type: "submit", clase: "boton principal" }, icono("lupa"), c.boton);
  const contar = () => {
    const n = campo.value.trim().split(/\s+/).filter(Boolean).length;
    ponTexto(cuantas, `${c.palabras(numero(n))}. ${c.corto}`);
  };
  campo.addEventListener("input", contar);
  contar();
  const buscar = async (ev: Event) => {
    ev.preventDefault();
    if (!campo.value.trim()) return campo.focus();
    boton.disabled = true;
    vaciar(sale, h("p", { clase: "tenue" }, c.buscando));
    try {
      const r = await pedirLocal<{ fichas: number; resultado: string }>("detectar", { texto: campo.value }, 120_000);
      const si = r.resultado === "lleva_marca";
      vaciar(sale, h("div", { clase: `veredicto ${si ? "bien" : ""}` }, icono(si ? "bien" : "info"), h("div", null,
        h("p", { clase: "gran-frase" }, si ? c.si : c.no), h("p", null, si ? c.siNota : c.noNota), h("p", { clase: "tenue" }, c.fichas(numero(r.fichas))), h("p", { clase: "tenue" }, c.siempre))));
    } catch (x) {
      vaciar(sale, h("p", { clase: "nota mal" }, x instanceof Fallo && x.message !== x.codigo ? x.message : t.preguntar.errores.programa));
    }
    boton.disabled = false;
  };
  return h("section", { clase: "panel" }, h("h2", null, h("label", { for: "texto" }, c.campo)),
    h("form", { clase: "cuerpo formulario", onsubmit: buscar }, campo, h("div", { clase: "bajo-campo" }, boton, cuantas)), sale);
}

// --- Legales ---

/** Resalta lo que falta: todo lo que va entre corchetes. */
const conHuecos = (x: string) => x.split(/(\[[^\]]+\])/).map((p) => (p[0] === "[" ? h("mark", null, p) : p));

/** Lo que va antes de los dos puntos dice de qué trata la frase: en negrita se encuentra de un vistazo. */
const parrafo = (x: string) => {
  const m = /^([^:.[\]]{3,50}:) (.*)$/.exec(x);
  return h("p", null, m ? [h("strong", null, m[1]), " ", conHuecos(m[2]!)] : conHuecos(x));
};

export const paginaLegal = (cual: "privacidad" | "aviso" | "condiciones") => (raiz: HTMLElement) => {
  const l = t.legal;
  const doc = legal[idioma][cual];
  const quien = h("div", null, h("p", null, t.cargando));
  const partes: [string, Contenido][] = doc.secciones.map(([a, p]) => [a, p.map(parrafo)]);
  if (cual !== "condiciones") partes.splice(1, 0, [l.hoyResponde, quien]); // junto a quién es responsable
  raiz.append(
    cabecera(t.paginas[cual], `${l.actualizado}: ${fechaIso(doc.revisado)}`),
    h("div", { clase: "borrador", role: "note" }, icono("aviso"), h("div", null, h("strong", null, l.borrador), h("p", null, l.borradorNota))));
  const soltar = conIndice(raiz, partes.map(([a, c], i) => h("section", null, h("h2", null, h("span", { clase: "num" }, `${i + 1}.`), ` ${a}`), c)), "documento");
  void directorio().then((d) => {
    const vistos = new Map((d?.red.contestadores ?? []).map((c) => [`${c.responsable}|${c.contacto}`, c]));
    if (!vistos.size) return vaciar(quien, h("p", null, d ? l.contestaGente : noHayRed() ? l.sinResponsables : t.estado.noSeSabeAhora)); // en la red de verdad la página no trae a nadie
    const paises = (r: string) => [...new Set(d!.red.contestadores.filter((c) => c.responsable === r).map((c) => pais(c.pais)))].filter(Boolean).join(", ");
    vaciar(quien, h("ul", { clase: "filas" }, [...vistos.values()].map((c) => h("li", null, h("span", { clase: "crece" },
      h("strong", null, `${l.responsable}: ${c.responsable || t.sinDatos}`),
      h("small", null, `${l.contacto}: ${c.contacto || t.sinDatos} · ${l.pais}: ${paises(c.responsable) || t.sinDatos}`))))));
  });
  return soltar;
};

// --- Más ---

let instalar: (Event & { prompt(): Promise<unknown> }) | null = null;
if (typeof window !== "undefined") {
  window.addEventListener("beforeinstallprompt", (e) => {
    e.preventDefault();
    instalar = e as typeof instalar;
  });
}

/** Todo a la vista y sin plegar nada. En las dos primeras, la segunda línea dice lo de hoy en cuanto se sabe. */
export function paginaMas(raiz: HTMLElement): () => void {
  const m = t.mas;
  const r = t.resumenes;
  const notas = new Map<string, HTMLElement>();
  const fila = (k: keyof typeof r, ic: string) => {
    const nota = h("small", null, r[k]);
    notas.set(k, nota);
    return h("li", null, h("a", { href: `#/${k}` }, icono(ic), h("span", null, h("strong", null, t.paginas[k]), nota), icono("punta", "icono punta")));
  };
  const tema = h("button", { type: "button", clase: "boton", onclick: () => (elegirTema(temaActual() === "oscuro" ? "claro" : "oscuro"), ponerTema()) });
  const ponerTema = () => {
    const a = temaActual() === "oscuro" ? "claro" : "oscuro";
    vaciar(tema, icono(a === "claro" ? "sol" : "luna"), h("span", null, m.colores[a]));
  };
  ponerTema();
  addEventListener("tema", ponerTema);
  const legales = (["privacidad", "aviso", "condiciones"] as const).map((k) => h("li", null, h("a", { href: `#/${k}` }, t.paginas[k])));
  raiz.append(h("div", { clase: "pantalla-mas" },
    cabecera(m.titulo),
    h("ul", { clase: "indice panel" }, fila("ias", "ias"), local ? fila("como", "como") : fila("moneda", "moneda"), fila("empresas", "codigo"), fila("comprobar", "lupa")),
    h("div", { clase: "panel" },
      h("ul", { clase: "legales", "aria-label": t.pie.legal }, legales),
      h("div", { clase: "a-medias" },
        h("button", { type: "button", clase: "boton", lang: idioma === "es" ? "en" : "es", title: t.otroIdiomaAyuda, onclick: cambiarIdioma }, icono("globo"), h("span", null, t.otroIdioma)), tema,
        instalar && !local && h("button", { type: "button", clase: "boton", title: m.instalarNota, onclick: () => void instalar?.prompt() }, icono("bajar"), h("span", null, m.instalar)))),
    h("p", { clase: "letra-menuda" }, m.primera)));
  let sigue = true;
  const pon = (k: string, texto: string) => sigue && notas.has(k) && vaciar(notas.get(k)!, frases(texto));
  void directorio().then((d) => {
    if (!d) return;
    void lasIas(d).then((l) => {
      const ella = l?.find((x) => x.contesta);
      if (ella) pon("ias", m.ias(deIA(ella.nombre, ella.id.slice(0, 12), ella.cuenta !== ""), l!.length - 1));
    }, () => {});
    void leerSituacion(d.red).then((s) => s.estado !== "sin_leer" && pon("moneda", m.moneda(t.moneda.estados[s.estado].nombre.toLowerCase())));
  });
  return () => {
    sigue = false;
    removeEventListener("tema", ponerTema);
  };
}

export function cambiarIdioma(): void {
  ponIdioma(idioma === "es" ? "en" : "es");
  dispatchEvent(new Event("idioma"));
}

export function paginaNoExiste(raiz: HTMLElement): () => void {
  raiz.append(cabecera(t.noExiste.titulo, t.noExiste.texto), h("p", null, h("a", { href: "#/preguntar", clase: "boton principal" }, t.noExiste.volver)));
  return () => {};
}
