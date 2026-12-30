// Idioma de la página y formatos de números y fechas.
import { guardar, leer } from "./guardar.ts";
import { en } from "./textos/en.ts";
import { es, type Textos } from "./textos/es.ts";

export type Idioma = "es" | "en";

const todos: Record<Idioma, Textos> = { es, en };

export let idioma: Idioma = leer<string>("idioma") === "en" ? "en" : "es";
export let t: Textos = todos[idioma];

export function ponIdioma(i: Idioma): void {
  idioma = i;
  t = todos[i];
  guardar("idioma", i);
}

export const numero = (n: number, dec = 0) =>
  n.toLocaleString(t.local, { maximumFractionDigits: dec, useGrouping: true });

/** La frase de un código que llega de fuera. Uno que no está en la lista no enseña nada, tampoco su texto. */
export const fraseDe = (frases: Record<string, string>, codigo: unknown): string =>
  typeof codigo === "string" && Object.prototype.hasOwnProperty.call(frases, codigo) ? frases[codigo]! : "";

/** Un texto que viene en los dos idiomas, {es, en}. Si falta el de la página, el español. */
export const deIdioma = (x: any): string => (typeof x === "string" ? x : String(x?.[idioma] ?? x?.es ?? ""));

/** Fecha corta con año: «29 de diciembre de 2026». */
export const fecha = (ms: number) => new Date(ms).toLocaleDateString(t.local, { day: "numeric", month: "long", year: "numeric" });

export const hora = (ms: number) => new Date(ms).toLocaleTimeString(t.local, { hour: "2-digit", minute: "2-digit" });

export const fechaHora = (ms: number) =>
  new Date(ms).toLocaleString(t.local, { day: "numeric", month: "long", hour: "2-digit", minute: "2-digit" });

/** Un plazo cercano se dice con su hora; uno lejano, con su año. */
export const fechaPlazo = (ms: number) => (Math.abs(ms - Date.now()) > 45 * 86_400_000 ? fecha(ms) : fechaHora(ms));

export const fechaIso = (f: string) => {
  const ms = Date.parse(f.length === 10 ? `${f}T12:00:00Z` : f);
  return Number.isFinite(ms) ? fecha(ms) : f;
};

export function duracion(seg: number): string {
  if (seg < 90) return t.mio.segundos(Math.max(0, Math.round(seg)));
  const m = Math.round(seg / 60);
  if (m < 90) return t.mio.minutos(m);
  return m < 48 * 60 ? t.mio.horas(Math.floor(m / 60), m % 60) : t.mio.dias(Math.round(m / 1440));
}

export const tamano = (b: number) =>
  b >= 1e9 ? `${numero(b / 1e9, 1)} ${t.unidades.gb}` : `${numero(b / 1e6)} ${t.unidades.mb}`;

/** Cantidad de monedas (18 decimales) con dos decimales como mucho, sin perder precisión. */
export function monedas(v: bigint | string): string {
  const n = typeof v === "bigint" ? v : BigInt(v);
  const cien = n / 10n ** 16n;
  if (n > 0n && cien === 0n) return `<${(0.01).toLocaleString(t.local)}`;
  const entero = (cien / 100n).toLocaleString(t.local);
  const resto = Number(cien % 100n);
  return resto ? entero + (resto / 100).toLocaleString(t.local, { maximumFractionDigits: 2 }).slice(1) : entero;
}

export const pais = (codigo: string) => t.paises[codigo.toUpperCase()] ?? codigo;
