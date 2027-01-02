// Piezas que comparten varias páginas.
import { alPortapapeles, h, ponTexto, s, vaciar } from "./dom.ts";
import { icono } from "./iconos.ts";
import { duracion, fecha, fechaHora, fechaPlazo, numero, t } from "./idioma.ts";
import { esquiva } from "./modelo.ts";
import { avance, AVISO, pagoDe, PLAZOS, proxima, type Situacion } from "./moneda.ts";
import { noHayRed } from "./red/directorio.ts";
import { nombreAjeno } from "./red/nombres.ts";
import type { Modelo, Red } from "./red/tipos.ts";
import { alLlegar, quieto } from "./vida.ts";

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
  return [ficha([[l.modelo, m && nombreAjeno(m.nombre)], [l.creado, m && nombreAjeno(m.origen)], [l.licencia, m && nombreAjeno(m.licencia)], [l.cambios, m && (m.parche ? [m.parche.nombre, m.parche.etiqueta].filter(Boolean).join(" ") : l.ninguno)]]),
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

/** Cuándo llega, como pronto, lo que se haga esta semana. Sin red, cuánto se tarda desde que se abra; si es que no se llega a ella, que no se sabe. */
export const llegaLoDeHoy = (red: Red | null | undefined, semana: number) =>
  red ? t.moneda.pagos.esta(eldia(red, pagoDe(red, semana))) : noHayRed() ? t.moneda.pagos.sinFecha(rato(red, PLAZOS.reduce((a, d) => a + d))) : t.estado.noSeSabeAhora;

/** Cuándo llega el pago de una semana, como pronto, y cuánto falta. */
export function cuandoPaga(red: Red, semana: number): Contenido {
  const p = t.moneda.pagos;
  const falta = pagoDe(red, semana) - Date.now() / 1000;
  return falta > 0 ? [p.llegan(eldia(red, pagoDe(red, semana))), entre(), h("strong", { clase: "frase" }, p.quedan(duracion(falta)))] : p.yaPueden;
}

/** El próximo pago: su fecha, lo que falta y por dónde va, con la misma línea que en «Moneda». */
export function proximoPago(red: Red, ultima: number | null | undefined): Node {
  const semana = proxima(red, ultima);
  return h("div", { clase: "proximo-pago" },
    h("p", { clase: "llegan" }, icono("reloj"), h("span", null, cuandoPaga(red, semana))),
    lineaDePago(red, semana));
}

/** Tres pasos seguidos y lo que lleva hecho cada uno, de 0 a 100. null: está en ello y no se sabe cuánto falta. */
export function tresPasos(l: [nombre: string, lleva: number | null, nota: string][]): HTMLElement {
  const toca = l.findIndex((x) => x[1] === null || x[1] < 100);
  return h("ol", { clase: "tres-pasos" }, l.map(([nombre, lleva, nota], i) => h("li", { "aria-current": i === toca ? "step" : null },
    h("progress", { max: 100, value: lleva === null ? null : lleva.toFixed(1), "aria-label": nombre }),
    h("strong", null, nombre), h("small", null, nota))));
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

// --- Plegados ---

/** Los que se han abierto, mientras no se cierre la página: al volver o al repintar siguen como estaban. */
const abiertos = new Set<string>();

/** El espacio entre dos trozos. Va aparte porque Safari y Firefox se comen el que cae al final de una línea: al copiar saldría «prueba:sus». */
export const entre = () => h("span", { clase: "entre" }, " ");

/** Un texto con cada frase en su trozo: la que cabe entera en una línea no se parte. Lo que se lee, se copia y se oye es lo mismo. */
export const frases = (texto: string): Contenido[] => (texto.match(/.+?(?:[.!?»](?= [A-ZÁÉÍÓÚÑ¿¡«])|$)/g) ?? [texto]).flatMap((x, i) => [i > 0 && entre(), h("span", { clase: "frase" }, x.trim())]);

/** Un bloque plegado con su conclusión a la vista: quien no lo abre se entera igual de lo que dice. */
export function plegado(id: string, titulo: string, conclusion: Contenido, o: { clase?: string; ic?: string }, ...c: Contenido[]): HTMLDetailsElement {
  const d = h("details", { clase: `plegado ${o.clase ?? ""}`.trim(), id: `p-${id}` },
    h("summary", null, o.ic && icono(o.ic), h("span", { clase: "crece" }, h("h2", null, titulo), conclusion ? h("small", null, conclusion) : null)),
    h("div", { clase: "dentro" }, c));
  d.open = abiertos.has(id);
  d.addEventListener("toggle", () => void (d.open ? abiertos.add(id) : abiertos.delete(id)));
  return d;
}

// --- El panal ---

export const CELDA = "M0-1L.866-.5V.5L0 1-.866.5V-.5z";
/** Los sitios de un panal de anillos alrededor del centro, del centro hacia fuera y en el sentido del reloj. */
export function sitios(anillos: number): [x: number, y: number][] {
  const r: [number, number][] = [[0, 0]];
  const pasos = [[1, 0], [0, 1], [-1, 1], [-1, 0], [0, -1], [1, -1]] as const; // en coordenadas de hexágono
  for (let k = 1; k <= anillos; k++) {
    let [q, z] = [0, -k];
    for (const [dq, dz] of pasos) for (let i = 0; i < k; i++) {
      r.push([Math.sqrt(3) * (q + z / 2), 1.5 * z]);
      q += dq;
      z += dz;
    }
  }
  return r;
}

const MAX_ANILLOS = 4;
/** Cuántos anillos hacen falta para n celdas alrededor de la central. Con pocas, dos: que se vea que caben más. */
export const anillosPara = (n: number) => {
  for (let k = 2; k < MAX_ANILLOS; k++) if (3 * k * (k + 1) >= n) return k;
  return MAX_ANILLOS;
};

/** Cuántos ordenadores vale cada celda encendida: uno, hasta que no caben. */
export const porCelda = (n: number) => Math.max(1, Math.ceil(n / (3 * MAX_ANILLOS * (MAX_ANILLOS + 1))));

let panales = 0;
/** La red dibujada: en el centro, la IA; alrededor, una celda encendida por cada ordenador que ayuda. Es adorno: la cifra va escrita al lado. */
export function panal(n: number): SVGElement {
  const id = `n${++panales}`;
  const k = anillosPara(n);
  const van = Math.ceil(n / porCelda(n));
  const R = (k * 2 + 1) * 0.866 + 0.15;
  const alto = k * 1.5 + 1.15;
  const celdas = sitios(k).map(([x, y], i) => {
    const clase = i === 0 ? "centro" : i <= van ? "viva" : "";
    const g = s("path", { d: CELDA, clase, fill: clase ? `url(#${id})` : "none", transform: `translate(${x.toFixed(3)} ${y.toFixed(3)}) scale(.9)` });
    if (clase === "viva") g.style.setProperty("--i", String(i));
    return g;
  });
  return s("svg", { clase: "panal", viewBox: `${-R} ${-alto} ${2 * R} ${2 * alto}`, "aria-hidden": "true", focusable: "false" },
    s("defs", null, s("linearGradient", { id, x1: 0, y1: 0, x2: 1, y2: 1 }, s("stop", { offset: 0, clase: "luz" }), s("stop", { offset: 1, clase: "sombra" }))),
    celdas,
    s("path", { clase: "boca", d: "M-.42-.34H.42V.2H.02L-.24 .46V.2H-.42z" }));
}

// --- Cosas que cambian solas: Estado, Las IA, Ayudar y Moneda ---

/** La persona está dentro de esa caja: la tiene con el teclado o ha seleccionado algo. */
function dentro(caja: Element): boolean {
  const s = getSelection();
  return caja.contains(document.activeElement) || (s !== null && !s.isCollapsed && s.rangeCount > 0 && s.getRangeAt(0).intersectsNode(caja));
}

const pintado = new WeakMap<Element, string>();

/**
 * Cambia lo que enseña una caja, y solo si es otra cosa: así no se pierden el foco, lo seleccionado ni el sitio de quien usa lector de pantalla.
 * Si la persona está dentro, espera a la próxima vez. Las demás cajas no esperan por ella.
 */
export function cambia(caja: Element, ...hijos: Contenido[]): void {
  const nuevo = h("div", null, hijos);
  const firma = nuevo.innerHTML;
  if (pintado.get(caja) === firma || (pintado.has(caja) && dentro(caja))) return;
  pintado.set(caja, firma);
  vaciar(caja, [...nuevo.childNodes]);
}

/** Un plegado que no se rehace nunca: cambian su conclusión y lo de dentro, cada uno por su lado. Abrirlo no para nada. */
export function plegadoVivo(id: string, titulo: string, o: { clase?: string; ic?: string }) {
  const nodo = plegado(id, titulo, " ", o);
  const [conclusion, interior] = [nodo.querySelector("small")!, nodo.querySelector(".dentro")!];
  return {
    nodo,
    poner(frase: Contenido, ...c: Contenido[]): void {
      cambia(conclusion, frase);
      cambia(interior, c);
    },
  };
}

/** Una cifra que sube hasta la suya al llegar a ella. Después, si cambia, va de una a otra. dec: con cuántos decimales. null: no se sabe. */
export function cifraViva(dec = 0) {
  const nodo = h("strong", null, "–");
  const por = 10 ** dec;
  let va = 0; // la que se ve
  let meta: number | null = null;
  let vista = false;
  let cuadro = 0;
  const correr = () => {
    cancelAnimationFrame(cuadro);
    const fin = meta;
    if (fin === null) return ponTexto(nodo, "–");
    const [desde, t0] = [va, performance.now()];
    const paso = (ahora: number) => {
      const x = quieto() || document.hidden ? 1 : Math.min(1, (ahora - t0) / 900);
      va = Math.round((desde + (fin - desde) * (1 - (1 - x) ** 3)) * por) / por;
      ponTexto(nodo, numero(va, dec));
      if (x < 1) cuadro = requestAnimationFrame(paso);
    };
    paso(t0);
  };
  return {
    nodo,
    poner(n: number | null): void {
      if (n === meta) return;
      meta = n;
      if (vista) return correr();
      if (n === null) return;
      vista = true;
      const r = nodo.getBoundingClientRect();
      if (r.height && r.top < innerHeight && r.bottom > 0) return correr();
      ponTexto(nodo, numero(n, dec)); // mientras nadie la ve, entera: se busca y se copia igual
      alLlegar(nodo, correr);
    },
  };
}

/** Deja dentro de una caja esas piezas, en ese orden. Las que ya están en su sitio no se mueven: moverlas quita el foco. */
export function coloca(en: Element, l: Node[]): void {
  for (const x of [...en.childNodes]) if (!l.includes(x)) en.removeChild(x);
  l.forEach((x, i) => en.childNodes[i] !== x && en.insertBefore(x, en.childNodes[i] ?? null));
}

/** Las celdas de más allá del panal, hasta llenar un campo de 2X por 2Y, y a cuántos anillos queda cada una. Son sitio libre: se pierden hacia los lados. */
function campo(k: number, X: number, Y: number): [x: number, y: number, lejos: number][] {
  const r: [number, number, number][] = [];
  const Z = Math.ceil(Y / 1.5);
  for (let z = -Z; z <= Z; z++) for (let q = Math.ceil(-X / 1.732 - z / 2); q <= X / 1.732 - z / 2; q++) {
    const anillo = Math.max(Math.abs(q), Math.abs(z), Math.abs(q + z));
    if (anillo > k) r.push([Math.sqrt(3) * (q + z / 2), 1.5 * z, anillo - k]);
  }
  return r;
}

/**
 * La red dibujada, para tenerla delante: se enciende celda a celda una vez y se queda quieta. Si entra otro ordenador, se enciende la suya y las demás
 * no se tocan. ensenan y examinan: cuántos hay de cada, con su color. La siguiente celda libre va a rayas: es el sitio de quien mira.
 */
export function panalVivo() {
  const nodo = h("div", { clase: "dibujo-panal", "aria-hidden": "true" });
  let anillos = -1;
  let celdas: Element[] = [];
  return {
    nodo,
    poner(ensenan: number, examinan: number): void {
      const n = ensenan + examinan;
      const k = anillosPara(n);
      if (k !== anillos) {
        anillos = k;
        const alto = k * 1.5 + 1.9;
        const ancho = alto * 3; // de sobra: por alto se ve siempre entero, y por ancho, hasta donde llegue la caja
        const id = `v${++panales}`;
        celdas = sitios(k).map(([x, y], i) => {
          const g = s("path", { d: CELDA, clase: i ? "" : "centro", fill: `url(#${id})`, transform: `translate(${x.toFixed(3)} ${y.toFixed(3)}) scale(.9)` });
          g.style.setProperty("--i", String(i));
          return g;
        });
        const libres = campo(k, ancho, alto).map(([x, y, lejos]) => s("path", { d: CELDA, clase: "libre", opacity: (0.55 ** lejos).toFixed(3), transform: `translate(${x.toFixed(3)} ${y.toFixed(3)}) scale(.9)` }));
        vaciar(nodo, s("svg", { clase: "panal vivo", viewBox: `${-ancho} ${-alto} ${2 * ancho} ${2 * alto}`, preserveAspectRatio: "xMidYMid slice", focusable: "false" },
          s("defs", null, s("linearGradient", { id, x1: 0, y1: 0, x2: 1, y2: 1 }, s("stop", { offset: 0, clase: "luz" }), s("stop", { offset: 1, clase: "sombra" }))),
          libres, celdas, s("path", { clase: "boca", d: "M-.42-.34H.42V.2H.02L-.24 .46V.2H-.42z" })));
      }
      const por = porCelda(n);
      const van = Math.ceil(n / por);
      const primeras = n ? Math.min(van, Math.ceil(ensenan / por)) : 0;
      celdas.forEach((g, i) => {
        if (i) g.setAttribute("class", i <= primeras ? "viva" : i <= van ? "viva suave" : i === van + 1 ? "tuya" : "");
      });
    },
  };
}

const HEXAGONO = "M22 2L42 13.5v23L22 48 2 36.5v-23z";
/** Una celda con su número dentro. Es adorno: lo que dice va escrito al lado. */
export const celda = (n: number | string, clase: string) => s("svg", { clase: `celda ${clase}`.trim(), viewBox: "0 0 44 50", "aria-hidden": "true", focusable: "false" },
  s("path", { d: HEXAGONO }), n !== "" && s("text", { x: 22, y: 31, "text-anchor": "middle" }, n));

/** Una pista con su corredora: cuánto lleva, de 0 a tope. null: todavía no ha corrido. Es adorno: la cifra va escrita al lado. */
export function pista(lleva: number | null, tope: number, clase = ""): HTMLElement {
  const e = h("span", { clase: `pista ${lleva === null ? "sin" : ""} ${clase}`.trim(), "aria-hidden": "true" }, h("i"), h("b"));
  e.style.setProperty("--lleva", String(Math.min(1, (lleva ?? 0) / tope)));
  return e;
}

declare const NOMBRE: string; // de spec/nombres.json, al construir

/** La orden no se llama igual en todas partes. Va debajo de las órdenes de una pantalla, una vez. */
export function comoSeEscribe(): HTMLElement {
  const o = t.laOrden;
  const suyas = [NOMBRE.toLowerCase(), "./red", `/Applications/${NOMBRE}.app/Contents/MacOS/red`, `& "$env:LOCALAPPDATA\\Programs\\${NOMBRE}\\red.exe"`];
  return plegado("la-orden", o.titulo, t.ordenDeb(NOMBRE.toLowerCase()), { clase: "suelto la-orden" },
    h("dl", { clase: "renglones" }, o.donde.map((donde, i) => h("div", null, h("dt", null, donde), h("dd", null, h("code", null, suyas[i]))))));
}

/** Una red de prueba puede ir más deprisa: cuánto dura de verdad una semana suya. En la de verdad, nada. */
export const deprisa = (red: Red | null | undefined): string => (red && red.perfil.dia < 86_400 ? t.moneda.pagos.deprisa(rato(red, PLAZOS[0]!)) : "");

/** Los plazos de un pago en una sola línea, a escala: así 3 días no parecen 30. La marca dice por dónde va hoy, y se llena al llegar a ella.
 *  Debajo, cada plazo con lo que dura: si cabe, justo bajo su trozo, porque lleva su misma medida. */
export function lineaDePago(red: Red, semana: number): HTMLElement {
  const p = t.moneda.pagos;
  const lleva = avance(red, semana);
  const [total, van] = [PLAZOS.reduce((a, d) => a + d), PLAZOS.reduce((a, d, i) => a + d * lleva[i]!, 0)];
  const conSuMedida = <T extends HTMLElement>(e: T, i: number): T => (e.style.setProperty("--dias", String(PLAZOS[i])), e);
  const tramos = lleva.map((x, i) => {
    const e = conSuMedida(h("span", null, h("i")), i);
    e.style.setProperty("--lleva", `${100 * x}%`);
    return e;
  });
  const hoy = h("span", { clase: "hoy" }, h("small", null, p.hoy));
  const linea = h("div", { clase: "linea-pago", role: "img", "aria-label": p.han(rato(red, van), rato(red, total)) }, h("div", { clase: "tramos" }, tramos), hoy);
  const va = `${(100 * van) / total}%`;
  hoy.style.setProperty("--va", va);
  hoy.style.setProperty("--corre", va); // la etiqueta se corre hacia dentro cuanto más cerca está del borde
  alLlegar(linea, () => linea.classList.add("visto"));
  return h("div", { clase: "a-escala" }, linea, h("ol", { clase: "sin-punto" }, p.plazos.map(([nombre], i) => conSuMedida(h("li", null, h("strong", null, nombre), h("small", null, rato(red, PLAZOS[i]!))), i))));
}
