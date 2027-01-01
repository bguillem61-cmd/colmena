// Las IA de la red según las puertas (GET /v1/ias): la que contesta y las que aspiran a su sitio. Lo cuenta un servidor, así que puede venir cualquier cosa.
import { type Directorio } from "./directorio.ts";
import { json } from "./pedir.ts";
import { siguen } from "./puertas.ts";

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
  /** Su último examen, si le faltan examinadores que puedan abrirla: cuántos han contestado, de tres. cerrado: esa semana ya se queda sin nota. */
  examen: { semana: number; hay: number; cerrado: boolean } | null;
}

const num = (x: unknown, tope: number): number | null => (typeof x === "number" && Number.isInteger(x) && x >= 0 && x <= tope ? x : null);
/** En una línea y sin nada raro: lo escribe quien presenta la IA. */
const texto = (x: unknown, largo: number): string => (typeof x === "string" ? x.replace(/[\p{C}\s]+/gu, " ").trim().slice(0, largo) : "");

function una(x: any): Ia | null {
  const pide = { tarjeta_gb: num(x?.pide?.tarjeta_gb, 999), memoria_gb: num(x?.pide?.memoria_gb, 9999) };
  const nombre = texto(x?.nombre, 80);
  if (typeof x?.id !== "string" || !/^([0-9a-f]{64})?$/.test(x.id) || !nombre || !pide.tarjeta_gb || !pide.memoria_gb) return null;
  const [semana, supera, mejora] = [num(x.nota?.semana, 1e6), num(x.nota?.supera, 100_000), num(x.nota?.mejora, 100_000)];
  const [cuentas, paso] = [num(x.ensenan?.cuentas, 1e6), num(x.ensenan?.paso, 1e7)];
  const [faltan, hay] = [num(x.examen?.semana, 1e6), num(x.examen?.hay, 2)];
  return {
    id: x.id, nombre, contesta: x.contesta === true, pide: pide as Pide,
    modelo: { nombre: texto(x.modelo?.nombre, 80), creador: texto(x.modelo?.creador, 80), licencia: texto(x.modelo?.licencia, 40) },
    practica: Object.keys(x.practica && typeof x.practica === "object" ? x.practica : {}).filter((k) => /^[a-z0-9_]{1,40}$/.test(k)).slice(0, 60),
    cuenta: /^0x[0-9a-f]{40}$/i.test(x.cuenta) ? x.cuenta : "", ms: num(x.ms, 8.64e15) ?? 0,
    ensenan: cuentas !== null && paso !== null ? { cuentas, paso, ...(x.ensenan.dice_su_mesa === true ? { dice: true as const } : {}) } : null,
    nota: semana !== null && supera !== null && mejora !== null ? { semana, supera, mejora } : null,
    examen: faltan !== null && hay !== null ? { semana: faltan, hay, cerrado: x.examen.cerrado === true } : null,
  };
}

/** Lo que dice una puerta. null: no lo cuenta. */
export function leerIas(v: any): Ia[] | null {
  return Array.isArray(v?.ias) ? v.ias.slice(0, 300).map(una).filter((x: Ia | null): x is Ia => x !== null) : null;
}

/** Lo que dicen varias, junto. Contesta la que diga la mayoría; y de una nota en la que no están de acuerdo, la que dicen más o, si empatan, la más baja: no se presume de más. */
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
    return { ...v[0]!, contesta: es, nota, examen, ensenan };
  });
  const peso = (x: Ia) => (x.contesta ? 2 : x.ensenan ? 1 : 0);
  return r.sort((a, b) => peso(b) - peso(a) || (b.nota?.supera ?? -1) - (a.nota?.supera ?? -1) || a.nombre.localeCompare(b.nombre));
}

/** null: no contesta ninguna que lo cuente. */
export async function lasIas(d: Directorio): Promise<Ia[] | null> {
  const urls = [...new Set([...(d.ajena !== null && d.puertas[0] ? [d.puertas[0]] : []), ...(await siguen(d)), ...d.puertas])].slice(0, 6);
  const l = (await Promise.all(urls.map((u) => json(`${u}/v1/ias`, 7000).then(leerIas, () => null)))).filter((x): x is Ia[] => x !== null && x.length > 0);
  return l.length ? juntar(l) : null;
}
