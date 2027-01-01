// La portada: lo que ve quien llega a la web antes de su primera pregunta. Arriba, el sueño, dónde se escribe y un planeta con una celda
// por cada ordenador que ayuda. Debajo, lo que queremos, lo que ya ha pasado, cómo funciona, a dónde va y cómo se entra. Dentro del programa
// no sale: ahí ya se sabe qué es.
import { alPortapapeles, h, ponTexto, vaciar } from "../dom.ts";
import { dibujo3d, icono } from "../iconos.ts";
import { fechaIso, numero, t } from "../idioma.ts";
import { pintar } from "../marcado.ts";
import type { Puede } from "../momento.ts";
import { flecha, plegado, sello } from "../piezas.ts";
import { CELDAS, planeta } from "../planeta.ts";
import { type Directorio, noHayRed } from "../red/directorio.ts";
import { json } from "../red/pedir.ts";
import { confirmado, leerServidores, type Leido } from "../red/puertas.ts";
import { alLlegar, aparece, sube } from "../vida.ts";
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
    h("div", { clase: "nota", role: "status" }, h("p", null, h("strong", null, m[0]), " ", m[1]), puede !== "sin_abrir" && h("button", { type: "button", clase: "boton menudo", onclick: otraVez }, icono("nueva"), p.otraVez)),
    (puede === "nadie" || puede === "sin_abrir") && h("figure", { clase: "muestra esq" },
      h("figcaption", null, sello(e.sello), h("span", null, e.de(fechaIso(e.fecha)))),
      h("p", { clase: "pregunta" }, e.pregunta),
      h("div", { clase: "texto" }, pintar(e.respuesta))));
}

/** Cuántos ayudan: los que examinan a la IA y los que le enseñan. Lo que dicen al menos dos servidores; null = no se sabe. */
export function cuantosAyudan(l: Leido[]): number | null {
  const de = (cuales: "ordenadores" | "ensenan") => confirmado(l, (v) => (v[cuales] ? (v[cuales].nuestros as number) + (v[cuales].otros as number) : null), (x) => x);
  const [a, b] = [de("ordenadores"), de("ensenan")];
  return a === null && b === null ? null : (a ?? 0) + (b ?? 0);
}

/** El planeta y, debajo, cuántas celdas hay encendidas. La que enciende quien mira no se suma a la cuenta: se dice que es una muestra. */
export function mirador(d: Promise<Directorio | null>, heroe: HTMLElement): { nodos: HTMLElement[]; parar: () => void } {
  const p = t.portada.planeta;
  const hueco = h("div", { clase: "hueco", "aria-hidden": "true" });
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
  let hay: number | null = null;
  const decir = () => {
    if (lleno) return;
    if (hay === null) return void vaciar(cifra, h("span", null, p.sinDatos));
    vaciar(cifra, hay > 0 ? [h("strong", null, numero(Math.min(hay, CELDAS))), " ", h("span", null, p.encendidas(numero(CELDAS)))] : h("span", null, p.ninguna));
    if (hay > CELDAS) ponTexto(nota, p.varias(Math.ceil(hay / CELDAS)));
  };
  const mundo = planeta((ancho, alto) => {
    const a = heroe.getBoundingClientRect();
    const b = hueco.getBoundingClientRect();
    const lado = ancho >= 960; // en mesa, el planeta va a la derecha y cabe entero; en el móvil asoma por los lados
    return { x: b.left - a.left + b.width / 2, y: lado ? alto * 0.46 : b.top - a.top + b.height * 0.52, r: lado ? Math.min(alto * 0.45, b.width * 0.52) : Math.max(ancho * 0.72, 250) };
  }, () => {
    if (!lleno) ponTexto(mio, miFrase());
    boton.hidden = true;
    deVerdad.hidden = false;
    todas.hidden = !mundo.vivo;
  }, () => (pausa.hidden = true));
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
  return { nodos: [mundo.nodo, hueco, h("div", { clase: "cuenta-celdas" }, h("h2", { clase: "solo-lector" }, p.titulo), cifra, mio, h("div", { clase: "botones" }, boton, deVerdad, todas, pausa), nota)], parar: mundo.parar };
}

/** Lo que queremos, en letras grandes: cada frase se enciende al llegar a ella. */
const manifiesto = (): Node =>
  h("section", { clase: "manifiesto cosmos" }, h("p", null, t.portada.manifiesto.map((x) => {
    const e = h("span", null, x);
    alLlegar(e, () => e.classList.add("visto"), 34);
    return [e, " "];
  })));

/** Lo que ya ha pasado, con sus números. */
function pruebas(): Node {
  const p = t.portada.pruebas;
  const barra = (nombre: string, n: number, clase: string, desde: number) => {
    const lleno = h("i");
    const cifra = h("span", { "aria-hidden": "true" });
    sube(cifra, n, desde);
    const e = h("div", { clase: `medida-grande ${clase}` }, h("dt", null, nombre), h("dd", null, h("strong", null, cifra, h("span", { clase: "solo-lector" }, `${numero(n)} ${p.deCien}`)), h("span", { clase: "barra-larga", "aria-hidden": "true" }, lleno)));
    lleno.style.setProperty("--hasta", `${n}%`);
    return aparece(e);
  };
  const cifras = p.otras.map(([n, que, texto]) => {
    const e = h("strong", { "aria-hidden": "true" });
    sube(e, n);
    return aparece(h("div", { clase: "hecho" }, e, h("h3", null, h("span", { clase: "solo-lector" }, `${n} `), que), h("p", null, texto)));
  });
  return h("section", { clase: "pruebas" },
    h("div", { clase: "encabeza" }, sello(p.sello), h("h2", null, p.titulo)),
    h("div", { clase: "logros" },
      h("div", { clase: "hecho grande" }, h("dl", null, barra(p.antesDe, p.antes, "", 0), barra(p.despuesDe, p.despues, "tras", p.antes)), h("p", { clase: "tenue" }, p.deCien), h("p", null, p.mejora)),
      cifras),
    h("p", { clase: "letra-menuda" }, p.letra));
}

/** Cómo funciona, en tres láminas. */
function asi(): Node {
  const p = t.portada.asi;
  return h("section", { clase: "asi" },
    h("div", { clase: "encabeza" }, sello(p.sello), h("h2", null, p.titulo)),
    h("ul", null, p.pasos.map(([dibujo, nombre, texto]) => h("li", null, h("span", { clase: "lamina" }, dibujo3d(dibujo!)), h("div", null, h("h3", null, nombre), h("p", null, texto))))),
    flecha("#/como", p.mas));
}

/** Hoy, lo siguiente y el sueño: cada cosa con su nombre. */
function camino(): Node {
  const p = t.portada.camino;
  return h("section", { clase: "camino-largo" },
    h("div", { clase: "encabeza" }, sello(p.sello), h("h2", null, p.titulo)),
    h("ol", null, p.pasos.map(([cuando, que]) => aparece(h("li", null, h("h3", null, cuando), h("p", null, que)), 22))));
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
    h("div", { clase: "encabeza" }, sello(p.sello), h("h2", null, p.titulo)),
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
    h("h2", null, p.dudasTitulo),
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
export const debajoDelCampo = (alCampo: () => void): Node[] => [manifiesto(), h("div", { clase: "ancho" }, pruebas(), asi(), camino(), sitio(), dudas(), cierre(alCampo))];
