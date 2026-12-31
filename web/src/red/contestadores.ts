// Quién contesta a personas y por dónde se llega a él. Lo hace cualquiera que se anuncie con su firma, esté o no en red.json
// (spec/PROTOCOLO.md, sección 6). Dentro del programa lo mira el programa; en internet se comprueba aquí: una puerta puede callarse a
// un equipo, pero no inventarlo ni cambiarle la clave. Son las mismas reglas que interno/contestadores en Go.
import { secp256k1 } from "@noble/curves/secp256k1.js";
import { keccak_256 } from "@noble/hashes/sha3.js";
import { guardar, leer } from "../guardar.ts";
import { type EstadoLocal, local, pedirLocal, verLocal } from "../local.ts";
import { aHex, aTexto, deB64, deTexto, sha256Hex } from "./bytes.ts";
import { CONFUNDIBLES } from "./confundibles.ts";
import { base, type Directorio } from "./directorio.ts";
import { json, jsonLargo } from "./pedir.ts";
import { siguen } from "./puertas.ts";
import { type Contestador, type Entrada, puertaBuena, type Red, servidorDe, variadas } from "./tipos.ts";

export interface Equipo extends Contestador {
  /** Por dónde buscarlo: lo dice él con su firma. */
  puertas: string[];
  /** De todas las de la red, las que dice que lleva él. */
  suyas: string[];
  /** Por dónde entrar, si lo ha elegido el programa. */
  entradas?: string[];
  enLinea: boolean;
}

export interface Responsable {
  /** El nombre, si viene en red.json; si no, la dirección que lo identifica y su país. */
  id: string;
  nombre: string;
  contacto: string;
  pais: string;
  deRed: boolean;
  /** Desde cuándo lo conocen más de la mitad de los servidores que han contestado (ms). 0 = no se sabe. */
  desde: number;
  enLinea: boolean;
  /** Hay otro con un nombre que se confunde con el suyo, y no se sabe cuál es el bueno. */
  parecido: boolean;
  /** El principio y el final de su dirección: lo único suyo que no se puede copiar. */
  codigo: string;
  equipos: Equipo[];
}

/** A quién ha aceptado la persona, con las palabras que aceptó: si cambian, se le vuelve a preguntar. */
export type Elegido = Pick<Responsable, "id" | "nombre" | "contacto" | "pais">;

export interface Lista {
  hay: Responsable[];
  elegido: Elegido | null;
}

const VALE = 24 * 3600_000;
const ADELANTO = 2 * 60_000;
const MAX_ANUNCIO = 2048;
const MAX_ANUNCIOS = 300; // los que se comprueban de una vez: cada uno cuesta un par de milésimas
const MAX_POR_PUERTA = 600; // una honrada no guarda más de 512, y los de red.json
/** Cuántos se enseñan de una vez, además de los que trae la página. */
export const CABEN = 30;
const A_LA_VEZ = 8; // puertas a las que se pregunta
const POR_SERVIDOR = 3; // puertas que se recuerdan de un mismo servidor

/** Qué dirección firmó un texto (personal_sign), o null si la firma no vale. */
export function quienFirmo(texto: string, firma: string): string | null {
  if (!/^0x[0-9a-fA-F]{130}$/.test(firma)) return null;
  const b = Uint8Array.from(firma.slice(2).match(/../g)!, (x) => parseInt(x, 16));
  const v = b[64]!;
  if (v !== 27 && v !== 28) return null;
  const m = deTexto(texto);
  const antes = deTexto(`\x19Ethereum Signed Message:\n${m.length}`);
  const todo = new Uint8Array(antes.length + m.length);
  todo.set(antes);
  todo.set(m, antes.length);
  try {
    const s = secp256k1.Signature.fromBytes(b.slice(0, 64), "compact");
    if (s.hasHighS()) return null;
    const p = s.addRecoveryBit(v - 27).recoverPublicKey(keccak_256(todo)).toBytes(false);
    return `0x${aHex(keccak_256(p.slice(1)).slice(12))}`;
  } catch {
    return null;
  }
}

export interface Anuncio extends Contestador {
  /** La cuenta que lo avala o, si no dice ninguna, el propio equipo. */
  quien: string;
  puertas: string[];
  suyas: string[];
  ms: number;
}

const alfabetos = [/\p{Script=Latin}/u, /\p{Script=Cyrillic}/u, /\p{Script=Greek}/u];

/** Ocupan sitio en el texto pero no en la pantalla, o son un hueco que no es un espacio. */
const NO_SE_VE = /[\p{C}\p{Zl}\p{Zp}\p{Default_Ignorable_Code_Point}\u2800]/u;

function limpio(v: unknown, max: number): v is string {
  if (typeof v !== "string") return false;
  const n = [...v].length;
  return n >= 2 && n <= max && !NO_SE_VE.test(v) && v === v.trim().replace(/\s+/g, " ") && v === v.normalize("NFC") && alfabetos.filter((a) => a.test(v)).length < 2;
}

/** Comprueba un anuncio. Devuelve null si no lo firma el equipo del que habla, es de otra red, ha caducado o no dice bien quién responde. */
export async function leerAnuncio(sobre: any, red: Red, ahora = Date.now()): Promise<Anuncio | null> {
  try {
    if (sobre?.t !== "contestador" || typeof sobre.c !== "string" || typeof sobre.f !== "string" || sobre.c.length > MAX_ANUNCIO) return null;
    const b = deB64(sobre.c);
    const c = JSON.parse(aTexto(b));
    const nodo = quienFirmo(`rv1/contestador\n${await sha256Hex(b)}`, sobre.f);
    if (c.v !== 1 || nodo === null || c.nodo !== nodo || !red.contratos.liquidador || c.red !== red.contratos.liquidador) return null;
    if (!Number.isSafeInteger(c.ms) || c.ms > ahora + ADELANTO || ahora - c.ms >= VALE) return null;
    if (!limpio(c.responsable, 80) || !limpio(c.contacto, 160) || !/^[A-Z]{2}$/.test(c.pais) || deB64(c.clave_x).length !== 32) return null;
    if ((c.cuenta || c.firma_cuenta) && quienFirmo(`rv1/cuenta\n${nodo}`, String(c.firma_cuenta)) !== c.cuenta) return null;
    const buenas = (l: unknown, max: number) => (Array.isArray(l) ? l.slice(0, max).map(puertaBuena).filter((x: string | null): x is string => x !== null) : []);
    return { nodo, clave_x: c.clave_x, responsable: c.responsable, contacto: c.contacto, pais: c.pais, quien: c.cuenta || nodo, puertas: buenas(c.puertas, 12), suyas: buenas(c.suyas, 3), ms: c.ms, sobre };
  } catch {
    return null;
  }
}

/** De una letra que imita a otras más corrientes, a cuáles (interno/contestadores/confundibles.txt). */
const parece = new Map(CONFUNDIBLES.trim().split("\n").flatMap((l) => {
  const [d, ...x] = l.split(" ");
  return x.map((h) => [String.fromCodePoint(parseInt(h, 16)), d!] as const);
}));
const JUNTAS: Record<string, string> = { i: "l", w: "vv", m: "rn", 0: "o", 1: "l" };
const una = (s: string) => [...s.normalize("NFKD")].map((c) => parece.get(c) ?? (/[\p{L}\p{Nd}]/u.test(c) ? c.toLowerCase() : "")).join("").replace(/[iwm01]/g, (c) => JUNTAS[c]!);

/**
 * Lo que se lee en un nombre, sin mayúsculas, acentos ni signos y con cada letra cambiada por la corriente a la que se parece. Dos que comparten
 * alguna se confunden al leerlos. Son dos porque una mayúscula puede parecerse a una letra y su minúscula a otra.
 */
export const huellas = (nombre: string): [string, string] => [una(nombre.toLowerCase()), una(nombre)];

/** Lo que dice una puerta de un equipo, además del anuncio. */
interface Visto {
  /** Por servidor. */
  desde: Map<string, number>;
  en: Set<string>;
  /** El primer servidor que lo enseñó. */
  de: string;
}

/** Lo que enseñan las puertas, por turnos entre ellas: aunque una enseñe miles de falsos, se mira lo de las demás. De cada una, antes a quien ya eligió la persona. */
function porTurnos(dicen: { puerta: string; v: any }[], elegido: string): { puerta: string; x: any }[] {
  const es = (x: any) => {
    try {
      return elegido !== "" && aTexto(deB64(x.sobre.c)).includes(elegido);
    } catch {
      return false;
    }
  };
  const filas = dicen.map(({ puerta, v }) => {
    const l: any[] = Array.isArray(v?.contestadores) ? v.contestadores.slice(0, MAX_POR_PUERTA) : [];
    const suyos = new Set(l.filter(es));
    return [...suyos, ...l.filter((x) => !suyos.has(x))].map((x) => ({ puerta, x }));
  });
  const r = [];
  for (let i = 0; i < MAX_POR_PUERTA; i++) for (const f of filas) if (f[i]) r.push(f[i]!);
  return r;
}

/** Junta lo que dicen varias puertas. Está aparte para poder probarlo sin red. elegido: el id de quien eligió la persona. */
export async function juntar(red: Red, dicen: { puerta: string; v: any }[], ahora = Date.now(), elegido = ""): Promise<Responsable[]> {
  const anuncios = new Map<string, Anuncio>();
  const vistos = new Map<string, Visto>();
  const mirados = new Map<string, Anuncio | null>();
  for (const { puerta, x } of porTurnos(dicen, elegido.startsWith("0x") ? elegido.slice(0, 42) : "")) {
    let nodo = typeof x?.nodo === "string" ? x.nodo.toLowerCase() : "";
    if (x?.sobre) {
      const clave = `${x.sobre.c}|${x.sobre.f}`;
      if (!mirados.has(clave)) {
        if (mirados.size >= MAX_ANUNCIOS) continue;
        mirados.set(clave, await leerAnuncio(x.sobre, red, ahora));
      }
      const a = mirados.get(clave);
      if (!a) continue;
      nodo = a.nodo;
      if ((anuncios.get(nodo)?.ms ?? 0) < a.ms) anuncios.set(nodo, a);
    }
    const w = vistos.get(nodo) ?? { desde: new Map<string, number>(), en: new Set<string>(), de: servidorDe(puerta) };
    if (x?.desde_ms > 0 && x.desde_ms <= ahora) w.desde.set(servidorDe(puerta), Number(x.desde_ms));
    if (x?.en_linea === true) w.en.add(puerta);
    vistos.set(nodo, w);
  }
  const por = new Map<string, Responsable & { quien: string }>();
  // Desde cuándo lo conocen, como poco, más de la mitad de los servidores que han contestado, y nunca menos de dos: lo dicen sin firmarlo.
  const mayoria = Math.max(new Set(dicen.map((x) => servidorDe(x.puerta))).size >> 1, 1);
  const sumar = (r: Pick<Responsable, "id" | "nombre" | "contacto" | "pais" | "deRed"> & { quien: string }, c: Contestador, puertas: string[]) => {
    const w = vistos.get(c.nodo.toLowerCase());
    const x = por.get(r.id) ?? { ...r, desde: 0, enLinea: false, parecido: false, codigo: r.quien && `${r.quien.slice(0, 12)}…${r.quien.slice(32)}`, equipos: [] };
    const d = [...(w?.desde.values() ?? [])].sort((a, b) => a - b)[mayoria] ?? 0;
    if (d && (!x.desde || d < x.desde)) x.desde = d;
    x.enLinea ||= !!w?.en.size;
    const a = anuncios.get(c.nodo.toLowerCase());
    x.equipos.push({ ...c, nodo: c.nodo.toLowerCase(), suyas: a?.suyas ?? [], sobre: a?.sobre, puertas: puertas.length ? puertas : [...new Set([...(w?.en ?? []), ...(r.deRed ? red.puertas : [])])], enLinea: !!w?.en.size });
    por.set(r.id, x);
  };
  const fijos = new Set(red.contestadores.map((c) => c.nodo.toLowerCase()));
  for (const c of red.contestadores) sumar({ id: c.responsable, nombre: c.responsable, contacto: c.contacto, pais: c.pais, deRed: true, quien: "" }, c, anuncios.get(c.nodo.toLowerCase())?.puertas ?? []);
  for (const a of [...anuncios.values()].filter((x) => !fijos.has(x.nodo)).sort((x, y) => y.ms - x.ms)) {
    const id = `${a.quien}-${a.pais}`;
    const ya = por.get(id);
    if (ya && (ya.nombre !== a.responsable || ya.contacto !== a.contacto)) continue; // se presenta de dos maneras: solo cuenta la última
    sumar({ id, nombre: a.responsable, contacto: a.contacto, pais: a.pais, deRed: false, quien: a.quien }, a, a.puertas);
  }
  const l = [...por.values()];
  const antes = (a: Responsable, b: Responsable) => (a.desde || Infinity) - (b.desde || Infinity) || 0;
  // Si dos nombres se confunden se marcan los dos: desde aquí no se sabe cuál es el bueno. Menos el que trae la página y el que ya eligió la persona.
  const llevan = new Map<string, Set<string>>();
  for (const x of l) for (const h of huellas(x.nombre)) llevan.set(h, (llevan.get(h) ?? new Set()).add(x.quien));
  for (const x of l) x.parecido = !x.deRed && x.id !== elegido && huellas(x.nombre).some((h) => llevan.get(h)!.size > 1);
  l.sort((a, b) => Number(b.deRed) - Number(a.deRed) || Number(b.enLinea) - Number(a.enLinea) || antes(a, b));
  // Si no caben todos los conectados, salen por turnos de los servidores que los enseñan: uno solo no llena lo primero que se ve.
  const conectados = l.filter((x) => !x.deRed && x.enLinea);
  if (conectados.length > CABEN) {
    const van = new Map<string, number>();
    const vez = new Map(conectados.map((x) => {
      const de = vistos.get(x.equipos[0]!.nodo)?.de ?? "";
      van.set(de, (van.get(de) ?? 0) + 1);
      return [x.id, van.get(de)!];
    }));
    l.sort((a, b) => Number(b.deRed) - Number(a.deRed) || Number(b.enLinea) - Number(a.enLinea) || (vez.get(a.id) ?? 0) - (vez.get(b.id) ?? 0));
  }
  for (const x of l) x.equipos.sort((a, b) => Number(b.enLinea) - Number(a.enLinea));
  return l.map(({ quien: _, ...x }) => x);
}

let ultima: { p: Promise<Responsable[]>; ms: number } | null = null;

/** Lo que dicen las puertas. Lo leído vale un minuto. */
function deLasPuertas(d: Directorio, forzar: boolean): Promise<Responsable[]> {
  if (!ultima || forzar || Date.now() - ultima.ms > 60_000) {
    const p = buscar(d);
    ultima = { p, ms: Date.now() };
    void p.then((l) => l.some((r) => r.enLinea) || (ultima = null)); // si no contestaba nadie, la próxima vez se vuelve a mirar
  }
  return ultima.p;
}

/** Si dentro del programa lo sabe él. Uno anterior no, y entonces se mira desde aquí como en internet. */
const elPrograma = async () => local !== null && (await verLocal<EstadoLocal>("estado").catch(() => null))?.funciones?.includes("responsables") === true;

/**
 * Quién contesta ahora y a quién ha elegido la persona. Lo segundo se mira siempre: puede haberlo cambiado en otra pestaña o, dentro del
 * programa, en la consola, y manda lo último que dijo.
 */
export async function quienes(d: Directorio, forzar = false): Promise<Lista> {
  if (await elPrograma()) {
    const v: any = await json("/local/responsables", 15_000, { headers: { "X-Token": local!.token } }).catch(() => null);
    if (v) return delPrograma(v);
  }
  const l = { hay: await deLasPuertas(d, forzar), elegido: leer<Elegido>("responsable") };
  if (l.elegido && !aQuien(l) && Date.now() - (ultima?.ms ?? 0) > 3000) l.hay = await deLasPuertas(d, true); // quizá es de los que han llegado después
  return l;
}

async function buscar(d: Directorio): Promise<Responsable[]> {
  // No solo a las que trae la página: si todas se callaran a alguien, basta con que otra lo enseñe.
  const suyas = await siguen(d); // sin las que ya no existen, según la puerta que enseña la página
  const otras = d.puertas.filter((p) => !d.red.puertas.includes(p)).slice(0, 3);
  const dicen = await Promise.all([...suyas.slice(0, A_LA_VEZ - otras.length), ...otras].map((puerta) =>
    jsonLargo(`${puerta}/v1/contestadores`, 4000, 12_000).then((v) => ({ puerta, v }), () => json(`${puerta}/v1/estado`, 2500).then((v) => ({ puerta, v }), () => null))));
  const bien = dicen.filter((x) => x !== null);
  const hay = await juntar(d.red, bien, Date.now(), leer<Elegido>("responsable")?.id);
  // Por si otro día no contesta ninguna de las que vienen en la página.
  const buenas = (l: unknown[]) => variadas([...new Set(l.map(puertaBuena).filter((x): x is string => x !== null))]);
  const dichas = bien.flatMap((x) => (Array.isArray(x.v?.puertas) ? x.v.puertas.slice(0, 300) : []));
  const deEquipos = hay.flatMap((r) => r.equipos.flatMap((e) => e.puertas));
  const otrasMas = buenas([...dichas, ...deEquipos]);
  const van = new Map<string, number>();
  const pocas = [...new Set([...buenas(bien.map((x) => x.puerta)), ...otrasMas])].filter((u) => {
    const s = servidorDe(u);
    van.set(s, (van.get(s) ?? 0) + 1);
    return van.get(s)! <= POR_SERVIDOR;
  });
  if (pocas.length) guardar("puertas", pocas.slice(0, 40));
  const deOtros = new Set([...buenas(dichas), ...bien.map((x) => x.puerta), ...d.red.puertas]);
  guardar("soloDeEquipos", deEquipos.filter((u) => !deOtros.has(u)).slice(0, 100)); // no se entra por ellas: podrían ser todas de quien contesta (porDonde)
  return hay;
}

function delPrograma(v: any): Lista {
  const hay = (Array.isArray(v.responsables) ? v.responsables : []).map((r: any): Responsable => ({
    id: String(r.id), nombre: String(r.nombre), contacto: String(r.contacto), pais: String(r.pais), deRed: r.de_red === true, desde: Number(r.desde_ms) || 0,
    enLinea: r.en_linea === true, parecido: r.parecido === true, codigo: String(r.codigo ?? ""),
    equipos: (Array.isArray(r.equipos) ? r.equipos : []).map((e: any): Equipo => ({
      nodo: String(e.nodo), clave_x: String(e.clave_x), responsable: String(r.nombre), contacto: String(r.contacto), pais: String(r.pais), puertas: (e.puertas ?? []).map(String), enLinea: r.en_linea === true,
      suyas: (e.suyas ?? []).map(String), sobre: e.sobre, entradas: Array.isArray(e.entradas) ? e.entradas.map(String) : undefined,
    })),
  }));
  return { hay, elegido: v.elegido ?? null };
}

/** A quién se le pregunta: el que eligió la persona o, si no ha elegido, el primero que trae la red. null = tiene que elegir. */
export function aQuien(l: Lista): Responsable | null {
  const e = l.elegido;
  if (!e) return l.hay.find((r) => r.deRed) ?? null;
  return l.hay.find((r) => r.id === e.id && r.nombre === e.nombre && r.contacto === e.contacto) ?? null;
}

/** Guarda a quién acepta la persona que lea sus preguntas. */
export async function elegir(r: Responsable): Promise<void> {
  const e: Elegido = { id: r.id, nombre: r.nombre, contacto: r.contacto, pais: r.pais };
  if (await elPrograma()) await pedirLocal("responsable", { id: r.id }).catch(() => null);
  guardar("responsable", e);
}

/**
 * Por dónde se le manda una pregunta a un equipo. Lo elige quien pregunta, no quien contesta: si él no espera en esa puerta, ella se la lleva cerrada a una en la que sí. Por una suya sabría, además de qué se
 * pregunta, desde dónde. Son las mismas reglas que ParaEntrar en Go (interno/contestadores):
 *   - Primero la que enseña esta página, que ya sabe desde dónde se entra. Después, la que sirvió la última vez: con una distinta cada vez, tarde o temprano tocaría una que él lleve sin decirlo.
 *   - No cuenta en cuáles dice él que espera. Si se evitaran, le bastaría con decirlas todas menos la suya para que todo el mundo entrara por ella.
 */
export function porDonde(e: Equipo, d: Pick<Directorio, "puertas">, pagina = base()): Entrada {
  if (e.entradas) return { ajenas: e.entradas, suyas: e.suyas };
  const lleva = new Set(e.suyas.map(servidorDe));
  const suya = (u: string) => lleva.has(servidorDe(u));
  const nombradas = new Set([leer<unknown>("soloDeEquipos")].flatMap((l) => (Array.isArray(l) ? l : [])));
  const ultima = leer<string>("entrada");
  const antes = (u: string) => (u === pagina ? 0 : u === ultima ? 1 : 2);
  const ajenas = d.puertas.filter((u) => !suya(u) && !nombradas.has(u)).sort((a, b) => antes(a) - antes(b));
  return { ajenas: ajenas.slice(0, 12), suyas: [...new Set([...d.puertas.filter(suya), ...e.suyas, ...e.puertas])].filter((u) => !ajenas.includes(u)).slice(0, 12) };
}

/** Recuerda por qué puerta ha llegado una respuesta. */
export const sirvio = (puerta: string): void => guardar("entrada", puerta);
