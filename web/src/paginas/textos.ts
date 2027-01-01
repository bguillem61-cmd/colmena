// Páginas de lectura: Cómo funciona, Empresas, Comprobar un texto, Legales y Más.
import { h, ponTexto, s, vaciar } from "../dom.ts";
import { dibujo3d, icono } from "../iconos.ts";
import { deIdioma, fechaIso, idioma, numero, pais, ponIdioma, t } from "../idioma.ts";
import { local, pedirLocal, verLocal, type EstadoLocal } from "../local.ts";
import { esquiva, modeloDeHoy, modeloNormal, pide } from "../modelo.ts";
import { aparte, cabecera, flecha, fuera, orden, panel, sello } from "../piezas.ts";
import { directorio } from "../red/directorio.ts";
import { Fallo, json } from "../red/pedir.ts";
import type { Modelo } from "../red/tipos.ts";
import { legal } from "../textos/legal.ts";

declare const NOMBRE: string; // de spec/nombres.json, al construir

type Contenido = Parameters<typeof h>[2];

/** El paquete .deb no puede llamar «red» a la orden: en Debian y Ubuntu ya hay otro programa con ese nombre. */
const enDebian = () => h("p", { clase: "tenue" }, t.ordenDeb(NOMBRE.toLowerCase()));

/** Lista con un icono delante de cada frase. */
const conIconos = (l: Contenido[], ic: string | string[], clase = "") =>
  h("ul", { clase: `puntos ${clase}`.trim() }, l.map((x, i) => h("li", null, icono(typeof ic === "string" ? ic : ic[i]!), h("span", null, x))));

const conTitulo = (l: string[][]) => l.map(([a, b]) => h("li", null, h("h3", null, a), h("p", null, b)));

/** Nombre a un lado y explicación al otro, una por renglón. */
const renglones = (l: [string, Contenido][]) => h("dl", { clase: "renglones" }, l.map(([a, b]) => h("div", null, h("dt", null, a), h("dd", null, b))));

/** De dónde sale el modelo, en una frase. */
function fraseModelo(m: Modelo | null): string {
  const o = t.preguntar.origen;
  return m ? `${o.base(m.nombre, m.origen, m.licencia)}; ${m.parche ? o.conParche([m.parche.nombre, m.parche.etiqueta].filter(Boolean).join(" ")) : o.sinCambios}.` : o.desconocido;
}

// --- Cómo funciona ---

/** El camino de un ejercicio. Cada caja lleva el número del paso que la explica. */
function dibujo(): Node {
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

/** Donde están publicadas las reglas, las preguntas y las respuestas de los exámenes. */
const DATOS = "https://github.com/bguillem61-cmd/colmena/tree/experimentos/resultados-2";

/** Lo medido: una fila por examen, con sus dos notas, lo que cambia y su margen; y, debajo, lo que no está tan bien o no se sabe. */
function medido(): HTMLElement {
  const m = t.como.medido;
  const [que, antes, despues, cambio] = m.columnas as [string, string, string, string];
  const nota = (nombre: string, x: string, clase = "") => {
    const i = h("i");
    i.style.width = `${Number(x.replace(",", "."))}%`; // la raya es adorno: el número va escrito
    return h("td", { "data-nombre": `${nombre}: ` }, h("strong", null, x), h("span", { clase: `medidor ${clase}`.trim(), "aria-hidden": "true" }, i));
  };
  return panel(m.titulo, { justo: true },
    h("p", { clase: "entradilla" }, m.entrada),
    h("table", { clase: "control medido" },
      h("thead", null, h("tr", null, [que, antes, despues, cambio].map((x) => h("th", { scope: "col" }, x)))),
      h("tbody", null, m.filas.map(([a, b, c, d]) => h("tr", null, h("th", { scope: "row" }, a!), nota(antes, b!, "antes"), nota(despues, c!), h("td", null, d!))))),
    h("div", { clase: "cuerpo pero" }, h("h3", null, m.peroTitulo), conIconos(m.pero, "info")),
    aparte([m.margen, " ", fuera(DATOS, m.ver)]));
}

export function paginaComo(raiz: HTMLElement): () => void {
  const c = t.como;
  const modelo = h("span", null, t.cargando);
  const pendiente = h("div");
  raiz.append(
    cabecera(c.titulo, c.entrada),
    panel(c.caminoTitulo, { clase: "esq", justo: true },
      h("div", { clase: "partido con-dibujo" }, dibujo(), h("ol", { clase: "pasos-grandes" }, conTitulo(c.pasos)))),
    h("section", { clase: "noche otro-camino" },
      h("div", null,
        h("h2", { clase: "gran-frase" }, c.preguntasTitulo),
        h("ol", { clase: "camino" }, c.paradas.map(([a, b], i) => h("li", null, icono(["ordenador", "nube", "ojo"][i]!), h("div", null, h("h3", null, a), h("p", null, b))))),
        conIconos(c.preguntas, ["aviso", "casa", "moneda"])),
      dibujo3d("candado")),
    panel(c.aprendeTitulo, { clase: "aprende", justo: true }, h("div", { clase: "partido" },
      h("ol", { clase: "pasos-grandes" }, conTitulo(c.aprende)),
      h("div", { clase: "quien" }, h("h3", null, c.quienTitulo), [c.quien, c.quienPrueba, c.quienRitmo].map((x) => h("p", null, x)), flecha("#/ayudar", c.quienEnlace)))),
    medido(),
    panel(c.iaTitulo, { justo: true }, renglones([...c.ia as [string, string][], [c.modeloHoy, modelo], [c.masTitulo, c.mas]])),
    h("section", { clase: "panel destaca esq aun-no" }, h("div", { clase: "partido" },
      h("div", null, h("h2", null, c.faltaTitulo), h("p", { clase: "gran-frase" }, c.faltaFrase), h("p", null, c.falta), flecha("#/estado", c.verEstado)),
      pendiente)),
  );
  void directorio().then(modeloDeHoy).then((m) => ponTexto(modelo, `${fraseModelo(m)} ${esquiva(m)}`.trim()));
  // Lo que falta por hacer se escribe una sola vez, en hechos.json, y es lo mismo que enseña «Estado».
  void json("hechos.json").then((v) => {
    const l = v.clases.find((x: any) => x.clase === "falta").puntos.map(deIdioma);
    vaciar(pendiente, sello(t.estado.clases.falta), conIconos(l, "mal", "mal"));
  }).catch(() => pendiente.remove());
  return () => {};
}

// --- Piezas de documentación ---

/** Índice de la página, a un lado en pantallas anchas. Marca lo que se está leyendo. Devuelve cómo dejar de mirarlo. */
function conIndice(raiz: HTMLElement, partes: HTMLElement[], clase = "pila"): () => void {
  const titulos = partes.map((p) => p.querySelector("h2")!);
  const enlaces = titulos.map((x) => {
    x.tabIndex = -1;
    return h("a", {
      href: location.hash,
      onclick: (e: Event) => {
        e.preventDefault(); // la dirección es la página: aquí solo se baja hasta el apartado
        x.scrollIntoView();
        x.focus({ preventScroll: true });
      },
    }, x.textContent);
  });
  const mirar = () => {
    const pasados = titulos.filter((x) => x.getBoundingClientRect().top < innerHeight * 0.35).length;
    const alFinal = innerHeight + scrollY > document.documentElement.scrollHeight - 4;
    const cual = alFinal && scrollY > 0 ? titulos.length - 1 : Math.max(0, pasados - 1);
    enlaces.forEach((a, i) => (i === cual ? a.setAttribute("aria-current", "true") : a.removeAttribute("aria-current")));
  };
  raiz.append(h("div", { clase: "con-indice" }, h("div", { clase }, partes),
    h("nav", { clase: "en-pagina panel", "aria-label": t.enEstaPagina }, h("p", null, t.enEstaPagina), h("ul", { clase: "apartados" }, enlaces.map((a) => h("li", null, a))))));
  addEventListener("scroll", mirar, { passive: true });
  mirar();
  return () => removeEventListener("scroll", mirar);
}

/** Código y, encima, dónde va. Lo que cada uno tiene que cambiar está escrito EN-MAYÚSCULAS y se resalta. */
function codigo(donde: string, texto: string): HTMLElement {
  const o = orden(texto);
  vaciar(o.querySelector("code")!, texto.split(/([A-Z]+(?:-[A-Z]+)+)/).map((x, i) => (i % 2 ? h("mark", null, x) : x)));
  return h("div", { clase: "con-nombre" }, h("p", null, donde), o);
}

// --- Empresas ---

/** El nombre que pide el puente en «model». Es el mismo que calcula nombreCorto en cmd/red/puente.go. */
export const nombreCorto = (nombre: string): string => nombre.split("(")[0]!.toLowerCase().replace(/[^a-z0-9.]+/g, "-").replace(/^-+|-+$/g, "");

export function paginaEmpresas(raiz: HTMLElement): () => void {
  const e = t.empresas;
  const tres = h("div");
  const prueba = h("div");
  const pideLocal = h("p", { clase: "tenue" });
  const medidas = (m: Modelo) => ponTexto(pideLocal, e.pideLocal(pide(m).memoria, pide(m).baja));
  medidas(modeloNormal());
  const poner = (modelo: string) => {
    vaciar(tres, codigo(e.tuPrograma, `base_url = "http://127.0.0.1:7789/v1"\napi_key  = "${e.claveAqui}"\nmodel    = "${modelo}"`));
    vaciar(prueba, codigo(e.prueba, `curl http://127.0.0.1:7789/v1/chat/completions \\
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
  const paso = (i: number, ...c: Contenido[]) => h("li", null, h("div", null, h("h3", null, e.pasos[i]![0]), h("p", null, e.pasos[i]![1])), h("div", null, c));
  raiz.append(cabecera(e.titulo, e.entrada));
  return conIndice(raiz, [
    panel(e.pasosTitulo, { clase: "esq", justo: true }, h("ol", { clase: "pasos-doc" },
      paso(0, h("a", { href: "#/ayudar", clase: "boton" }, icono("bajar"), t.descargarPrograma)),
      paso(1, codigo(e.terminal, "red puente --local"), enDebian(), pideLocal, h("p", { clase: "nota" }, e.sinLocal)),
      paso(2, tres, prueba))),
    panel(e.haceTitulo, { justo: true },
      h("div", { clase: "partido" },
        h("div", null, h("h3", null, e.funcionaTitulo), conIconos(e.funciona, "bien", "bien")),
        h("div", null, h("h3", null, e.noTitulo), conIconos(e.no, "mal", "mal"))),
      h("div", { clase: "errores" }, h("h3", null, e.erroresTitulo), renglones(e.errores as [string, string][]))),
    h("section", { clase: "panel serio" }, h("h2", null, icono("aviso"), e.avisoTitulo), h("ul", { clase: "avisos" }, e.aviso.map((x) => h("li", null, x)))),
    panel(e.servidorTitulo, {}, h("p", null, e.servidor), codigo(e.terminal, `sudo red servidor --responsable "${e.tuNombre}"`), h("p", { clase: "tenue" }, e.servidorNombre)),
    panel(e.cuentasTitulo, {}, h("p", null, e.cuentas), codigo(e.tuOrdenador, "red comprobar --epoca 0"), h("p", { clase: "tenue" }, e.cuentasUltimo)),
  ]);
}

// --- Comprobar un texto ---

export function paginaComprobar(raiz: HTMLElement): () => void {
  const c = t.comprobar;
  const caja = h("div", { clase: "pila" });
  raiz.append(cabecera(c.titulo, c.entrada), h("div", { clase: "rejilla con-lado" }, caja,
    panel(c.dirasTitulo, {},
      h("ul", { clase: "puntos" },
        h("li", { clase: "bien" }, icono("bien"), h("div", null, h("strong", null, c.si), h("p", null, c.siNota))),
        h("li", null, icono("info"), h("div", null, h("strong", null, c.no), h("p", null, c.noNota)))),
      h("p", { clase: "aparte" }, icono("aviso"), h("span", null, c.siempre, " ", c.corto)))));
  const web = () => vaciar(caja,
    panel(c.comoTitulo, { clase: "esq", justo: true },
      h("div", { clase: "cuerpo" }, h("ol", { clase: "pasos-grandes" }, conTitulo(c.pasos)), h("a", { href: "#/ayudar", clase: "boton principal" }, c.ver)),
      h("div", { clase: "cuerpo" }, h("p", null, c.conPrograma), codigo(t.empresas.tuOrdenador, "red detectar texto.txt"), enDebian())),
    h("p", { clase: "aparte suelto" }, icono("info"), h("span", null, h("strong", null, c.porQueTitulo, ". "), c.porQue)));
  if (!local) {
    web();
    return () => {};
  }
  void verLocal<EstadoLocal>("estado").then((e) => (e.funciones?.includes("detectar") ? vaciar(caja, buscador()) : web()), web);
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
  return h("section", { clase: "panel esq" }, h("div", { clase: "cuerpo" },
    h("form", { clase: "formulario", onsubmit: buscar }, h("label", { for: "texto" }, c.campo), campo, h("div", { clase: "bajo-campo" }, boton, cuantas)), sale));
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
  const soltar = conIndice(raiz, partes.map(([a, c], i) => h("section", null, h("h2", null, `${i + 1}. ${a}`), c)), "documento");
  void directorio().then((d) => {
    const vistos = new Map((d?.red.contestadores ?? []).map((c) => [`${c.responsable}|${c.contacto}`, c]));
    if (!vistos.size) return vaciar(quien, h("p", null, d ? l.contestaGente : l.sinResponsables)); // en la red de verdad la página no trae a nadie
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

export function paginaMas(raiz: HTMLElement): () => void {
  const m = t.mas;
  const r = t.resumenes;
  const fila = (ic: string, a: string, b: string) => [icono(ic), h("span", null, h("strong", null, a), h("small", null, b)), icono("punta", "icono punta")];
  const indice = (titulo: string, l: [keyof typeof r, string][]) =>
    panel(titulo, { justo: true }, h("ul", { clase: "indice" }, l.map(([k, ic]) => h("li", null, h("a", { href: `#/${k}` }, fila(ic, t.paginas[k], r[k]))))));
  raiz.append(
    cabecera(m.titulo),
    h("div", { clase: "dos" },
      indice(t.pie.saber, [["ias", "libro"], ["como", "info"], ["empresas", "codigo"], ["comprobar", "lupa"]]),
      indice(t.pie.legal, [["privacidad", "candado"], ["aviso", "empresa"], ["condiciones", "documento"]])),
    panel(m.ajustes, { justo: true }, h("ul", { clase: "indice" },
      h("li", null, h("button", { type: "button", lang: idioma === "es" ? "en" : "es", onclick: cambiarIdioma }, fila("globo", t.otroIdioma, t.otroIdiomaAyuda))),
      instalar && !local && h("li", null, h("button", { type: "button", onclick: () => void instalar?.prompt() }, fila("bajar", m.instalar, m.instalarNota))))),
  );
  return () => {};
}

export function cambiarIdioma(): void {
  ponIdioma(idioma === "es" ? "en" : "es");
  dispatchEvent(new Event("idioma"));
}

export function paginaNoExiste(raiz: HTMLElement): () => void {
  raiz.append(cabecera(t.noExiste.titulo, t.noExiste.texto), h("p", null, h("a", { href: "#/preguntar", clase: "boton principal" }, t.noExiste.volver)));
  return () => {};
}
