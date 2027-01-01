// En qué estado está la moneda y cuándo llegan las que se ganan. Las reglas están en spec/CONTRATOS.md: aquí solo se hacen
// las cuentas de fechas, con lo que dicen red.json y el contrato. Aquí no se dibuja nada.
import { type Cuentas, leerApertura } from "./red/cadena.ts";
import { noHayRed } from "./red/directorio.ts";
import type { Red } from "./red/tipos.ts";

const SEMANA = 7;
/** Los plazos de un pago, en DIA: la semana de trabajo, la espera para comprobarla y el rato que tienen tres puestos para frenarlo. */
export const PLAZOS = [SEMANA, 30, 3];
/** Con cuánto se avisa antes de adelantar la apertura, en DIA. */
export const AVISO = 7;

export type Estado = "sin_crear" | "cerrada" | "anunciada" | "abierta" | "caduca" | "sin_leer";

export interface Situacion {
  estado: Estado;
  /** La fecha que importa en ese estado, en segundos unix: desde cuándo se puede enviar o, si es de las que caducan, hasta cuándo dura. 0 = no hay. */
  fecha: number;
}

const ya = () => Date.now() / 1000;

/** No es la red de verdad: una simulación, una prueba nuestra o una moneda que caduca. */
export const esPrueba = (red: Red): boolean => red.perfil.nombre !== "definitivo" || red.contratos.fin !== 0;

/** apertura: la fecha que dice el contrato. Sin ella solo se dice lo seguro, que es lo que hay en red.json. */
export function situacion(red: Red | null | undefined, apertura: number | null | undefined, ahora = ya()): Situacion {
  const c = red?.contratos;
  if (!c?.moneda) return { estado: red || noHayRed() ? "sin_crear" : "sin_leer", fecha: 0 }; // si no se ha llegado a nadie, no se dice que no exista
  if (c.fin) return { estado: "caduca", fecha: c.fin };
  const tope = c.apertura_maxima;
  // En el contrato la fecha solo puede bajar: quien conteste otra mayor no está leyendo esta moneda.
  const sabida = apertura != null && apertura <= tope;
  const fecha = sabida ? apertura : tope;
  if (ahora >= fecha) return { estado: "abierta", fecha };
  return { estado: !sabida ? "sin_leer" : fecha < tope ? "anunciada" : "cerrada", fecha };
}

/** Cuándo empieza una semana de la red. La primera es la 0. */
const empieza = (red: Red, semana: number) => red.contratos.genesis + semana * SEMANA * red.perfil.dia;
export const semanaDe = (red: Red, ahora = ya()) => Math.max(0, Math.floor((ahora - red.contratos.genesis) / (SEMANA * red.perfil.dia)));

/** Cuándo llega, como pronto, lo hecho en una semana. */
export const pagoDe = (red: Red, semana: number) => empieza(red, semana) + PLAZOS.reduce((a, d) => a + d) * red.perfil.dia;

/** La próxima semana que se paga. ultima: la última pagada; null si ninguna; sin saberla, la primera que no ha podido pagarse aún. */
export function proxima(red: Red, ultima: number | null | undefined, ahora = ya()): number {
  if (ultima !== undefined) return ultima === null ? 0 : ultima + 1;
  return Math.max(0, Math.ceil((ahora - pagoDe(red, 0)) / (SEMANA * red.perfil.dia)));
}

/** Lo que lleva hecho una semana de cada uno de sus tres plazos, de 0 a 1. */
export function avance(red: Red, semana: number, ahora = ya()): number[] {
  let desde = empieza(red, semana);
  return PLAZOS.map((d) => {
    const largo = d * red.perfil.dia;
    const parte = (ahora - desde) / largo;
    desde += largo;
    return Math.min(1, Math.max(0, parte));
  });
}

/** Qué pasa con lo que se gasta hoy: cuenta cómo esté la moneda al acabar la semana, y eso ya está decidido. */
export function gasto(red: Red, s: Situacion, ahora = ya()): "todo" | "parte" | "no_se" {
  if (s.estado === "caduca") return "todo";
  if (s.estado === "sin_leer") return "no_se";
  return empieza(red, semanaDe(red, ahora) + 1) >= s.fecha ? "parte" : "todo";
}

export type Lectura = Situacion & Partial<Pick<Cuentas, "ultima">>;

let leida: { de: string; ms: number; v: Promise<Awaited<ReturnType<typeof leerApertura>> | null> } | null = null;

/** El estado de ahora. Lo piden varias partes de la página: la cadena se lee como mucho cada 5 minutos, o cada medio si ha fallado. */
export async function leerSituacion(red: Red | null | undefined): Promise<Lectura> {
  if (!red?.contratos.moneda) return situacion(null, null);
  const de = red.contratos.moneda;
  if (leida?.de !== de || Date.now() - leida.ms > 5 * 60_000) {
    const esta = (leida = { de, ms: Date.now(), v: leerApertura(red).catch(() => null) });
    void esta.v.then((v) => v?.apertura == null && (esta.ms -= 4.5 * 60_000));
  }
  const v = await leida.v;
  return { ...situacion(red, v?.apertura), ultima: v?.ultima };
}
