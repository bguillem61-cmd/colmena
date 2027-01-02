// Una pregunta a la red: se cifra aquí, va por una puerta cualquiera y, si esa puerta cae o engaña, la
// respuesta sigue por otra desde el último trozo leído. Hace lo mismo que interno/cliente en Go.
//
// Reglas (spec/PROTOCOLO.md, sección 6):
//   - La pregunta solo se cifra para equipos del responsable que la persona ha aceptado.
//   - Un trozo que no se puede descifrar nunca se enseña.
//   - Si el equipo empezó de nuevo (otra sal), se tira lo leído y se empieza de cero.
//   - Entra por una puerta que no es de quien contesta, y la elige quien pregunta: si no, él sabría qué se pregunta y también desde dónde.
//     Por una suya, solo si la persona dice que sí.
//   - Lo que diga una puerta es solo una pista. Un silencio, un error o un código raro significan «prueba
//     otra», y sus frases nunca se enseñan: de aquí solo salen motivos, y la página pone las palabras.
import { aB64, aHex, alAzar, aTexto, deB64, deTexto, sha256Hex } from "./bytes.ts";
import { cerrar, type Exportador, Flujo } from "./cifrado.ts";
import { alFinal, apuntar, comoFallo, dormir, Fallo, limite } from "./pedir.ts";
import { eventos } from "./sse.ts";
import type { Contestador, Entrada, Mensaje } from "./tipos.ts";

export interface Peticion {
  mensajes: Mensaje[];
  max_fichas: number;
  t_mil: number;
}

export interface Resultado {
  fin: string; // eog, largo, bucle
  modelo: string;
  fichas: number;
  id: string;
  equipo: Contestador;
  puerta: string; // por la que ha acabado de llegar
}

/** Quien firma los pagos. Solo existe dentro del programa: aquí no hay ninguna clave. */
export interface Pagador {
  /** Firma que esta pregunta se paga para pasar antes. */
  paga(id: string, nodo: string): Promise<{ cuenta: string; firma: string }>;
  /** Firma y entrega el vale por las fichas que tuvo la respuesta. */
  vale(id: string, nodo: string, fichas: number): Promise<void>;
}

export interface Avisos {
  /** Texto completo hasta ahora. Puede volver a "" si el equipo empieza de nuevo. */
  texto(t: string): void;
  estado(e: Estado): void;
  /** Se han pagado estas fichas, también si la respuesta se paró a mitad. */
  pagado?(fichas: number): void;
  /** Se quería pagar, pero la pregunta va sin pagar: el código de la puerta o la frase del propio programa. */
  sinPagar?(codigo: string, delPrograma?: string): void;
  /** Solo se llega a ese equipo por una puerta suya: además de leer la pregunta, podría saber desde dónde se hace. ¿Se manda? */
  porLaSuya?(e: Contestador): Promise<boolean>;
}

export type Estado =
  | { tipo: "buscando" }
  | { tipo: "cola"; segundos: number | undefined }
  | { tipo: "otro_camino" }
  | { tipo: "otro_equipo" }
  | { tipo: "escribiendo" };

/** Tiempos en milisegundos. Las pruebas los acortan. */
export const tiempos = {
  enviar: 12_000, // que la puerta acepte la pregunta, como mucho
  aceptar: 5_000, // lo mismo, sin contar lo que tarda en subir: una pregunta corta no espera doce segundos a una puerta colgada
  silencio: 6_000, // sin nada, ni «: sigo», la puerta está caída
  sinTrozo: 12_000, // viva pero sin trozos nuevos: se mira también en otra puerta
  ritmo: 500, // la paciencia que da cada trozo nuevo: si llegan mucho más despacio, la puerta los está reteniendo
  sinAvance: 90_000, // nadie da un trozo nuevo: el equipo no contesta
  reencuentro: 25_000, // con la respuesta empezada: lo que se espera a que el equipo aparezca en otra puerta
  cola: 3 * 60_000, // lo más que se cree a cada puerta cuando dice que hay cola
  total: 15 * 60_000,
  respiro: 700,
};

export type Motivo =
  | "sin_equipos" // nadie libre
  | "sin_conexion" // ninguna puerta contesta
  | "cola_larga"
  | "respuesta_rota" // no se puede descifrar
  | "demasiado_larga" // la conversación no cabe en la IA
  | "solo_suyas" // solo quedaban puertas de quien contesta, y la persona no ha querido
  | "rechazada"; // el equipo no puede con ella

export class NoContesta extends Error {
  readonly motivo: Motivo;
  /** Lo que se llegó a leer, para no perderlo. */
  readonly parcial: string;
  constructor(motivo: Motivo, parcial = "") {
    super(motivo);
    this.motivo = motivo;
    this.parcial = parcial;
  }
}

/** Una respuesta nunca es más larga, y alguna ficha no escribe nada (la que cierra la respuesta). */
const MAX_FICHAS = 1024;
const MAX_TEXTO = 64 * 1024; // letras de una respuesta entera: la más larga no llega ni a la décima parte
const MARGEN_FICHAS = 4;

/** Números que se prueban con un mismo equipo si alguien ocupa el de la pregunta: uno más que las puertas de otra gente en las que espera. */
const MAX_NUMEROS = 6;
/** Puertas que han visto pasar un número que luego ha salido mal, y cuándo. Durante una hora van las últimas; se siguen usando. */
export const sospechosas = new Map<string, number>();
const SOSPECHA = 3600_000;

/** El cifrado no esconde el largo: con espacios al final solo se ve de cuántos bloques es la pregunta. */
const RELLENO = 512;

interface Curso {
  id: string;
  cuerpo: string;
  /** El mismo cuerpo sin pagar, mientras se intenta pagada. */
  gratis: string | null;
  pagada: boolean; // alguna puerta la ha aceptado pagada
  fichas: number; // las que el equipo dice llevar escritas
  exportar: Exportador;
  equipo: Contestador;
  sal: string;
  flujo: Flujo | null;
  texto: string;
  aceptada: boolean; // el equipo ha dicho que la tiene
  enCola: number; // última noticia creíble de que sigue en la cola
  colas: Map<string, number>; // tiempo ya dado a cada puerta que dice que hay cola: la que engaña no gasta el de las demás
  tope: number; // la hora a la que se deja de esperar, pase lo que pase
  primera: string; // la primera puerta que ha visto su número
  presentado: Set<string>; // puertas a las que ya se les ha dicho quién es el equipo
  fin: { fin: string; modelo: string; fichas: number } | null;
}

/** Lo que ha pasado con una puerta. */
type Salida =
  | "terminada"
  | "caida" // no contesta, ha cortado o dice algo que no se entiende
  | "muda" // contesta, pero no da trozos nuevos
  | "cola" // lleva un rato diciendo que hay cola
  | "llena" // pide esperar
  | "misma_puerta" // hay que volver a pedir desde otro número
  | "sin_equipo" // la puerta dice que el equipo no está
  | "ocupada" // tiene ese número con otra cosa dentro
  | "rota"; // ha dado algo que no se puede descifrar

type Entrega = { s: Salida | "dentro"; espera: number };

// La puerta está bien, pero el equipo no contesta por ella.
const codigosSinEquipo = new Set(["sin_equipos", "equipo_caido", "sin_respuesta", "caducada", "equipo_desconocido"]);

/**
 * Orden en que se prueban las puertas para una pregunta. Quien contesta calcula el mismo
 * (enlace.Orden en Go): si una cae, los dos se encuentran en la siguiente.
 */
export async function ordenar(id: string, puertas: string[]): Promise<string[]> {
  const con = await Promise.all(puertas.map(async (u) => ({ u, k: await sha256Hex(deTexto(`${id}|${u.replace(/\/+$/, "")}`)) })));
  return con.sort((a, b) => (a.k < b.k ? -1 : a.k > b.k ? 1 : 0)).map((x) => x.u);
}

async function preparar(p: Peticion, equipo: Contestador, tope: number, avisos: Avisos, pagador?: Pagador): Promise<Curso> {
  const id = aHex(alAzar(32));
  const claro = deTexto(JSON.stringify({ mensajes: p.mensajes, max_fichas: p.max_fichas, t_mil: p.t_mil }));
  const relleno = deTexto(" ".repeat(Math.ceil(claro.length / RELLENO) * RELLENO));
  relleno.set(claro);
  const c = await cerrar(equipo.clave_x, id, relleno);
  const cuerpo = { id, nodo: equipo.nodo, enc: aB64(c.enc), ct: aB64(c.ct) };
  // Si no se puede firmar (límite del día, programa ocupado…), la pregunta va igual, sin pagar.
  const paga = await pagador?.paga(id, equipo.nodo).catch((x: unknown) => {
    avisos.sinPagar?.("", x instanceof Fallo && x.message !== x.codigo ? x.message : "");
    return null;
  });
  return {
    id,
    equipo,
    exportar: c.exportar,
    cuerpo: JSON.stringify(paga ? { ...cuerpo, paga } : cuerpo),
    gratis: paga ? JSON.stringify(cuerpo) : null,
    pagada: false,
    fichas: 0,
    sal: "",
    flujo: null,
    texto: "",
    aceptada: false,
    enCola: 0,
    colas: new Map(),
    tope,
    primera: "",
    presentado: new Set(),
    fin: null,
  };
}

/**
 * Entrega la pregunta cifrada a una puerta. Repetirla no hace daño: el número es el mismo. Si la puerta está
 * llena, dice también cuánto pide esperar.
 */
async function entregar(puerta: string, c: Curso, avisos: Avisos, para: AbortSignal): Promise<Entrega> {
  const l = limite(Math.min(tiempos.enviar, tiempos.aceptar + c.cuerpo.length / 4), para); // 4 KB por segundo: un móvil con muy mala cobertura
  c.primera ||= puerta;
  try {
    const r = await fetch(`${puerta}/v1/preguntas`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: c.cuerpo,
      credentials: "omit",
      cache: "no-store",
      signal: l.signal,
    });
    apuntar(puerta, true);
    if (r.ok) {
      r.body?.cancel().catch(() => {});
      c.pagada ||= c.gratis !== null;
      return { s: "dentro", espera: 0 };
    }
    const f = await comoFallo(r);
    if (f.codigo === "equipo_desconocido" && c.equipo.sobre && !c.presentado.has(puerta)) { // se ha anunciado hace un momento y esta aún no lo sabe: se lo dice quien pregunta
      c.presentado.add(puerta);
      const y = await fetch(`${puerta}/v1/contestadores`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ sobre: c.equipo.sobre }), credentials: "omit", cache: "no-store", signal: l.signal });
      if (y.ok) return await entregar(puerta, c, avisos, para);
    }
    if (r.status === 402 && c.gratis !== null) { // no la deja pagar: la misma pregunta, sin pagar
      c.cuerpo = c.gratis;
      c.gratis = null;
      avisos.sinPagar?.(f.codigo);
      return await entregar(puerta, c, avisos, para);
    }
    const s = r.status === 409 ? "ocupada" : r.status === 429 || f.codigo === "llena" ? "llena" : codigosSinEquipo.has(f.codigo) ? "sin_equipo" : "caida";
    return { s, espera: Math.min(Math.max(f.segundos ?? 5, 1), 60) * 1000 };
  } catch (e) {
    if (para.aborted) throw e;
    if (l.vencido) apuntar(puerta, false);
    return { s: "caida", espera: 0 };
  } finally {
    l.soltar();
  }
}

/** Lee la respuesta de una puerta hasta que termina o deja de servir. deCero: el equipo la ha empezado otra vez. */
async function escuchar(puerta: string, c: Curso, varias: boolean, avisos: Avisos, para: AbortSignal, deCero = false): Promise<Salida> {
  const l = limite(tiempos.silencio, para);
  const entra = Date.now();
  let trozo = entra; // hasta cuándo ha ido todo bien: trozos nuevos o noticias creíbles de que hay cola
  let hayCola = false;
  const enColaAntes = c.colas.get(puerta) ?? 0;
  let otraVez = false;
  // Una sal nueva no se da por buena hasta abrir un trozo con ella: la puerta podría inventarla.
  let flujo = deCero ? null : c.flujo;
  let sal = deCero ? "" : c.sal;
  const desde = flujo?.siguiente ?? 0;
  try {
    const r = await fetch(`${puerta}/v1/preguntas/${c.id}/flujo?nodo=${c.equipo.nodo.toLowerCase()}&desde=${desde}`, {
      headers: { Accept: "text/event-stream" },
      credentials: "omit",
      cache: "no-store",
      signal: l.signal,
    });
    if (!r.ok) return "caida";
    for await (const e of eventos(r)) {
      l.otraVez(tiempos.silencio);
      if (Date.now() > c.tope) return "muda"; // también si da el texto con cuentagotas
      const d: any = e.tipo === ":" ? {} : JSON.parse(e.datos); // si no es JSON, falla y se prueba otra puerta
      if (e.tipo === "error") return codigosSinEquipo.has(d.codigo) ? "sin_equipo" : "caida";
      if (e.tipo === "espera") {
        const seg = d.segundos >= 0 && d.segundos <= tiempos.cola / 1000 ? Number(d.segundos) : undefined; // más no se va a esperar
        avisos.estado(seg !== undefined && seg < 3 ? { tipo: "buscando" } : { tipo: "cola", segundos: seg });
        hayCola = true;
        // La cola se respeta un tiempo; pasado ese límite, la puerta podría estar engañando.
        if (enColaAntes + Date.now() - entra < tiempos.cola) {
          trozo = c.enCola = Date.now();
          if (varias && trozo - entra > tiempos.sinTrozo) return "cola";
        }
      } else if (e.tipo === "sal") {
        if (typeof d.sal !== "string") return "rota";
        c.aceptada = true;
        if (d.sal !== sal) {
          if ((otraVez = desde > 0)) break; // hay que pedirla desde el trozo 0
          flujo = await Flujo.nuevo(c.exportar, c.id, d.sal);
          sal = d.sal;
        }
      } else if (e.tipo === "trozo") {
        if (!flujo || typeof d.n !== "number" || typeof d.ct !== "string") return "rota";
        if (d.n > flujo.siguiente) return "misma_puerta"; // falta alguno: se pide desde ahí
        if (d.n === flujo.siguiente) {
          let claro: Uint8Array;
          try {
            claro = await flujo.abrir(deB64(d.ct), d.fin === true);
          } catch {
            return "rota";
          }
          if (sal !== c.sal) { // primera prueba de que esa sal es del equipo de verdad
            c.sal = sal;
            c.flujo = flujo;
            c.fichas = 0;
            if (c.texto) {
              c.texto = "";
              avisos.texto("");
            }
          }
          trozo = Math.min(Date.now(), trozo + tiempos.ritmo);
          if (recibir(claro, d.fin === true, c, avisos)) return "terminada";
        }
      }
      // La puerta vive, pero puede estar escondiendo trozos o dándolos con cuentagotas: se mira también en las demás.
      if (Date.now() - trozo > (varias ? tiempos.sinTrozo : tiempos.sinAvance)) return "muda";
    }
    return otraVez ? await escuchar(puerta, c, varias, avisos, para, true) : "caida"; // se cerró sin terminar
  } catch (e) {
    if (para.aborted || e instanceof NoContesta) throw e;
    if (l.vencido) apuntar(puerta, false);
    return "caida";
  } finally {
    l.soltar();
    // Cuenta la visita entera, y nunca menos de un silencio: si no, decir «hay cola» y callar o cortar valdría siempre.
    if (hayCola) c.colas.set(puerta, enColaAntes + Math.max(Date.now() - entra, tiempos.silencio));
  }
}

/** Añade el texto de un trozo ya descifrado: esto sí lo ha escrito el equipo. Devuelve true si era el último. */
function recibir(claro: Uint8Array, ultimo: boolean, c: Curso, avisos: Avisos): boolean {
  let t: any;
  try {
    t = JSON.parse(aTexto(claro));
  } catch {
    throw new NoContesta("respuesta_rota", c.texto);
  }
  if (Number.isInteger(t.fichas) && t.fichas > 0) c.fichas = t.fichas;
  if (typeof t.t === "string" && t.t) {
    if (c.texto.length + t.t.length > MAX_TEXTO) throw new NoContesta("respuesta_rota", c.texto); // con eso solo se quiere atascar esta página
    c.texto += t.t;
    avisos.estado({ tipo: "escribiendo" });
    avisos.texto(c.texto);
  }
  if (!ultimo) return false;
  if (t.fin === "error") throw new NoContesta(t.codigo === "demasiado_larga" ? "demasiado_larga" : "rechazada", c.texto);
  if (!["eog", "largo", "bucle"].includes(t.fin)) throw new NoContesta("sin_equipos", c.texto); // parada antes de tiempo
  c.fin = { fin: t.fin, modelo: typeof t.modelo === "string" ? t.modelo : "", fichas: typeof t.fichas === "number" ? t.fichas : 0 };
  return true;
}

/** Firma el vale de lo leído. No se fía del número del equipo: cada ficha escribe al menos un byte. */
function liquidar(c: Curso, avisos: Avisos, pagador?: Pagador): void {
  const fichas = Math.min(c.fichas, deTexto(c.texto).length + MARGEN_FICHAS, MAX_FICHAS);
  if (!pagador || !c.pagada || !c.texto || fichas < 1) return;
  void pagador.vale(c.id, c.equipo.nodo, fichas).then(() => avisos.pagado?.(fichas)).catch(() => {});
}

/**
 * Pregunta y va dando el texto según llega. equipos: los del responsable aceptado, por orden de
 * preferencia. puertas: por dónde entrar para cada uno, por orden (porDonde); o unas cuantas para todos, y entonces
 * el orden sale del número de la pregunta. Con pagador, la pregunta pasa antes en la cola. Falla con NoContesta
 * (con motivo) o AbortError si se para.
 */
export async function preguntar(
  p: Peticion,
  equipos: Contestador[],
  puertas: string[] | ((e: Contestador) => Entrada),
  avisos: Avisos,
  para: AbortSignal,
  pagador?: Pagador,
): Promise<Resultado> {
  if (!equipos.length) throw new NoContesta("sin_equipos");
  const deTodos = Array.isArray(puertas) ? puertas : null;
  if (deTodos && !deTodos.length) throw new NoContesta("sin_conexion");
  if (new Set(equipos.map((e) => e.responsable)).size > 1) throw new Error("equipos de varios responsables");
  avisos.estado({ tipo: "buscando" });
  const tope = Date.now() + tiempos.total;
  let huboPuerta = false;
  let noQuiso = false;
  // Primero, a todos los equipos por puertas ajenas; solo después, si la persona quiere, por las de quien contesta.
  const caminos = deTodos ? equipos.map((equipo) => ({ equipo, por: deTodos, suyas: false })) : (["ajenas", "suyas"] as const).flatMap((cuales) =>
    equipos.map((equipo) => ({ equipo, por: (puertas as (e: Contestador) => Entrada)(equipo)[cuales], suyas: cuales === "suyas" })).filter((x) => x.por.length));
  if (!caminos.length) throw new NoContesta("sin_conexion");
  for (const [k, { equipo, por, suyas }] of caminos.entries()) {
    if (Date.now() > tope || noQuiso) break;
    if (suyas && avisos.porLaSuya && !(await avisos.porLaSuya(equipo))) {
      noQuiso = true;
      break;
    }
    if (k > 0 && !suyas) avisos.estado({ tipo: "otro_equipo" });
    // Si alguien ocupa el número de la pregunta con otra cosa, se cierra con otro. La primera puerta que vio el que ha salido mal es la única que
    // ha podido estropearlo para las demás: la próxima vez va la última.
    for (let numeros = 1; ; numeros++) {
      const c = await preparar(p, equipo, tope, avisos, pagador);
      try {
        const r = await intentar(c, por, numeros < MAX_NUMEROS);
        if (r === "otro_numero") {
          sospechosas.delete(c.primera); // y se apunta otra vez al final
          sospechosas.set(c.primera, Date.now());
          continue;
        }
        if (r) return r;
        break;
      } finally {
        liquidar(c, avisos, pagador); // también si se corta o se para: se paga lo leído
      }
    }
  }
  throw new NoContesta(noQuiso ? "solo_suyas" : huboPuerta ? "sin_equipos" : "sin_conexion");

  /** Una pregunta a un equipo, por todas las puertas. null = ese equipo no contesta. otro: si hace falta, se puede cambiar de número. */
  async function intentar(c: Curso, por: string[], otro: boolean): Promise<Resultado | "otro_numero" | null> {
    const atras = [...sospechosas].filter(([, ms]) => Date.now() - ms < SOSPECHA).map(([u]) => u);
    const orden = alFinal((deTodos ? await ordenar(c.id, por) : [...por]).sort((a, b) => atras.indexOf(a) - atras.indexOf(b))); // -1 si no está
    const cambia = () => otro && !c.texto && !c.flujo; // no se ha leído nada
    const n = orden.length;
    const ult = new Map<string, { s: Salida; espera: number }>(); // lo último de cada puerta desde el último avance
    let avance = Date.now();
    let llenasDesde = 0;
    let pasos = 0; // puertas probadas desde el último avance
    let seguidas = 0;
    // El equipo reparte la respuesta a todas las puertas, y deja de escribir si nadie la lee en 30 s. Por eso, mientras
    // una dice que hay cola, cada poco se mira si otra ya la tiene. Solo se mira: no se ocupa sitio en dos colas.
    let enFila = false; // la pregunta ya está en la cola de la puerta que toca
    let mira = 0; // a cuál de las siguientes se está mirando; 0 = a ninguna
    let miradas = 0;
    for (let i = 0; Date.now() < tope; ) {
      const puerta = orden[(i + mira) % n]!;
      const entra = Date.now();
      const antes = `${c.sal} ${c.flujo?.siguiente ?? 0}`;
      const e: Entrega = enFila ? { s: "dentro", espera: 0 } : await entregar(puerta, c, avisos, para);
      if (e.s === "dentro" && !c.flujo && !enFila) avisos.estado({ tipo: "buscando" });
      if (e.s === "ocupada" && cambia()) return "otro_numero";
      // Ocupada y con parte ya leída: si el equipo le ha dado la respuesta, se lee igual.
      let s: Salida = e.s === "dentro" || e.s === "ocupada" ? await escuchar(puerta, c, n > 1, avisos, para) : e.s;
      huboPuerta ||= s !== "caida";
      if (s === "terminada") return { ...c.fin!, id: c.id, equipo: c.equipo, puerta };
      const nuevo = `${c.sal} ${c.flujo?.siguiente ?? 0}` !== antes;
      if (nuevo || c.enCola > avance) { // esperar turno no es estar parado
        avance = nuevo ? Date.now() : c.enCola;
        pasos = 0;
        ult.clear();
      }
      if (mira && !nuevo) { // allí no está: se vuelve a la cola, y este rato también se le cuenta
        const cola = orden[i % n]!;
        c.colas.set(cola, (c.colas.get(cola) ?? 0) + Date.now() - entra);
        mira = 0;
        continue;
      }
      i += mira; // si estaba, se sigue por ella
      mira = 0;
      enFila = s === "cola";
      if (enFila) {
        mira = 1 + (miradas++ % (n - 1));
        continue;
      }
      if (s === "misma_puerta") {
        if (++seguidas <= 2) {
          await dormir(Math.min(50, tiempos.respiro), para);
          continue;
        }
        s = "muda"; // siempre le falta algo: no es de fiar
      }
      seguidas = 0;
      pasos++;
      ult.set(puerta, { s, espera: e.espera });
      const cuantas = (...x: Salida[]) => [...ult.values()].filter((v) => x.includes(v.s)).length;
      const todas = (x: Salida) => cuantas(x) === n || (pasos >= 2 * n && cuantas(x) > 0 && cuantas("muda", "llena") === 0);
      const parado = Date.now() - avance;
      // Si la respuesta ya había empezado, el equipo está vivo: puede tardar en volver a conectar con las
      // puertas que quedan, sobre todo si alguna acaba de arrancar.
      const vuelve = (c.flujo?.siguiente ?? 0) > 0 && parado < tiempos.reencuentro;
      if (todas("sin_equipo") && !vuelve) break;
      if (todas("rota")) {
        if (cambia()) return "otro_numero"; // al equipo ha podido llegarle antes otra pregunta con este
        throw new NoContesta("respuesta_rota", c.texto);
      }
      if (pasos >= 2 * n && cuantas("caida") === n && !vuelve) break;
      if (cuantas("llena") > 0 && cuantas("llena", "caida", "sin_equipo") === n) { // se espera lo que pidan, con un límite
        const espera = Math.min(...[...ult.values()].filter((v) => v.s === "llena").map((v) => v.espera));
        llenasDesde ||= Date.now();
        if (Date.now() - llenasDesde + espera > tiempos.cola) throw new NoContesta("cola_larga", c.texto);
        avisos.estado({ tipo: "cola", segundos: espera / 1000 });
        await dormir(espera, para);
        ult.clear();
        pasos = 0;
      } else if (parado > tiempos.sinAvance * (c.aceptada ? 2 : 1) && pasos > n) {
        // El doble si el equipo la tiene: quizá lee una conversación larga o termina otra respuesta. Y nunca sin una
        // vuelta entera a las puertas: si el móvil se ha dormido, la respuesta puede estar ya esperando en otra.
        break;
      } else if (n > 1 && (s === "caida" || s === "rota")) {
        avisos.estado({ tipo: "otro_camino" });
      }
      if (++i % n === 0) await dormir(tiempos.respiro, para);
    }
    // Con parte de la respuesta ya leída no se empieza otra distinta sin que la persona lo pida.
    if (c.texto) throw new NoContesta("sin_conexion", c.texto);
    return null;
  }
}

export { Fallo };
