// Claro u oscuro. Sin elección a mano, manda el dispositivo.
import { guardar, leer } from "./guardar.ts";

export type Tema = "claro" | "oscuro";

export function temaElegido(): Tema | null {
  const v = leer<Tema>("tema");
  return v === "claro" || v === "oscuro" ? v : null;
}

export const temaActual = (): Tema => temaElegido() ?? (matchMedia("(prefers-color-scheme: dark)").matches ? "oscuro" : "claro");

export function ponerTema(t: Tema | null): void {
  if (t) document.documentElement.dataset.tema = t;
  else delete document.documentElement.dataset.tema;
  for (const m of document.querySelectorAll<HTMLMetaElement>('meta[name="theme-color"]')) {
    m.content = (t ?? (m.media.includes("dark") ? "oscuro" : "claro")) === "oscuro" ? "#010513" : "#eff3fa";
  }
}

/** Se cambia desde la cabecera y desde «Más»: el aviso es para que las dos digan lo mismo. */
export function elegirTema(t: Tema): void {
  guardar("tema", t);
  ponerTema(t);
  dispatchEvent(new Event("tema"));
}
