// La conversación y sus reglas, sin nada de pantalla. Solo vive en la memoria de esta ventana.
import type { Contestador, Mensaje, Modelo, Red } from "./red/tipos.ts";

export type Final = "eog" | "largo" | "bucle" | "parada" | "a_medias" | "error";

export interface Turno {
  pregunta: string;
  respuesta: string;
  haciendo: boolean;
  fin: Final | null;
  aqui: boolean; // contestó este ordenador
  id: string;
  error: string; // clave de t.preguntar.errores
  detalle: string; // frase del programa de este ordenador; las de una puerta no se enseñan nunca
  equipo: Contestador | null;
  modelo: Modelo | null;
  modeloTexto: string;
  hora: number;
  recortada: boolean;
  gastadas?: number; // fichas pagadas con monedas para pasar antes
  sinPagar?: string | null; // se quería pagar y fue sin pagar: la razón ("" si no se sabe)
}

export const LIMITE_PREGUNTA = 8000; // letras
const LIMITE_CONTEXTO = 9000; // letras: unas 3000 fichas, y quedan 1024 para contestar

const SISTEMA =
  "Eres una inteligencia artificial que ayuda a personas. Si te preguntan qué eres, di siempre que eres una IA y no " +
  "una persona. Contesta en el idioma de la pregunta, con frases claras. No inventes datos: si no sabes algo, dilo.";

/**
 * Mensajes que se envían con una pregunta nueva. Lo que se preguntó «Solo en mi ordenador» nunca se
 * incluye al preguntar a la red. Si no cabe todo, se quitan los turnos más viejos.
 */
export function contexto(turnos: Turno[], pregunta: string, aqui: boolean): { mensajes: Mensaje[]; recortada: boolean } {
  let quedan = LIMITE_CONTEXTO - SISTEMA.length - pregunta.length;
  const r: Mensaje[] = [{ rol: "usuario", texto: pregunta }];
  let recortada = false;
  for (const x of [...turnos].reverse()) {
    if (!x.respuesta || (x.aqui && !aqui)) continue;
    const n = x.pregunta.length + x.respuesta.length;
    if (n > quedan) {
      recortada = true;
      break;
    }
    quedan -= n;
    r.unshift({ rol: "usuario", texto: x.pregunta }, { rol: "asistente", texto: x.respuesta });
  }
  return { mensajes: [{ rol: "sistema", texto: SISTEMA }, ...r], recortada };
}

/** Equipos del primer responsable de la lista. Los que se sabe que están apagados van al final. */
export function equiposDe(red: Red, apagados: Set<string> = new Set()): Contestador[] {
  const primero = red.contestadores[0];
  if (!primero) return [];
  const suyos = red.contestadores.filter((x) => x.responsable === primero.responsable);
  return [...suyos.filter((x) => !apagados.has(x.nodo)), ...suyos.filter((x) => apagados.has(x.nodo))];
}
