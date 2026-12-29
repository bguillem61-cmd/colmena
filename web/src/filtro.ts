// Busca datos personales antes de enviar una pregunta. Se ejecuta aquí, en este dispositivo: el
// texto no sale para revisarlo. Comprueba las cifras de control para no avisar por cualquier número.
// No lo detecta todo y la página lo dice.
//
// Sin «lookbehind»: los navegadores de hace pocos años no lo entienden y no cargaría la página.

export type TipoDato = "dni" | "iban" | "tarjeta" | "seguridad_social" | "correo" | "telefono" | "contrasena";

export interface Hallazgo {
  tipo: TipoDato;
  inicio: number;
  fin: number;
  texto: string;
}

const LETRAS_DNI = "TRWAGMYFPDXBNJZSQVHLCKE";

const soloCifras = (s: string) => s.replace(/\D/g, "");

export function esDni(s: string): boolean {
  const m = /^([XYZ]?)(\d{7,8})([A-Z])$/.exec(s.toUpperCase().replace(/[^0-9A-Z]/g, ""));
  if (!m) return false;
  const [, nie, cifras, letra] = m as unknown as [string, string, string, string];
  if (nie ? cifras.length !== 7 : cifras.length !== 8) return false;
  const n = Number((nie ? "XYZ".indexOf(nie) : "") + cifras);
  return LETRAS_DNI[n % 23] === letra;
}

export function esTarjeta(s: string): boolean {
  const c = soloCifras(s);
  if (c.length < 13 || c.length > 19 || !/^[2-6]/.test(c) || /^(\d)\1+$/.test(c)) return false;
  let suma = 0;
  for (let i = 0; i < c.length; i++) {
    let d = Number(c[c.length - 1 - i]);
    if (i % 2 === 1 && (d *= 2) > 9) d -= 9;
    suma += d;
  }
  return suma % 10 === 0;
}

// Longitud del IBAN en cada país (los que más se ven en España y toda la zona SEPA).
const IBAN: Record<string, number> = {
  AD: 24, AT: 20, BE: 16, BG: 22, CH: 21, CY: 28, CZ: 24, DE: 22, DK: 18, EE: 20, ES: 24, FI: 18, FR: 27, GB: 22,
  GI: 23, GR: 27, HR: 21, HU: 28, IE: 22, IS: 26, IT: 27, LI: 21, LT: 20, LU: 20, LV: 21, MC: 27, MT: 31, NL: 18,
  NO: 15, PL: 28, PT: 25, RO: 24, SE: 24, SI: 19, SK: 24, SM: 27, VA: 22, MD: 24, AL: 28, ME: 22, RS: 22, MK: 19,
  UA: 29, TR: 26, MA: 28, BR: 29, DO: 28, CR: 22, GT: 28, SV: 28,
};

export function esIban(s: string): boolean {
  const c = s.toUpperCase().replace(/[^0-9A-Z]/g, "");
  if (IBAN[c.slice(0, 2)] !== c.length || !/^[A-Z]{2}\d{2}/.test(c)) return false;
  let r = 0;
  for (const x of c.slice(4) + c.slice(0, 4)) {
    const v = x >= "A" ? x.charCodeAt(0) - 55 : Number(x);
    r = (r * (v > 9 ? 100 : 10) + v) % 97;
  }
  return r === 1;
}

/** Número de la Seguridad Social: provincia, ocho cifras y resto de dividir entre 97. */
export function esSeguridadSocial(s: string): boolean {
  const c = soloCifras(s);
  if (c.length !== 12) return false;
  const provincia = Number(c.slice(0, 2));
  if (!((provincia >= 1 && provincia <= 53) || provincia === 66)) return false;
  const numero = Number(c.slice(2, 10));
  const base = numero < 10_000_000 ? numero + provincia * 10_000_000 : Number(c.slice(0, 10));
  return base % 97 === Number(c.slice(10));
}

/** cifras: solo números. internacional: llevaba + delante. */
export function esTelefono(cifras: string, internacional = false): boolean {
  if (/^(\d)\1+$/.test(cifras) || /0{5,}$/.test(cifras)) return false; // 600000000 suele ser una cantidad
  if (/^(?:(?:00)?34)?[6789]\d{8}$/.test(cifras)) return true;
  if (internacional) return cifras.length >= 9 && cifras.length <= 15;
  return /^00[1-9]\d{8,14}$/.test(cifras);
}

interface Grupo {
  inicio: number;
  fin: number;
  cifras: string;
  mas: boolean; // lleva + delante
  suelto: boolean; // no va unido con un guion, un punto o una barra a las cifras de delante
}

// Trozos de cifras separados por espacios, puntos, guiones, barras o paréntesis.
const TIRA = /[+(]{0,2}\d(?:[ \u00a0\u2007\u2009\u202f.\-/()]{0,3}\d)*/g;

function numeros(t: string, r: Hallazgo[], libre: (a: number, b: number) => boolean): void {
  TIRA.lastIndex = 0;
  for (let m = TIRA.exec(t); m; m = TIRA.exec(t)) {
    const grupos: Grupo[] = [];
    const g = /(\+?)\(?(\d+)/g;
    for (let x = g.exec(m[0]); x; x = g.exec(m[0])) {
      const inicio = x[1] ? m.index + x.index : m.index + g.lastIndex - x[2]!.length;
      const suelto = !grupos.length || /[^.\-/]/.test(t.slice(grupos.at(-1)!.fin, inicio));
      grupos.push({ inicio, fin: m.index + g.lastIndex, cifras: x[2]!, mas: x[1] === "+", suelto });
    }
    const letra = /[\p{L}\p{N}]/u;
    for (let i = 0; i < grupos.length; ) {
      let mejor: { tipo: TipoDato; j: number } | null = null;
      let cifras = "";
      const pegado = !grupos[i]!.suelto || (grupos[i]!.inicio > 0 && letra.test(t[grupos[i]!.inicio - 1]!));
      for (let j = i; j < grupos.length && j < i + 8 && !pegado; j++) {
        if (j > i && grupos[j]!.mas) break;
        cifras += grupos[j]!.cifras;
        if (cifras.length > 19) break;
        const sigue = t[grupos[j]!.fin];
        if ((sigue && letra.test(sigue)) || grupos[j + 1]?.suelto === false) continue;
        const forma = grupos.slice(i, j + 1).map((x) => x.cifras.length).join("-");
        if (esTarjeta(cifras) && !grupos[i]!.mas) mejor = { tipo: "tarjeta", j };
        else if (/^(12|2-7-2|2-8-2|2-10)$/.test(forma) && esSeguridadSocial(cifras)) mejor = { tipo: "seguridad_social", j };
        else if (mejor?.tipo !== "tarjeta" && esTelefono(cifras, grupos[i]!.mas)) mejor = { tipo: "telefono", j };
      }
      if (!mejor) {
        i++;
        continue;
      }
      const { inicio } = grupos[i]!;
      const { fin } = grupos[mejor.j]!;
      if (libre(inicio, fin)) r.push({ tipo: mejor.tipo, inicio, fin, texto: t.slice(inicio, fin) });
      i = mejor.j + 1;
    }
  }
}

function correos(t: string): Hallazgo[] {
  const r: Hallazgo[] = [];
  for (let i = t.indexOf("@"); i >= 0; i = t.indexOf("@", i + 1)) {
    const antes = /[^\s@<>()[\]{},;:"'«»¿¡=|/\\]+$/.exec(t.slice(Math.max(0, i - 64), i));
    const despues = /^(?:[\p{L}\p{N}-]+\.)+\p{L}{2,}/u.exec(t.slice(i + 1, i + 200));
    if (!antes || !despues) continue;
    const inicio = i - antes[0].length;
    const fin = i + 1 + despues[0].length;
    r.push({ tipo: "correo", inicio, fin, texto: t.slice(inicio, fin) });
  }
  return r;
}

/** El IBAN puede ir pegado a la palabra siguiente: se cuentan justo las letras de su país. */
function ibanes(t: string): Hallazgo[] {
  const r: Hallazgo[] = [];
  const b = /(^|[^\p{L}\p{N}])([A-Za-z]{2})(?=[ \u00a0]?\d{2})/gu;
  for (let m = b.exec(t); m; m = b.exec(t)) {
    const largo = IBAN[m[2]!.toUpperCase()];
    if (!largo) continue;
    const inicio = m.index + m[1]!.length;
    let i = inicio;
    let n = 0;
    let huecos = 0;
    for (; i < t.length && n < largo; i++) {
      if (/[0-9A-Za-z]/.test(t[i]!)) {
        n++;
        huecos = 0;
      } else if (++huecos > 2 || !/[ \u00a0\u2009\u202f.\-]/.test(t[i]!)) break;
    }
    const s = t.slice(inicio, i);
    if (n === largo && esIban(s)) r.push({ tipo: "iban", inicio, fin: i, texto: s });
  }
  return r;
}

const DNI =
  /(^|[^\p{L}\p{N}])((?:\d{8}|\d{1,2}\.\d{3}\.\d{3}|[XYZxyz][ -]?\d{7}|[XYZxyz][ -]?\d\.\d{3}\.\d{3})[ -]?[A-Za-z])(?![\p{L}\p{N}])/gu;
const CONTRASENA = /((?:contrase[ñn]as?|password|clave|pin)\s{0,3}(?:es|son|is|:|=)\s{0,3})(\S{4,64})/giu;

/** Todos los datos que parece haber en el texto, por orden y sin pisarse. */
export function buscarDatos(t: string): Hallazgo[] {
  // Lo más seguro primero: lo que ya está marcado no se vuelve a marcar.
  const r = [...ibanes(t), ...correos(t)];
  const libre = (a: number, b: number) => r.every((x) => b <= x.inicio || a >= x.fin);
  for (const m of t.matchAll(DNI)) {
    const inicio = m.index + m[1]!.length;
    if (esDni(m[2]!) && libre(inicio, inicio + m[2]!.length)) {
      r.push({ tipo: "dni", inicio, fin: inicio + m[2]!.length, texto: m[2]! });
    }
  }
  numeros(t, r, libre);
  for (const m of t.matchAll(CONTRASENA)) {
    const dato = m[2]!.replace(/[.,;:?)»"']+$/, "");
    const inicio = m.index + m[1]!.length;
    if (dato.length >= 4 && /\d/.test(dato) && libre(inicio, inicio + dato.length)) {
      r.push({ tipo: "contrasena", inicio, fin: inicio + dato.length, texto: dato });
    }
  }
  return r.sort((a, b) => a.inicio - b.inicio);
}

/** Cambia cada dato por una palabra entre corchetes, p. ej. [teléfono]. */
export function quitarDatos(t: string, h: Hallazgo[], nombre: (t: TipoDato) => string): string {
  let r = "";
  let i = 0;
  for (const x of h) {
    r += t.slice(i, x.inicio) + `[${nombre(x.tipo)}]`;
    i = x.fin;
  }
  return r + t.slice(i);
}
