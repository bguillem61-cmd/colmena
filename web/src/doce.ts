// Las 12 casillas para escribir las palabras de una cartera. Las usan las dos pantallas que las piden, y ninguna las guarda.
import { h, ponTexto } from "./dom.ts";
import { t } from "./idioma.ts";

const CUANTAS = 12;
// Sin corrector, traductor ni sugerencias: cambian lo que se escribe, y algunos lo mandan fuera del ordenador.
const CALLADA = { type: "text", autocomplete: "off", autocorrect: "off", autocapitalize: "none", spellcheck: "false", writingsuggestions: "false", translate: "no" };

/** Las palabras de un texto pegado, aunque vengan en columna o con números delante. */
export const trozos = (s: string): string[] => s.toLowerCase().match(/\p{L}+/gu) ?? [];

/** Lo que dice el programa de unas palabras: las que no existen, y si juntas no son de ninguna cartera. */
export interface Dicho {
  malas: number[];
  ninguna: boolean;
}

export interface Doce {
  casillas: HTMLElement;
  /** Una celda por palabra: se enciende al escribirla y se pone en rojo si no existe. Solo dice cuántas van, nunca cuáles. */
  celdas: HTMLElement;
  mal: HTMLElement;
  palabras(): string[];
  /** Cuántas faltan por escribir. */
  faltan(): number;
  di(texto?: string): void;
  /** Marca las que no existen y dice qué falla. completa: también si falta alguna. */
  explica(v: Dicho, completa?: boolean): void;
  /** La primera que hay que arreglar o, si están bien, la primera. */
  foco(): void;
  olvidar(): void;
}

/** alMirar se llama al salir de una casilla y al pegar. */
export function doce(alMirar: () => void): Doce {
  const r = t.mio.recuperar;
  const campos = Array.from({ length: CUANTAS }, (_, i) => h("input", {
    ...CALLADA, clase: "campo-texto", "aria-label": r.palabra(i + 1), "aria-describedby": "mal-palabras", enterkeyhint: i < CUANTAS - 1 ? "next" : "done",
    onpaste: (e: ClipboardEvent) => {
      const l = trozos(e.clipboardData?.getData("text") ?? "");
      if (l.length < 2) return;
      e.preventDefault();
      repartir(l.length >= CUANTAS ? 0 : i, l);
    },
    oninput: () => {
      const c = campos[i]!;
      marcar(i, false);
      if (/\s/.test(c.value)) repartir(i, trozos(c.value)); // el espacio pasa a la siguiente
      encender();
    },
    onkeydown: (e: KeyboardEvent) => {
      const escrita = campos[i]!.value !== "";
      const a = e.key === "Backspace" && !escrita ? campos[i - 1] : e.key === "Enter" && escrita && !campos[i + 1]?.value ? campos[i + 1] : null;
      if (!a) return; // Intro en la última, o sin huecos por delante, es «Seguir»
      e.preventDefault();
      a.focus();
    },
    onchange: alMirar,
  }));
  const celdas = h("div", { clase: "doce-celdas", "aria-hidden": "true" }, campos.map(() => h("i")));
  const encender = () => campos.forEach((c, i) => (celdas.children[i]!.className = c.hasAttribute("aria-invalid") ? "mal" : c.value.trim() ? "si" : ""));
  const mal = h("p", { id: "mal-palabras", clase: "nota mal", role: "alert", hidden: true });
  const palabras = () => campos.map((c) => trozos(c.value).join(" "));
  const faltan = () => palabras().filter((w) => !w).length;

  function di(texto = "") {
    mal.hidden = !texto;
    ponTexto(mal, texto);
  }
  function marcar(i: number, malo: boolean) {
    if (malo) campos[i]!.setAttribute("aria-invalid", "true");
    else campos[i]!.removeAttribute("aria-invalid");
  }
  /** Reparte las palabras a partir de una casilla y deja el foco en la primera que siga vacía. */
  function repartir(desde: number, l: string[]) {
    campos[desde]!.value = "";
    l.slice(0, CUANTAS - desde).forEach((w, i) => (campos[desde + i]!.value = w));
    (campos.find((c, i) => i >= desde && !c.value) ?? campos[CUANTAS - 1]!).focus();
    encender();
    alMirar();
  }

  return {
    casillas: h("ol", { clase: "casillas" }, campos.map((c, i) => h("li", null, h("span", { "aria-hidden": "true" }, i + 1), c))),
    celdas, mal, palabras, faltan, di,
    explica(v, completa = false) {
      campos.forEach((_, i) => marcar(i, v.malas.includes(i + 1)));
      encender();
      const n = faltan();
      di(v.malas.length === 1 ? r.mala(String(v.malas[0]))
        : v.malas.length ? r.malas(new Intl.ListFormat(t.local, { type: "conjunction" }).format(v.malas.map(String)))
        : n ? (completa ? r.faltan(n) : "")
        : v.ninguna ? r.ninguna : "");
    },
    foco: () => (campos.find((c) => !c.value || c.hasAttribute("aria-invalid")) ?? campos[0]!).focus(),
    olvidar: () => {
      campos.forEach((c, i) => ((c.value = ""), marcar(i, false)));
      encender();
    },
  };
}
