// Las páginas van detrás de «#/»: basta un solo fichero HTML en cualquier servidor, y al cambiar de
// página no se pierde la conversación.

export type Pagina =
  | "ordenador" | "recuperar" | "copia" | "preguntar" | "ayudar" | "estado" | "moneda" | "mas" | "ias" | "como" | "empresas" | "comprobar"
  | "privacidad" | "aviso" | "condiciones" | "no_existe";

export const paginaActual = (): string => location.hash.replace(/^#\/?/, "").split(/[/?]/)[0] ?? "";

export function ir(p: Pagina): void {
  location.hash = `#/${p}`;
}
