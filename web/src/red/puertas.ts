// Lo que cuenta cada servidor de entrada de sí mismo (/v1/estado). En red.json salen dos veces, con su nombre y con su número,
// por si falla el servicio de nombres: aquí cada servidor cuenta una.
import { type EstadoLocal, local, verLocal } from "../local.ts";
import type { Directorio } from "./directorio.ts";
import { lista, numero, objeto, siONo, texto } from "./formas.ts";
import { alFinal, json, plazo, pronto, recordada, sinRomper } from "./pedir.ts";
import { direccionBuena, servidorDe } from "./tipos.ts";

export interface Leido {
  url: string;
  ms: number | null; // null = no contesta
  /** Lo que ha dicho. Lo de API_ESTADO.md ya viene comprobado: cada campo es de su tipo, o no está. */
  v: any;
  /** Cuándo contestó, o se le dejó de esperar. */
  cuando: number;
}

/**
 * Para ir pintando según llega: l es lo que se sabe hasta ahora, y faltan, de cuántos servidores no se sabe nada todavía. La última vez, faltan es 0.
 */
export type Llega<T> = (l: T, faltan: number) => void;

const deEnsenar = { u: texto, cuentas: numero, fichas: numero, mejora: numero };
const revisar = objeto({
  version: texto, ahora_ms: numero, turno: numero, epoca: numero,
  puerta: objeto({ dir: texto, responsable: texto, pais: texto, desde_ms: numero }),
  ordenadores: objeto({ nuestros: numero, otros: numero }),
  ensenan: objeto({ nuestros: numero, otros: numero, paso: numero, ms: numero }),
  hoy: objeto({ tareas: numero, repasos: numero, fichas: numero, preguntas: numero }),
  contestadores: lista(objeto({ nodo: texto, en_linea: siONo, espera_s: numero }), 300),
  puertas: lista(texto, 300),
  puestos: lista(objeto({ silla: numero, dir: texto, en_linea: siONo, visto_ms: numero, empresa: siONo, desde_ms: numero, caduca_ms: numero, merito: siONo, callado_desde_ms: numero }), 9),
  epocas: lista(objeto({
    epoca: numero, estado: texto, u: texto, cuentas: numero, tareas: numero, comprobado: numero, ms: numero, motivo: texto, datos: texto,
    ensenar: objeto({ ...deEnsenar, aspirante: objeto({ id: texto, ...deEnsenar }) }),
  }), 20),
  control: objeto({ puestos_ajenos: numero, puestos: numero, para_publicar: numero, para_frenar: numero, aviso: texto }),
  incidencias: lista(objeto({ ms: numero, fin_ms: numero, texto }), 50),
});

const estados = recordada(async (url: string): Promise<Leido> => {
  const t0 = performance.now();
  const v: any = await json(`${url}/v1/estado`, plazo(url)).then(revisar, () => undefined);
  return { url, ms: v ? Math.round(performance.now() - t0) : null, v: v ?? null, cuando: Date.now() };
});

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

/**
 * Las de red.json a las que merece la pena preguntar. Si la página la enseña una puerta de otra persona, solo las que ella dice que contestan: son
 * de quien empezó la red, y puede que ya no existan. dice: lo que ha contado esa puerta, si ya se le ha preguntado; null = no contesta.
 */
export async function siguen(d: Directorio, dice?: Leido | null): Promise<string[]> {
  const deRed = d.red.puertas;
  const suya = d.puertas[0];
  if (d.ajena === null || !suya) return deRed;
  const vivas = (dice === undefined ? (estados.sabe(suya) ?? (await pronto(estados.una(suya)))) : dice)?.v?.puertas;
  if (!Array.isArray(vivas)) return deRed; // no contesta, o es de un programa anterior y no lo dice
  const van = vivas.slice(0, 50).map(direccionBuena);
  return deRed.filter((u) => van.includes(u));
}

/**
 * Cómo está la red, según sus servidores: primero el que enseña la página. Si no contesta ninguno, se prueba con los demás que se conozcan.
 * Con llega no hay que esperar al más lento.
 */
export async function leerServidores(d: Directorio, llega?: Llega<Leido[]>): Promise<Leido[]> {
  const van = (hay: Leido[], faltan: string[]) => {
    if (!hay.some((x) => x.v)) return; // puede que aún haya que probar con otros
    // La otra dirección de uno que todavía no ha contestado: no se sabe si está apagado.
    const l = unicos(hay).filter((x) => x.v || !faltan.some((u) => maquina(u) === maquina(x.url)));
    llega?.(l, new Set(faltan.map(maquina)).size);
  };
  const pedidas = new Map<string, Promise<Leido>>();
  const suya = d.ajena !== null ? d.puertas[0] : undefined;
  if (suya) pedidas.set(suya, estados.una(suya));
  const mas = await siguen(d, suya ? ((await pronto(pedidas.get(suya)!)) ?? null) : undefined);
  let l = unicos(await estados.todas([...new Set([...pedidas.keys(), ...mas])], van, pedidas));
  if (!l.some((x) => x.v)) {
    const otras = d.puertas.filter((u) => !l.some((x) => x.url === u));
    // Dentro del programa, por la que está usando él.
    const usa = local && direccionBuena((await verLocal<EstadoLocal>("estado").catch(() => null))?.red?.puerta);
    l = unicos([...l, ...(await estados.todas([...new Set([...(usa && !d.red.puertas.includes(usa) ? [usa] : []), ...alFinal(otras).slice(0, 5)])], van))]);
  }
  sinRomper(llega)(l, 0);
  return l;
}

/** Una cantidad o un instante. Más allá no hay fechas: quien lo manda no dice nada que se pueda enseñar. */
const num = (x: unknown): number | null => (typeof x === "number" && x >= 0 && x <= 8.64e15 ? x : null);

/** Cada servidor habla una vez, tenga las direcciones que tenga: queda lo primero que dice, o lo que gane a lo que ya había dicho. */
function porServidor<T>(l: Leido[], saca: (v: any) => T | null, gana: (x: T, a: T) => boolean = () => false): T[] {
  const r = new Map<string, T>();
  for (const { url, v } of l) {
    const x = v ? saca(v) : null;
    const s = servidorDe(url);
    if (x !== null && (!r.has(s) || gana(x, r.get(s)!))) r.set(s, x);
  }
  return [...r.values()];
}

/**
 * De lo que dicen varios servidores, lo más alto a lo que llegan al menos dos: cada uno ve una parte, y uno solo no puede hincharlo. Si solo lo dice
 * uno, lo suyo. cuanto: por lo que se ordena, si son varias cifras que tienen que cuadrar entre sí.
 */
export function confirmado<T>(l: Leido[], saca: (v: any) => T | null, cuanto: (x: T) => number): T | null {
  const r = porServidor(l, saca, (x, a) => cuanto(x) > cuanto(a)).sort((a, b) => cuanto(b) - cuanto(a));
  return r[1] ?? r[0] ?? null;
}

/** La cifra honrada de las que dicen los servidores (confirmado), o null si no la dice ninguno. */
export const cifra = (l: Leido[], saca: (v: any) => unknown): number | null => confirmado(l, (v) => num(saca(v)), (x) => x);

const DE_MENOS_A_MAS = ["abierta", "espera", "sin_informe", "ventana", "pagada"];

/** Lo que dicen más. Si empatan, lo que antes salga al ordenar con menos: no se presume de más. */
function masDicho<T>(l: T[], clave: (x: T) => unknown, menos: (a: T, b: T) => number): T[] {
  const grupos = new Map<unknown, T[]>();
  for (const x of l) grupos.set(clave(x), [...(grupos.get(clave(x)) ?? []), x]);
  return [...grupos.values()].sort((a, b) => b.length - a.length || menos(a[0]!, b[0]!))[0]!;
}

/** Las semanas, de la última a la primera. De cada una, lo que digan más servidores. La que solo cuenta uno, habiendo más, no sale: podría inventarla. */
export function semanasDe(l: Leido[]): any[] {
  const dicen = porServidor<any[]>(l, (v) => (Array.isArray(v.epocas) && v.epocas.length ? v.epocas : null));
  const por = new Map<number, any[]>();
  for (const suyas of dicen) {
    const vistas = new Set<number>(); // una vez por servidor
    for (const x of suyas) {
      const n = num(x?.epoca);
      if (n === null || vistas.has(n)) continue;
      vistas.add(n);
      por.set(n, [...(por.get(n) ?? []), x]);
    }
  }
  const rango = (x: any) => (DE_MENOS_A_MAS.indexOf(x.estado) + 1 || Infinity); // un estado que no existe, lo último
  return [...por].filter(([, v]) => v.length >= Math.min(2, dicen.length)).sort(([a], [b]) => b - a).map(([, v]) => {
    const igual = masDicho(masDicho(v, (x) => x.estado, (a, b) => rango(a) - rango(b) || 0),
      (x) => JSON.stringify(x, ["u", "cuentas", "tareas", "ensenar", "mejora", "aspirante", "id"]), (a, b) => (num(a.cuentas) ?? 0) - (num(b.cuentas) ?? 0) || (num(a.tareas) ?? 0) - (num(b.tareas) ?? 0));
    const horas = igual.map((x) => num(x.ms)).filter((x) => x !== null).sort((a, b) => a - b); // cada uno lo vio a su hora: la de en medio
    return { ...igual[0], ms: horas[horas.length >> 1] };
  });
}
