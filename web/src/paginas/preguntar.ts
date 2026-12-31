// Página «Preguntar». Orden antes de enviar: filtro de datos personales y, la primera vez, el aviso.
import { contexto, type Final, LIMITE_PREGUNTA, type Turno } from "../charla.ts";
import { dialogo } from "../dialogo.ts";
import { alPortapapeles, h, ponTexto, s, vaciar } from "../dom.ts";
import { buscarDatos, quitarDatos } from "../filtro.ts";
import { monedasYa, pagador } from "../gastar.ts";
import { guardar, leer } from "../guardar.ts";
import { dibujo3d, icono } from "../iconos.ts";
import { duracion, fechaHora, fraseDe, pais, t } from "../idioma.ts";
import { chatLocal, type EstadoLocal, local, pedirLocal, verLocal } from "../local.ts";
import { pintar } from "../marcado.ts";
import { modeloDeHoy, modeloNormal, pide } from "../modelo.ts";
import { ficha, fichaModelo, flecha, panel, sello } from "../piezas.ts";
import { sePuedeCifrar } from "../red/cifrado.ts";
import { aQuien, CABEN, elegir, type Equipo, type Lista, porDonde, quienes, type Responsable, sirvio } from "../red/contestadores.ts";
import { type Directorio, directorio, modeloDe } from "../red/directorio.ts";
import { dormir, Fallo, json } from "../red/pedir.ts";
import { type Estado, NoContesta, preguntar } from "../red/preguntar.ts";
import type { Modelo } from "../red/tipos.ts";
import { ir } from "../ruta.ts";
import { avisoGasto, zonaMonedas } from "./gastar.ts";

const VERSION_AVISO = "2026-12-29";
const MAX_FICHAS = 1024;
const ICONOS_EJEMPLOS = ["lapiz", "libro", "idea", "traducir"]; // en el orden de t.preguntar.ejemplos

// Viven fuera de la página: al ir a otra pantalla y volver, la conversación sigue aquí.
const turnos: Turno[] = [];
let borrador = "";
let soloAqui = local !== null; // en el programa, encendido cada vez que se abre
let parar: AbortController | null = null;
let estado = "";
let repintar: ((que: "todo" | "texto" | "estado" | "quien") => void) | null = null;

/** Cada responsable pide su aviso, también si se llama igual que otro: lo que lo distingue es su id. */
const avisoVisto = (r: Responsable, ajena: string | null) => {
  const a = leer<{ v: string; responsable: string; id?: string; ajena?: string | null }>("aviso");
  return a?.v === VERSION_AVISO && a.responsable === r.nombre && (a.id ?? a.responsable) === r.id && (a.ajena ?? null) === ajena;
};

/** Enseña quién puede contestar y deja elegir. Devuelve a quien se elige, o null si se cierra sin elegir. */
async function pedirQuien(l: Lista, porque = ""): Promise<Responsable | null> {
  const q = t.preguntar.quienes;
  const ya = aQuien(l);
  const salen = l.hay.filter((r) => r.enLinea || r.deRed).slice(0, CABEN);
  const filas = [...new Set([...salen, ...(ya ? [ya] : [])])].map((r) => {
    const radio = h("input", { type: "radio", name: "quien", value: r.id, marcado: r.id === ya?.id });
    const datos = [r.contacto, pais(r.pais), r.deRed ? q.deRed : q.codigo(r.codigo), r.desde > 0 && q.desde(duracion((Date.now() - r.desde) / 1000)), r.enLinea ? q.enLinea : q.noEnLinea];
    return { r, radio, nodo: h("label", { clase: "opcion quien" }, radio, h("span", null, h("strong", null, r.nombre), h("small", null, datos.filter(Boolean).join(" · ")), r.parecido && h("small", { clase: "mal" }, q.parecido))) };
  });
  const si = await dialogo<boolean>(
    q.titulo,
    () => (filas.length ? [porque ? h("p", null, porque) : null, h("p", null, q.intro), h("fieldset", null, h("legend", { clase: "solo-lector" }, q.titulo), filas.map((f) => f.nodo))] : [h("p", null, q.nadie)]),
    filas.length ? [{ texto: t.cancelar, valor: false }, { texto: q.elegir, valor: true, clase: "principal" }] : [{ texto: t.cerrar, valor: false }],
  );
  const r = si ? (filas.find((f) => f.radio.checked)?.r ?? null) : null;
  if (r) await elegir(r);
  return r;
}

/** La línea que va debajo de cada respuesta: de dónde sale el modelo y quién contestó. */
export function origen(x: Turno): string[] {
  const o = t.preguntar.origen;
  const m = x.modelo;
  const r: string[] = [];
  if (m) {
    const p = m.parche ? o.conParche([m.parche.nombre, m.parche.etiqueta].filter(Boolean).join(" ")) : o.sinCambios;
    r.push(`${o.base(m.nombre, m.origen, m.licencia)}; ${p}`);
  } else r.push(x.modeloTexto && !/^[0-9a-f]{64}$/.test(x.modeloTexto) ? `${x.modeloTexto}` : o.desconocido);
  if (x.aqui) r.push(o.aqui);
  else if (x.equipo?.responsable) r.push(o.quien(x.equipo.responsable, pais(x.equipo.pais)));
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

/** ajena: quién lleva el servidor que enseña esta página, si no es del proyecto. */
async function pedirAviso(e: Responsable, ajena: string | null): Promise<boolean> {
  const a = t.preguntar.aviso;
  const punto = (ic: string, texto: string, extra?: Node) => h("li", null, icono(ic), h("span", null, texto, extra && " ", extra));
  const r = await dialogo<boolean>(
    a.titulo,
    (cerrar) => [
      h("ul", { clase: "puntos" },
        punto("preguntar", a.ia),
        punto("nube", a.sale(e.nombre || t.sinDatos, pais(e.pais))),
        ajena !== null && punto("aviso", a.ajena(ajena)),
        e.deRed ? punto("candado", a.guarda) : punto("aviso", t.preguntar.quienes.ajeno(e.nombre)),
        punto("aviso", a.datos),
        punto("casa", a.aqui, h("a", { href: "#/ayudar", onclick: () => cerrar(null) }, a.programa)),
      ),
      h("p", { clase: "tenue" }, a.edad, " ", e.nombre ? a.responsable(e.nombre, e.contacto) : a.sinResponsable, " ",
        h("a", { href: "#/privacidad", onclick: () => cerrar(null) }, a.privacidad)),
    ],
    [
      { texto: t.cancelar, valor: false },
      { texto: a.aceptar, valor: true, clase: "principal" },
    ],
  );
  if (r) guardar("aviso", { v: VERSION_AVISO, responsable: e.nombre, id: e.id, ajena, ms: Date.now() });
  return r === true;
}

/** A quiénes ha dejado la persona, mientras no cierre la página, que le contesten entrando por una puerta suya. */
const porLaSuyaVale = new Set<string>();

/** Antes de mandarla por una puerta de quien contesta se pregunta: sabría qué se le pregunta y también desde dónde. */
async function pedirPorLaSuya(e: Responsable): Promise<boolean> {
  const a = t.preguntar.porLaSuya;
  if (porLaSuyaVale.has(e.id)) return true;
  const si = await dialogo<boolean>(a.titulo, () => [h("p", null, a.texto(e.nombre || t.sinDatos)), h("p", { clase: "tenue" }, a.otra)], [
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

function nuevoTurno(pregunta: string, aqui: boolean): Turno {
  return {
    pregunta, respuesta: "", haciendo: true, fin: null, aqui, id: "", error: "", detalle: "", equipo: null, modelo: null,
    modeloTexto: "", hora: Date.now(), recortada: false,
  };
}

function acabar(x: Turno, fin: Final, error = "", detalle = ""): void {
  Object.assign(x, { haciendo: false, fin, error, detalle });
  parar = null;
  estado = fin === "error" || fin === "a_medias" || fin === "parada" ? "" : t.preguntar.lista;
  repintar?.("todo");
}

/** Envía una pregunta. Llama a salio() cuando pasa a la conversación; si se cancela, no la llama. */
async function enviar(textoOriginal: string, salio: () => void): Promise<void> {
  let texto = textoOriginal.trim();
  if (!texto || parar) return;
  const aqui = local !== null && soloAqui;
  const control = new AbortController();
  parar = control; // desde ya: dos toques seguidos no envían dos veces
  let d: Directorio | null = null;
  let quien: Responsable | null = null;
  if (!aqui) {
    const falla = (error: string) => {
      const x = nuevoTurno(texto, false);
      turnos.push(x);
      salio();
      acabar(x, "error", error);
    };
    if (navigator.onLine === false) return falla("sin_conexion");
    d = await directorio();
    if (!d) return falla("sin_red");
    if (d.contradice) return falla("no_coincide");
    if (!sePuedeCifrar()) return falla("sin_cifrado");
    const l = await quienes(d);
    if (!l.hay.length) return falla("sin_red");
    quien = aQuien(l) ?? (await pedirQuien(l, l.elegido ? t.preguntar.quienes.yaNo(l.elegido.nombre) : ""));
    const limpio = quien && (await pasarFiltro(texto));
    if (!quien || limpio === null || (!avisoVisto(quien, d.ajena) && !(await pedirAviso(quien, d.ajena)))) {
      parar = null;
      return;
    }
    texto = limpio;
    repintar?.("quien"); // puede haber elegido a otro fuera de esta pantalla
  }
  const { mensajes, recortada } = contexto(turnos, texto, aqui, quien?.id);
  const x = nuevoTurno(texto, aqui);
  x.quien = quien?.id;
  x.recortada = recortada;
  turnos.push(x);
  salio();
  estado = aqui ? t.preguntar.arrancando : t.preguntar.buscando;
  repintar?.("todo");
  const pon = (s: string) => {
    x.respuesta = s;
    repintar?.("texto");
  };
  const di = (s: string) => {
    if (s === estado) return;
    estado = s;
    repintar?.("estado");
  };
  const manifiesto = d ? modeloDe(d.modelo, d.puertas) : Promise.resolve<Modelo | null>(null);
  try {
    if (aqui) {
      const f = await chatLocal({ mensajes, max_fichas: MAX_FICHAS, t_mil: 1000 }, (s) => (di(t.preguntar.escribiendo), pon(s)),
        (motivo, seg) => di(motivo === "ocupado" && seg ? t.preguntar.cola(seg) : t.preguntar.arrancando), control.signal);
      x.modeloTexto = f.modelo;
      x.modelo = (await json("/local/estado", 5000, { headers: { "X-Token": local!.token } }).catch(() => null))?.modelo ?? null;
      return acabar(x, f.fin === "largo" || f.fin === "bucle" ? f.fin : "eog");
    }
    const m = await Promise.race([manifiesto, new Promise<null>((r) => setTimeout(() => r(null), 1500))]);
    const f = await preguntar(
      { mensajes, max_fichas: MAX_FICHAS, t_mil: Math.min(1200, Math.max(500, m?.t_mil ?? 1000)) },
      quien!.equipos, (e) => porDonde(e as Equipo, d!),
      {
        porLaSuya: () => pedirPorLaSuya(quien!),
        texto: pon,
        estado: (e) => di(fraseEstado(e)),
        pagado: (n) => {
          x.gastadas = n;
          repintar?.("todo");
        },
        sinPagar: (codigo, delPrograma) => (x.sinPagar = delPrograma ?? fraseDe(t.preguntar.monedas.razones, codigo)),
      },
      control.signal,
      monedasYa().puede && monedasYa().usar ? pagador : undefined,
    );
    x.id = f.id;
    x.equipo = f.equipo;
    if (!porDonde(f.equipo as Equipo, d!).suyas.includes(f.puerta)) sirvio(f.puerta);
    x.modeloTexto = f.modelo;
    x.modelo = /^[0-9a-f]{64}$/.test(f.modelo) ? await modeloDe(f.modelo, d!.puertas) : await manifiesto;
    acabar(x, f.fin === "largo" || f.fin === "bucle" ? f.fin : "eog");
  } catch (e) {
    x.equipo ??= quien?.equipos[0] ?? null;
    if (!x.modelo && x.respuesta && !aqui) x.modelo = await manifiesto;
    if (control.signal.aborted) acabar(x, "parada");
    else if (e instanceof NoContesta) acabar(x, x.respuesta ? "a_medias" : "error", e.motivo);
    else if (e instanceof Fallo) acabar(x, x.respuesta ? "a_medias" : "error", e.codigo === "sin_modelo" ? "sin_modelo" : "rechazada", e.message === e.codigo ? "" : e.message);
    else acabar(x, x.respuesta ? "a_medias" : "error", aqui ? "programa" : "sin_conexion");
  }
}

async function avisarProblema(x: Turno): Promise<void> {
  const p = t.preguntar.problema;
  const contacto = x.equipo?.contacto ?? "";
  const quien = x.equipo?.responsable || t.sinDatos;
  const motivos = p.motivos.map((m, i) => h("label", { clase: "opcion" }, h("input", { type: "radio", name: "motivo", value: m, marcado: i === 0 }), h("span", null, m)));
  const incluir = h("input", { type: "checkbox" });
  const cuerpo = () => {
    const m = motivos.map((l) => l.querySelector("input")!).find((i) => i.checked)?.value ?? "";
    const base = p.cuerpo(m, x.id, origen(x).join(". "), fechaHora(x.hora));
    return incluir.checked ? `${base}\n${p.preguntaEra}:\n${x.pregunta}\n\n${p.respuestaEra}:\n${x.respuesta}\n` : base;
  };
  const copiar = () => void alPortapapeles(cuerpo()).then((bien) => {
    estado = bien ? t.copiado : t.noCopiado;
    repintar?.("estado");
  });
  const correo = () => {
    // Un correo muy largo no cabe en un enlace: se corta y se ve cortado en el propio correo.
    const c = cuerpo();
    location.href = `mailto:${encodeURIComponent(contacto).replace(/%40/g, "@")}?subject=${encodeURIComponent(p.asunto)}&body=${encodeURIComponent(c.length > 1500 ? `${c.slice(0, 1500)}…` : c)}`;
  };
  await dialogo(
    p.titulo,
    () => [
      h("p", null, contacto ? p.intro(quien) : p.sinContacto),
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

/** Las celdas de línea fina que hay detrás del título. */
const celdas = (): Node => {
  const c = (a: number, b: number) => `M0-${a} ${b}-${a / 2}V${a / 2}L0 ${a}-${b} ${a / 2}V-${a / 2}z`;
  return h("div", { clase: "arcos", "aria-hidden": "true" }, s("svg", { viewBox: "-550 -450 1100 900", focusable: "false" },
    [[150, 130], [250, 216.5], [350, 303], [440, 381]].map(([a, b]) => s("path", { d: c(a!, b!) }))));
};

export function paginaPreguntar(raiz: HTMLElement): () => void {
  const p = t.preguntar;
  const lista = h("div", { clase: "mensajes", role: "log", "aria-label": p.respuesta });
  const linea = h("p", { clase: "linea-estado", role: "status" });
  const campo = h("textarea", { id: "pregunta", rows: 1, placeholder: p.pista, "aria-describedby": "pie-pregunta", autocomplete: "off", enterkeyhint: matchMedia("(pointer: coarse)").matches ? "enter" : "send" });
  const pie = h("p", { id: "pie-pregunta", clase: "pie-pregunta" });
  // Al pulsar no se quita el foco del campo: así nada se mueve bajo el dedo.
  const boton = h("button", { type: "submit", clase: "enviar", onmousedown: (e: Event) => e.preventDefault() });
  const eleccionTexto = h("span", null, "");
  const eleccion = h("button", { type: "button", clase: "boton enlace", onclick: () => void cambiarQuien() }, eleccionTexto, icono("punta"));
  eleccion.hidden = true; // hasta saber quién hay
  const nueva = h("button", { type: "button", clase: "boton menudo", onclick: () => limpiar() }, icono("nueva"), h("span", null, p.nueva));
  const cab = h("div", { clase: "cabecera-charla" });
  const debajo = h("div", { clase: "despues" });
  const lado = h("aside", { clase: "lado", "aria-label": p.lado.quien });
  const quienLee = h("p", { clase: "quien-lee" });
  let vivo: { turno: Turno; caja: HTMLElement } | null = null;
  let pendiente = 0;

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
    turnos.length = 0;
    estado = "";
    pintarTodo();
    campo.focus();
  }

  async function mandar(texto: string) {
    if (texto.length > LIMITE_PREGUNTA) {
      estado = p.muyLarga(texto.length, LIMITE_PREGUNTA);
      pintarEstado();
      return;
    }
    let ha = false;
    await enviar(texto, () => {
      ha = true;
      if (campo.value.trim() !== texto.trim()) return; // un reintento no borra lo que se esté escribiendo
      campo.value = borrador = "";
      crecer();
      if (matchMedia("(pointer: coarse)").matches) campo.blur(); // cierra el teclado para ver la respuesta
    });
    if (!ha) campo.focus();
    pintarEstado();
  }

  function acciones(x: Turno): Node {
    return h("div", { clase: "acciones" },
      x.respuesta && botonCopiar(() => x.respuesta),
      x.respuesta && h("button", { type: "button", clase: "boton menudo", onclick: () => void avisarProblema(x) }, icono("bandera"), h("span", null, p.problema.boton)),
    );
  }

  function cierre(x: Turno, ultimo: boolean): Node[] {
    const r: Node[] = [];
    const nota = (texto: string, clase = "") => r.push(h("p", { clase: `nota ${clase}` }, texto));
    if (x.fin === "parada") nota(p.parada);
    if (x.fin === "a_medias") nota(p.aMedias, "mal");
    if (x.fin === "largo") nota(p.alMaximo);
    if (x.fin === "bucle") nota(p.bucle);
    if (x.fin === "error") nota(x.detalle || (p.errores as Record<string, string>)[x.error] || p.errores.sin_conexion, "mal");
    if (x.recortada) nota(p.larga);
    const gasto = avisoGasto(x);
    if (gasto) r.push(gasto);
    if (ultimo && x.fin === "largo") {
      r.push(h("button", { type: "button", clase: "boton", onclick: () => void mandar(p.ordenSeguir) }, icono("seguir"), h("span", null, p.seguir)));
    }
    if (ultimo && x.error === "sin_modelo") {
      r.push(h("button", { type: "button", clase: "boton principal", onclick: () => void pedirLocal("modelo/bajar").finally(() => ir("ordenador")) }, icono("bajar"), h("span", null, p.bajarIa)));
    } else if (ultimo && (x.fin === "error" || x.fin === "a_medias")) {
      if (!x.aqui && ["sin_equipos", "sin_conexion", "cola_larga"].includes(x.error)) { // a otro solo se le pregunta si la persona lo dice
        r.push(h("button", { type: "button", clase: "boton", onclick: () => void cambiarQuien() }, icono("ojo"), h("span", null, p.quienes.otro)));
      }
      r.push(h("button", {
        type: "button",
        clase: "boton principal",
        onclick: () => {
          turnos.pop();
          void directorio(true).then(() => mandar(x.pregunta));
        },
      }, t.reintentar));
    }
    return r;
  }

  function pintarTurno(x: Turno, ultimo: boolean): Node {
    const caja = h("div", { clase: "texto" }, x.respuesta ? pintar(x.respuesta, (c) => botonCopiar(() => c, "boton menudo de-codigo")) : null);
    if (x.haciendo) vivo = { turno: x, caja };
    return h("article", { clase: "turno", "aria-busy": x.haciendo ? "true" : "false" },
      h("div", { clase: "pregunta" }, h("h2", null, p.tuPregunta), h("p", null, x.pregunta)),
      h("div", { clase: "respuesta" },
        h("div", { clase: "quien-habla" }, dibujo3d("celda"), h("h2", null, p.respuesta), h("span", { clase: "cinta" }, p.escritoPorIa)),
        x.haciendo && !x.respuesta ? h("div", { clase: "pensando", "aria-hidden": "true" }, h("i"), h("i"), h("i")) : null,
        caja,
        cierre(x, ultimo),
        !x.haciendo && x.respuesta
          ? h("div", { clase: "bajo-respuesta" },
              h("p", { clase: "origen" }, origen(x).map((o, i) => [i > 0 && h("span", { clase: "sep", "aria-hidden": "true" }, "·"), h("span", null, o)])),
              acciones(x))
          : null,
      ),
    );
  }

  function bienvenida(): Node {
    const [antes, despues] = p.titulo.split(p.tituloPalabra);
    return h("div", { clase: "bienvenida" },
      h("h1", { tabindex: "-1" }, antes, h("em", null, p.tituloPalabra), despues),
      h("p", null, p.esIa));
  }

  /** Lo que hay debajo del campo antes de la primera pregunta. */
  function inicio(): Node[] {
    const poner = (e: string) => {
      campo.value = borrador = e;
      crecer();
      pintarEstado();
      campo.focus();
    };
    const v = local ? p.invitaLocal : p.invita;
    return [
      h("dl", { clase: "tres-hechos" }, p.hechos.map(([a, b]) => h("div", null, h("dt", null, a), h("dd", null, b)))),
      h("div", { clase: "fila-inicio" },
        panel(p.ejemplosTitulo, { justo: true }, h("ul", { clase: "indice" }, p.ejemplos.map((e, i) => h("li", null, h("button", { type: "button", onclick: () => poner(e) },
          icono(ICONOS_EJEMPLOS[i]!), h("span", null, h("strong", null, e), h("small", null, p.ejemplosTipo[i])), icono("punta", "icono punta")))))),
        h("section", { clase: "invita esq" },
          h("div", null, sello(v.sello), h("h2", null, v.titulo), h("p", null, v.texto), flecha(local ? "#/ordenador" : "#/ayudar", v.enlace)),
          dibujo3d(local ? "ordenador" : "panal"))),
    ];
  }

  let lee: Responsable | null = null; // a quién iría una pregunta ahora; null = todavía no se sabe o hay que elegir
  let hayQueElegir = false;
  let soloSuyas = false; // solo se llega a él por puertas suyas

  /** La persona cambia quién contesta. La lista se vuelve a pedir. */
  async function cambiarQuien(): Promise<void> {
    const d = await directorio();
    if (!d || d.contradice) return;
    if (await pedirQuien(await quienes(d, true))) await pintarQuien();
  }

  async function pintarQuien(): Promise<void> {
    const d = local && soloAqui ? null : await directorio();
    const l = d && !d.contradice ? await quienes(d) : null;
    lee = l && aQuien(l);
    hayQueElegir = l !== null && l.hay.length > 0 && !lee;
    soloSuyas = d !== null && lee !== null && lee.equipos.length > 0 && lee.equipos.every((e) => !porDonde(e, d).ajenas.length);
    if (!repintar) return;
    eleccion.hidden = !l?.hay.length || (local !== null && soloAqui);
    ponTexto(eleccionTexto, lee ? p.quienes.boton(lee.nombre) : p.quienes.sinElegir);
    pintarPie();
    void pintarLado();
  }

  function pintarPie(): void {
    const aqui = local && soloAqui;
    vaciar(pie, icono(aqui ? "casa" : "ojo"), h("span", null, aqui ? p.pieLocal : hayQueElegir ? p.pieSinElegir : !lee || lee.deRed ? p.pieRed : p.pieOtro(lee.nombre), !aqui && lee && soloSuyas && ` ${p.porLaSuya.pie}`));
    if (local) ponTexto(explica, soloAqui ? p.soloAquiEncendido : hayQueElegir ? p.soloAquiSinElegir : !lee || lee.deRed ? p.soloAquiApagado : p.soloAquiOtro(lee.nombre));
  }

  /** A la derecha de la conversación, y en una línea en el móvil: quién lee la pregunta y qué IA contesta. */
  async function pintarLado(): Promise<void> {
    if (!turnos.length) return;
    const aqui = local !== null && soloAqui;
    const l = p.lado;
    const d = aqui ? null : await directorio();
    const e = turnos.at(-1)?.equipo ?? lee?.equipos[0] ?? d?.red.contestadores[0];
    const suyo = !!e && !d?.red.contestadores.some((c) => c.nodo.toLowerCase() === e.nodo.toLowerCase()); // no es del proyecto
    const m = aqui ? (await verLocal<EstadoLocal>("estado").catch(() => null))?.modelo : d && (await modeloDe(d.modelo, d.puertas));
    if (!repintar || aqui !== (local !== null && soloAqui)) return;
    vaciar(quienLee, icono(aqui ? "casa" : "ojo"), h("span", null, aqui ? l.noSale : e?.responsable ? l.laLee(e.responsable, pais(e.pais)) : p.pieRed));
    vaciar(lado,
      panel(l.quien, {},
        ficha([[l.contesta, aqui ? l.este : e?.responsable], !aqui && [l.donde, e && pais(e.pais)], [l.guarda, suyo && !aqui ? l.noSabemos : l.no], [l.entrena, suyo && !aqui ? l.noSabemos : l.no]]),
        h("p", { clase: "aparte" }, icono(aqui ? "casa" : "candado", "icono"), h("span", null, aqui ? l.noSale : l.cifrada))),
      panel(l.ia, {},
        fichaModelo(m),
        flecha("#/estado", l.examenes)));
  }

  function pintarTodo() {
    vivo = null;
    const pegado = abajo();
    const nada = turnos.length === 0;
    raiz.classList.toggle("vacia", nada);
    crecer(); // en la conversación, el campo es más bajo que en la portada
    if (nada) {
      vaciar(cab);
      vaciar(lista, bienvenida());
      if (!debajo.firstChild) vaciar(debajo, inicio());
    } else {
      if (!cab.firstChild) vaciar(cab, h("h1", { tabindex: "-1" }, p.conversacion), nueva);
      vaciar(debajo);
      vaciar(lista, h("p", { clase: "tenue" }, p.esIa), turnos.map((x, i) => pintarTurno(x, i === turnos.length - 1)));
      void pintarLado();
    }
    pintarEstado();
    if (pegado && !nada) bajar();
  }

  function pintarTexto() {
    pendiente = 0;
    if (!vivo) return pintarTodo();
    const pegado = abajo();
    const art = vivo.caja.closest("article")!;
    if (vivo.turno.respuesta) art.querySelector(".pensando")?.remove();
    vaciar(vivo.caja, pintar(vivo.turno.respuesta));
    if (pegado) bajar();
  }

  function pintarEstado() {
    const haciendo = parar !== null && turnos.at(-1)?.haciendo === true;
    ponTexto(linea, estado);
    linea.classList.toggle("solo-lector", !haciendo && estado === p.lista); // verlo ya se ve; quien escucha, no
    if (boton.dataset.modo !== (haciendo ? "parar" : "enviar")) {
      boton.dataset.modo = haciendo ? "parar" : "enviar";
      vaciar(boton, h("span", { clase: "palabra", "aria-hidden": "true" }, haciendo ? p.parar : p.enviar), icono(haciendo ? "parar" : "enviar"));
      boton.title = haciendo ? p.parar : p.enviar;
      boton.setAttribute("aria-label", boton.title);
    }
    boton.disabled = !haciendo && !campo.value.trim();
    pintarPie();
  }

  repintar = (que) => {
    if (que === "todo") {
      pintarTodo();
      if (!turnos.at(-1)?.haciendo) gastar?.refrescar(); // puede haber bajado el crédito
    }
    else if (que === "estado") pintarEstado();
    else if (que === "quien") void pintarQuien();
    else if (!pendiente) pendiente = requestAnimationFrame(pintarTexto);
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
  const explica = h("span", { clase: "tenue", role: "status" }, soloAqui ? p.soloAquiEncendido : p.soloAquiApagado);

  const forma = h("form", {
    clase: "redactor",
    onsubmit: (e: Event) => {
      e.preventDefault();
      if (parar) {
        if (turnos.at(-1)?.haciendo) parar.abort();
      } else if (campo.value.trim()) void mandar(campo.value);
    },
  },
    linea,
    h("div", { clase: "caja" }, h("label", { for: "pregunta", clase: "solo-lector" }, p.campo), campo, boton),
    h("div", { clase: "bajo-caja" }, pie, eleccion, h("div", { clase: "privado" }, interruptor, local && explica)),
    gastar?.nodo,
  );
  campo.addEventListener("input", () => {
    borrador = campo.value;
    crecer();
    if (campo.value.length > LIMITE_PREGUNTA) estado = p.muyLarga(campo.value.length, LIMITE_PREGUNTA);
    else if (!parar) estado = "";
    pintarEstado();
  });
  campo.addEventListener("keydown", (e) => {
    // En el ordenador, Intro envía y Mayúsculas+Intro salta de línea. En el móvil, Intro salta de línea.
    if (e.key === "Enter" && !e.shiftKey && !e.isComposing && matchMedia("(pointer: fine)").matches) {
      e.preventDefault();
      if (!parar) forma.requestSubmit();
    }
  });

  campo.value = borrador;
  raiz.classList.add("charla");
  raiz.append(celdas(), cab, h("div", { clase: "zona" }, quienLee, lista, forma), debajo, lado);
  pintarTodo();
  gastar?.ver(!soloAqui);
  requestAnimationFrame(crecer);
  if (turnos.length) requestAnimationFrame(bajar);
  void pintarQuien();
  const enOtraPestaña = (e: StorageEvent) => void (e.key?.endsWith("responsable") && pintarQuien());
  addEventListener("storage", enOtraPestaña);
  // Se lee ya, para que la primera pregunta no espere y para no dejar escribir en vano.
  void directorio().then(async (d) => {
    if (!repintar || estado || parar || (local && soloAqui) || navigator.onLine === false) return;
    if (d && !d.contradice && (d.red.contestadores.length || (await quienes(d)).hay.length)) return;
    estado = d?.contradice ? p.errores.no_coincide : d ? t.legal.sinResponsables : p.errores.sin_red;
    repintar("estado");
  });
  return () => {
    repintar = null;
    removeEventListener("storage", enOtraPestaña);
    gastar?.soltar();
    raiz.classList.remove("charla", "vacia");
  };
}
