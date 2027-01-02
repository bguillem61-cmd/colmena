// En qué momento está la red. Un solo sitio: de aquí salen la etiqueta de arriba, la franja, la línea de abajo, la portada y «Estado»,
// para que todas digan lo mismo.
import { local } from "./local.ts";
import { esPrueba } from "./moneda.ts";
import { aQuien, quienes, type Lista, type Responsable } from "./red/contestadores.ts";
import { type Directorio, directorio, noHayRed } from "./red/directorio.ts";
import type { Red } from "./red/tipos.ts";

/**
 * Si se puede preguntar ahora:
 *   sin_conexion  este aparato no llega a internet
 *   sin_abrir     todavía no hay ninguna red
 *   no_coincide   el servidor que enseña la página dice otra cosa que ella: no se pregunta a nadie
 *   sin_servidores  no se llega a ningún servidor: ni a los de la red ni, si aún no se sabe cuál es, al que enseña la página
 *   nadie         hay red, pero ahora no contesta nadie
 *   elegir        contesta alguien, y falta que la persona diga quién quiere que le lea
 *   lista         sí
 */
export type Puede = "sin_conexion" | "sin_abrir" | "no_coincide" | "sin_servidores" | "nadie" | "elegir" | "lista";

export interface Momento {
  puede: Puede;
  d: Directorio | null;
  /** A quién iría una pregunta ahora. */
  quien: Responsable | null;
  /** Cuántos contestan ahora. */
  contestan: number;
}

/** No es la red de verdad: "local" es una simulación en una máquina y "prueba", una red con moneda sin valor. "" = lo es, o no hay red. */
export const ensayo = (red: Red | null | undefined): "" | "local" | "prueba" => (!red || !esPrueba(red) ? "" : red.perfil.nombre === "local" ? "local" : "prueba");

/** Está aparte para poder probarlo sin red. */
export function juzgar(d: Directorio | null, l: Lista | null, conexion = navigator.onLine !== false || local !== null, sinRed = noHayRed()): Momento {
  const contestan = l?.hay.filter((r) => r.enLinea).length ?? 0;
  const quien = l && aQuien(l);
  const puede: Puede = !conexion ? "sin_conexion" : !d ? (sinRed ? "sin_abrir" : "sin_servidores") : d.contradice ? "no_coincide" : l?.puertas === 0 ? "sin_servidores" : !contestan ? "nadie" : quien ? "lista" : "elegir";
  return { puede, d, quien, contestan };
}

export async function momento(forzar = false): Promise<Momento> {
  const d = await directorio();
  return juzgar(d, d && !d.contradice ? await quienes(d, forzar) : null);
}
