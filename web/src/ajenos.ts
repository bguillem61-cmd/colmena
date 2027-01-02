// Cómo dice la página el nombre de alguien que no conocemos: siempre entre comillas, porque lo ha escrito él (red/nombres.ts).
import { comillas, numero, t } from "./idioma.ts";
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

/** Las IA que vienen con el programa se llaman «Qwen3.5 de 4.000 millones», siempre en español. Aquí, en dos: cómo se llama y cuántos millones, o null si no lo dice. */
export const enPartes = (nombre: string): [llama: string, millones: number | null] => {
  const m = /^(.+) de ([\d.]+) millones$/.exec(nombre);
  return m ? [m[1]!, Number(m[2]!.replace(/\D/g, ""))] : [nombre, null];
};

/** El nombre de una que viene con el programa, con su tamaño en el idioma de la página. */
export const dePrograma = (nombre: string): string => {
  const [llama, millones] = enPartes(nombre);
  return millones === null ? nombre : t.conMillones(llama, numero(millones));
};

/** El nombre de una IA o de quien la hizo. Si la presentó alguien, lo ha escrito él: entre comillas. */
export const deIA = (nombre: string, codigo: string, ajena: boolean): string => {
  const n = principio(nombre, codigo, 40);
  return n && ajena ? comillas(n) : dePrograma(n);
};

/** En mitad de una frase nuestra: solo el principio, para que nada de lo que siga parezca dicho por la página. */
export const enFrase = (x: Ajeno): string => comillas(principio(x.nombre ?? x.responsable, codigoDe(x)));
