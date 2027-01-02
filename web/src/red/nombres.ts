// Lo que escribe gente que no conocemos y la página repite: cómo se llama quien contesta o quien lleva un servidor, su contacto, y la IA que alguien presenta.
// Nada de eso puede parecer una frase nuestra. Va entre comillas, en una línea, sin direcciones ni teléfonos, y en mitad de una frase, solo el principio.
import { mezcla, NO_SE_VE } from "./contestadores.ts";

const DIRECCION = /:\/\/|@|[\p{L}\p{N}][\p{L}\p{N}-]*\.\p{L}{2}|\p{Nd}+(?:\.\p{Nd}+){3}/u; // de internet, con su nombre o su número, o de correo
const TELEFONO = /(?:\p{Nd}[\s().+-]*){9}/u;
const FECHA = /\p{Nd}{1,4}([-/.])\p{Nd}{1,2}\1\p{Nd}{1,4}/gu;
const noSeVe = new RegExp(`(?:${NO_SE_VE.source}|\\s)+`, "gu");
/** Lo que no hace falta para escribir un nombre, comillas de cualquier clase incluidas. Se dice lo que vale y no lo que no: lista de comillas no hay una completa. */
const NO_ES_NOMBRE = /[^\p{L}\p{M}\p{N} .,'’&()_+/-]+/gu;
/** Después de estas, el punto no acaba una frase. */
const ABREVIATURA = /(?:^|[\s.])(?:\p{L}|Dra?|Sra?|Srta|Dña|Profa?|Sta|Sto|St|Mrs?|Ms|Ing|Lic|Hnos?|Hnas?|Avda|Inc|Ltd|Co)$/u;

const enLinea = (x: unknown) => (typeof x === "string" ? x.normalize("NFC").replace(noSeVe, " ").replace(/(\p{M}{2})\p{M}+/gu, "$1").trim() : "");
const corta = (x: string, letras: number) => [...x].slice(0, letras).join("").trim();

/** En una línea y corto. Vacío si lleva una dirección, un teléfono o letras de varios alfabetos. */
export function textoAjeno(x: unknown, letras: number): string {
  const t = enLinea(x);
  return DIRECCION.test(t) || TELEFONO.test(t.replace(FECHA, "")) || mezcla(t) ? "" : corta(t, letras);
}

/** El nombre de alguien entero, solo con letras de nombre: así no puede salirse de nuestras comillas. Si no se puede enseñar, su código. */
export function nombreAjeno(x: unknown, codigo = ""): string {
  const t = textoAjeno(x, 80).replace(NO_ES_NOMBRE, " ").replace(/\s+/g, " ").trim();
  return /[\p{L}\p{N}]/u.test(t) ? t : codigo;
}

/**
 * El principio de un nombre, para decirlo en mitad de una frase de la página: hasta la primera pausa, y corto. «Ana, que no guarda nada» es «Ana».
 * Pausa es todo lo que no va dentro de un nombre. El punto de una abreviatura no corta: «Dra. J. M. Gil» sigue entero.
 */
export function principio(x: unknown, codigo = "", letras = 28): string {
  const n = textoAjeno(x, 80).replace(/^[^\p{L}\p{N}]+/u, "");
  let hasta = n.length;
  for (const m of n.matchAll(/[^\p{L}\p{M}\p{N} .'’&_+/-]|\s-\s|\.(?=\s)/gu)) {
    if (m[0] === "." && ABREVIATURA.test(n.slice(0, m.index))) continue;
    hasta = m.index;
    break;
  }
  const t = n.slice(0, hasta).replace(/[^\p{L}\p{M}\p{N}]+$/u, "");
  return !t ? codigo : [...t].length > letras ? `${corta(t, letras - 1)}…` : t;
}

const CORREO = /^[^\s@<>()"',;:]+@[\p{L}\p{N}-]+(?:\.[\p{L}\p{N}-]+)+$/u;
const PAGINA = /^(?:https?:\/\/)?[\p{L}\p{N}-]+(?:\.[\p{L}\p{N}-]+)+(?::\d+)?(?:\/\S*)?$/u;
export const esCorreo = (x: unknown): x is string => typeof x === "string" && CORREO.test(x);
/** El contacto que da alguien: tal cual si es un correo o una página. Si es otra cosa, no se sabe qué es, y va entre comillas y corto. */
export function contactoAjeno(x: unknown, comillas: (t: string) => string): string {
  const t = enLinea(x);
  if (CORREO.test(t) || PAGINA.test(t)) return t;
  const c = corta(t.replace(NO_ES_NOMBRE, " ").replace(/\s+/g, " "), 40);
  return c && comillas(c);
}
