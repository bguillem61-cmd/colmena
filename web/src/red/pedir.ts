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

/** Servidores que hace poco han hecho esperar y no han contestado, y cuándo. Se olvida a los pocos minutos: quizá solo se había ido la conexión. */
const calladas = new Map<string, number>();
const OLVIDO = 5 * 60_000;
const origenDe = (url: string) => (/^https?:/.test(url) ? new URL(url).origin : ""); // "": lo de la propia página

/** Apunta si un servidor contesta, aunque sea con un error, o si ha hecho esperar para nada. Del que corta al momento no se dice nada: no retrasa. */
export function apuntar(url: string, contesta: boolean): void {
  if (contesta) calladas.delete(origenDe(url));
  else if (origenDe(url)) calladas.set(origenDe(url), Date.now());
}

export const callada = (url: string): boolean => Date.now() - (calladas.get(origenDe(url)) ?? -OLVIDO) < OLVIDO;

/** Lo que se espera a que un servidor cuente algo, en milisegundos. Al que calló hace poco, menos. Las pruebas los acortan. */
export const tiempos = { leer: 7000, callado: 3000 };
export const plazo = (url: string): number => (callada(url) ? tiempos.callado : tiempos.leer);

/** Las mismas direcciones, con las de los que callan al final: se les sigue preguntando, pero nadie espera por ellos. */
export const alFinal = (l: string[]): string[] => [...l.filter((u) => !callada(u)), ...l.filter(callada)];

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

/** Lo que ha fallado es una respuesta: ahí no hay lo que se pedía. Si no, es que no se ha llegado o que le pasa algo, y no se sabe nada. */
export const diceQueNo = (e: unknown): boolean => (e instanceof Fallo ? e.estado < 500 && e.estado !== 429 : !(e instanceof TypeError || e instanceof DOMException));

const MUCHO = 1500; // lo que se nota al esperar

/** Hace una petición y apunta si ese servidor contesta. l: su límite de tiempo. Pararla desde aquí no dice nada de él. */
async function apuntando<T>(url: string, l: ReturnType<typeof limite>, pide: () => Promise<T>): Promise<T> {
  const t0 = performance.now();
  try {
    const x = await pide();
    apuntar(url, true);
    return x;
  } catch (e) {
    if (e instanceof Fallo || e instanceof SyntaxError) apuntar(url, true); // un error, o algo que no se entiende, también es contestar
    else if (l.vencido || (!l.signal.aborted && performance.now() - t0 > MUCHO)) apuntar(url, false);
    throw e;
  }
}

export async function json(url: string, ms = 8000, opciones: RequestInit = {}, para?: AbortSignal): Promise<any> {
  const l = limite(ms, para);
  try {
    return await apuntando(url, l, async () => {
      const r = await fetch(url, { credentials: "omit", cache: "no-store", ...opciones, signal: l.signal });
      if (!r.ok) throw await comoFallo(r);
      return await leerJson(r, 4 * 1024 * 1024);
    });
  } finally {
    l.soltar();
  }
}

/** Si, a los van milisegundos de pedirla, una respuesta de la que han llegado n bytes llega deprisa: 16 KB por segundo, sin contar el primero. */
export const deprisa = (n: number, van: number): boolean => n > 16 * (van - 1000);

/**
 * Como json, para una respuesta que puede ser larga: ms es lo que se espera a que empiece y a que siga llegando, si llega deprisa; total, a que
 * acabe. Con una conexión lenta tarda; a quien la da con cuentagotas no se le espera. A llega se le dice cuánto se lleva recibido.
 */
export async function jsonLargo(url: string, ms: number, total: number, llega?: (bytes: number) => void): Promise<any> {
  const ini = Date.now();
  const l = limite(ms);
  try {
    return await apuntando(url, l, async () => {
      const r = await fetch(url, { credentials: "omit", cache: "no-store", signal: l.signal });
      if (!r.ok) throw await comoFallo(r);
      return await leerJson(r, 2 * 1024 * 1024, (n) => {
        const van = Date.now() - ini;
        llega?.(n);
        if (deprisa(n, van)) l.otraVez(Math.max(0, Math.min(ms, total - van)));
      });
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

/** Lo que se espera a un servidor cuando se puede seguir sin él. */
export async function pronto<T>(p: Promise<T>, ms = 2000): Promise<T | undefined> {
  const c = new AbortController();
  const nada = () => undefined;
  try {
    return await Promise.race([p, dormir(ms, c.signal).then(nada, nada)]);
  } finally {
    c.abort();
  }
}

/** Prueba con una dirección tras otra hasta que una sirva. Si una tarda, empieza con la siguiente sin dejar la de antes. null: no sirve ninguna. */
export function laPrimera<T>(urls: string[], pide: (url: string) => Promise<T | null>, tarda = 1200): Promise<T | null> {
  return new Promise((bien) => {
    const quedan = alFinal(urls);
    let vivas = 0;
    let hecho = false;
    const otra = () => {
      if (hecho) return;
      const u = quedan.shift();
      if (u === undefined) return void (vivas || bien(null));
      vivas++;
      const reloj = setTimeout(otra, tarda);
      void pide(u).catch(() => null).then((x) => {
        clearTimeout(reloj);
        vivas--;
        hecho ||= x !== null;
        if (x !== null) bien(x);
        else otra();
      });
    };
    otra();
  });
}

/** Para avisar a quien pinta. Si al pintar se rompe algo, lo que se estaba leyendo sigue. */
export const sinRomper = <A extends unknown[]>(f?: (...a: A) => void) => (...a: A): void => {
  try {
    f?.(...a);
  } catch (e) {
    console.error(e);
  }
};

const RECIENTE = 2 * 60_000;

/**
 * Una misma pregunta para muchos servidores, con lo último que contestó cada uno. Nadie tiene que esperar al más lento: todas() avisa cada vez que
 * llega algo. De los que faltan da lo último que dijeron, si es de hace poco: así, al refrescar, nada aparece y desaparece.
 */
export function recordada<T>(pide: (url: string) => Promise<T>) {
  const dicho = new Map<string, { x: T; ms: number }>();
  const enCurso = new Map<string, { p: Promise<T>; ms: number }>();
  /** Lo que dijo hace poco, o undefined. */
  const sabe = (u: string): T | undefined => {
    const y = dicho.get(u);
    return y && Date.now() - y.ms < RECIENTE ? y.x : undefined;
  };
  /** Si otra parte de la página acaba de preguntarle lo mismo, es la misma petición. */
  const una = (u: string): Promise<T> => {
    const ya = enCurso.get(u);
    if (ya && Date.now() - ya.ms < 1000) return ya.p;
    const p = pide(u).then((x) => (dicho.set(u, { x, ms: Date.now() }), x)).finally(() => enCurso.get(u)?.p === p && enCurso.delete(u));
    enCurso.set(u, { p, ms: Date.now() });
    return p;
  };
  /** llega: lo que se sabe hasta ahora, en el orden de urls, y de cuáles no se sabe nada todavía. pedidas: las que ya están en marcha. */
  const todas = (urls: string[], llega?: (hay: T[], faltan: string[]) => void, pedidas = new Map<string, Promise<T>>()): Promise<T[]> => {
    const avisa = sinRomper(llega);
    const van = () => avisa(urls.map(sabe).filter((x) => x !== undefined) as T[], urls.filter((u) => sabe(u) === undefined));
    if (urls.some((u) => sabe(u) !== undefined)) van();
    return Promise.all(urls.map(async (u) => {
      const x = await (pedidas.get(u) ?? una(u));
      van();
      return x;
    }));
  };
  return { sabe, una, todas };
}
