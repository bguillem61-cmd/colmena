// El modelo de hoy: de quién es, cuánto ocupa y qué ordenador pide. Todo sale de su manifiesto: el que usa la red o, si todavía no
// hay red, el de siempre, que construir.mjs deja dentro de la página.
import { t, tamano } from "./idioma.ts";
import { type Directorio, modeloDe } from "./red/directorio.ts";
import { leerModelo, type Modelo } from "./red/tipos.ts";

declare const MODELO: unknown;

export const modeloNormal = (): Modelo => leerModelo(MODELO);

/** null: hay red, pero ahora no se puede leer su manifiesto. */
export const modeloDeHoy = async (d: Directorio | null): Promise<Modelo | null> => (d ? modeloDe(d.modelo, d.puertas) : modeloNormal());

/** Las cuentas del programa antes de bajar la IA (interno/app/trabajo.go e interno/motor/equipo.go), en gigas enteros. */
export function pide(m: Modelo) {
  const bytes = m.bytes ?? 0;
  const memoria = (m.memoria ?? bytes + 300 * 2 ** 20) + 1500 * 2 ** 20;
  // tarjeta: con una de esos gigas sobra la memoria. Solo los de especialistas que caben enteros en una de 24.
  return { baja: tamano(bytes), libres: Math.ceil((bytes + 2 ** 30) / 1e9), memoria: [8, 16, 32].find((g) => g * 1e9 >= memoria) ?? 64, tarjeta: m.especialistas && bytes < 23e9 ? 24 : null };
}

/** Lo que conviene saber de quien hizo el modelo base. Vacío si no hay nada que avisar. */
export const esquiva = (m: Pick<Modelo, "nombre" | "origen"> | null | undefined): string => (/qwen|alibaba/i.test(`${m?.nombre} ${m?.origen}`) ? t.como.esquiva : "");
