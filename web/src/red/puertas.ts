// Lo que cuenta cada servidor de entrada de sí mismo (/v1/estado). En red.json salen dos veces, con su nombre y con su número,
// por si falla el servicio de nombres: aquí cada servidor cuenta una.
import { json } from "./pedir.ts";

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
