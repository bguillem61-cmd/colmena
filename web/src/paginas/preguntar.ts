// Página «Preguntar». Orden antes de enviar: filtro de datos personales y, la primera vez, el aviso.
import { contexto, type Final, LIMITE_PREGUNTA, type Turno } from "../charla.ts";
import { enFrase } from "../ajenos.ts";
import { dialogo } from "../dialogo.ts";
import { alPortapapeles, anadir, h, ponTexto, vaciar } from "../dom.ts";
import { buscarDatos, quitarDatos } from "../filtro.ts";
import { monedasYa, pagador } from "../gastar.ts";
import { dibujo3d, icono } from "../iconos.ts";
import { comillas, fechaHora, fraseDe, pais, t } from "../idioma.ts";
import { chatLocal, type EstadoLocal, local, pedirLocal, verLocal } from "../local.ts";
import { pintar } from "../marcado.ts";
import { juzgar } from "../momento.ts";
import { modeloDeHoy, modeloNormal, pide } from "../modelo.ts";
import { aparte, ficha, fichaModelo, flecha, frases, panel } from "../piezas.ts";
import { sePuedeCifrar } from "../red/cifrado.ts";
import { aQuien, type Equipo, type Lista, porDonde, quienes, type Responsable, sirvio } from "../red/contestadores.ts";
import { type Directorio, directorio, modeloDe, noHayRed } from "../red/directorio.ts";
import { contactoAjeno, esCorreo, nombreAjeno, principio } from "../red/nombres.ts";
import { dormir, Fallo, json, pronto } from "../red/pedir.ts";
import { type Estado, NoContesta, preguntar } from "../red/preguntar.ts";
import type { Mensaje, Modelo } from "../red/tipos.ts";
import { ir } from "../ruta.ts";
import { avisoGasto, zonaMonedas } from "./gastar.ts";
import { conColor, debajoDelCampo, enSuSitio, ideas, mirador, saludo } from "./portada.ts";
import { quieto } from "../vida.ts";
import { avisoVisto, pedirPermiso } from "./primera.ts";

const MAX_FICHAS = 1024;
const ICONOS_EJEMPLOS = ["lapiz", "libro", "idea", "traducir"]; // en el orden de t.preguntar.ejemplos

// Viven fuera de la página: al ir a otra pantalla y volver, la conversación sigue aquí.
const turnos: Turno[] = [];
let borrador = "";
let soloAqui = local !== null; // en el programa, encendido cada vez que se abre
let parar: AbortController | null = null; // lo que hay en marcha: una pregunta que se prepara o una respuesta que llega
let estado: (() => string) | null = null; // qué se dice encima del campo. La frase se escribe al pintar: así sale en el idioma que haya
let porLeer: Turno | null = null; // el último, mientras no se haya leído en voz alta a quien escucha la página
let repintar: ((que: "todo" | "texto" | "estado" | "quien") => void) | null = null;

/** Si al recargar la página se perdería algo: no se guarda en ningún sitio. */
export const hayConversacion = (): boolean => turnos.length > 0 || borrador.trim() !== "";

/** La línea que va debajo de cada respuesta: de dónde sale el modelo y quién contestó. */
export function origen(x: Turno): string[] {
  const o = t.preguntar.origen;
  const m = x.modelo;
  const r: string[] = [];
  if (m) {
    const p = m.parche ? o.conParche([m.parche.nombre, m.parche.etiqueta].filter(Boolean).join(" ")) : o.sinCambios;
    r.push(`${o.base(principio(m.nombre, "", 40), principio(m.origen, "", 40), principio(m.licencia, "", 40))}; ${p}`);
  } else r.push(/^[0-9a-f]{64}$/.test(x.modeloTexto) || !nombreAjeno(x.modeloTexto) ? o.desconocido : o.dice(comillas(nombreAjeno(x.modeloTexto)))); // lo dice quien contesta
  if (x.aqui) r.push(o.aqui);
  else if (x.equipo?.responsable) r.push(o.quien(enFrase(x.equipo), pais(x.equipo.pais)));
  return r;
}

function fraseEstado(e: Estado): string {
  const p = t.preguntar;
  switch (e.tipo) {
    case "buscando":
      return p.buscando;
    case "cola":
      return e.segundos === undefined ? p.colaSinTiempo : p.cola(Math.max(1, Math.round(e.segundos)));
    case "otro_camino":
      return p.otroCamino;
    case "otro_equipo":
      return p.otroEquipo;
    case "escribiendo":
      return p.escribiendo;
  }
}

/** A quiénes ha dejado la persona, mientras no cierre la página, que le contesten entrando por una puerta suya. */
const porLaSuyaVale = new Set<string>();

/** Antes de mandarla por una puerta de quien contesta se pregunta: sabría qué se le pregunta y también desde dónde. */
async function pedirPorLaSuya(e: Responsable): Promise<boolean> {
  const a = t.preguntar.porLaSuya;
  if (porLaSuyaVale.has(e.id)) return true;
  const si = await dialogo<boolean>(a.titulo, () => [h("p", null, a.texto(enFrase(e))), h("p", { clase: "tenue" }, a.otra)], [
    { texto: t.cancelar, valor: false, clase: "principal" },
    { texto: a.mandar, valor: true },
  ]);
  if (si) porLaSuyaVale.add(e.id);
  return si === true;
}

/** Devuelve el texto que se puede enviar, o null si la persona quiere cambiarlo. */
async function pasarFiltro(texto: string): Promise<string | null> {
  const f = t.preguntar.filtro;
  const hay = buscarDatos(texto);
  if (!hay.length) return texto;
  const r = await dialogo<"quitar" | "cambiar" | "asi">(
    f.titulo,
    () => [
      h("p", null, f.intro),
      h("ul", { clase: "hallazgos" }, hay.map((x) => h("li", null, h("span", { clase: "etiqueta" }, f.tipos[x.tipo]), " ", h("code", null, x.texto)))),
    ],
    [
      { texto: f.quitar, valor: "quitar", clase: "principal" },
      { texto: f.cambiar, valor: "cambiar" },
      { texto: f.asi, valor: "asi", clase: "enlace" },
    ],
  );
  if (r === "quitar") return quitarDatos(texto, hay, (x) => f.tipos[x]);
  return r === "asi" ? texto : null;
}

/**
 * Lo que hay que saber antes de mandar nada: a quién va, que puede leerla y que no lleva datos personales. null: la persona prefiere no
 * mandarla, y lo que ha escrito sigue en el campo.
 */
async function antesDeEnviar(l: Lista, d: Directorio, texto: string): Promise<{ quien: Responsable; texto: string } | null> {
  const limpio = await pasarFiltro(texto);
  if (limpio === null) return null;
  const ya = aQuien(l);
  const quien = ya && avisoVisto(ya, d.ajena) ? ya : await pedirPermiso(l, d.ajena, true);
  return quien && { quien, texto: limpio };
}

const nuevoTurno = (pregunta: string, aqui: boolean): Turno => ({
  pregunta, respuesta: "", haciendo: true, fin: null, aqui, id: "", error: "", detalle: "", equipo: null, modelo: null, modeloTexto: "",
  hora: Date.now(), recortada: false, quien: undefined, gastadas: undefined, sinPagar: undefined, vieja: false, repetida: false,
});

/** Cambia lo que se dice encima del campo. Suelta el botón si ya no hay nada en marcha. */
function decir(f: (() => string) | null): void {
  estado = f;
  repintar?.("estado");
}

interface Listo {
  texto: string;
  /** Sin ellos, contesta este ordenador. */
  quien: Responsable | null;
  d: Directorio | null;
}

/**
 * Mira a quién se le puede mandar y pide lo que haga falta. Si no se puede, devuelve por qué (una clave de t.preguntar.errores). null: la persona se
 * ha echado atrás. otraVez: se vuelve a mirar todo, porque lo de antes no ha servido.
 */
async function preparar(texto: string, otraVez: boolean, para: AbortSignal): Promise<Listo | string | null> {
  if (local !== null && soloAqui) return { texto, quien: null, d: null };
  if (navigator.onLine === false) return "sin_conexion";
  const antes = directorio();
  const d = (otraVez && (await pronto(directorio(true), 1000))) || (await antes);
  if (!d) return noHayRed() ? "sin_red" : "sin_servidores";
  if (d.contradice) return "no_coincide";
  if (!sePuedeCifrar()) return "sin_cifrado";
  const l = await quienes(d, otraVez);
  if (l.puertas === 0) return "sin_servidores";
  if (!aQuien(l) && !l.hay.some((r) => r.enLinea)) return "nadie";
  if (para.aborted) return null;
  const si = await antesDeEnviar(l, d, texto);
  return si && { ...si, d };
}

/**
 * Envía una pregunta. Llama a salio() cuando pasa a la conversación; si se cancela, no la llama. otraVez: el turno que se repite, en su mismo sitio.
 * Lo que ya se había leído de él sigue a la vista hasta que llegue algo nuevo y, si no llega nada, se queda.
 */
async function enviar(pregunta: string, salio: () => void, otraVez?: Turno): Promise<void> {
  const aqui = local !== null && soloAqui;
  const control = new AbortController();
  parar = control; // desde ya: dos toques seguidos no envían dos veces
  decir(() => (aqui ? t.preguntar.arrancando : t.preguntar.buscandoQuien));
  const antes = otraVez && { ...otraVez };
  let x = null as Turno | null;
  const abrir = (texto: string): Turno => {
    const y: Turno = Object.assign(otraVez ?? {}, nuevoTurno(texto, aqui), antes?.respuesta ? { respuesta: antes.respuesta, vieja: true } : {});
    if (!otraVez) turnos.push(y);
    x = porLeer = y;
    salio();
    return y;
  };
  const cerrar = (y: Turno, fin: Final, error = "", detalle = "") => {
    if (y.vieja) Object.assign(y, antes, fin === "parada" ? {} : { error, detalle, repetida: true });
    else Object.assign(y, { haciendo: false, fin, error, detalle });
    if (parar !== control) return; // ya se ha empezado otra cosa
    parar = null;
    estado = fin === "error" || fin === "a_medias" || fin === "parada" ? null : () => t.preguntar.lista;
    repintar?.("todo");
  };
  try {
    const parado = new Promise<null>((bien) => control.signal.addEventListener("abort", () => bien(null)));
    const listo = await Promise.race([preparar(pregunta, otraVez !== undefined, control.signal), parado]);
    if (typeof listo === "string") return cerrar(abrir(pregunta), "error", listo);
    if (!listo) {
      if (parar !== control) return;
      parar = null;
      return decir(() => t.preguntar.primera.noEnviada);
    }
    if (listo.quien) repintar?.("quien"); // puede haber elegido a otro fuera de esta pantalla
    const { mensajes, recortada } = contexto(turnos.filter((y) => y !== otraVez), listo.texto, aqui, listo.quien?.id);
    const y = Object.assign(abrir(listo.texto), { quien: listo.quien?.id, recortada });
    estado = () => (aqui ? t.preguntar.arrancando : t.preguntar.buscando);
    repintar?.("todo");
    await contestar(y, listo, mensajes, control.signal, (...z) => cerrar(y, ...z));
  } catch (e) {
    // Pase lo que pase, se dice y se suelta el botón.
    console.error(e);
    if (x) cerrar(x, "error", "roto");
    else if (parar === control) {
      parar = null;
      decir(() => t.preguntar.errores.roto);
    }
  }
}

/** Pide la respuesta y va llenando el turno con ella. */
async function contestar(x: Turno, { quien, d }: Listo, mensajes: Mensaje[], para: AbortSignal, cerrar: (fin: Final, error?: string, detalle?: string) => void): Promise<void> {
  const pon = (s: string) => {
    if (x.vieja && !s) return; // todavía se ve la de antes
    Object.assign(x, { respuesta: s, vieja: false });
    repintar?.("texto");
  };
  const di = (f: () => string) => {
    if (f() !== estado?.()) decir(f);
  };
  const acaba = (fin: string) => cerrar(fin === "largo" || fin === "bucle" ? fin : "eog");
  const manifiesto = d ? modeloDe(d.modelo, d.puertas) : Promise.resolve<Modelo | null>(null);
  try {
    if (!quien || !d) {
      const f = await chatLocal({ mensajes, max_fichas: MAX_FICHAS, t_mil: 1000 }, (s) => (di(() => t.preguntar.escribiendo), pon(s)),
        (motivo, seg) => di(() => (motivo === "ocupado" && seg ? t.preguntar.cola(seg) : t.preguntar.arrancando)), para);
      x.modeloTexto = f.modelo;
      x.modelo = (await json("/local/estado", 5000, { headers: { "X-Token": local!.token } }).catch(() => null))?.modelo ?? null;
      return acaba(f.fin);
    }
    const m = await pronto(manifiesto, 700);
    const f = await preguntar(
      { mensajes, max_fichas: MAX_FICHAS, t_mil: Math.min(1200, Math.max(500, m?.t_mil ?? 1000)) },
      quien.equipos, (e) => porDonde(e as Equipo, d),
      {
        porLaSuya: () => pedirPorLaSuya(quien),
        texto: pon,
        estado: (e) => di(() => fraseEstado(e)),
        pagado: (n) => {
          x.gastadas = n;
          repintar?.("todo");
        },
        sinPagar: (codigo, delPrograma) => (x.sinPagar = () => delPrograma ?? fraseDe(t.preguntar.monedas.razones, codigo)),
      },
      para,
      monedasYa().puede && monedasYa().usar ? pagador : undefined,
    );
    x.id = f.id;
    x.equipo = f.equipo;
    if (!porDonde(f.equipo as Equipo, d).suyas.includes(f.puerta)) sirvio(f.puerta);
    x.modeloTexto = f.modelo;
    x.modelo = /^[0-9a-f]{64}$/.test(f.modelo) ? await modeloDe(f.modelo, d.puertas) : await manifiesto;
    acaba(f.fin);
  } catch (e) {
    const algo = x.respuesta !== "" && !x.vieja;
    x.equipo ??= quien?.equipos[0] ?? null;
    if (!x.modelo && algo) x.modelo = await manifiesto;
    const mal = algo ? "a_medias" : "error";
    if (para.aborted) cerrar("parada");
    else if (e instanceof NoContesta) cerrar(mal, e.motivo);
    else if (e instanceof Fallo) cerrar(mal, e.codigo === "sin_modelo" ? "sin_modelo" : "rechazada", quien || e.message === e.codigo ? "" : e.message); // lo que diga un servidor no se repite: puede ser de cualquiera
    else cerrar(mal, quien ? "sin_conexion" : "programa");
  }
}

async function avisarProblema(x: Turno): Promise<void> {
  const p = t.preguntar.problema;
  const contacto = esCorreo(x.equipo?.contacto) ? x.equipo.contacto : ""; // si es una página u otra cosa, se dice cuál es y se copia el mensaje
  const otro = contactoAjeno(x.equipo?.contacto, comillas);
  const quien = x.equipo ? enFrase(x.equipo) : t.sinDatos;
  const motivos = p.motivos.map((m, i) => h("label", { clase: "opcion" }, h("input", { type: "radio", name: "motivo", value: m, marcado: i === 0 }), h("span", null, m)));
  const incluir = h("input", { type: "checkbox" });
  const cuerpo = () => {
    const m = motivos.map((l) => l.querySelector("input")!).find((i) => i.checked)?.value ?? "";
    const base = p.cuerpo(m, x.id, origen(x).join(". "), fechaHora(x.hora));
    return incluir.checked ? `${base}\n${p.preguntaEra}:\n${x.pregunta}\n\n${p.respuestaEra}:\n${x.respuesta}\n` : base;
  };
  const copiar = () => void alPortapapeles(cuerpo()).then((bien) => {
    decir(() => (bien ? t.copiado : t.noCopiado));
  });
  const correo = () => {
    // Un correo muy largo no cabe en un enlace: se corta y se ve cortado en el propio correo.
    const c = cuerpo();
    location.href = `mailto:${encodeURIComponent(contacto).replace(/%40/g, "@")}?subject=${encodeURIComponent(p.asunto)}&body=${encodeURIComponent(c.length > 1500 ? `${c.slice(0, 1500)}…` : c)}`;
  };
  await dialogo(
    p.titulo,
    () => [
      h("p", null, contacto ? p.intro(quien) : otro ? p.otroContacto(otro) : p.sinContacto),
      h("fieldset", null, h("legend", null, p.que), motivos),
      h("label", { clase: "opcion" }, incluir, h("span", null, p.incluir)),
    ],
    [
      ...(contacto ? [{ texto: p.correo, valor: null, clase: "principal", al: correo }] : []),
      { texto: p.copiar, valor: null, al: copiar },
      { texto: t.cancelar, valor: null, clase: "enlace" },
    ],
  );
}

function botonCopiar(texto: () => string, clase = "boton menudo"): HTMLButtonElement {
  const et = h("span", null, t.copiar);
  return h("button", {
    type: "button",
    clase,
    onclick: async () => {
      ponTexto(et, (await alPortapapeles(texto())) ? t.copiado : t.noCopiado);
      setTimeout(() => ponTexto(et, t.copiar), 2000);
    },
  }, icono("copiar"), et);
}

/** Lo que hay en pantalla de un turno. */
interface Pintado {
  nodo: HTMLElement;
  pregunta: HTMLElement;
  caja: HTMLElement;
  puesto: string; // la respuesta que hay pintada
  firma: string; // todo lo demás, para no volver a pintar lo mismo
}

export function paginaPreguntar(raiz: HTMLElement): () => void {
  const p = t.preguntar;
  const lista = h("div", { clase: "mensajes", role: "log", "aria-live": "off", "aria-label": p.respuesta });
  // Lo que oye quien usa un lector de pantalla: cada respuesta una vez, entera, al acabar. La conversación no se anuncia sola: se oiría a trozos.
  const voz = h("div", { clase: "solo-lector", "aria-live": "polite" });
  const linea = h("p", { clase: "linea-estado", role: "status" });
  const campo = h("textarea", { id: "pregunta", rows: 1, placeholder: local ? p.pista : t.portada.pista, "aria-describedby": "pie-pregunta", autocomplete: "off", enterkeyhint: matchMedia("(pointer: coarse)").matches ? "enter" : "send" });
  const pie = h("p", { id: "pie-pregunta", clase: "pie-pregunta" });
  // Al pulsar no se quita el foco del campo: así nada se mueve bajo el dedo.
  const boton = h("button", {
    type: "submit", clase: "enviar", onmousedown: (e: Event) => e.preventDefault(),
    onclick: (e: MouseEvent) => void (parar && e.detail > 1 && e.preventDefault()), // el segundo toque de un doble clic no para lo que acaba de pedirse
  });
  const eleccionTexto = h("span", null, "");
  const eleccion = h("button", { type: "button", clase: "boton enlace a-quien", onclick: () => void cambiarQuien() }, eleccionTexto, icono("punta"));
  eleccion.hidden = true; // hasta saber quién hay
  const nueva = h("button", { type: "button", clase: "boton menudo", onclick: () => limpiar() }, icono("nueva"), h("span", null, p.nueva));
  const cab = h("div", { clase: "cabecera-charla" });
  const debajo = h("div", { clase: "despues" });
  const enSitio = h("div", { clase: "en-su-sitio" }); // lo que sale en vez del campo cuando no se puede preguntar
  const lado = h("aside", { clase: "lado", "aria-label": p.lado.quien });
  const quienLee = h("p", { clase: "quien-lee" });
  const zona = h("div", { clase: "zona" });
  let vistas: ReturnType<typeof mirador> | null = null; // el planeta, solo antes de la primera pregunta
  // En el programa, antes de la primera pregunta: un dibujo al lado y, al pie, los tres hechos.
  const adorno = local ? [dibujo3d("pregunta"), h("dl", { clase: "tres-hechos" }, p.hechos.map(([a, b]) => h("div", null, h("dt", null, a), h("dd", null, b))))] : [];
  const intro = h("p", { clase: "intro-charla" }, icono("info"), h("span", null, frases(`${p.esIa} ${p.noSeGuarda}`)));
  const pintados = new Map<Turno, Pintado>();
  let pendiente = 0;
  let pulsado = 0; // cuándo se ha pulsado «Preguntar»

  // En pantallas anchas se mueve la conversación; en el móvil, la página entera.
  const rueda = (): Element => (getComputedStyle(lista).overflowY === "auto" ? lista : document.scrollingElement!);
  const abajo = () => {
    const r = rueda();
    return r.scrollHeight - r.clientHeight - r.scrollTop < 140;
  };
  const bajar = () => {
    const r = rueda();
    r.scrollTop = r.scrollHeight;
  };

  function crecer() {
    campo.style.height = "auto";
    campo.style.height = `${Math.min(campo.scrollHeight + 2, Math.max(120, innerHeight * 0.4))}px`; // 2: los bordes
  }

  function limpiar() {
    parar?.abort();
    parar = porLeer = estado = null;
    turnos.length = 0;
    pintarTodo();
    campo.focus();
  }

  /** otraVez: el turno que se repite. */
  async function mandar(texto: string, otraVez?: Turno): Promise<void> {
    texto = texto.trim();
    if (!texto || parar) return;
    if (texto.length > LIMITE_PREGUNTA) {
      const n = texto.length;
      return decir(() => t.preguntar.muyLarga(n, LIMITE_PREGUNTA));
    }
    let ha = false;
    await enviar(texto, () => {
      ha = true;
      if (campo.value.trim() !== texto) return; // un reintento no borra lo que se esté escribiendo
      campo.value = borrador = "";
      crecer();
      if (matchMedia("(pointer: coarse)").matches) campo.blur(); // cierra el teclado para ver la respuesta
    }, otraVez);
    if (ha || !repintar) return;
    if (otraVez && !campo.value.trim()) poner(texto); // se ha echado atrás: la pregunta, a mano para cambiarla
    campo.focus();
  }

  function acciones(x: Turno): Node {
    return h("div", { clase: "acciones" },
      x.respuesta && botonCopiar(() => x.respuesta),
      x.respuesta && h("button", { type: "button", clase: "boton menudo", onclick: () => void avisarProblema(x) }, icono("bandera"), h("span", null, p.problema.boton)),
    );
  }

  /** Un botón que manda algo. Se apaga al primer toque, y vuelve si al final no ha salido nada. */
  function botonManda(clase: string, ic: string | null, texto: string, hace: () => Promise<void>): HTMLButtonElement {
    const b = h("button", {
      type: "button", clase,
      onclick: () => {
        b.disabled = true;
        void hace().finally(() => (b.disabled = false));
      },
    }, ic && icono(ic), ic ? h("span", null, texto) : texto);
    return b;
  }

  /** A otro solo se le pregunta si la persona lo dice: lo elige, y la pregunta sale. */
  async function preguntarAOtro(x: Turno): Promise<void> {
    decir(() => t.preguntar.buscandoQuien);
    const si = await cambiarQuien(true).finally(() => decir(null));
    if (si) await mandar(x.pregunta, x);
  }

  /** Lo que falló se puede repetir; y lo que se paró antes de que llegara nada, también. */
  const seRepite = (x: Turno) => x.error !== "sin_modelo" && (x.fin === "error" || x.fin === "a_medias" || (x.fin === "parada" && !x.respuesta));
  /** Si es el último, lleva debajo algún botón para seguir. */
  const seSigue = (x: Turno) => !x.haciendo && (seRepite(x) || x.fin === "largo" || x.error === "sin_modelo");

  /** reciente: acaba de pasar, así que lo malo se dice también en voz alta. */
  function cierre(x: Turno, ultimo: boolean, reciente: boolean): Node[] {
    const r: Node[] = [];
    const nota = (texto: string, mal = false) => r.push(h("p", { clase: `nota ${mal ? "mal" : ""}`, role: mal && reciente ? "alert" : null }, texto));
    const porque = x.detalle || (p.errores as Record<string, string>)[x.error] || p.errores.sin_conexion;
    if (x.fin === "parada") nota(p.parada);
    if (x.fin === "a_medias") nota(x.repetida ? `${p.otraVezNada} ${porque}` : p.aMedias, true);
    if (x.fin === "largo") nota(p.alMaximo);
    if (x.fin === "bucle") nota(p.bucle);
    if (x.fin === "error") nota(porque, true);
    if (x.recortada) nota(p.larga);
    const gasto = avisoGasto(x);
    if (gasto) r.push(gasto);
    if (!ultimo || !seSigue(x)) return r;
    return [...r, h("div", { clase: "botones" },
      x.fin === "largo" && botonManda("boton", "seguir", p.seguir, () => mandar(p.ordenSeguir)),
      x.error === "sin_modelo" && h("button", { type: "button", clase: "boton principal", onclick: () => void pedirLocal("modelo/bajar").finally(() => ir("ordenador")) }, icono("bajar"), h("span", null, p.bajarIa)),
      seRepite(x) && !x.aqui && ["sin_equipos", "sin_conexion", "cola_larga"].includes(x.error) && botonManda("boton", "ojo", p.quienes.otro, () => preguntarAOtro(x)),
      seRepite(x) && botonManda("boton principal", null, t.reintentar, () => mandar(x.pregunta, x)))];
  }

  /**
   * El trozo de página de un turno. Se hace una vez y después solo se cambia lo que haya cambiado: rehacerlo quitaría a quien lee lo que tenga
   * seleccionado, y a quien va con el teclado o con un lector de pantalla, el sitio.
   */
  function pintarTurno(x: Turno, ultimo: boolean): HTMLElement {
    let y = pintados.get(x);
    if (!y) {
      const [pregunta, caja] = [h("p", null), h("div", { clase: "texto" })];
      y = { pregunta, caja, puesto: "", firma: "", nodo: h("article", { clase: "turno" },
        h("div", { clase: "pregunta" }, h("h2", null, p.tuPregunta), pregunta),
        h("div", { clase: "respuesta" },
          h("div", { clase: "quien-habla" }, dibujo3d("celda"), h("h2", null, p.respuesta), h("span", { clase: "cinta" }, p.escritoPorIa)),
          caja)) };
      pintados.set(x, y);
    }
    ponerRespuesta(x, y);
    const { respuesta, hora: _, ...resto } = x;
    const firma = JSON.stringify([resto, respuesta !== "", x.sinPagar?.(), ultimo && seSigue(x)]);
    if (firma === y.firma) return y.nodo;
    y.firma = firma;
    ponTexto(y.pregunta, x.pregunta);
    y.nodo.setAttribute("aria-busy", String(x.haciendo));
    const dentro = y.caja.parentElement!;
    const tocaba = dentro.contains(document.activeElement) && !y.caja.contains(document.activeElement);
    for (const n of [...dentro.children].slice(1)) if (n !== y.caja) n.remove();
    if (x.haciendo && (!x.respuesta || x.vieja)) y.caja.before(h("div", { clase: "pensando", "aria-hidden": "true" }, h("i"), h("i"), h("i")));
    anadir(dentro, [cierre(x, ultimo, x === porLeer),
      !x.haciendo && x.respuesta !== "" && h("div", { clase: "bajo-respuesta" },
        h("p", { clase: "origen" }, origen(x).map((o, i) => [i > 0 && h("span", { clase: "sep", "aria-hidden": "true" }, "·"), h("span", null, o)])),
        acciones(x))]);
    if (tocaba && matchMedia("(pointer: fine)").matches) campo.focus({ preventScroll: true }); // ya no está el botón que se acaba de pulsar
    return y.nodo;
  }

  /** El texto de la respuesta, solo si es otro. Los botones de copiar el código salen cuando ha acabado. */
  function ponerRespuesta(x: Turno, y: Pintado): void {
    const copia = !x.haciendo && /```|~~~/.test(x.respuesta);
    const puesto = `${copia} ${x.respuesta}`;
    if (puesto === y.puesto) return;
    y.puesto = puesto;
    vaciar(y.caja, pintar(x.respuesta, copia ? (c) => botonCopiar(() => c, "boton menudo de-codigo") : undefined));
  }

  /** Se la lee a quien escucha. Se quita enseguida: para volver a leerla está en su sitio. */
  function leerEnVozAlta(x: Turno): void {
    const n = h("div", null, pintar(x.respuesta));
    for (const e of n.querySelectorAll("[tabindex]")) e.removeAttribute("tabindex");
    voz.append(n);
    setTimeout(() => n.remove(), 7000);
  }

  const bienvenida = (): Node => (local ? h("div", { clase: "bienvenida" }, conColor(p.titulo, p.tituloPalabra), h("p", null, frases(p.esIa))) : saludo());

  const poner = (e: string) => {
    campo.value = borrador = e;
    crecer();
    pintarEstado();
    campo.focus();
  };

  /** Lo que hay debajo del campo antes de la primera pregunta. En la web, la portada; en el programa, unas ideas y cómo ayudar. */
  function inicio(): Node[] {
    if (!local) return debajoDelCampo(() => {
      campo.focus({ preventScroll: true });
      // En el móvil, con el foco se va la barra de abajo y la página encoge: si se sube a la vez, Firefox se queda a medias.
      requestAnimationFrame(() => requestAnimationFrame(() => scrollTo({ top: 0, behavior: quieto() ? "auto" : "smooth" })));
    });
    const v = p.invitaLocal;
    return [h("div", { clase: "fila-inicio" },
      panel(p.ejemplosTitulo, { justo: true }, h("ul", { clase: "indice" }, p.ejemplos.map((e, i) => h("li", null, h("button", { type: "button", onclick: () => poner(e) },
        icono(ICONOS_EJEMPLOS[i]!), h("span", null, h("strong", null, p.ejemplosTipo[i]), " ", h("small", null, e)), icono("punta", "icono punta")))))),
      h("section", { clase: "invita" }, dibujo3d("ordenador"),
        h("div", null, h("small", null, v.sello), h("h2", null, v.titulo), h("p", null, v.texto), flecha("#/ordenador", v.enlace))))];
  }

  let lee: Responsable | null = null; // a quién iría una pregunta ahora; null = todavía no se sabe o hay que elegir
  let hayQueElegir = false;
  let apagado = false; // el que se eligió no contesta ahora, y otros sí
  let soloSuyas = false; // solo se llega a él por puertas suyas

  /** La persona cambia quién contesta. La lista se vuelve a pedir. Devuelve si ha elegido. enviar: después sale una pregunta que ya estaba escrita, y la ventana lo dice. */
  async function cambiarQuien(enviar = false): Promise<boolean> {
    const d = await directorio();
    if (!d || d.contradice || !(await pedirPermiso(await quienes(d, true), d.ajena, enviar, false))) return false;
    await pintarQuien();
    return true;
  }

  let mirar = 0; // mientras no se pueda preguntar, se vuelve a mirar de vez en cuando
  const mirarOtraVez = () => void pintarQuien(true);

  async function pintarQuien(deNuevo = false): Promise<void> {
    clearTimeout(mirar);
    const d = local && soloAqui ? null : await directorio(deNuevo && !local);
    const l = d && !d.contradice ? await quienes(d, deNuevo) : null;
    lee = l && aQuien(l);
    hayQueElegir = l !== null && l.hay.length > 0 && !lee;
    soloSuyas = d !== null && lee !== null && lee.equipos.length > 0 && lee.equipos.every((e) => !porDonde(e, d).ajenas.length);
    if (!repintar) return;
    // Antes de la primera pregunta no se pide elegir a nadie: lo hace la ventana que sale al preguntar.
    eleccion.hidden = !l?.hay.length || (local !== null && soloAqui) || (!local && !lee && !turnos.length);
    // El aviso ocupa el sitio del campo. Con algo escrito, o con una conversación, el campo se queda: eso no se esconde.
    const aviso = local || turnos.length || parar ? null : enSuSitio(juzgar(d, l).puede, mirarOtraVez);
    if (!aviso !== !enSitio.firstChild || aviso?.textContent !== enSitio.textContent) vaciar(enSitio, aviso);
    raiz.classList.toggle("sin-preguntar", aviso !== null && !campo.value.trim());
    if (aviso) mirar = window.setTimeout(mirarOtraVez, 25_000);
    apagado = lee !== null && !lee.enLinea && l!.hay.some((r) => r.enLinea);
    pintarPie();
    void pintarLado();
  }

  function pintarPie(): void {
    const aqui = local && soloAqui;
    // En la conversación ya se sabe de quién es: una línea corta, con «Cambiar» al lado, y más sitio para leer.
    const corta = turnos.length > 0 && lee !== null && !apagado;
    ponTexto(eleccionTexto, apagado ? p.quienes.otro : corta ? p.quienes.cambiar : lee ? p.quienes.boton(enFrase(lee)) : p.quienes.sinElegir);
    if (corta) eleccion.setAttribute("aria-label", `${p.quienes.boton(enFrase(lee!))}. ${p.quienes.cambiar}`);
    else eleccion.removeAttribute("aria-label");
    vaciar(pie, icono(aqui ? "casa" : "ojo"), h("span", null, frases(aqui ? p.pieLocal : hayQueElegir ? p.pieSinElegir : lee && apagado ? p.pieApagado(enFrase(lee)) : !lee || lee.deRed ? p.pieRed : corta ? p.pieCorto(enFrase(lee)) : p.pieOtro(enFrase(lee))),
      !aqui && lee && soloSuyas && ` ${p.porLaSuya.pie}`));
    if (local) ponTexto(explica, soloAqui ? p.soloAquiEncendido : hayQueElegir ? p.soloAquiSinElegir : !lee || lee.deRed ? p.soloAquiApagado : p.soloAquiOtro(enFrase(lee)));
  }

  /** A la derecha de la conversación, y en una línea en el móvil: quién lee la pregunta y qué IA contesta. */
  async function pintarLado(): Promise<void> {
    if (!turnos.length) return;
    const aqui = local !== null && soloAqui;
    const l = p.lado;
    const d = aqui ? null : await directorio();
    const m = aqui ? (await verLocal<EstadoLocal>("estado").catch(() => null))?.modelo : d && (await modeloDe(d.modelo, d.puertas));
    if (!repintar || !turnos.length || aqui !== (local !== null && soloAqui)) return;
    // Quién leería la próxima. Si es quien contestó la última, el ordenador con el que lo hizo: puede tener varios, en países distintos.
    const ultimo = turnos.at(-1)!;
    const e = ultimo.equipo && (!lee || ultimo.quien === lee.id) && !hayQueElegir ? ultimo.equipo : lee?.equipos[0] ?? (hayQueElegir ? undefined : d?.red.contestadores[0]);
    const suyo = !!e && !d?.red.contestadores.some((c) => c.nodo.toLowerCase() === e.nodo.toLowerCase()); // no es del proyecto
    const pegado = abajo(); // esta línea llega tarde y empuja lo de abajo: que no lo esconda
    vaciar(quienLee, icono(aqui ? "casa" : "ojo"), h("span", null, aqui ? l.noSale : e?.responsable ? l.laLee(enFrase(e), pais(e.pais)) : hayQueElegir ? p.pieSinElegir : p.pieRed));
    if (pegado) bajar();
    vaciar(lado,
      panel(l.quien, { justo: true },
        ficha([[l.contesta, aqui ? l.este : e && enFrase(e)], !aqui && [l.donde, e && pais(e.pais)], [l.guarda, suyo && !aqui ? l.noSabemos : l.no], [l.entrena, suyo && !aqui ? l.noSabemos : l.no]]),
        aparte(aqui ? l.noSale : l.cifrada, aqui ? "casa" : "candado")),
      panel(l.ia, { justo: true },
        fichaModelo(m),
        flecha("#/estado", l.examenes)));
  }

  function pintarTodo() {
    if (!turnos.length && !local && !vistas) zona.append(...(vistas = mirador(directorio(), zona)).nodos);
    else if (turnos.length && vistas) {
      vistas.parar();
      for (const x of vistas.nodos) x.remove();
      vistas = null;
    }
    const nada = turnos.length === 0;
    zona.classList.toggle("cosmos", vistas !== null);
    zona.classList.toggle("esq", nada);
    for (const x of adorno) if (x.isConnected !== nada) nada ? zona.append(x) : x.remove();
    const pegado = abajo() || (!nada && raiz.classList.contains("vacia")); // al empezar, a donde va a salir la respuesta
    if (raiz.classList.contains("vacia") !== nada) pintarPie();
    raiz.classList.toggle("vacia", nada);
    campo.placeholder = !nada ? p.pistaOtra : local ? p.pista : t.portada.pista;
    crecer(); // en la conversación, el campo es más bajo que en la portada
    if (nada) {
      pintados.clear();
      vaciar(cab);
      vaciar(lista, bienvenida());
      if (!debajo.firstChild) vaciar(debajo, inicio());
    } else {
      if (!cab.firstChild) vaciar(cab, h("h1", { tabindex: "-1" }, p.conversacion), nueva);
      if (debajo.firstChild) vaciar(debajo);
      if (!intro.isConnected) vaciar(lista, intro);
      for (const [i, x] of turnos.entries()) { // los que ya estaban no se mueven de su sitio
        const n = pintarTurno(x, i === turnos.length - 1);
        if (!n.isConnected) lista.append(n);
      }
      void pintarLado();
    }
    if (porLeer && !porLeer.haciendo) {
      if (porLeer.respuesta && !porLeer.repetida) leerEnVozAlta(porLeer);
      porLeer = null;
    }
    pintarEstado();
    if (pegado && !nada) bajar();
  }

  function pintarTexto() {
    pendiente = 0;
    const x = turnos.at(-1);
    const y = x && pintados.get(x);
    if (!x || !y) return pintarTodo();
    const pegado = abajo();
    if (x.respuesta && !x.vieja) y.nodo.querySelector(".pensando")?.remove();
    ponerRespuesta(x, y);
    if (pegado) bajar();
  }

  function pintarEstado() {
    const haciendo = parar !== null;
    const frase = estado?.() ?? "";
    const pegado = frase !== linea.textContent && turnos.length > 0 && abajo(); // esa línea ocupa sitio: que no tape lo último
    ponTexto(linea, frase);
    linea.classList.toggle("solo-lector", !haciendo && frase === p.lista); // verlo ya se ve; quien escucha, no
    if (boton.dataset.modo !== (haciendo ? "parar" : "enviar")) {
      boton.dataset.modo = haciendo ? "parar" : "enviar";
      vaciar(boton, h("span", { clase: "palabra", "aria-hidden": "true" }, haciendo ? p.parar : p.enviar), icono(haciendo ? "parar" : "enviar"));
      boton.title = haciendo ? p.parar : p.enviar;
      boton.setAttribute("aria-label", boton.title);
    }
    if (fichas) fichas.hidden = campo.value.trim() !== "" && !t.portada.fichas.some(([, x]) => x === campo.value); // tocarlas borraría lo que se ha escrito
    pintarPie();
    if (pegado) bajar();
  }

  repintar = (que) => {
    try {
      if (que === "todo") {
        pintarTodo();
        if (!turnos.at(-1)?.haciendo) gastar?.refrescar(); // puede haber bajado el crédito
      } else if (que === "estado") pintarEstado();
      else if (que === "quien") void pintarQuien();
      else if (!pendiente) pendiente = requestAnimationFrame(pintarTexto);
    } catch (e) {
      console.error(e); // que una cosa no se pueda pintar no para la pregunta
    }
  };

  const gastar = local ? zonaMonedas() : null;
  const interruptor = local
    ? h("label", { clase: "interruptor" },
        h("input", {
          type: "checkbox", role: "switch", marcado: soloAqui,
          onchange: (e: Event) => {
            soloAqui = (e.target as HTMLInputElement).checked;
            gastar?.ver(!soloAqui);
            pintarEstado();
            void pintarQuien();
          },
        }),
        h("span", { clase: "riel", "aria-hidden": "true" }),
        h("span", null, p.soloAqui))
    : h("button", {
        type: "button", clase: "boton enlace",
        onclick: async () => {
          const m = await Promise.race([directorio().then(modeloDeHoy), dormir(1000)]);
          const r = await dialogo<"ver">(p.solo.titulo, () => [h("p", null, p.solo.texto), h("p", { clase: "tenue" }, p.solo.necesita(pide(m || modeloNormal()).memoria))], [
            { texto: p.solo.ver, valor: "ver", clase: "principal" },
            { texto: t.cerrar, valor: null as never },
          ]);
          if (r === "ver") ir("ayudar");
        },
      }, h("span", null, p.soloAquiEnlace), icono("flecha"));
  const fichas = local ? null : ideas(poner);
  const explica = h("span", { clase: "solo-lector", role: "status" }, soloAqui ? p.soloAquiEncendido : p.soloAquiApagado); // a la vista ya lo dice la línea de al lado

  const quien = h("div", { clase: "quien-la-lee" }, pie, eleccion);
  const privado = h("div", { clase: local ? "privado" : "privado en-web" }, interruptor, local && explica);
  const forma = h("form", {
    clase: "redactor",
    onsubmit: (e: Event) => {
      e.preventDefault();
      if (parar) {
        if (!matchMedia("(pointer: coarse)").matches || Date.now() - pulsado > 350) parar.abort(); // con el dedo, dos toques seguidos son uno
      } else if (campo.value.trim()) {
        pulsado = Date.now();
        void mandar(campo.value);
      } else {
        decir(() => t.preguntar.escribeAntes);
        campo.focus();
      }
    },
  },
    linea,
    h("div", { clase: "caja" }, h("label", { for: "pregunta", clase: "solo-lector" }, p.campo), campo, boton),
    h("div", { clase: "bajo-caja" }, local ? [privado, quien] : [quien, privado]), // en el programa va antes el interruptor: así no se mueve al pulsarlo
    gastar?.nodo,
    fichas,
  );
  campo.addEventListener("input", () => {
    borrador = campo.value;
    crecer();
    const n = campo.value.length;
    if (n > LIMITE_PREGUNTA) estado = () => p.muyLarga(n, LIMITE_PREGUNTA);
    else if (!parar) estado = null;
    pintarEstado();
  });
  campo.addEventListener("keydown", (e) => {
    // En el ordenador, Intro envía y Mayúsculas+Intro salta de línea. En el móvil, Intro salta de línea.
    if (e.key === "Enter" && !e.shiftKey && !e.isComposing && matchMedia("(pointer: fine)").matches) {
      e.preventDefault();
      if (!parar) boton.click(); // como pulsarlo: requestSubmit() no está en Safari 15
    }
  });

  campo.value = borrador;
  raiz.classList.add("charla");
  raiz.classList.toggle("web", !local);
  zona.append(quienLee, lista, voz, enSitio, forma);
  raiz.append(cab, zona, debajo, lado);
  pintarTodo();
  gastar?.ver(!soloAqui);
  requestAnimationFrame(crecer);
  if (turnos.length) requestAnimationFrame(bajar);
  void pintarQuien();
  const enOtraPestaña = (e: StorageEvent) => void (e.key?.endsWith("responsable") && pintarQuien());
  addEventListener("storage", enOtraPestaña);
  const alVolver = () => void (!document.hidden && enSitio.firstChild && mirarOtraVez());
  for (const x of ["online", "offline"]) addEventListener(x, mirarOtraVez);
  document.addEventListener("visibilitychange", alVolver);
  // Se lee ya, para que la primera pregunta no espere y para no dejar escribir en vano.
  void directorio().then(async (d) => {
    if (!repintar || estado || parar || !local || soloAqui) return; // en la web lo dice el aviso que sale en el sitio del campo
    const l = d && !d.contradice ? await quienes(d) : null;
    if (l && l.puertas !== 0 && (d!.red.contestadores.length || l.hay.length)) return;
    if (!estado && !parar) decir(() => (d?.contradice ? t.preguntar.errores.no_coincide : !l ? t.preguntar.errores.sin_red : l.puertas === 0 ? t.preguntar.errores.sin_servidores : t.legal.sinResponsables));
  });
  return () => {
    repintar = null;
    removeEventListener("storage", enOtraPestaña);
    for (const x of ["online", "offline"]) removeEventListener(x, mirarOtraVez);
    document.removeEventListener("visibilitychange", alVolver);
    clearTimeout(mirar);
    gastar?.soltar();
    vistas?.parar();
    raiz.classList.remove("charla", "vacia", "web", "sin-preguntar");
  };
}
