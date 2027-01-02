// La portada: lo que ve quien llega a la web antes de su primera pregunta. Arriba, el sueño, dónde se escribe y un planeta con una celda
// por cada ordenador que ayuda; debajo del planeta, su franja. Después, por qué se hace, lo que ya ha pasado, cómo funciona, a dónde va y
// cómo se entra. Dentro del programa no sale: ahí ya se sabe qué es.
import { alPortapapeles, h, ponTexto, s, vaciar } from "../dom.ts";
import { dibujo3d, icono } from "../iconos.ts";
import { fechaIso, numero, t } from "../idioma.ts";
import { pintar } from "../marcado.ts";
import type { Puede } from "../momento.ts";
import { celda, CELDA, flecha, plegado, sello } from "../piezas.ts";
import { CELDAS, planeta } from "../planeta.ts";
import { type Directorio, noHayRed } from "../red/directorio.ts";
import { json } from "../red/pedir.ts";
import { confirmado, leerServidores, type Leido } from "../red/puertas.ts";
import { aparece, sube } from "../vida.ts";
import { leerDescargas } from "./ayudar.ts";

const ICONOS = ["lapiz", "libro", "idea", "traducir"]; // en el orden de t.portada.fichas

/** El título con una parte en el color de la casa. */
export const conColor = (titulo: string, parte: string) => {
  const [antes, despues] = titulo.split(parte);
  return h("h1", { tabindex: "-1" }, antes, h("em", null, parte), despues);
};

export const saludo = (): Node =>
  h("div", { clase: "bienvenida" }, sello(t.portada.sello), conColor(t.portada.titulo, t.portada.palabra), h("p", null, t.portada.frase));

/** Ideas para empezar: se pulsan y se escriben en el campo. */
export const ideas = (poner: (texto: string) => void): HTMLElement =>
  h("ul", { clase: "ideas", "aria-label": t.portada.ideas }, t.portada.fichas.map(([nombre, texto], i) =>
    h("li", null, h("button", { type: "button", title: texto, onclick: () => poner(texto!) }, icono(ICONOS[i]!), nombre))));

/** En el sitio del campo, cuando no se puede preguntar: por qué, y una pregunta ya contestada, para que se vea qué hace la IA. */
export function enSuSitio(puede: Puede, otraVez: () => void): Node | null {
  const p = t.portada;
  const m = (p.noSePuede as Partial<Record<Puede, string[]>>)[puede];
  if (!m) return null;
  const e = p.muestra;
  return h("section", { clase: "no-se-puede" },
    h("div", { clase: "aviso", role: "status" }, icono("reloj"), h("p", null, h("strong", null, m[0]), " ", m[1]), puede !== "sin_abrir" && h("button", { type: "button", clase: "boton menudo", onclick: otraVez }, icono("nueva"), p.otraVez)),
    (puede === "nadie" || puede === "sin_abrir") && h("details", { clase: "muestra" }, h("summary", null, e.titulo),
      h("div", null, h("p", { clase: "tenue" }, e.de(fechaIso(e.fecha))), h("p", { clase: "pregunta" }, e.pregunta), h("div", { clase: "texto" }, pintar(e.respuesta)))));
}

/** Cuántos ayudan: los que examinan a la IA y los que le enseñan. Lo que dicen al menos dos servidores; null = no se sabe. */
export function cuantosAyudan(l: Leido[]): number | null {
  const de = (cuales: "ordenadores" | "ensenan") => confirmado(l, (v) => (v[cuales] ? (v[cuales].nuestros as number) + (v[cuales].otros as number) : null), (x) => x);
  const [a, b] = [de("ordenadores"), de("ensenan")];
  return a === null && b === null ? null : (a ?? 0) + (b ?? 0);
}

/** El planeta, sin nada encima, y su franja: cuántas celdas hay encendidas, qué son y encender la tuya. Esa no se suma a la cuenta: se dice que es una muestra. */
export function mirador(d: Promise<Directorio | null>, heroe: HTMLElement): { nodos: HTMLElement[]; parar: () => void } {
  const p = t.portada.planeta;
  const cifra = h("p", { clase: "cuantas", role: "status" }, h("span", null, p.mirando));
  const nota = h("p", { clase: "letra-menuda" }, p.nota);
  const boton = h("button", { type: "button", clase: "boton encender", onclick: () => mundo.encender() }, icono("rayo"), p.boton);
  const deVerdad = h("a", { href: "#/ayudar", clase: "boton principal hondo" }, p.deVerdad, icono("flecha"));
  deVerdad.hidden = true;
  const mio = h("p", { clase: "la-tuya", role: "status" });
  // El sueño, de un vistazo: el planeta entero encendido, desde tu celda. Y vuelta a lo de hoy.
  let lleno = false;
  const miFrase = () => (hay === null ? p.hechoSinSaber : hay ? p.hecho(numero(hay + 1)) : p.hechoPrimera); // no saber cuántas hay no es que no haya ninguna
  const etTodas = h("span", null, p.todas);
  const todas = h("button", { type: "button", clase: "boton encender", onclick: () => {
    lleno = !lleno;
    mundo.llenar(lleno);
    ponTexto(etTodas, lleno ? p.hoy : p.todas);
    ponTexto(mio, !lleno ? miFrase() : hay === null ? p.todasSinSaber : p.todasDice(numero(hay)));
    if (lleno) {
      const n = h("strong", { "aria-hidden": "true" }, numero(hay ?? 0)); // mientras sube cambia decenas de veces: un lector de pantalla solo dice la última
      vaciar(cifra, [n, h("span", { clase: "solo-lector" }, numero(CELDAS)), " ", h("span", null, p.todasCifra)]);
      sube(n, CELDAS, hay ?? 0);
    } else decir();
  } }, icono("rayo"), etTodas);
  todas.hidden = true;
  // Lo que se mueve solo más de cinco segundos tiene que poder pararse.
  const pausa = h("button", { type: "button", clase: "solo-icono pausa", "aria-pressed": "false", onclick: () => {
    const quieto = mundo.parado(pausa.getAttribute("aria-pressed") !== "true");
    pausa.setAttribute("aria-pressed", String(quieto));
    vaciar(pausa, icono(quieto ? "seguir" : "pausa"));
  } }, icono("pausa"));
  pausa.title = p.pausa;
  pausa.setAttribute("aria-label", p.pausa);
  const hueco = h("div", { clase: "hueco" }, pausa); // el sitio del planeta
  let hay: number | null = null;
  const decir = () => {
    if (lleno) return;
    if (hay === null) return void vaciar(cifra, h("span", null, p.sinDatos));
    vaciar(cifra, hay > 0 ? [h("strong", null, numero(Math.min(hay, CELDAS))), " ", h("span", null, p.encendidas(numero(CELDAS)))] : h("span", null, p.ninguna));
    if (hay > CELDAS) ponTexto(nota, p.varias(Math.ceil(hay / CELDAS)));
  };
  const mundo = planeta(() => {
    const a = heroe.getBoundingClientRect();
    const b = hueco.getBoundingClientRect();
    return { x: b.left - a.left + b.width / 2, y: b.top - a.top + b.height / 2, r: Math.min(b.width, b.height) / 2 };
  }, () => {
    if (!lleno) ponTexto(mio, miFrase());
    boton.hidden = true;
    deVerdad.hidden = false;
    todas.hidden = !mundo.vivo;
  }, () => {
    pausa.hidden = true;
    if (!mundo.vivo && !lleno) todas.hidden = true; // ya no encendería nada
  });
  mundo.poner(0);
  pausa.hidden = !mundo.vivo || !mundo.fluido; // ya está quieto
  void d.then(async (x) => {
    const ver = (l: Leido[]) => {
      const n = cuantosAyudan(l);
      if (n === null || n === hay) return;
      hay = n;
      decir();
      mundo.poner(n > CELDAS ? CELDAS : n);
    };
    if (x) ver(await leerServidores(x, ver));
    if (hay === null && !x && noHayRed()) hay = 0;
    decir();
  });
  return { nodos: [mundo.nodo, hueco, h("div", { clase: "franja-planeta" }, h("h2", { clase: "solo-lector" }, p.titulo), cifra, h("div", { clase: "que-son" }, mio, nota), h("div", { clase: "botones" }, boton, deVerdad, todas))], parar: mundo.parar };
}

const encabeza = (etiqueta: string, titulo: string, frase = ""): Node =>
  h("div", { clase: "encabeza" }, sello(etiqueta), h("h2", null, titulo), frase && h("p", null, frase));

/** Una celda de los dibujos. i: su turno al encenderse. */
const pieza = (x: number, y: number, r: number, clase: string, i = 0): SVGElement => {
  const e = s("path", { d: CELDA, clase, transform: `translate(${x.toFixed(1)} ${y.toFixed(1)}) scale(${r})` });
  e.style.setProperty("--i", String(i));
  return e;
};
const raya = ([a, b]: number[], [x, y]: number[]): SVGElement => s("path", { clase: "hilo", d: `M${a} ${b}L${x} ${y}` });
const lienzo = (clase: string, caja: string, ...c: (SVGElement | SVGElement[])[]): SVGElement => s("svg", { clase, viewBox: caja, "aria-hidden": "true", focusable: "false" }, ...c);

/** Hoy: todo pasa por una sola celda grande. */
function unas(): SVGElement {
  const l = [...Array(10).keys()].map((k) => [160 + 122 * Math.cos((k * Math.PI) / 5 + 0.31), 100 + 74 * Math.sin((k * Math.PI) / 5 + 0.31)].map(Math.round));
  return lienzo("unas", "0 0 320 200", l.map((x) => raya([160, 100], x)), l.map(([x, y]) => pieza(x!, y!, 10, "chica")), pieza(160, 100, 40, "grande"));
}

/** Así: todas iguales, unidas entre ellas, y cada una se enciende en su turno. */
function todasIguales(): SVGElement {
  const l = [[72, 40], [130, 40], [188, 40], [246, 40], [43, 100], [101, 100], [159, 100], [217, 100], [275, 100], [72, 160], [130, 160], [188, 160], [246, 160]];
  const hilos = l.flatMap((a, i) => l.slice(i + 1).filter((b) => Math.hypot(a[0]! - b[0]!, a[1]! - b[1]!) < 70).map((b) => raya(a, b)));
  return lienzo("todas-iguales", "0 0 320 200", hilos, l.map(([x, y], i) => pieza(x!, y!, 19, "igual", (i * 5) % 13)));
}

/** Por qué se hace: cómo es hoy y cómo puede ser, dibujado. */
function sueno(): Node {
  const p = t.portada.sueno;
  const lado = (clase: string, dibujo: SVGElement, [cuando, que]: string[], ...mas: Node[]) =>
    aparece(h("div", { clase }, h("span", { clase: "dibujo" }, dibujo), h("div", null, h("small", null, cuando), h("h3", null, que)), ...mas));
  return h("section", { clase: "sueno" }, encabeza(p.sello, p.titulo),
    h("div", { clase: "compara" },
      lado("como-hoy", unas(), p.hoy, h("p", null, p.hoy[2]!)),
      lado("como-sera cosmos esq", todasIguales(), p.asi, h("ul", null, p.como.map(([ic, x]) => h("li", null, icono(ic!), h("span", null, x)))))));
}

/** Cien preguntas, cien celdas: las que acertaba, las que acierta de más y las que aún falla. Se llenan de abajo arriba. */
function cien(antes: number, despues: number): SVGElement {
  const l = [...Array(100).keys()].map((n) => {
    const [fila, col] = [Math.floor(n / 10), n % 10];
    return pieza(9.4 + 17.32 * (col + (fila % 2 ? 0.5 : 0)), 145.5 - 15 * fila, 9.2, n < antes ? "antes" : n < despues ? "nueva" : "", n < antes ? n / 3 : n - antes);
  });
  return lienzo("cien", "0 0 183 156", l);
}

/** Lo que ya ha pasado, con sus números. */
function pruebas(): Node {
  const p = t.portada.pruebas;
  const medida = (nombre: string, n: number, clase: string, desde: number) => {
    const cifra = h("span", { "aria-hidden": "true" });
    sube(cifra, n, desde);
    return h("div", { clase: `medida-grande ${clase}` }, h("dt", null, nombre), h("dd", null, clase && icono("flecha"), h("strong", null, cifra, h("span", { clase: "solo-lector" }, `${numero(n)} ${p.deCien}`))));
  };
  const cifras = p.otras.map(([n, que, texto]) => {
    const e = h("strong", { "aria-hidden": "true" });
    sube(e, n);
    return h("div", { clase: "hecho" }, e, h("div", null, h("h3", null, h("span", { clase: "solo-lector" }, `${n} `), que), h("p", null, texto)));
  });
  return h("section", { clase: "pruebas" }, encabeza(p.sello, p.titulo),
    aparece(h("div", { clase: "logros" },
      h("div", { clase: "hecho grande" },
        h("dl", null, medida(p.antesDe, p.antes, "", 0), medida(p.despuesDe, p.despues, "tras", p.antes)),
        h("p", { clase: "unidad", "aria-hidden": "true" }, p.deCien),
        h("p", null, p.mejora)),
      h("figure", null, cien(p.antes, p.despues), h("figcaption", null, p.celdas.map((x, i) => h("span", null, celda("", ["antes", "nueva", ""][i]!), x)))),
      cifras)),
    h("p", { clase: "letra-menuda" }, p.letra));
}

/** Cómo funciona, en tres láminas. */
function asi(): Node {
  const p = t.portada.asi;
  return h("section", { clase: "asi" },
    encabeza(p.sello, p.titulo),
    h("ul", null, p.pasos.map(([dibujo, nombre, texto]) => h("li", null, h("span", { clase: "lamina" }, dibujo3d(dibujo!)), h("div", null, h("h3", null, nombre), h("p", null, texto))))),
    flecha("#/como", p.mas));
}

/** Hoy, lo siguiente y el sueño: cada cosa con su nombre. */
function camino(): Node {
  const p = t.portada.camino;
  return h("section", { clase: "camino-largo" },
    encabeza(p.sello, p.titulo),
    h("ol", null, p.pasos.map(([cuando, que], i) => aparece(h("li", null, celda("", ["bien", "medio", "ahora"][i]!), h("h3", null, cuando), h("p", null, que)), 22))));
}

function sitio(): Node {
  const p = t.portada.sitio;
  const et = h("span", null, p.compartir);
  const mandar = async () => {
    const url = new URL(".", document.baseURI).href;
    if (navigator.share) return void navigator.share({ title: t.portada.titulo, text: t.portada.frase, url }).catch(() => {});
    if (await alPortapapeles(url)) ponTexto(et, p.copiado);
  };
  return h("section", { clase: "participa" },
    h("header", null, h("small", null, p.sello), h("h2", null, p.titulo)),
    h("ul", { clase: "indice" },
      p.filas.map(([ic, nombre, texto]) => h("li", null, h("a", { href: "#/ayudar" }, icono(ic!), h("span", null, h("strong", null, nombre), h("small", null, texto)), icono("punta", "icono punta")))),
      h("li", { clase: "con-movil" }, icono("movil"), h("span", null, h("strong", null, p.movil), h("small", null, p.movilTexto)), h("button", { type: "button", clase: "boton menudo", onclick: () => void mandar() }, icono("compartir"), et))));
}

function dudas(): Node {
  const p = t.portada;
  const codigo = h("a", { href: "#/como" }, p.codigo);
  // La dirección del código la dice la lista de descargas: aquí no va escrita.
  void json("descargas.json").then((v) => {
    const u = leerDescargas(v).codigo;
    if (u) Object.assign(codigo, { href: u, target: "_blank", rel: "noopener noreferrer" });
  }, () => {});
  return h("section", { clase: "dudas" },
    h("header", null, h("small", null, p.dudasSello), h("h2", null, p.dudasTitulo)),
    h("div", null, p.dudas.map(([duda, respuesta], i) => plegado(`duda-${i}`, duda!, null, {}, h("p", null, respuesta)))),
    h("p", { clase: "quien-esta" }, h("a", { href: "#/aviso" }, p.detras), h("a", { href: "#/privacidad" }, t.paginas.privacidad), codigo));
}

const cierre = (alCampo: () => void): Node => {
  const p = t.portada.cierre;
  return h("section", { clase: "cierre cosmos esq" },
    h("div", null, h("h2", null, p.titulo), h("p", null, p.texto),
      h("div", { clase: "botones" }, h("a", { href: "#/ayudar", clase: "boton principal gordo" }, p.ayudar, icono("flecha")), h("button", { type: "button", clase: "boton gordo", onclick: alCampo }, p.preguntar))),
    dibujo3d("panal"));
};

/** Todo lo que va debajo de la primera pantalla. alCampo: lleva a donde se escribe. */
export const debajoDelCampo = (alCampo: () => void): Node[] => [h("div", { clase: "ancho" }, sueno(), pruebas(), asi(), camino(), h("div", { clase: "a-dos" }, sitio(), dudas()), cierre(alCampo))];
