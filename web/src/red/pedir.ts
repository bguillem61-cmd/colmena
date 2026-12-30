// Peticiones con límite de tiempo y de tamaño. Nada se queda esperando para siempre ni llena la memoria.
import type { Bytes } from "./bytes.ts";

export class Fallo extends Error {
  readonly estado: number;
  readonly codigo: string;
  readonly segundos: number | undefined;
  constructor(estado: number, codigo: string, detalle: string, segundos?: number) {
    super(detalle || codigo);
    this.estado = estado;
    this.codigo = codigo;
    this.segundos = segundos;
  }
}

/** Une varias señales de parada y un límite de tiempo. Hay que llamar a soltar() al acabar. */
export function limite(ms: number, ...otras: (AbortSignal | undefined)[]) {
  const c = new AbortController();
  let vencido = false;
  const corta = () => c.abort();
  let reloj = setTimeout(() => {
    vencido = true;
    c.abort();
  }, ms);
  for (const o of otras) {
    if (o?.aborted) c.abort();
    else o?.addEventListener("abort", corta, { once: true });
  }
  return {
    signal: c.signal,
    get vencido() {
      return vencido;
    },
    /** Vuelve a empezar la cuenta. */
    otraVez(nuevo: number) {
      clearTimeout(reloj);
      reloj = setTimeout(() => {
        vencido = true;
        c.abort();
      }, nuevo);
    },
    soltar() {
      clearTimeout(reloj);
      for (const o of otras) o?.removeEventListener("abort", corta);
    },
  };
}

/** El cuerpo de una respuesta, con un tope: una puerta mala podría no acabarlo nunca. A llega se le dice cuánto se lleva recibido. */
export async function leerCuerpo(r: Response, max: number, llega?: (bytes: number) => void): Promise<Bytes> {
  const trozos: Bytes[] = [];
  let n = 0;
  const l = r.body?.getReader();
  for (let x = await l?.read(); x && !x.done; x = await l!.read()) {
    trozos.push(x.value);
    n += x.value.length;
    llega?.(n);
    if (n > max) {
      l!.cancel().catch(() => {});
      throw new Error("respuesta demasiado grande");
    }
  }
  return new Uint8Array(await new Blob(trozos).arrayBuffer());
}

const leerJson = async (r: Response, max: number, llega?: (bytes: number) => void): Promise<any> => JSON.parse(new TextDecoder().decode(await leerCuerpo(r, max, llega)));

export async function comoFallo(r: Response): Promise<Fallo> {
  let codigo = `http_${r.status}`;
  let detalle = "";
  let s = Number(r.headers.get("Retry-After") ?? NaN);
  try {
    const j = await leerJson(r, 64 * 1024);
    if (typeof j?.error === "string") codigo = j.error;
    if (typeof j?.detalle === "string") detalle = j.detalle;
    if (typeof j?.segundos === "number") s = j.segundos;
  } catch {
    // Respuesta sin JSON: basta con el número de estado.
  }
  return new Fallo(r.status, codigo, detalle, Number.isFinite(s) && s >= 0 ? Math.min(s, 600) : undefined);
}

export async function json(url: string, ms = 8000, opciones: RequestInit = {}, para?: AbortSignal): Promise<any> {
  const l = limite(ms, para);
  try {
    const r = await fetch(url, { credentials: "omit", cache: "no-store", ...opciones, signal: l.signal });
    if (!r.ok) throw await comoFallo(r);
    return await leerJson(r, 4 * 1024 * 1024);
  } finally {
    l.soltar();
  }
}

/**
 * Como json, para una respuesta que puede ser larga: ms es lo que se espera a que empiece y a que siga llegando, si llega deprisa; total, a que
 * acabe. Con una conexión lenta tarda; a quien la da con cuentagotas no se le espera.
 */
export async function jsonLargo(url: string, ms: number, total: number): Promise<any> {
  const ini = Date.now();
  const l = limite(ms);
  try {
    const r = await fetch(url, { credentials: "omit", cache: "no-store", signal: l.signal });
    if (!r.ok) throw await comoFallo(r);
    return await leerJson(r, 2 * 1024 * 1024, (n) => {
      const van = Date.now() - ini;
      if (n > 16 * (van - 1000)) l.otraVez(Math.max(0, Math.min(ms, total - van))); // 16 KB por segundo
    });
  } finally {
    l.soltar();
  }
}

export const dormir = (ms: number, para?: AbortSignal) =>
  new Promise<void>((bien, mal) => {
    if (para?.aborted) return mal(new DOMException("parado", "AbortError"));
    const corta = () => {
      clearTimeout(t);
      mal(new DOMException("parado", "AbortError"));
    };
    const t = setTimeout(() => {
      para?.removeEventListener("abort", corta);
      bien();
    }, ms);
    para?.addEventListener("abort", corta, { once: true });
  });
