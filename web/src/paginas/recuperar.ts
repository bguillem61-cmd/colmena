// «Recuperar mi cartera»: solo dentro del programa. Las 12 palabras van de estas casillas al programa, en este mismo
// ordenador, y a ningún otro sitio (API_LOCAL.md, apartado 6). Al salir de la pantalla se olvidan.
import { h, ponTexto, vaciar } from "../dom.ts";
import { dibujo3d, icono } from "../iconos.ts";
import { t } from "../idioma.ts";
import { type AjustesLocal, type CarteraLocal, type EstadoLocal, recuperarLocal, type RecuperacionLocal, verLocal } from "../local.ts";
import { corta, orden } from "../piezas.ts";
import { Fallo } from "../red/pedir.ts";
import { ir } from "../ruta.ts";
import { frase } from "./ordenador.ts";

const CUANTAS = 12;
// Sin corrector, traductor ni sugerencias: cambian lo que se escribe, y algunos lo mandan fuera del ordenador.
const CALLADA = { type: "text", autocomplete: "off", autocorrect: "off", autocapitalize: "none", spellcheck: "false", writingsuggestions: "false", translate: "no" };

/** Las palabras de un texto pegado, aunque vengan en columna o con números delante. */
export const trozos = (s: string): string[] => s.toLowerCase().match(/\p{L}+/gu) ?? [];

export function paginaRecuperar(raiz: HTMLElement): () => void {
  const m = t.mio;
  const r = m.recuperar;
  let vivo = true;
  let pregunta = 0; // la última comprobación pedida: la respuesta de una anterior ya no vale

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
    },
    onkeydown: (e: KeyboardEvent) => {
      const escrita = campos[i]!.value !== "";
      const a = e.key === "Backspace" && !escrita ? campos[i - 1] : e.key === "Enter" && escrita && !campos[i + 1]?.value ? campos[i + 1] : null;
      if (!a) return; // Intro en la última, o sin huecos por delante, es «Seguir»
      e.preventDefault();
      a.focus();
    },
    onchange: () => void mirar(),
  }));
  const mal = h("p", { id: "mal-palabras", clase: "nota mal", role: "alert", hidden: true });
  const cuerpo = h("div", { clase: "cuerpo" });
  const palabras = () => campos.map((c) => trozos(c.value).join(" "));

  function di(texto = "") {
    mal.hidden = !texto;
    ponTexto(mal, texto);
  }
  function marcar(i: number, malo: boolean) {
    if (malo) campos[i]!.setAttribute("aria-invalid", "true");
    else campos[i]!.removeAttribute("aria-invalid");
  }
  function olvidar() {
    for (const c of campos) c.value = "";
  }

  /** Reparte las palabras a partir de una casilla y deja el foco en la primera que siga vacía. */
  function repartir(desde: number, l: string[]) {
    campos[desde]!.value = "";
    l.slice(0, CUANTAS - desde).forEach((w, i) => (campos[desde + i]!.value = w));
    (campos.find((c, i) => i >= desde && !c.value) ?? campos[CUANTAS - 1]!).focus();
    void mirar();
  }

  /** Pregunta al programa qué cartera sale. Marca las palabras que no existen y dice qué falla. */
  async function mirar(completa = false): Promise<RecuperacionLocal | null> {
    const yo = ++pregunta;
    const l = palabras();
    const faltan = l.filter((w) => !w).length;
    if (faltan === CUANTAS && !completa) return di(), null;
    let v: RecuperacionLocal;
    try {
      v = await recuperarLocal(l);
    } catch (x) {
      if (vivo && yo === pregunta) di(frase(x, m.sinRespuesta));
      return null;
    }
    if (!vivo || yo !== pregunta) return null;
    campos.forEach((_, i) => marcar(i, v.malas.includes(i + 1)));
    di(v.malas.length === 1 ? r.mala(String(v.malas[0]))
      : v.malas.length ? r.malas(new Intl.ListFormat(t.local, { type: "conjunction" }).format(v.malas.map(String)))
      : faltan ? (completa ? r.faltan(faltan) : "")
      : v.cuenta ? "" : r.ninguna);
    return v;
  }

  const boton = (texto: string, al: () => unknown, clase = "") => h("button", { type: "button", clase: `boton ${clase}`, onclick: al }, texto);
  const volver = () => boton(r.volver, () => ir("ordenador"), "principal");
  /** Cambia de paso y lleva el foco a lo nuevo. */
  function paso(foco: HTMLElement | null, ...c: Parameters<typeof vaciar>[1][]) {
    di();
    vaciar(cuerpo, c);
    foco?.focus();
  }

  function escribir(foco: HTMLElement | null = campos[0]!) {
    paso(foco, h("p", null, r.entrada),
      h("form", {
        clase: "separado", autocomplete: "off",
        onsubmit: (e: Event) => {
          e.preventDefault();
          void seguir();
        },
      },
        h("ol", { clase: "casillas" }, campos.map((c, i) => h("li", null, h("span", { "aria-hidden": "true" }, i + 1), c))),
        mal,
        h("div", { clase: "botones" }, h("button", { type: "submit", clase: "boton principal" }, h("span", null, r.seguir), icono("flecha")), boton(t.cancelar, () => ir("ordenador")))),
      h("p", { clase: "aparte" }, icono("candado"), h("span", null, r.aqui)));
  }

  async function seguir() {
    const v = await mirar(true);
    if (!v) return;
    if (!v.cuenta) return (campos.find((c) => !c.value || c.hasAttribute("aria-invalid")) ?? campos[0]!).focus();
    const e = await verLocal<EstadoLocal>("estado").catch(() => null);
    const c = e?.funciones?.includes("cartera") ? await verLocal<CarteraLocal>("cartera").catch(() => null) : null;
    const a = await verLocal<AjustesLocal>("ajustes").catch(() => null);
    const verMonedas = Boolean(e?.red && !a?.aviso_aceptado); // hasta aceptar el aviso el programa no pregunta por ellas
    if (!vivo) return;
    const titulo = h("h2", { tabindex: "-1" }, r.sale);
    if (c?.cuenta === v.cuenta) {
      olvidar();
      return paso(titulo, titulo, orden(v.cuenta), h("p", { clase: "senal bien" }, icono("bien", "icono pequeno"), r.misma), h("div", { clase: "botones" }, volver()));
    }
    const usar = boton(r.usar, () => void cambiar(usar, verMonedas), "principal");
    paso(titulo, titulo, orden(v.cuenta), h("p", { clase: "tenue" }, r.compara),
      v.anterior !== null && h("div", { clase: "nota separado" },
        h("p", null, v.anterior && v.anterior !== v.cuenta ? `${r.hayOtra(corta(v.anterior))} ${r.aparta}` : r.apartaRota),
        c && !c.palabras_apuntadas && h("p", null, h("strong", null, r.sinApuntar))),
      e?.encendido && c && h("p", { clase: "tenue" }, r.trabajando),
      mal,
      h("div", { clase: "botones" }, usar, boton(r.cambiar, () => escribir())));
  }

  async function cambiar(b: HTMLButtonElement, verMonedas: boolean) {
    b.disabled = true;
    b.textContent = r.cambiando;
    di();
    try {
      const v = await recuperarLocal(palabras(), true);
      olvidar();
      if (!vivo) return;
      const titulo = h("h2", { tabindex: "-1" }, r.hecho);
      paso(titulo, titulo, orden(v.cuenta!), v.apartada && h("p", { clase: "tenue" }, r.guardada(v.apartada)),
        verMonedas && h("p", null, r.verMonedas), h("div", { clase: "botones" }, volver()));
    } catch (x) {
      if (!vivo) return;
      di(x instanceof Fallo && x.codigo === "a_medias" ? r.aMedias : frase(x, m.sinRespuesta));
      b.disabled = false;
      b.textContent = r.usar;
    }
  }

  raiz.append(h("section", { clase: "panel esq recuperar" },
    h("header", null, dibujo3d("candado"), h("h1", { tabindex: "-1" }, t.paginas.recuperar)), cuerpo));
  escribir(null);
  // El navegador puede guardar la página entera al ir a otra: las palabras no van dentro.
  const fuera = () => {
    olvidar();
    escribir(null);
  };
  addEventListener("pagehide", fuera);
  return () => {
    vivo = false;
    removeEventListener("pagehide", fuera);
    olvidar();
  };
}
