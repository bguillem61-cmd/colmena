// «Las IA»: la que contesta ahora y la carrera de las que quieren su sitio. Lo cuentan las puertas. Cada cosa va en su zona: quién contesta, sus
// datos, cómo se le enseña y la carrera. Cada una se pinta una vez y después solo cambia lo que cambie: así no se pierde el botón que se acaba de
// pulsar ni lo que se estaba leyendo.
import { deIA, enPartes } from "../ajenos.ts";
import { h, ponTexto, vaciar } from "../dom.ts";
import { guia } from "../guias.ts";
import { dibujo3d, icono } from "../iconos.ts";
import { fecha, hora, numero, t } from "../idioma.ts";
import { local, pedirLocal } from "../local.ts";
import { cabecera, cambia, cargando, cifraViva, coloca, comoSeEscribe, corta, orden, pista, plegado, puntos as lista, rato, sello } from "../piezas.ts";
import { directorio, noHayRed } from "../red/directorio.ts";
import { type Ia, lasIas, META, type Pide } from "../red/ias.ts";
import { Fallo } from "../red/pedir.ts";
import { ir } from "../ruta.ts";
import { alLlegar } from "../vida.ts";

declare const NOMBRE: string; // de spec/nombres.json, al construir

/** Lo que hay que tener, como lo pone en la caja: el programa siempre ve algo menos. */
export const loQuePide = (p: Pide) => t.ias.pide(numero(p.tarjeta_gb), numero(p.memoria_gb + (p.memoria_gb % 2)));

const puntos = (milesimas: number) => numero(milesimas / 1000, 1);
const SE_NOTA = 50; // milésimas: con menos, redondeado, sería «0,0 más»

/** Lo que se dice de su último examen. */
export function deExamen(x: Ia): string {
  const m = t.ias;
  if (!x.nota) return m.sinExamen;
  const s = numero(x.nota.semana);
  if (x.nota.empeora) return [x.nota.supera >= SE_NOTA && m.supera(s, puntos(x.nota.supera)), m.empeora(s)].filter(Boolean).join(" ");
  if (x.contesta) return x.nota.mejora >= SE_NOTA ? m.mejora(s, puntos(x.nota.mejora)) : m.noMejora(s);
  return x.nota.supera >= SE_NOTA ? m.supera(s, puntos(x.nota.supera)) : m.noSupera(s);
}

/** Si le faltan examinadores: a los demás que les ha tocado puede que no les quepa. */
export const quienFalta = (x: Ia): string => (x.examen ? (x.examen.cerrado ? t.ias.faltaron(numero(x.examen.semana)) : t.ias.faltan(numero(x.examen.semana), numero(x.examen.hay))) : "");

/** Quién le enseña. De una que aspira no se da por seguro nunca, guarde o no esa puerta sus registros: su mesa la pone cualquiera, y puede apuntar en ella cuentas inventadas. Lo que hicieron se comprueba al acabar la semana. */
export function quienLeEnsena(x: Ia): string {
  const e = x.ensenan;
  return e?.cuentas ? (e.dice || !x.contesta ? t.ias.diceSuMesa : t.ias.ensenan)(e.cuentas, numero(e.cuentas), numero(e.paso)) : t.ias.nadie;
}

/** Los nombres de lo que practica, para una persona. Uno que esta página no conozca sale como lo llama el programa. */
export const loQuePractica = (x: Ia): string[] => x.practica.map((k) => (t.ias.tareas as Record<string, string>)[k] ?? k.replace(/_/g, " "));

/** El nombre de una que ha presentado alguien va entre comillas: lo ha escrito esa persona, y sin las suyas no se sale de las nuestras. */
const nombre = (x: Ia) => deIA(x.nombre, x.id.slice(0, 12), x.cuenta !== "");

const deQuien = (x: Ia): string =>
  [x.modelo.creador && t.ias.creada(deIA(x.modelo.creador, "", x.cuenta !== ""), x.modelo.licencia), !x.contesta && (x.cuenta ? t.ias.presentada(corta(x.cuenta), x.ms ? fecha(x.ms) : t.sinDatos) : t.ias.dentro)].filter(Boolean).join(" ");

export type Marcha = { como: "gana" | "va" | "mal" | "sin"; lleva: number | null; cifra: string };

/** Cómo va en la carrera: lo que lleva en milésimas de punto, null si no ha corrido, y cómo se dice. */
export function enLaCarrera(x: Ia): Marcha {
  const m = t.ias;
  if (x.nota && x.nota.supera >= SE_NOTA) return { como: x.nota.supera >= x.minimo ? "gana" : "va", lleva: x.nota.supera, cifra: m.alMenos(puntos(x.nota.supera)) };
  if (x.nota) return { como: x.nota.empeora ? "mal" : "va", lleva: 0, cifra: x.nota.empeora ? m.peor : m.noLaSupera };
  return { como: "sin", lleva: null, cifra: !x.examen ? m.sinNota : x.examen.cerrado ? m.sinNotaEsaVez : m.examenes(x.examen.hay) };
}

const enDebian = () => h("p", { clase: "tenue" }, t.ordenDeb(NOMBRE.toLowerCase()));

const linea = (ic: string, texto: string) => h("li", null, icono(ic), h("span", null, texto));

/** La ficha: lo que no hace falta para ver la carrera. */
const ficha = (x: Ia) => [
  h("p", { clase: "tenue" }, deQuien(x)),
  h("ul", { clase: "puntos" }, linea("libro", quienLeEnsena(x)), linea("bandera", deExamen(x)), !!quienFalta(x) && linea("bandera", quienFalta(x)), linea("ordenador", loQuePide(x.pide))),
  x.practica.length > 0 && h("details", null, h("summary", null, t.ias.practica), lista(loQuePractica(x))),
];

/** Elegir a cuál se enseña. Dentro del programa, con un botón: buscar su fichero puede tardar, y se dice. En internet, la orden. */
function ensenarle(x: Ia): Node | null {
  const m = t.ias;
  if (!local) return x.contesta ? h("a", { href: "#/ayudar", clase: "boton principal" }, icono("rayo"), m.ensenale) : x.id ? h("details", null, h("summary", null, m.ensenarle), h("p", null, m.conOrden), orden(`red ensena --a ${x.id.slice(0, 12)}`), enDebian()) : null;
  if (!x.contesta && !x.id) return null;
  const dice = h("div", { clase: "dice", role: "status" });
  const boton = h("button", { type: "button", clase: x.contesta ? "boton principal" : "boton", onclick: async () => {
    boton.disabled = true; // un toque, una petición
    vaciar(dice, h("p", { clase: "tenue" }, m.buscandola));
    try {
      await pedirLocal("ensenar/elegir", { a: x.contesta ? "" : x.id }, 70_000);
      vaciar(dice);
      if (boton.isConnected) ir("ordenador");
    } catch (y) {
      vaciar(dice, h("p", { clase: "nota mal", role: "alert" }, y instanceof Fallo && y.message !== y.codigo ? y.message : t.mio.sinRespuesta));
    }
    boton.disabled = false;
  } }, icono("rayo"), h("span", null, m.ensenarle));
  return h("div", { clase: "accion" }, boton, dice);
}

/** El nombre, en dos: cómo se llama, en grande, y su tamaño, en el idioma de la página. «Qwen3.5» y «4.000 millones de parámetros»; en una pista, más corto. El que ha escrito alguien, tal cual. */
export function enDos(x: Ia): [nombre: string, tamano: string] {
  const [llama, millones] = x.cuenta ? ["", null] : enPartes(x.nombre);
  return millones === null ? [nombre(x), ""] : [llama, (x.contesta ? t.ias.parametros : t.ias.millones)(numero(millones))];
}

/** La que contesta, en cuatro zonas: quién es, sus datos, el botón y, plegada, su ficha. */
function campeona() {
  const m = t.ias;
  const [quien, tamano, cuerpo, accion] = [h("span"), h("small"), h("div", { clase: "dentro" }), h("div", { clase: "ayudarle" })];
  const titulo = h("h2", null, quien, " ", tamano);
  const dato = (nombre: string) => {
    const [valor, nota] = [h("dd"), h("dd", { clase: "detalle" })];
    return { nodo: h("div", null, h("dt", null, nombre), valor, " ", nota), valor, nota };
  };
  const [ha, examen, quienes] = [dato(m.haMejorado), dato(m.ultimoExamen), dato(m.leEnsenan)];
  const mejora = cifraViva(1);
  const [mas, palabra] = [h("span", null, "+", mejora.nodo), h("span")];
  ha.valor.append(mas, palabra);
  let puesta = "-";
  return {
    nodo: h("article", { clase: "cosmos esq ia campeona" },
      h("header", null, h("div", null, sello(m.contesta), titulo), dibujo3d("pregunta")),
      h("dl", { clase: "tira-ia" }, ha.nodo, examen.nodo, quienes.nodo),
      accion,
      h("details", { clase: "su-ficha" }, h("summary", null, m.suFicha), cuerpo)),
    poner(x: Ia): void {
      const n = x.nota;
      const sube = n !== null && !n.empeora && n.mejora >= SE_NOTA;
      const [llama, mide] = enDos(x);
      ponTexto(quien, llama);
      ponTexto(tamano, mide);
      titulo.className = llama.length > 11 ? "largo" : "";
      mas.hidden = !sube;
      mejora.poner(sube ? n.mejora / 1000 : null);
      ponTexto(palabra, sube ? "" : n ? m.nada : m.sinNotaAun);
      ponTexto(ha.nota, sube ? m.deCien : !n ? m.aunNo : n.empeora ? m.peor : m.noMejor);
      examen.nodo.hidden = !n;
      ponTexto(examen.valor, n ? m.semana(numero(n.semana)) : "");
      const hay = x.ensenan?.cuentas ?? 0;
      ponTexto(quienes.valor, hay ? numero(hay) : m.nadieAhora);
      ponTexto(quienes.nota, hay ? m.ordenadores(hay, x.ensenan?.dice === true) : "");
      cambia(cuerpo, ficha(x));
      if (puesta !== x.id) vaciar(accion, ensenarle(x));
      puesta = x.id;
    },
  };
}

/** Una de las que quieren el sitio: su pista a la vista y, al abrirla, su ficha. */
function corredora(x: Ia) {
  const [quien, tamano, cifra, via] = [h("span"), h("small"), h("span", { clase: "cifra-pista" }), h("span", { clase: "hueco-pista" })];
  const cuerpo = h("div");
  const nodo = h("details", { clase: "ia corredora" }, h("summary", null, h("span", { clase: "nombre-y-cifra" }, h("h3", null, quien, " ", tamano), cifra), via), h("div", { clase: "dentro" }, cuerpo, ensenarle(x)));
  return {
    nodo,
    poner(y: Ia, tope: number): void {
      const c = enLaCarrera(y);
      const [llama, mide] = enDos(y);
      ponTexto(quien, llama);
      ponTexto(tamano, mide);
      cambia(cifra, c.como === "gana" && icono("bandera", "icono pequeno"), c.cifra);
      cifra.className = `cifra-pista ${c.como}`;
      cambia(via, pista(c.lleva, tope, c.como));
      cambia(cuerpo, ficha(y));
    },
  };
}

/** Las pistas, todas a la misma escala, con su marca en el mismo sitio. La meta se dice una vez, debajo de la última, como el rótulo de un eje; al leerla, primero. */
const pistas = (meta: number, tope: number, ...l: Node[]): HTMLElement => {
  const e = h("div", { clase: "pistas" }, h("p", { clase: "meta" }, t.ias.meta(puntos(meta))), l);
  e.style.setProperty("--meta", String(meta / tope));
  alLlegar(e, () => e.classList.add("visto"));
  return e;
};
/** Hasta dónde llegan las pistas: la meta siempre se ve, y la que más lleva cabe entera. */
const topeDe = (meta: number, llevan: number[]) => Math.max(2 * meta, ...llevan.map((x) => x * 1.08));

/** La única vez que ha pasado de verdad: en una prueba nuestra, y así se dice. */
function yaPaso(): Node[] {
  const p = t.ias.yaPaso;
  const semanas = p.semanas.map(([n, x]) => ({ n: n!, x: x!, lleva: Number(x!.replace(",", ".")) * 1000 }));
  const tope = topeDe(META, semanas.map((x) => x.lleva));
  return [
    pistas(META, tope, ...semanas.map(({ n, x, lleva }) => h("div", { clase: "ejemplo" }, h("span", { clase: "nombre-y-cifra" }, h("span", null, t.ias.semana(n)), h("span", { clase: "cifra-pista gana" }, icono("bandera", "icono pequeno"), t.ias.alMenos(x))), pista(lleva, tope, "gana")))),
    h("p", { clase: "letra-menuda" }, p.letra)];
}

const A_LA_VISTA = 6;

export function paginaIas(raiz: HTMLElement): () => void {
  const m = t.ias;
  let vivo = true;
  let reloj = 0;
  const caja = h("section", { clase: "cosmos esq las-ias" }, h("div", { clase: "cosmos esq sin-carrera" }, cargando()));
  const leido = h("p", { clase: "leido" });
  const conclusion = h("span", null, m.comoConclusion(puntos(META)));
  const como = h("div", null, lista(m.como(rato(null, 7), rato(null, 28)))); // en una red de prueba los días duran menos: se escribe al saber cuál es
  const pasado = plegado("ya-paso", m.yaPaso.titulo, m.yaPaso.conclusion, { ic: "bien" }, yaPaso());
  raiz.append(
    cabecera(m.titulo, m.entrada),
    caja,
    h("div", { clase: "plegados en-dos" },
      plegado("como-se-gana", m.comoTitulo, conclusion, { ic: "bandera" }, como),
      pasado,
      plegado("que-se-cobra", m.cobraTitulo, m.cobraConclusion, { ic: "moneda" }, h("p", null, m.cobra)),
      presentar()));

  const suya = campeona();
  const filas = new Map<string, ReturnType<typeof corredora>>();
  const delante = h("div", { clase: "filas-ia" });
  const detras = h("div", { clase: "filas-ia" });
  const verMas = h("summary");
  const otras = h("details", { clase: "las-otras" }, verMas, detras);
  const ninguna = h("p", { clase: "sin-nadie" }, icono("bandera"), h("span", null, m.ninguna));
  let meta = META;
  let via = pistas(meta, 2 * meta);
  const carrera = h("section", { clase: "cosmos esq la-carrera" }, h("header", null, h("h2", null, m.carrera), h("p", null, m.regla)), via, leido);

  function pintar(l: Ia[]): void {
    const x = l.find((y) => y.contesta);
    // Primero, las que más llevan; después, las que se están examinando; al final, las que aún no han corrido.
    const lleva = (y: Ia) => (y.nota ? y.nota.supera + (y.nota.empeora ? 0 : 1) : y.examen && !y.examen.cerrado ? -1 : y.ensenan?.cuentas ? -2 : -3);
    const corren = l.filter((y) => !y.contesta).sort((a, b) => lleva(b) - lleva(a));
    meta = corren[0]?.minimo ?? META;
    const tope = topeDe(meta, corren.map((y) => y.nota?.supera ?? 0));
    via.style.setProperty("--meta", String(meta / tope));
    ponTexto(via.querySelector(".meta")!, m.meta(puntos(meta)));
    ponTexto(conclusion, m.comoConclusion(puntos(meta)));
    for (const y of corren) {
      if (!filas.has(y.id)) filas.set(y.id, corredora(y));
      filas.get(y.id)!.poner(y, tope);
    }
    const nodos = corren.map((y) => filas.get(y.id)!.nodo);
    coloca(delante, nodos.slice(0, A_LA_VISTA));
    coloca(detras, nodos.slice(A_LA_VISTA));
    ponTexto(verMas, m.lasOtras(numero(nodos.length - A_LA_VISTA)));
    pasado.hidden = false;
    if (x) suya.poner(x);
    (via.querySelector(".meta") as HTMLElement).hidden = !nodos.length; // sin nadie que corra, no señala nada
    coloca(via, [via.querySelector(".meta")!, ...(nodos.length ? [delante] : [ninguna]), ...(nodos.length > A_LA_VISTA ? [otras] : [])]);
    coloca(caja, [...(x ? [suya.nodo] : []), carrera]);
    leido.className = "leido vivo bien";
    ponTexto(leido, t.estado.leido(hora(Date.now())));
  }

  /** Cuando no hay carrera que enseñar: por qué, y cómo fue la que ya ha pasado. */
  const enSuLugar = (titulo: string, texto?: string) => {
    pasado.hidden = true; // ya está arriba
    cambia(caja, h("div", { clase: "cosmos esq sin-carrera" }, h("div", null, h("h2", null, titulo), texto && h("p", null, texto)), dibujo3d("examen")),
      h("section", { clase: "cosmos esq la-carrera" }, h("header", null, h("h2", null, m.yaPaso.asiFue), h("p", null, m.regla)), yaPaso()));
  };

  async function vuelta() {
    const d = await directorio();
    if (d && vivo) cambia(como, lista(m.como(rato(d.red, 7), rato(d.red, 28))));
    const l = d && (await lasIas(d, (x) => vivo && pintar(x)));
    if (!vivo) return;
    if (l) pintar(l);
    else if (!d) noHayRed() ? enSuLugar(t.estado.sinRed, m.sinRed) : enSuLugar(t.estado.noLlego, t.estado.noLlegoNota);
    else if (!suya.nodo.isConnected && !carrera.isConnected) enSuLugar(m.sinDatos);
    else {
      leido.className = "leido vivo mal";
      ponTexto(leido, m.sinDatos);
    }
    reloj = window.setTimeout(siguiente, 30_000);
  }
  const siguiente = () => (document.hidden ? (reloj = window.setTimeout(siguiente, 3000)) : void vuelta());
  void vuelta();
  return () => {
    vivo = false;
    clearTimeout(reloj);
  };
}

/** Presentar otra: con un botón dentro del programa, que tiene la cartera que la firma. En internet, cómo se hace. */
function presentar(): Node {
  const m = t.ias.presentar;
  const dice = h("div", { role: "status" });
  const campo = h("input", { type: "file", id: "aspirante", accept: ".json,application/json", clase: "solo-lector", onchange: () => void manda() });
  const boton = h("label", { for: "aspirante", clase: "boton" }, icono("documento"), h("span", null, m.elegir));
  async function manda() {
    const f = campo.files?.[0];
    campo.value = ""; // para poder elegir otra vez el mismo
    if (!f) return;
    vaciar(dice, h("p", { clase: "tenue" }, m.haciendo));
    try {
      const r = await pedirLocal<{ id: string; nombre: string }>("aspirantes/presentar", { fichero: await f.text() }, 60_000);
      vaciar(dice, h("p", { clase: "nota bien" }, m.hecha(r.nombre)), h("p", null, m.carrera), orden(`red mesa --abrir --aspirante ${r.id.slice(0, 12)} --url ${m.direccion}`));
    } catch (x) {
      vaciar(dice, h("p", { clase: "nota mal", role: "alert" }, x instanceof Fallo && x.message !== x.codigo ? x.message : t.mio.sinRespuesta));
    }
  }
  return plegado("presentar", m.titulo, m.conclusion, { ic: "documento" }, m.texto.map((x) => h("p", null, x)), guia("otra-ia.md", m.guia),
    local ? [h("p", null, m.conBoton), h("div", { clase: "botones" }, campo, boton), dice] : [h("p", null, m.conOrden), orden("red aspirante presentar asp.json"), comoSeEscribe()]);
}
