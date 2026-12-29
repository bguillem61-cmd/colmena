// Piezas que comparten varias páginas.
import { alPortapapeles, h, ponTexto } from "./dom.ts";
import { icono } from "./iconos.ts";
import { t } from "./idioma.ts";
import type { Modelo } from "./red/tipos.ts";

type Contenido = Parameters<typeof h>[2];

/** Cabecera de página. El título recibe el foco al llegar, para el lector de pantalla. */
export const cabecera = (titulo: string, entrada?: string) =>
  h("header", { clase: "titular" }, h("h1", { tabindex: "-1" }, titulo), entrada ? h("p", { clase: "entrada" }, entrada) : null);

/** Un panel: su título con una línea debajo y el contenido. extra va a la derecha del título. */
export const panel = (titulo: string, o: { clase?: string; id?: string; extra?: Contenido; justo?: boolean }, ...c: Contenido[]) =>
  h("section", { clase: `panel ${o.clase ?? ""}`.trim(), id: o.id },
    o.extra ? h("div", { clase: "cab-panel" }, h("h2", null, titulo), o.extra) : h("h2", null, titulo),
    o.justo ? c : h("div", { clase: "cuerpo" }, c)); // justo: el contenido llega hasta el borde (tablas y listas que se pulsan)

export const seccion = (titulo: string, ...c: Contenido[]) => panel(titulo, {}, ...c);

/** Etiqueta pequeña entre escuadras. */
export const sello = (texto: string) => h("span", { clase: "sello esq" }, texto);

/** Enlace con su flecha. */
export const flecha = (href: string, texto: string, mas: Record<string, unknown> = {}) =>
  h("a", { href, clase: "flecha-enlace", ...mas }, texto, icono("flecha"));

/** Nombre a la izquierda y valor a la derecha. */
export const ficha = (l: ([string, Contenido] | false | null | undefined)[]) =>
  h("dl", { clase: "ficha" }, l.map((x) => x && h("div", null, h("dt", null, x[0]), h("dd", null, x[1] ?? t.sinDatos))));

/** De dónde sale la IA que contesta. */
export function fichaModelo(m: Pick<Modelo, "nombre" | "origen" | "licencia" | "parche"> | null | undefined): HTMLElement {
  const l = t.preguntar.lado;
  return ficha([[l.modelo, m?.nombre], [l.creado, m?.origen], [l.licencia, m?.licencia], [l.cambios, m && (m.parche ? [m.parche.nombre, m.parche.etiqueta].filter(Boolean).join(" ") : l.ninguno)]]);
}

export const puntos = (l: string[], clase = "lista") => h("ul", { clase }, l.map((x) => h("li", null, x)));

/** Un dato con su nombre. Sin valor enseña «sin datos», nunca un cero inventado. */
export function dato(nombre: string, valor: string | null, detalle?: string | Node | null, clase = ""): HTMLElement {
  return h("div", { clase: `dato ${clase}` },
    h("dt", null, nombre),
    h("dd", { clase: valor === null ? "sin" : "" }, valor ?? t.sinDatos),
    detalle ? h("dd", { clase: "detalle" }, detalle) : null);
}

/** Una orden para copiar. */
export function orden(texto: string, etiqueta = t.copiar): HTMLElement {
  const et = h("span", null, etiqueta);
  return h("div", { clase: `orden ${texto.length > 28 ? "larga" : ""}` },
    h("pre", { tabindex: "0" }, h("code", null, texto)),
    h("button", {
      type: "button",
      clase: "boton menudo",
      onclick: async () => {
        ponTexto(et, (await alPortapapeles(texto)) ? t.copiado : t.noCopiado);
        setTimeout(() => ponTexto(et, etiqueta), 2000);
      },
    }, icono("copiar"), et));
}

/** Enlace a otra dirección. Dice que se abre fuera. */
export const fuera = (href: string, texto: Contenido, clase = "") =>
  h("a", { href, clase, target: "_blank", rel: "noopener noreferrer" }, texto, " ", icono("fuera", "icono pequeno"), h("span", { clase: "solo-lector" }, ` (${t.abreFuera})`));

export const corta = (dir: string) => `${dir.slice(0, 8)}…${dir.slice(-6)}`;

export const cargando = () => h("p", { clase: "tenue cargando", role: "status" }, t.cargando);
