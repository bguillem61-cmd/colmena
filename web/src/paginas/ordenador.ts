// «Mi ordenador»: solo dentro del programa de escritorio. Enseña lo que dice /local/estado cada 2 s. Arriba manda una sola
// pieza: en qué está, qué hace ahora y el botón grande; al lado, el planeta sin nada encima; y al pie, su franja: si la celda
// está encendida y lo de hoy. Lo demás va debajo, en tarjetas, y solo se vuelve a pintar si ha cambiado.
import { deAviso } from "../avisos.ts";
import { dialogo } from "../dialogo.ts";
import { h, ponTexto, vaciar } from "../dom.ts";
import { icono } from "../iconos.ts";
import { duracion, fechaHora, idioma, monedas, numero, t, tamano } from "../idioma.ts";
import { type AjustesLocal, type CarteraLocal, type EstadoLocal, pedirLocal, type VersionLocal, verLocal } from "../local.ts";
import { esquiva, modeloNormal } from "../modelo.ts";
import { type Lectura, leerSituacion, PLAZOS, situacion } from "../moneda.ts";
import { aparte, celda as unaCelda, dato, ficha, frases, orden, panel, plegado, proximoPago, rato, seEnvia, tresPasos } from "../piezas.ts";
import { planeta } from "../planeta.ts";
import { type Directorio, directorio } from "../red/directorio.ts";
import { dormir, Fallo, pronto } from "../red/pedir.ts";
import { leerServidores } from "../red/puertas.ts";
import type { Red } from "../red/tipos.ts";
import { ir } from "../ruta.ts";
import { es } from "../textos/es.ts";
import { AVISO_ENSENAR, avisoEnsenar, montarEnsenar, type OrdenEnsenar } from "./ensenar.ts";
import { cuantosAyudan } from "./portada.ts";

const VERSION_ANTES = "2026-12-29";
const ICONOS_ANTES = ["enchufe", "ordenador", "libro", "moneda", "bien", "ojo", "info"]; // en el orden de t.mio.antes.puntos

/** Trabajos entregados a los que se enciende cada celda de la fila. */
const METAS = [1, 10, 100, 1_000, 10_000, 100_000];

type Hijos = Parameters<typeof vaciar>[1];
type Orden = "empezar" | "parar" | "otraVez" | "seguirYa" | "actualizar" | "recuperar" | "preguntar";

/** Lo que manda en la pantalla. */
export interface Vista {
  /** En qué está: una de t.mio.fases. */
  fase: string;
  titular: string;
  /** La razón que da el programa, en español. */
  detalle: string;
  /** Qué pasa después o qué puede hacer la persona. */
  texto: string[];
  boton: Orden | null;
  otro: Orden | null;
}

export const frase = (x: unknown, defecto: string) => (x instanceof Fallo && x.message && x.message !== x.codigo ? x.message : defecto);

const aceptado = (a: AjustesLocal | null) => a?.aviso_aceptado === VERSION_ANTES;

/** Lo que añade el programa. A veces empieza con la misma frase que ya manda en la pantalla: no se dice dos veces. */
function resto(detalle: string, titular: string): string {
  const base = titular.replace(/\.$/, "");
  const r = detalle.startsWith(base) ? /^[.:;]\s*(.*)$/.exec(detalle.slice(base.length))?.[1] ?? "" : detalle;
  return r.charAt(0).toUpperCase() + r.slice(1);
}

/** Qué se dice y qué se puede pulsar en cada momento. Solo se nombra un botón si está. */
export function vista(e: EstadoLocal, a: AjustesLocal | null): Vista {
  const m = t.mio;
  const tiene = (f: string) => e.funciones?.includes(f) === true;
  const di = (titular: string, texto: string[], boton: Orden | null, otro: Orden | null = null, detalle = "", fase = e.fase ?? ""): Vista =>
    ({ fase, titular, detalle, texto: texto.filter(Boolean), boton, otro });
  const puede = tiene("trabajar");
  const motivo = e.motivo ?? "";
  if (e.ensenar?.encendido) return di(m.ensenar.mando, [m.ensenar.mandoTexto], null, null, "", e.ensenar.pausado ? "pausa" : "ensenando"); // la tarjeta no se comparte
  if (e.fase === "parado") {
    const mala = e.avisos?.find((x) => x.codigo === "cartera");
    // Quien no puede ayudar lo sabe antes de leer el aviso y de bajar nada. La razón la escribe el programa, en español.
    if (puede && e.red?.no_cabe) return di(m.noCabe, [m.noCabeTexto], "preguntar", null, idioma === "es" ? `${e.red.no_cabe.charAt(0).toUpperCase()}${e.red.no_cabe.slice(1)}.` : "");
    if (puede && !aceptado(a)) return di(m.primera.titular, [m.primera.texto], "empezar");
    if (puede) return di(m.frases.parado!, [m.cuando(a?.pausa_en_uso !== false, a?.solo_enchufado !== false)], "empezar");
    if (e.red === null) return di(m.sinRed, [m.sinRedTexto], "preguntar");
    return mala ? di(m.sinCartera, [], tiene("recuperar") ? "recuperar" : null, null, deAviso(mala), "error") : di(m.noPuede, [], null);
  }
  const hayNueva = tiene("actualizar") && ["disponible", "error"].includes(e.actualizacion?.estado ?? "");
  const boton: Orden | null = !puede ? (e.fase === "error" ? "preguntar" : null)
    : !e.encendido ? "empezar"
    : e.fase !== "error" || (motivo === "version" && !hayNueva) ? "parar"
    : motivo === "version" ? "actualizar" : motivo === "memoria" ? "preguntar" : "otraVez";
  const otro = !puede || !e.encendido ? null : boton !== "parar" ? "parar" : motivo === "en_uso" ? "seguirYa" : null;
  const titular = m.frases[motivo];
  if (!titular) return di(e.detalle || m.fases[e.fase ?? ""] || t.sinDatos, [], boton, otro);
  // Lo que cuenta el programa está en español: en inglés solo se enseña si es la razón de un problema.
  const suyo = resto(e.detalle ?? "", es.mio.frases[motivo]!);
  const detalle = suyo !== es.mio.despues[motivo] && (idioma === "es" || e.fase === "error") ? suyo : "";
  const p = e.progreso;
  return di(titular, [
    motivo === "bajando" && p?.total ? `${m.bajado(tamano(p.hechos), tamano(p.total))}. ${p.quedan_s ? m.faltan(duracion(p.quedan_s)) : ""}`.trim() : "",
    e.sigue_en_s ? m.sigueEn(duracion(e.sigue_en_s)) : motivo === "en_uso" ? m.cuandoLibre(a?.minutos_libre ?? 3) : "",
    /vuelvo a intentar/.test(detalle) || (motivo === "chat" && e.sigue_en_s) ? "" : m.despues[motivo] ?? "",
  ], boton, otro, detalle);
}

/** Una parte de la pantalla. Solo se vuelve a pintar si cambia lo que enseña y nadie la está usando: nada se mueve bajo el dedo. */
function zona(clase = "") {
  const caja = h("div", { clase });
  let antes = "";
  return {
    caja,
    pinta(datos: unknown, hijos: () => Hijos, obliga = false) {
      const ahora = JSON.stringify(datos) ?? "";
      if (ahora === antes || (!obliga && caja.contains(document.activeElement))) return;
      antes = ahora;
      vaciar(caja, hijos());
    },
  };
}


/** Cambia la conclusión de un plegado sin tocar lo demás. */
function concluir(p: HTMLElement, texto: string): void {
  const caja = p.querySelector("summary .crece")!;
  const s = caja.querySelector("small") ?? caja.appendChild(h("small"));
  ponTexto(s, texto);
}

const botonDe = (nombre: string, ic: string, al: (e: Event) => unknown, clase = "") =>
  h("button", { type: "button", clase: `boton ${clase}`.trim(), onclick: al }, icono(ic), h("span", null, nombre));

export function paginaOrdenador(raiz: HTMLElement): () => void {
  const m = t.mio;
  let vivo = true;
  let reloj = 0;
  let ultimo: EstadoLocal | null = null;
  let ajustes: AjustesLocal | null = null;
  let cartera: CarteraLocal | null = null;
  let red: Red | null = null;
  let moneda: Lectura | null = null;
  const deRed = (d: Directorio | null | undefined) => void (red = d?.red.contratos.moneda ? d.red : null);
  let mudo = 0; // veces seguidas que el programa no ha contestado
  const tiene = (f: string) => ultimo?.funciones?.includes(f) === true;

  // --- La pieza que manda ---

  const fase = h("span", { clase: "sello esq mando-fase", hidden: true });
  const titular = h("p", { clase: "mando-frase" }, t.cargando);
  const explica = zona("mando-texto");
  const avance = zona();
  const boton = h("button", { type: "button", clase: "boton gordo", hidden: true });
  const otro = h("button", { type: "button", clase: "boton gordo", hidden: true });
  const fallo = h("p", { clase: "nota mal", role: "alert", hidden: true });
  const pie = zona("tenue");
  const celda = h("p", { clase: "la-tuya" });
  const alPie = zona(); // los tres pasos de la primera vez o, después, lo de hoy
  const franja = h("div", { clase: "franja-mando", hidden: true }, celda, alPie.caja);
  // El planeta de la portada, con la celda de este ordenador: encendida mientras trabaja. Se mueve un rato al cambiar algo y se queda quieto,
  // para no gastar en dibujos lo que hace falta para trabajar.
  const hueco = h("div", { clase: "hueco" }); // su sitio
  const mundo = planeta(() => {
    const [a, b] = [mando.getBoundingClientRect(), hueco.getBoundingClientRect()];
    return { x: b.left - a.left + b.width / 2, y: b.top - a.top + b.height / 2, r: Math.min(b.width, b.height) / 2 };
  }, () => {});
  const mando: HTMLElement = h("section", { clase: "cosmos esq mando" }, mundo.nodo,
    h("div", { clase: "mando-cuerpo" }, h("div", { role: "status" }, fase, titular), explica.caja, avance.caja, h("div", { clase: "botones" }, boton, otro), fallo, pie.caja),
    hueco, franja);
  /** Donde no se puede mover, o si el aparato le quita el dibujo, queda una lámina: va en su sitio, y no detrás de todo. */
  const laminaEnSuSitio = () => void (mundo.vivo || hueco.contains(mundo.nodo) || hueco.append(mundo.nodo));
  laminaEnSuSitio();
  let quietud = 0;
  const moverUnRato = () => {
    mundo.parado(false);
    clearTimeout(quietud);
    quietud = window.setTimeout(() => mundo.parado(true), 12_000);
  };
  moverUnRato();
  let trabajaba: boolean | null = null;
  let hechas = -1;
  function pintarCelda(e: EstadoLocal) {
    const trabaja = Boolean(e.ensenar?.encendido && !e.ensenar.pausado) || (e.encendido === true && e.fase === "trabajando");
    const van = (e.hoy?.tareas ?? 0) + (e.hoy?.repasos ?? 0) + (e.ensenar?.total?.dentro ?? 0);
    if (trabaja !== trabajaba) {
      if (trabaja) mundo.encender();
      else if (trabajaba !== null) mundo.apagar();
      moverUnRato();
    } else if (trabaja && van > hechas && hechas >= 0) {
      mundo.onda(); // acaba de entregar algo
      moverUnRato();
    }
    trabajaba = trabaja;
    hechas = van;
    celda.classList.toggle("encendida", trabaja);
    ponTexto(celda, trabaja ? m.celda.si : e.red && tiene("trabajar") ? m.celda.no : "");
  }

  function falla(texto = "") {
    fallo.hidden = !texto;
    ponTexto(fallo, texto);
  }

  async function hacer(f: () => Promise<unknown>) {
    const pulsado = document.activeElement;
    boton.disabled = otro.disabled = true;
    falla();
    // Un poco apagado siempre: el segundo toque de un doble clic no puede caer en «Parar».
    const [r] = await Promise.allSettled([f(), dormir(500)]);
    if (r.status === "rejected") falla(frase(r.reason, m.sinRespuesta));
    await vuelta();
    boton.disabled = otro.disabled = false;
    // Un botón apagado suelta el foco: se le devuelve si nadie lo ha llevado a otro sitio.
    if ((pulsado === boton || pulsado === otro) && [document.body, null].includes(document.activeElement as HTMLElement)) (otro.hidden ? boton : pulsado as HTMLElement).focus();
  }

  async function empezar() {
    ajustes ??= await verLocal<AjustesLocal>("ajustes").catch(() => null);
    const primera = !aceptado(ajustes);
    if (primera) {
      const a = m.antes;
      // Qué se puede hacer con las monedas hay que decirlo antes de aceptar. Si aún no se ha leído se espera un poco y, si no llega, se dice lo seguro.
      if (!red) deRed(await pronto(directorio()));
      const s = red && (moneda ?? (await pronto(leerSituacion(red))) ?? situacion(red, null));
      const puntos = a.puntos(tamano(ultimo?.modelo?.bytes ?? modeloNormal().bytes!), s ? seEnvia(red, s) : "", rato(red, PLAZOS.reduce((x, y) => x + y)));
      const ok = await dialogo<boolean>(a.titulo, () => [h("ul", { clase: "puntos en-filas" }, puntos.map((x, i) => h("li", null, icono(ICONOS_ANTES[i]!), h("span", null, x))))], [
        { texto: a.no, valor: false },
        { texto: a.si, valor: true, clase: "principal" },
      ]);
      if (!ok) return;
    }
    await hacer(async () => {
      await pedirLocal("empezar", primera ? { acepta: VERSION_ANTES } : {});
      ajustes = await verLocal<AjustesLocal>("ajustes").catch(() => ajustes);
    });
    if (!primera || !ajustes || !aceptado(ajustes) || ajustes.arranque || ajustes.no_disponibles.includes("arranque")) return;
    const si = await dialogo<boolean>(m.arranque.pregunta, () => [h("p", null, m.arranque.texto)], [
      { texto: m.arranque.no, valor: false },
      { texto: m.arranque.si, valor: true, clase: "principal" },
    ]);
    if (si) await cambiar({ arranque: true });
  }

  /** Se pide por su código: se instala justo la que se tenía delante. */
  const instalar = (x: VersionLocal | null | undefined) => hacer(() => pedirLocal("actualizar", x?.sha256 ? { sha256: x.sha256 } : {}));
  const ordenes: Record<Orden, [texto: string, icono: string, al: () => unknown]> = {
    empezar: [m.empezar, "seguir", empezar],
    parar: [m.parar, "parar", () => hacer(() => pedirLocal("parar"))],
    otraVez: [m.otraVez, "nueva", () => hacer(async () => {
      await pedirLocal("parar"); // si no, esperaría a que le tocara volver a intentarlo
      await pedirLocal("empezar");
    })],
    seguirYa: [m.seguirYa, "seguir", () => hacer(() => pedirLocal("empezar", { ya: true }))],
    actualizar: [m.actualizacion.boton, "bajar", () => instalar(ultimo?.actualizacion)],
    recuperar: [m.recuperarla, "llave", () => ir("recuperar")],
    preguntar: [m.preguntar, "preguntar", () => ir("preguntar")],
  };
  for (const b of [boton, otro]) b.addEventListener("click", () => void ordenes[b.dataset.orden as Orden][2]());

  function ponBoton(b: HTMLButtonElement, o: Orden | null) {
    b.hidden = !o;
    if (!o || b.dataset.orden === o) return;
    b.dataset.orden = o;
    b.classList.toggle("principal", o !== "parar" && o !== "seguirYa"); // el morado es para lo que conviene pulsar
    vaciar(b, icono(ordenes[o][1]), h("span", null, ordenes[o][0]));
  }

  /** La primera vez, qué está hecho ya de sus tres pasos; después, null. Volver a bajar la IA no es empezar de cero, y bajarla para usarla en privado tampoco. */
  function primeraVez(e: EstadoLocal): boolean[] | null {
    const hechos = [aceptado(ajustes), e.modelo?.listo === true, typeof e.equipo?.fichas_s_mil === "number"];
    const es = tiene("trabajar") && ajustes !== null && !(hechos[0] && hechos[2]) && !e.ensenar?.encendido && !(e.red?.no_cabe && e.fase === "parado") && (e.encendido === true || e.fase === "parado");
    return es ? hechos : null;
  }

  /** Los tres pasos de la primera vez. Salen de lo que ya está hecho: valen también si se cerró a medias. */
  function pasos(e: EstadoLocal, hechos: boolean[]): Node {
    const p = e.progreso;
    const toca = hechos.indexOf(false);
    return tresPasos(m.primera.pasos.map(([nombre, nota], i) => [
      nombre!,
      hechos[i] ? 100 : i !== toca || e.fase !== "preparando" ? 0 : p?.total ? (100 * p.hechos) / p.total : null,
      hechos[i] ? m.primera.hecho : i === 1 && e.modelo?.bytes ? tamano(e.modelo.bytes) : nota!,
    ]));
  }

  function pintarMando(e: EstadoLocal, v: Vista) {
    const p = e.progreso;
    const sinIcono = e.avisos?.some((x) => x.codigo === "sin_icono");
    const texto = v.texto.join(" ");
    const sigue = e.encendido || e.ensenar?.encendido ? [e.despierto && m.despierto, sinIcono ? m.cierraSinIcono : m.cierra].filter(Boolean).join(" ") : "";
    mando.dataset.fase = v.fase;
    fase.hidden = false;
    ponTexto(fase, m.fases[v.fase] ?? "");
    ponTexto(titular, v.titular);
    // Primero, lo que pasa ahora. Que no se apaga y que la ventana se puede cerrar vale siempre: si hay algo delante, va debajo y pequeño.
    explica.pinta([v.detalle, texto, sigue], () => [v.detalle && h("p", { lang: "es" }, frases(v.detalle)), texto && h("p", null, frases(texto)),
      sigue && h("p", { clase: v.detalle || texto ? "tenue" : undefined }, frases(sigue))]);
    avance.pinta([p, primeraVez(e)], () => // la primera vez lo dicen los pasos
      !primeraVez(e) && p?.total ? h("progress", { max: 100, value: String((100 * p.hechos) / p.total), "aria-label": v.titular }) : null);
    const tenia = document.activeElement === otro;
    ponBoton(boton, v.boton);
    ponBoton(otro, v.otro);
    boton.parentElement!.hidden = boton.hidden && otro.hidden; // sin botones no queda su hueco
    if (tenia && otro.hidden) boton.focus(); // el foco no se pierde con el botón que se va
    const invita = v.boton === "empezar" && !aceptado(ajustes) && tiene("recuperar");
    pie.pinta(invita, () => invita && [m.primera.otra, " ", h("a", { href: "#/recuperar" }, m.primera.otraBoton)]);
  }

  /** Antes de empezar no hay nada que contar. */
  const empezo = (e: EstadoLocal) => Boolean(e.red && cartera && (ajustes?.aviso_aceptado || e.ensenar?.aviso_aceptado));

  /** La franja del pie: si la celda está encendida y, al lado, los pasos que faltan o lo que lleva hecho hoy. */
  function pintarFranja(e: EstadoLocal) {
    const [hoy, todo, primera] = [e.hoy, e.siempre, primeraVez(e)];
    alPie.pinta([primera, primera && [e.progreso, e.fase, e.modelo?.bytes], hoy, todo, empezo(e)], () =>
      primera ? pasos(e, primera)
      : empezo(e) && h("dl", { clase: "mis-datos de-hoy" },
        dato(m.tareas, hoy ? numero(hoy.tareas) : null, todo && m.enTotal(numero(todo.tareas))),
        dato(m.repasos, hoy ? numero(hoy.repasos) : null, todo && m.enTotal(numero(todo.repasos))),
        dato(m.tiempo, hoy ? duracion(hoy.segundos) : null, todo && m.enTotal(duracion(todo.segundos)))));
    franja.hidden = !celda.textContent && !alPie.caja.firstChild;
  }

  /** El programa no contesta: se dice, y se quita de la pantalla lo que ya no se sabe si es verdad. */
  function pintarFuera(x: unknown) {
    const [que, texto] = ultimo?.actualizacion?.estado === "lista" ? [m.reinicia, m.reiniciaTexto]
      : x instanceof Fallo && x.estado === 401 ? [m.sinPermiso, m.sinPermisoTexto] : [m.sinRespuesta, m.sinRespuestaTexto];
    mando.dataset.fase = "fuera";
    fase.hidden = false;
    ponTexto(fase, m.fases.fuera!);
    ponTexto(titular, que);
    explica.pinta(texto, () => h("p", null, texto));
    for (const z of [avance, pie]) z.pinta("fuera", () => null, true);
    boton.hidden = otro.hidden = fallo.hidden = franja.hidden = debajo.hidden = true;
  }

  // --- Enseñar ---

  const ensenar = montarEnsenar((o) => void ordenEnsenar(o), (id) => void elegirEnsenar(id));
  let ensenando = false; // haciendo lo que se ha pulsado
  let falloEnsenar = "";
  const pintarEnsenar = (e: EstadoLocal) => ensenar.pinta(e, ensenando, falloEnsenar);

  /** Cambia a qué IA se enseña. Buscar el fichero de una que no viene con el programa puede tardar. */
  async function elegirEnsenar(a: string) {
    if (ensenando || !ultimo) return;
    ensenando = true;
    falloEnsenar = "";
    (document.activeElement as HTMLElement | null)?.blur(); // con el foco en la lista no se vuelve a pintar
    pintarEnsenar(ultimo);
    await pedirLocal("ensenar/elegir", { a }, 70_000).catch((x) => (falloEnsenar = frase(x, m.sinRespuesta)));
    await vuelta();
    ensenando = false;
    if (vivo && ultimo) pintarEnsenar(ultimo);
    document.getElementById("ensenar-a")?.focus({ preventScroll: true });
  }

  async function ordenEnsenar(o: OrdenEnsenar) {
    if (ensenando || !ultimo) return;
    const primera = ultimo.ensenar?.aviso_aceptado !== AVISO_ENSENAR;
    if (o === "empezar" && primera && !(await avisoEnsenar())) return;
    const b = m.ensenar.borrando;
    if (o === "borrar" && !(await dialogo<boolean>(b.titulo, () => [h("p", null, b.texto)], [{ texto: b.no, valor: false }, { texto: b.si, valor: true, clase: "principal" }]))) return;
    if (!vivo) return;
    const pulsado = document.activeElement;
    ensenando = true;
    falloEnsenar = "";
    pintarEnsenar(ultimo);
    const [r] = await Promise.allSettled([pedirLocal(`ensenar/${o}`, o === "empezar" && primera ? { acepta: AVISO_ENSENAR } : {}, 60_000), dormir(500)]);
    if (r.status === "rejected") falloEnsenar = frase(r.reason, m.sinRespuesta);
    await vuelta();
    ensenando = false;
    if (!vivo || !ultimo) return;
    pintarEnsenar(ultimo);
    // Un botón apagado suelta el foco: se devuelve al que se pulsó o, si ya no está, al primero.
    if (ensenar.caja.contains(pulsado) && [document.body, null].includes(document.activeElement as HTMLElement)) {
      (pulsado instanceof HTMLButtonElement && !pulsado.hidden ? pulsado : ensenar.caja.querySelector<HTMLElement>("button:not([hidden])"))?.focus({ preventScroll: true });
    }
  }

  // --- Avisos y versión nueva ---

  const avisos = zona("pila");
  function pintarAvisos(e: EstadoLocal, v: Vista) {
    const a = m.actualizacion;
    const nuevas = [e.actualizacion, e.otra_version].filter((x): x is VersionLocal => Boolean(x));
    const quien = (x: VersionLocal) => (!x.aprueban?.includes("puestos") ? a.quien.claves
      : `${x.aprueban.includes("claves") ? a.quien.dos : a.quien.puestos}${typeof x.de_casa === "number" ? ` ${a.deCasa(String(x.de_casa))}` : ""}`);
    const lista = (e.avisos ?? []).filter((x) => v.detalle !== deAviso(x)); // el que ya manda arriba no se repite
    avisos.pinta([nuevas, lista, v.boton, e.funciones], () => [
      nuevas.map((act, i) => h("section", { clase: "panel novedad" }, icono("bajar"),
        h("div", null, h("h2", null, a.titulo(act.version)), h("p", null, quien(act)),
          act.estado === "bajando" || act.estado === "lista"
            ? h("p", { role: "status" }, act.estado === "lista" ? a.lista : a.bajando)
            : [act.notas && h("p", null, act.notas), act.estado === "error" && h("p", { clase: "senal mal" }, icono("mal", "icono pequeno"), a.error), act.detalle && h("p", null, act.detalle), h("small", null, a.nota)]),
        tiene("actualizar") && (i > 0 || v.boton !== "actualizar") && ["disponible", "error"].includes(act.estado) &&
          botonDe(a.boton, "bajar", (ev) => ((ev.currentTarget as HTMLElement).blur(), instalar(act))))),
      lista.map((x) => h("p", { clase: "nota" }, h("span", { lang: deAviso(x) === x.texto ? "es" : null }, deAviso(x)),
        x.codigo.startsWith("cartera") && tiene("recuperar") && [" ", h("a", { href: "#/recuperar" }, m.recuperarla)])),
    ]);
  }

  // --- Monedas, hoy y este ordenador ---

  const zMonedas = zona();
  function pintarMonedas(e: EstadoLocal) {
    const mo = e.monedas;
    const c = cartera;
    const mira = Boolean(mo || ajustes?.aviso_aceptado || ajustes?.usar_monedas); // antes de eso el programa no pregunta por la cartera
    const v = (x: string | null | undefined) => (x === null || x === undefined ? null : monedas(x));
    const p = t.moneda.pagos;
    zMonedas.pinta([mo, c, mira, moneda, red && Math.floor(Date.now() / 1000 / Math.min(3600, red.perfil.dia))], () => {
      const abiertos = [...zMonedas.caja.querySelectorAll("details")].map((x) => x.open);
      return panel(m.monedas, { justo: true },
        mira ? h("dl", { clase: "mis-datos" }, dato(m.enEspera, v(mo?.pendientes)), dato(m.tuyas, v(mo?.recibidas)),
            c?.credito && c.credito !== "0" && dato(m.credito, v(c.credito)))
          : h("div", { clase: "cuerpo" }, h("p", null, m.sinMonedas), h("p", { clase: "tenue" }, m.sinMonedasPorque)),
        red && proximoPago(red, moneda?.ultima),
        h("p", { clase: "valen" }, mira && [h("strong", null, p.cuenta), " "], t.moneda.sinValor),
        h("details", { clase: "pie-panel", open: abiertos[0] }, h("summary", null, m.porQueTarda), h("p", null, m.porQueEspera, " ", p.alPrincipio), moneda && h("p", null, seEnvia(red, moneda)),
          c && h("div", { clase: "mi-direccion" }, h("p", { clase: "tenue" }, m.direccion), orden(c.cuenta))),
        c && mira && h("details", { clase: "pie-panel", open: abiertos[1] }, h("summary", null, m.pagos), h("p", { clase: "tenue" }, p.solas),
          c.pagos.length
            ? h("ul", { clase: "filas" }, c.pagos.slice(0, 20).map((x) => h("li", null,
                h("span", { clase: "crece" }, `${t.estado.semana} ${numero(x.epoca)}`, h("small", null, m.estadosPago[x.estado] ?? x.estado, x.ms ? ` · ${fechaHora(x.ms)}` : "", x.ensenar ? ` · ${m.porEnsenar(monedas(x.ensenar))}` : "")),
                h("strong", null, monedas(x.cantidad)))))
            : h("p", { clase: "tenue" }, m.sinPagos)));
    });
  }

  // Las medallas: una celda por cada meta, unidas por una línea que se va llenando. Son trabajos entregados desde el primer día, no monedas.
  const zMetas = zona();
  function pintarMetas(e: EstadoLocal) {
    const [todo, en] = [e.siempre, e.ensenar?.total];
    const van = (todo ? todo.tareas + todo.repasos : 0) + (en ? en.dentro + en.repasos : 0);
    const meta = METAS.find((x) => x > van);
    const desde = meta ? METAS[METAS.indexOf(meta) - 1] ?? 0 : 0;
    zMetas.pinta([van, Boolean(todo && empezo(e))], () => todo && empezo(e) && h("section", { clase: "panel medallas" },
      h("div", null, h("h2", null, m.llevas(van, numero(van))), h("p", null, meta ? m.siguiente(numero(meta)) : m.todas)),
      h("ol", { clase: "metas", "aria-hidden": "true" }, METAS.map((x) => {
        const li = h("li", { clase: x <= van ? "hecha" : x === meta ? "toca" : "" }, unaCelda(x < 10_000 ? numero(x) : m.miles(x / 1000), x <= van ? "bien" : x === meta ? "medio" : ""));
        li.style.setProperty("--lleva", x === meta ? `${(100 * (van - desde)) / (meta - desde)}%` : "0%");
        return li;
      }))));
  }

  const zEquipo = zona("sin-marco");
  const pEquipo = plegado("la-ia", m.modelo, "", { ic: "ias" }, zEquipo.caja);
  function pintarEquipo(e: EstadoLocal) {
    const eq = e.equipo;
    const mod = e.modelo;
    const red = e.red;
    const deberia = e.motivo === "sin_red" || e.fase === "trabajando"; // parado o preparándose aún no se conecta: eso no es un fallo
    const ensena = Boolean(e.ensenar?.encendido && !e.ensenar.pausado); // entonces no contesta: ni velocidad ni tareas a la vez
    const unido = Boolean(red?.conectado || (ensena && e.ensenar?.carrera));
    concluir(pEquipo, [mod?.nombre ?? t.sinDatos, !ensena && eq?.fichas_s_mil ? m.velocidadUnidad(numero(eq.fichas_s_mil / 1000, 1)) : unido ? m.conectado : ""].filter(Boolean).join(" · "));
    zEquipo.pinta([eq, mod, unido, deberia, ensena], () => [
      ficha([
        [t.preguntar.lado.modelo, mod?.nombre], [t.preguntar.lado.creado, mod?.origen], [m.enDisco, mod && (mod.en_disco || mod.listo ? tamano(mod.en_disco || mod.bytes) : m.modeloNo)],
        !ensena && [m.velocidad, eq?.fichas_s_mil ? m.velocidadUnidad(numero(eq.fichas_s_mil / 1000, 1)) : m.velocidadNo],
        !ensena && [m.aLaVez, eq && (eq.huecos_max > 1 ? m.aLaVezN(eq.huecos, eq.huecos_max) : eq.huecos)],
        red && (unido || !ensena) && [m.red, h("span", { clase: `vivo ${unido ? "bien" : deberia ? "mal" : ""}` }, unido ? m.conectado : deberia ? m.desconectado : m.alTrabajar)],
      ]), esquiva(mod) && aparte(esquiva(mod)),
    ]);
  }

  // --- Comprobar pagos y las 12 palabras ---

  function cuentas(): HTMLElement {
    const c = m.cuentas;
    const salida = h("div", { role: "status" });
    const b = botonDe(c.boton, "nueva", async () => {
      b.disabled = true;
      vaciar(salida, h("p", { clase: "tenue" }, c.haciendo));
      try {
        const r = await pedirLocal<{ coincide: boolean; detalle: string }>("comprobar", {}, 6 * 60_000);
        vaciar(salida, h("p", { clase: `nota ${r.coincide ? "bien" : "mal"}` }, h("strong", null, r.coincide ? c.bien : c.mal), " ", r.detalle));
      } catch (x) {
        vaciar(salida, h("p", { clase: "nota mal" }, frase(x, m.sinRespuesta)));
      }
      b.disabled = false;
    });
    return plegado("cuentas", c.titulo, c.corto, { ic: "bien" }, h("p", null, c.texto), b, salida);
  }
  const zCuentas = cuentas();

  let esconder = () => {}; // quita de la pantalla las 12 palabras
  async function ensenarPalabras() {
    const p = m.palabras;
    const ok = await dialogo<boolean>(p.titulo, () => [h("div", { clase: "a-solas" }, h("i", { "aria-hidden": "true" }, icono("ojo")), h("p", null, frases(p.confirmar)))], [
      { texto: t.cancelar, valor: false },
      { texto: p.si, valor: true, clase: "principal" },
    ]);
    if (!ok || !vivo) return;
    let l: string[];
    try {
      l = (await pedirLocal<{ palabras: string[] }>("cartera/palabras", { confirmo: true })).palabras;
    } catch (x) {
      return falla(frase(x, m.sinRespuesta));
    }
    if (!vivo) return;
    let solas = 0;
    const apuntadas = await dialogo<boolean>(p.titulo, (cerrar) => {
      esconder = () => cerrar(null);
      solas = window.setTimeout(esconder, 120_000);
      return [h("div", { clase: "zonas-ventana" }, h("p", null, p.texto), h("ol", { clase: "palabras", translate: "no" }, l.map((w) => h("li", null, w))), aparte(p.seBorran, "reloj"))];
    }, [{ texto: p.ocultar, valor: false }, { texto: p.apuntadas, valor: true, clase: "principal" }]);
    clearTimeout(solas);
    esconder = () => {};
    if (!apuntadas) return;
    await pedirLocal("cartera/apuntadas").catch((x) => falla(frase(x, m.sinRespuesta)));
    cartera = await verLocal<CarteraLocal>("cartera").catch(() => cartera);
    pintarPalabras(true);
    zPalabras.caja.querySelector("button")?.focus();
  }

  const zPalabras = zona("sin-marco");
  const pPalabras = plegado("palabras", m.palabras.titulo, "", { ic: "llave" }, zPalabras.caja);
  // Mientras no estén apuntadas se pide arriba del todo: de eso depende no perder las monedas.
  const zApuntar = zona();
  function pintarPalabras(obliga = false) {
    const p = m.palabras;
    const ya = cartera?.palabras_apuntadas === true;
    const c = tiene("copia") && cartera?.codigo_copia;
    const abierto = zPalabras.caja.querySelector("details")?.open;
    concluir(pPalabras, ya ? p.apuntado : p.faltan);
    pPalabras.classList.toggle("con-aviso", !ya);
    const urge = cartera !== null && !ya && Boolean(ajustes?.aviso_aceptado || ultimo?.ensenar?.aviso_aceptado);
    const solo = (boton.hidden || !boton.classList.contains("principal")) && !ultimo?.ensenar?.pausado; // un botón morado a la vez: si ya hay otro, este va sin color
    zApuntar.pinta([urge, solo], () => urge && h("section", { clase: "apuntar esq" }, h("i", { "aria-hidden": "true" }, icono("llave")),
      h("p", null, h("strong", null, p.faltan), " ", p.sinEllas), botonDe(p.verlas, "candado", ensenarPalabras, solo ? "principal" : "")), obliga);
    zPalabras.pinta([cartera !== null, ya, tiene("recuperar"), c], () => cartera && h("div", null, h("p", null, p.texto),
      h("div", { clase: "botones" }, botonDe(p.ver, "candado", ensenarPalabras), tiene("recuperar") && h("a", { href: "#/recuperar", clase: "boton enlace" }, p.otras)),
      c && h("details", { clase: "pie-panel", open: abierto }, h("summary", null, m.copia.llevo), h("p", null, m.copia.codigo), h("p", { clase: "tenue" }, ya ? m.copia.publico : m.copia.antes), orden(c),
        h("p", null, h("a", { href: "#/copia" }, m.copia.ir)))), obliga);
  }

  // --- Ajustes ---

  async function cambiar(c: Partial<AjustesLocal>) {
    let error = "";
    try {
      ajustes = await pedirLocal<AjustesLocal>("ajustes", c);
    } catch (x) {
      error = frase(x, m.ajustes.noGuardado);
    }
    pintarAjustes(error, true);
    if (ultimo) pintarMando(ultimo, vista(ultimo, ajustes));
  }

  const zAjustes = zona("sin-marco");
  const pAjustes = plegado("ajustes", m.ajustes.titulo, "", { ic: "enchufe" }, zAjustes.caja);
  let cambios = 0;
  function pintarAjustes(error = "", obliga = false) {
    const a = ajustes;
    const x = m.ajustes;
    const foco = document.activeElement?.id;
    concluir(pAjustes, a ? [a.pausa_en_uso ? x.siUsas : x.aunqueUses, a.solo_enchufado ? x.conLuz : x.sinLuz].join(" ") : "");
    if (obliga) cambios++; // si no se ha guardado, el interruptor tiene que volver a su sitio
    zAjustes.pinta([a, cambios, tiene("salir"), tiene("mejora")], () => {
      if (!a) return null;
      const no = (k: string) => a.no_disponibles.includes(k);
      const fila = (k: keyof typeof x.notas, control: Node) =>
        h("li", null, h("label", null, h("span", null, x[k], h("small", null, no(k) ? x.noDisponible : x.notas[k])), control));
      const si = (k: "arranque" | "solo_enchufado" | "pausa_en_uso" | "despierto" | "mejora") => fila(k, h("span", { clase: "interruptor" },
        h("input", { type: "checkbox", role: "switch", id: `aj-${k}`, marcado: a[k], disabled: no(k), onchange: (e: Event) => void cambiar({ [k]: (e.target as HTMLInputElement).checked }) }),
        h("span", { clase: "riel", "aria-hidden": "true" })));
      const cuantos = (k: "minutos_libre" | "huecos", l: number[], apagado = false) => fila(k,
        h("select", { id: `aj-${k}`, disabled: no(k) || apagado || l.length < 2, onchange: (e: Event) => void cambiar({ [k]: Number((e.target as HTMLSelectElement).value) }) },
          l.map((n) => h("option", { value: n, selected: n === a[k] }, n))));
      const minutos = [...new Set([1, 3, 5, 10, 15, 30, a.minutos_libre])].sort((p, q) => p - q);
      return h("div", null,
        error && h("p", { clase: "nota mal", role: "alert" }, error),
        h("ul", { clase: "ajustes" }, si("solo_enchufado"), si("arranque"), si("pausa_en_uso"), cuantos("minutos_libre", minutos, !a.pausa_en_uso), si("despierto"),
          cuantos("huecos", Array.from({ length: Math.max(1, a.huecos_max) }, (_, i) => i + 1)), tiene("mejora") && si("mejora")),
        tiene("salir") && h("div", { clase: "pie-panel salir" }, h("p", null, m.salir.titulo, h("small", null, m.salir.texto)),
          h("button", { type: "button", clase: "boton", "aria-label": m.salir.titulo, onclick: () => void salir() }, t.cerrar)));
    }, obliga);
    if (foco?.startsWith("aj-") && document.activeElement?.id !== foco) document.getElementById(foco)?.focus();
  }

  async function salir() {
    await pedirLocal("salir").catch(() => null);
    parar();
    const fin = h("p", { clase: "mando-frase", tabindex: "-1" }, m.salir.hecho);
    vaciar(raiz, titulo, h("div", { clase: "pila" }, h("section", { clase: "cosmos esq mando", "data-fase": "fuera" }, h("div", { clase: "mando-cuerpo" }, fin, h("p", { clase: "mando-texto" }, m.salir.hechoTexto)))));
    fin.focus();
  }

  // --- Vueltas ---

  const titulo = h("h1", { tabindex: "-1", clase: "solo-lector" }, m.titulo);
  const reparto = zona();
  const debajo = h("div", { clase: "pila", hidden: true }, zApuntar.caja, avisos.caja, zMetas.caja, h("div", { clase: "ensenar-y-monedas" }, ensenar.caja, zMonedas.caja), reparto.caja);
  raiz.append(titulo, h("div", { clase: "pila" }, mando, debajo));

  /** Qué partes hay: lo que no hace falta ver siempre va plegado, con su conclusión a la vista. */
  function repartir(e: EstadoLocal) {
    const pagos = tiene("comprobar");
    const palabras = cartera !== null;
    zMonedas.caja.hidden = !e.red || !palabras;
    reparto.pinta([pagos, palabras, ajustes !== null], () =>
      h("div", { clase: "plegados de-mio" }, pEquipo, palabras && pPalabras, pagos && zCuentas, ajustes !== null && pAjustes), true);
  }

  let vueltas = 0;
  let turno = 0;
  async function vuelta() {
    clearTimeout(reloj);
    const yo = ++turno; // si se pide otra mientras esta espera, sigue solo la última
    const sigo = () => vivo && yo === turno;
    try {
      const e = await verLocal<EstadoLocal>("estado");
      if (!sigo()) return;
      const f = e.funciones ?? [];
      if (vueltas++ % 10 === 0 || (f.includes("cartera") && !cartera)) {
        // La prueba de velocidad y el sistema cambian los ajustes sin que nadie los toque.
        const [a, c] = await Promise.all([
          f.includes("ajustes") ? verLocal<AjustesLocal>("ajustes").catch(() => ajustes) : null,
          f.includes("cartera") ? verLocal<CarteraLocal>("cartera").catch(() => cartera) : null,
        ]);
        if (!sigo()) return;
        ajustes = a;
        cartera = c;
      }
      mudo = 0;
      ultimo = e;
      if (red) void leerSituacion(red).then((s) => (moneda = s)); // se guarda cinco minutos: no se pregunta cada vez
      debajo.hidden = false;
      if (fallo.textContent === m.sinRespuesta) falla(); // ya contesta
      const v = vista(e, ajustes);
      laminaEnSuSitio();
      pintarMando(e, v);
      pintarCelda(e);
      pintarFranja(e);
      pintarAvisos(e, v);
      pintarMetas(e);
      pintarEnsenar(e);
      repartir(e);
      if (e.red && cartera) pintarMonedas(e);
      pintarEquipo(e);
      pintarPalabras();
      pintarAjustes();
    } catch (x) {
      if (!sigo()) return;
      if (++mudo > 1 || !ultimo) pintarFuera(x); // una vez suelta es que el ordenador va cargado
    }
    reloj = window.setTimeout(siguiente, 2000);
  }
  const siguiente = () => (document.hidden ? (reloj = window.setTimeout(siguiente, 1500)) : void vuelta());
  function parar() {
    vivo = false;
    clearTimeout(reloj);
    clearTimeout(quietud);
    clearInterval(cuenta);
    mundo.parar();
    esconder();
  }
  // Los demás que ayudan, en el planeta. Se mira de vez en cuando: es un adorno, y la cifra está en «Estado».
  const mirarPlaneta = async () => {
    const d = await directorio();
    const n = d && cuantosAyudan(await leerServidores(d));
    if (vivo && n !== null) mundo.poner(n);
  };
  const cuenta = window.setInterval(() => void (!document.hidden && mirarPlaneta()), 120_000);
  void mirarPlaneta();
  void directorio().then(deRed);
  void vuelta();
  return parar;
}
