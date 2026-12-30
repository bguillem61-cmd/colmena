// Lo que cuenta cada servidor de entrada de sí mismo (/v1/estado). En red.json salen dos veces, con su nombre y con su número,
// por si falla el servicio de nombres: aquí cada servidor cuenta una.
import { type EstadoLocal, local, verLocal } from "../local.ts";
import type { Directorio } from "./directorio.ts";
import { json } from "./pedir.ts";
import { direccionBuena } from "./tipos.ts";

export interface Leido {
  url: string;
  ms: number | null; // null = no contesta
  v: any;
}

async function leer(url: string): Promise<Leido> {
  const t0 = performance.now();
  try {
    const v = await json(`${url}/v1/estado`, 7000);
    return { url, ms: Math.round(performance.now() - t0), v };
  } catch {
    return { url, ms: null, v: null };
  }
}

/** El número que lleva dentro un nombre prestado: «1-2-3-4.sslip.io» es 1.2.3.4. Los demás se quedan como están. */
const maquina = (url: string) => {
  const u = new URL(url);
  return u.hostname.replace(/^(\d+)-(\d+)-(\d+)-(\d+)\.(sslip|nip)\.io$/, "$1.$2.$3.$4") + (u.port && `:${u.port}`);
};

/** Un servidor, una vez: con la primera dirección suya que conteste o, si no contesta ninguna, con la primera. */
export function unicos(l: Leido[]): Leido[] {
  const vistos = new Set<string>();
  const buenos = [...l].sort((a, b) => Number(!a.v) - Number(!b.v)).filter(({ url, v }) => {
    const suyo = [maquina(url), typeof v?.puerta?.dir === "string" ? v.puerta.dir : ""].filter(Boolean);
    const nuevo = !suyo.some((x) => vistos.has(x));
    for (const x of suyo) vistos.add(x);
    return nuevo;
  });
  return l.filter((x) => buenos.includes(x));
}

export const leerPuertas = async (urls: string[]): Promise<Leido[]> => unicos(await Promise.all(urls.map(leer)));

/**
 * Las de red.json a las que merece la pena preguntar. Si la página la enseña una puerta de otra persona, solo las que ella dice que contestan: son
 * de quien empezó la red, y puede que ya no existan. suya: lo que ha contado esa puerta, si ya se sabe.
 */
export async function siguen(d: Directorio, suya?: Leido): Promise<string[]> {
  const deRed = d.red.puertas;
  if (d.ajena === null || !d.puertas[0]) return deRed;
  const dice = (suya ?? (await leer(d.puertas[0]))).v?.puertas;
  if (!Array.isArray(dice)) return deRed; // no contesta, o es de un programa anterior y no lo dice
  const vivas = dice.slice(0, 50).map(direccionBuena);
  return deRed.filter((u) => vivas.includes(u));
}

/** Cómo está la red, según sus servidores: primero el que enseña la página. Si no contesta ninguno, se prueba con los demás que se conozcan. */
export async function leerServidores(d: Directorio): Promise<Leido[]> {
  const primera = d.ajena !== null && d.puertas[0] ? await leer(d.puertas[0]) : null;
  const mas = (await siguen(d, primera ?? undefined)).filter((u) => u !== primera?.url);
  const l = unicos([...(primera ? [primera] : []), ...(await Promise.all(mas.map(leer)))]);
  if (l.some((x) => x.v)) return l;
  const otras = d.puertas.filter((u) => !l.some((x) => x.url === u));
  // Dentro del programa, por la que está usando él.
  const suya = local && direccionBuena((await verLocal<EstadoLocal>("estado").catch(() => null))?.red?.puerta);
  return unicos([...l, ...(await leerPuertas([...new Set([...(suya && !d.red.puertas.includes(suya) ? [suya] : []), ...otras.slice(0, 5)])]))]);
}
