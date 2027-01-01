// Cómo dice la página el nombre de alguien que no conocemos: siempre entre comillas, porque lo ha escrito él (red/nombres.ts).
import { comillas } from "./idioma.ts";
import { nombreAjeno, principio } from "./red/nombres.ts";

/** Quien contesta, uno de sus ordenadores, a quien eligió la persona, o quien lleva un servidor. */
interface Ajeno {
  nombre?: string;
  responsable?: string;
  codigo?: string;
  nodo?: string;
  id?: string;
}

const codigoDe = (x: Ajeno): string => x.codigo || (x.nodo || x.id ? `${(x.nodo || x.id)!.slice(0, 12)}…` : "");

/** Entero, donde se elige o donde se cuenta quién es. */
export const suNombre = (x: Ajeno): string => comillas(nombreAjeno(x.nombre ?? x.responsable, codigoDe(x)));

/** El nombre de una IA o de quien la hizo. Si la presentó alguien, lo ha escrito él: entre comillas. */
export const deIA = (nombre: string, codigo: string, ajena: boolean): string => {
  const n = principio(nombre, codigo, 40);
  return n && ajena ? comillas(n) : n;
};

/** En mitad de una frase nuestra: solo el principio, para que nada de lo que siga parezca dicho por la página. */
export const enFrase = (x: Ajeno): string => comillas(principio(x.nombre ?? x.responsable, codigoDe(x)));
