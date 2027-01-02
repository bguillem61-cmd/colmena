// Cliente de la API local del programa de escritorio (API_LOCAL.md). En internet no existe.
import { Fallo, json, limite } from "./red/pedir.ts";
import { comoFallo } from "./red/pedir.ts";
import { eventos } from "./red/sse.ts";
import type { Mensaje } from "./red/tipos.ts";

declare global {
  interface Window {
    __LOCAL__?: { token: string };
  }
}

function leerToken(): { token: string } | null {
  if (typeof document === "undefined") return null;
  try {
    const v = window.__LOCAL__ ?? JSON.parse(document.getElementById("local")?.textContent || "null");
    if (v && typeof v.token === "string" && v.token) {
      window.__LOCAL__ = { token: v.token };
      return { token: v.token };
    }
  } catch {
    // Sin token no hay modo local.
  }
  return null;
}

/** El token de esta ejecución del programa, o null si la página se ha abierto en internet. */
export const local = leerToken();

const cabeceras = () => ({ "X-Token": local!.token, "Content-Type": "application/json" });

export const verLocal = <T>(ruta: string): Promise<T> => json(`/local/${ruta}`, 8000, { headers: cabeceras() });

export const pedirLocal = <T = { ok: boolean }>(ruta: string, cuerpo: unknown = {}, ms = 15_000): Promise<T> =>
  json(`/local/${ruta}`, ms, { method: "POST", headers: cabeceras(), body: JSON.stringify(cuerpo) });

export interface EstadoLocal {
  version?: string;
  sistema?: string;
  funciones?: string[];
  encendido?: boolean;
  fase?: string;
  motivo?: string | null;
  detalle?: string | null;
  sigue_en_s?: number | null;
  despierto?: boolean;
  progreso?: { hechos: number; total: number; quedan_s: number | null } | null;
  modelo?: {
    nombre: string;
    origen: string;
    licencia: string;
    parche: { nombre: string; etiqueta: string } | null;
    bytes: number;
    listo: boolean;
    en_disco?: number;
  } | null;
  equipo?: { fichas_s_mil: number | null; memoria_bytes: number | null; huecos: number; huecos_max: number };
  hoy?: { tareas: number; repasos: number; fichas: number; segundos: number };
  /** Lo mismo desde el primer día en este ordenador. Un programa de antes no lo manda. */
  siempre?: { tareas: number; repasos: number; fichas: number; segundos: number };
  monedas?: { simbolo: string; pendientes: string | null; recibidas: string | null; proximo_pago_ms: number | null } | null;
  red?: { perfil: string; aviso: string; conectado: boolean; no_cabe?: string; puerta: string | null; turno: number | null } | null;
  actualizacion?: VersionLocal | null;
  /** Si los nueve puestos y quien hizo el programa responden de dos versiones distintas, la segunda. */
  otra_version?: VersionLocal | null;
  /** Enseñar a la IA con la tarjeta de este ordenador. null: este programa no enseña, o aún no se sabe si puede. */
  ensenar?: EnsenarLocal | null;
  avisos?: { codigo: string; texto: string }[];
}

export interface EnsenarLocal {
  puede: boolean;
  /** Una frase en español: con qué enseñaría, o qué le falta. */
  motivo: string;
  otra: string;
  /** Parte del modelo se queda en la memoria del ordenador: va más despacio. */
  con_memoria: boolean;
  encendido: boolean;
  pausado: boolean;
  aviso_aceptado: string | null;
  /** Bytes que ocupa lo bajado para enseñar. */
  bajado: number;
  fase: string;
  detalle: string;
  progreso: { hechos: number; total: number; quedan_s: number | null } | null;
  /** En la que está ahora, según su registro público. */
  carrera: { id: string; paso: number; aportes: number; dentro: number; repasos: number; fichas: number; no_paga?: string } | null;
  /** De todas las carreras de esta cartera. */
  total: { carreras: number; dentro: number; repasos: number; fichas: number };
  error: string;
  /** A qué IA se ha elegido enseñar. Vacío: a la de la red. */
  a?: string;
  /** Entre las que se puede elegir: la primera, la de la red. */
  cuales?: Ensenable[] | null;
}

export interface Ensenable {
  id: string;
  nombre: string;
  /** La presentó alguien: no viene con el programa. */
  ajena: boolean;
  bytes: number;
  pide: { tarjeta_gb: number; memoria_gb: number };
  puede: boolean;
  motivo: string;
}

export interface VersionLocal {
  version: string;
  bytes: number;
  notas: string;
  estado: string;
  detalle?: string;
  /** Quién responde de ella: «puestos», «claves» o los dos. */
  aprueban?: string[];
  /** De los nueve puestos, cuántos eran todavía los que puso quien hizo el programa. No está si no se sabe. */
  de_casa?: number;
  /** Del paquete para este ordenador: con él se pide instalar justo esta. */
  sha256?: string;
}

export interface AjustesLocal {
  arranque: boolean;
  solo_enchufado: boolean;
  pausa_en_uso: boolean;
  minutos_libre: number;
  despierto: boolean;
  mejora: boolean;
  huecos: number;
  huecos_max: number;
  aviso_aceptado: string | null;
  usar_monedas?: boolean;
  no_disponibles: string[];
}

export interface CarteraLocal {
  cuenta: string;
  nodo: string;
  simbolo: string;
  saldo: string | null;
  credito?: string | null;
  pendientes: string | null;
  proximo_pago_ms: number | null;
  pagos: { epoca: number; cantidad: string; ensenar?: string; estado: string; ms: number | null }[];
  palabras_apuntadas: boolean;
  codigo_copia?: string;
}

/** Qué cartera sale de unas palabras (API_LOCAL.md, apartado 6). */
export interface RecuperacionLocal {
  /** Las que no existen, contando desde 1. */
  malas: number[];
  cuenta: string | null;
  /** La que hay ahora: vacía si está pero no se puede leer, null si no hay ninguna. */
  anterior: string | null;
  apartada?: string;
}

/** Sin confirmar solo dice cuál es. Al confirmar la cambia, que con el trabajo en marcha tarda unos segundos. */
export const recuperarLocal = (palabras: string[], confirmo = false) =>
  pedirLocal<RecuperacionLocal>("cartera/recuperar", confirmo ? { palabras, confirmo } : { palabras }, 60_000);

/** Una copia de las llaves de los puestos y, si se dan las 12 palabras, si la abren (API_LOCAL.md, apartado 6). */
export interface CopiaLocal {
  creada: string;
  huella: string;
  entera: boolean;
  /** La abre la cartera de este ordenador. */
  mia: boolean;
  malas: number[];
  ninguna: boolean;
  otra: boolean;
  abre: boolean;
}

export const probarCopiaLocal = (fichero: string, palabras: string[] = []) => pedirLocal<CopiaLocal>("copia/probar", { fichero, palabras });

export interface FinLocal {
  fin: string;
  modelo: string;
  fichas: number;
}

/** Pregunta a la IA de este ordenador. Nada sale de él. */
export async function chatLocal(
  p: { mensajes: Mensaje[]; max_fichas: number; t_mil: number },
  texto: (t: string) => void,
  espera: (motivo: string, segundos: number | null) => void,
  para: AbortSignal,
): Promise<FinLocal> {
  const l = limite(30_000, para);
  let todo = "";
  try {
    const r = await fetch("/local/chat", {
      method: "POST",
      headers: { ...cabeceras(), Accept: "text/event-stream" },
      body: JSON.stringify(p),
      cache: "no-store",
      signal: l.signal,
    });
    if (!r.ok) throw await comoFallo(r);
    for await (const e of eventos(r)) {
      l.otraVez(30_000);
      if (e.tipo === ":") continue;
      const d = JSON.parse(e.datos);
      if (e.tipo === "trozo") texto((todo += String(d.t ?? "")));
      else if (e.tipo === "espera") espera(String(d.motivo ?? ""), typeof d.segundos === "number" ? d.segundos : null);
      else if (e.tipo === "error") throw new Fallo(500, String(d.codigo ?? "motor"), String(d.detalle ?? ""));
      else if (e.tipo === "fin") return { fin: String(d.fin ?? "eog"), modelo: String(d.modelo ?? ""), fichas: Number(d.fichas ?? 0) };
    }
    throw new Fallo(0, "cortada", "");
  } finally {
    l.soltar();
  }
}
