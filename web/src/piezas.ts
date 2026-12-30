// Piezas que comparten varias páginas.
import { alPortapapeles, h, ponTexto } from "./dom.ts";
import { icono } from "./iconos.ts";
import { duracion, fecha, fechaHora, fechaPlazo, t } from "./idioma.ts";
import { esquiva } from "./modelo.ts";
import { avance, AVISO, pagoDe, PLAZOS, proxima, type Situacion } from "./moneda.ts";
import type { Modelo, Red } from "./red/tipos.ts";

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

export const aparte = (texto: Contenido, ic = "info", clase = "") => h("p", { clase: `aparte ${clase}`.trim() }, icono(ic), h("span", null, texto));

/** De dónde sale la IA que contesta. */
export function fichaModelo(m: Pick<Modelo, "nombre" | "origen" | "licencia" | "parche"> | null | undefined): Contenido {
  const l = t.preguntar.lado;
  return [ficha([[l.modelo, m?.nombre], [l.creado, m?.origen], [l.licencia, m?.licencia], [l.cambios, m && (m.parche ? [m.parche.nombre, m.parche.etiqueta].filter(Boolean).join(" ") : l.ninguno)]]),
    esquiva(m) && aparte(esquiva(m))];
}

// --- La moneda, igual en todas las páginas ---

/** Un rato de la red, en DIA, escrito: «30 días». En una prueba son segundos. */
export const rato = (red: Red | null | undefined, dias: number) => duracion(dias * (red?.perfil.dia ?? 86_400));

/** Un día de la red. En una prueba dura segundos, y entonces hace falta la hora. */
const eldia = (red: Red, seg: number) => (red.perfil.dia < 86_400 ? fechaHora : fecha)(seg * 1000);

/** Cuándo cambia lo que se puede hacer con la moneda. */
export const cuandoCambia = (red: Red | null | undefined, s: Situacion) => t.moneda.estados[s.estado].cuando(s.fecha ? fechaPlazo(s.fecha * 1000) : "", rato(red, AVISO));

/** Si se puede enviar hoy y cuándo cambia, en dos o tres frases. */
export const seEnvia = (red: Red | null | undefined, s: Situacion) => `${t.moneda.estados[s.estado].frase} ${cuandoCambia(red, s)}`;

/** Cuándo llega, como pronto, lo que se haga esta semana. Sin red, cuánto se tarda desde que se abra. */
export const llegaLoDeHoy = (red: Red | null | undefined, semana: number) =>
  red ? t.moneda.pagos.esta(eldia(red, pagoDe(red, semana))) : t.moneda.pagos.sinFecha(rato(red, PLAZOS.reduce((a, d) => a + d)));

/** El próximo pago: su fecha, lo que falta y por dónde va cada plazo. explica: con las razones de cada espera. */
export function proximoPago(red: Red, ultima: number | null | undefined, explica = false): Node {
  const p = t.moneda.pagos;
  const semana = proxima(red, ultima);
  const falta = pagoDe(red, semana) - Date.now() / 1000;
  return h("div", { clase: "proximo-pago" },
    h("p", { clase: "llegan" }, icono("reloj"), h("span", null, falta > 0 ? [p.llegan(eldia(red, pagoDe(red, semana))), " ", h("strong", null, p.quedan(duracion(falta)))] : p.yaPueden)),
    tresPasos(avance(red, semana).map((x, i) => [p.plazos[i]![0]!, 100 * x, rato(red, PLAZOS[i]!), explica && p.plazos[i]![1]!])));
}

/** Tres pasos seguidos y lo que lleva hecho cada uno, de 0 a 100. null: está en ello y no se sabe cuánto falta. */
export function tresPasos(l: [nombre: string, lleva: number | null, nota: string, mas?: string | false][]): HTMLElement {
  const toca = l.findIndex((x) => x[1] === null || x[1] < 100);
  return h("ol", { clase: "tres-pasos" }, l.map(([nombre, lleva, nota, mas], i) => h("li", { "aria-current": i === toca ? "step" : null },
    h("progress", { max: 100, value: lleva === null ? null : lleva.toFixed(1), "aria-label": nombre }),
    h("strong", null, nombre), h("small", null, nota), mas && h("p", null, mas))));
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
