// Las IA de la red según las puertas (GET /v1/ias): la que contesta y las que aspiran a su sitio. Lo cuenta un servidor, así que puede venir cualquier cosa.
// Y el nombre de una que aspira lo escribe cualquiera, gratis: sin estas reglas sería un cartel de anuncios.
import { huellas } from "./contestadores.ts";
import { type Directorio } from "./directorio.ts";
import { textoAjeno } from "./nombres.ts";
import { alFinal, json, plazo, recordada } from "./pedir.ts";
import { type Llega, siguen } from "./puertas.ts";

export interface Pide {
  tarjeta_gb: number;
  memoria_gb: number;
}

export interface Nota {
  semana: number;
  /** A la que contestaba, en milésimas de punto. */
  supera: number;
  /** Sobre lo que sabía ella antes. */
  mejora: number;
  /** Contestó peor que antes. */
  empeora?: true;
}

export interface Ia {
  /** Su nombre de verdad, 64 letras y cifras. Vacío: la de siempre, que no lo lleva. */
  id: string;
  nombre: string;
  contesta: boolean;
  modelo: { nombre: string; creador: string; licencia: string };
  pide: Pide;
  /** Los nombres de lo que practica. */
  practica: string[];
  /** Quién la presentó. Vacío si viene con el programa. */
  cuenta: string;
  ms: number;
  /** dice: solo lo dice su mesa. Esa puerta no guarda los registros con los que se comprueba. */
  ensenan: { cuentas: number; paso: number; dice?: true } | null;
  nota: Nota | null;
  /** Cuánto tiene que superar a la que contesta para ocupar su sitio, en milésimas de punto. */
  minimo: number;
  /** Su último examen, si le faltan examinadores que puedan abrirla: cuántos han contestado, de tres. cerrado: esa semana ya se queda sin nota. */
  examen: { semana: number; hay: number; cerrado: boolean } | null;
}

/** El minimo de siempre, para una puerta anterior que no lo dice. Una prueba de Go mira que sea el del relevo (interno/acciones). */
export const META = 5_000;

const LETRAS = 40;

const num = (x: unknown, tope: number): number | null => (typeof x === "number" && Number.isInteger(x) && x >= 0 && x <= tope ? x : null);
/** «Apache-2.0», «MIT»… Otra cosa no se enseña. */
const licencia = (x: unknown): string => (typeof x === "string" && /^[\w .+()-]{2,40}$/.test(x) ? x : "");
/** Lo que ha escrito quien presenta la IA (nombres.ts). */
const texto = (x: unknown): string => textoAjeno(x, LETRAS);

function una(x: any): Ia | null {
  const pide = { tarjeta_gb: num(x?.pide?.tarjeta_gb, 999), memoria_gb: num(x?.pide?.memoria_gb, 9999) };
  if (typeof x?.id !== "string" || !/^([0-9a-f]{64})?$/.test(x.id) || !pide.tarjeta_gb || !pide.memoria_gb) return null;
  const nombre = texto(x.nombre) || (x.nombre ? x.id.slice(0, 12) : ""); // el que no se puede enseñar se cambia por su código, el de las órdenes
  if (!nombre) return null;
  const [semana, supera, mejora] = [num(x.nota?.semana, 1e6), num(x.nota?.supera, 100_000), num(x.nota?.mejora, 100_000)];
  const [cuentas, paso] = [num(x.ensenan?.cuentas, 1e6), num(x.ensenan?.paso, 1e7)];
  const [faltan, hay] = [num(x.examen?.semana, 1e6), num(x.examen?.hay, 2)];
  return {
    id: x.id, nombre, contesta: x.contesta === true, pide: pide as Pide,
    modelo: { nombre: texto(x.modelo?.nombre), creador: texto(x.modelo?.creador), licencia: licencia(x.modelo?.licencia) },
    practica: Object.keys(x.practica && typeof x.practica === "object" ? x.practica : {}).filter((k) => /^[a-z0-9_]{1,40}$/.test(k)).slice(0, 60),
    cuenta: typeof x.cuenta === "string" && /^0x[0-9a-f]{40}$/i.test(x.cuenta) ? x.cuenta : "", ms: num(x.ms, 8.64e15) ?? 0,
    ensenan: cuentas !== null && paso !== null ? { cuentas, paso, ...(x.ensenan.dice_su_mesa === true ? { dice: true as const } : {}) } : null,
    nota: semana !== null && supera !== null && mejora !== null ? { semana, supera, mejora, ...(x.nota.empeora === true ? { empeora: true as const } : {}) } : null,
    examen: faltan !== null && hay !== null ? { semana: faltan, hay, cerrado: x.examen.cerrado === true } : null,
    minimo: num(x.minimo, 100_000) || META,
  };
}

/** Lo que dice una puerta. null: no lo cuenta. */
export function leerIas(v: any): Ia[] | null {
  return Array.isArray(v?.ias) ? v.ias.slice(0, 300).map(una).filter((x: Ia | null): x is Ia => x !== null) : null;
}

/** Cómo es: lo que dice su fichero. Lo que cambia de un día para otro no va aquí. */
const ficha = (x: Ia) => JSON.stringify([x.nombre, x.modelo, x.pide, x.cuenta]);

/** La primera de las que más se repiten, según clave. */
function comun(v: Ia[], clave: (x: Ia) => unknown = ficha): Ia {
  const veces = new Map<unknown, number>();
  for (const x of v) veces.set(clave(x), (veces.get(clave(x)) ?? 0) + 1);
  return v.find((x) => veces.get(clave(x)) === Math.max(...veces.values()))!;
}

/**
 * Lo que dicen varias, junto. Contesta la que diga la mayoría, y de cada una se dice lo que digan más. De una nota en la que no están de acuerdo, la
 * que dicen más o, si empatan, la más baja: no se presume de más.
 */
export function juntar(l: Ia[][]): Ia[] {
  const todas = new Map<string, Ia[]>();
  for (const x of l.flat()) todas.set(x.id, [...(todas.get(x.id) ?? []), x]);
  const votos = (x: Ia[]) => x.filter((y) => y.contesta).length;
  const contesta = Math.max(0, ...[...todas.values()].map(votos));
  let dicha = false; // solo una
  const r = [...todas.values()].map((v): Ia => {
    const notas = new Map<string, { n: Nota; veces: number }>();
    for (const { nota } of v) if (nota) notas.set(JSON.stringify(nota), { n: nota, veces: (notas.get(JSON.stringify(nota))?.veces ?? 0) + 1 });
    const nota = [...notas.values()].sort((a, b) => b.n.semana - a.n.semana || b.veces - a.veces || a.n.supera - b.n.supera)[0]?.n ?? null;
    const ensenan = v.map((x) => x.ensenan).filter((x) => x !== null).sort((a, b) => Number(a.dice ?? false) - Number(b.dice ?? false) || b.paso - a.paso)[0] ?? null; // antes la que lo ha comprobado
    const examen = v.map((x) => x.examen).filter((x) => x !== null && x.semana > (nota?.semana ?? -1)).sort((a, b) => b!.semana - a!.semana || b!.hay - a!.hay)[0] ?? null; // si alguna sabe ya la nota, no faltó nadie
    const es = !dicha && contesta > 0 && votos(v) === contesta;
    dicha ||= es;
    return { ...comun(v), contesta: es, nota, examen, ensenan, minimo: comun([...v].sort((a, b) => Number(b.minimo === META) - Number(a.minimo === META)), (x) => x.minimo).minimo }; // si empatan, el de siempre
  });
  // Dos que se leen igual: la que ha presentado alguien lleva además su código. A la que viene con el programa no se le cambia el nombre.
  const llevan = new Map<string, number>();
  for (const x of r) for (const k of new Set(huellas(x.nombre))) llevan.set(k, (llevan.get(k) ?? 0) + 1);
  for (const x of r) if (x.cuenta && huellas(x.nombre).some((k) => llevan.get(k)! > 1)) x.nombre = `${[...x.nombre].slice(0, LETRAS - 9).join("").trim()} (${x.id.slice(0, 6)})`;
  const peso = (x: Ia) => (x.contesta ? 2 : x.ensenan ? 1 : 0);
  return r.sort((a, b) => peso(b) - peso(a) || (b.nota?.supera ?? -1) - (a.nota?.supera ?? -1) || a.nombre.localeCompare(b.nombre));
}

const dichas = recordada((url: string): Promise<Ia[] | null> => json(`${url}/v1/ias`, plazo(url)).then((v) => leerIas(v) ?? [], () => null)); // null solo si no contesta: sin ninguna también es una respuesta

/**
 * null: no contesta ninguna que lo cuente. Con llega no hay que esperar a la más lenta: avisa cada vez que una lo cuenta. Como en «Estado», a las que
 * empezaron la red y ya no siguen solo se les pregunta si no lo cuenta ninguna otra.
 */
export async function lasIas(d: Directorio, llega?: Llega<Ia[]>): Promise<Ia[] | null> {
  const primeras = [...new Set([...(d.ajena !== null && d.puertas[0] ? [d.puertas[0]] : []), ...(await siguen(d))])];
  const junto = (l: (Ia[] | null)[]) => {
    const dicen = l.filter((x): x is Ia[] => x !== null && x.length > 0);
    return dicen.length ? juntar(dicen) : null;
  };
  const de = (urls: string[]) => dichas.todas(alFinal(urls).slice(0, 6), (hay, faltan) => {
    const l = junto(hay);
    if (l) llega?.(l, faltan.length);
  });
  const hay = await de(primeras);
  return junto(hay.some((x) => x !== null) ? hay : await de(d.puertas.filter((u) => !primeras.includes(u))));
}
