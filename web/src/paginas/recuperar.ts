// «Recuperar mi cartera»: solo dentro del programa. Las 12 palabras van de estas casillas al programa, en este mismo
// ordenador, y a ningún otro sitio (API_LOCAL.md, apartado 6). Al salir de la pantalla se olvidan.
import { doce } from "../doce.ts";
import { h, vaciar } from "../dom.ts";
import { dibujo3d, icono } from "../iconos.ts";
import { t } from "../idioma.ts";
import { type AjustesLocal, type CarteraLocal, type EstadoLocal, recuperarLocal, type RecuperacionLocal, verLocal } from "../local.ts";
import { corta, frases, orden } from "../piezas.ts";
import { Fallo } from "../red/pedir.ts";
import { ir } from "../ruta.ts";
import { frase } from "./ordenador.ts";

export function paginaRecuperar(raiz: HTMLElement): () => void {
  const m = t.mio;
  const r = m.recuperar;
  let vivo = true;
  let pregunta = 0; // la última comprobación pedida: la respuesta de una anterior ya no vale
  const casillas = doce(() => void mirar());
  const { palabras, di, olvidar, mal } = casillas;
  const cuerpo = h("div", { clase: "cuerpo" });

  /** Pregunta al programa qué cartera sale. Marca las palabras que no existen y dice qué falla. */
  async function mirar(completa = false): Promise<RecuperacionLocal | null> {
    const yo = ++pregunta;
    if (casillas.faltan() === palabras().length && !completa) return di(), null;
    let v: RecuperacionLocal;
    try {
      v = await recuperarLocal(palabras());
    } catch (x) {
      if (vivo && yo === pregunta) di(frase(x, m.sinRespuesta));
      return null;
    }
    if (!vivo || yo !== pregunta) return null;
    casillas.explica({ malas: v.malas, ninguna: !v.cuenta }, completa);
    return v;
  }

  const boton = (texto: string, al: () => unknown, clase = "") => h("button", { type: "button", clase: `boton ${clase}`, onclick: al }, texto);
  const volver = () => boton(r.volver, () => ir("ordenador"), "principal");
  /** Cambia de paso y lleva el foco a lo nuevo. */
  function paso(foco: HTMLElement | null, ...c: Parameters<typeof vaciar>[1][]) {
    di();
    vaciar(cuerpo, c);
    casillas.celdas.hidden = !cuerpo.contains(casillas.casillas); // solo mientras se escribe
    foco?.focus();
  }

  function escribir(foco = true) {
    paso(null, h("p", null, frases(r.entrada)),
      h("form", {
        clase: "separado", autocomplete: "off",
        onsubmit: (e: Event) => {
          e.preventDefault();
          void seguir();
        },
      },
        casillas.casillas,
        mal,
        h("div", { clase: "botones" }, h("button", { type: "submit", clase: "boton principal" }, h("span", null, r.seguir), icono("flecha")), boton(t.cancelar, () => ir("ordenador")))),
      h("p", { clase: "aparte" }, icono("candado"), h("span", null, r.aqui)));
    if (foco) casillas.casillas.querySelector("input")!.focus();
  }

  async function seguir() {
    const v = await mirar(true);
    if (!v) return;
    if (!v.cuenta) return casillas.foco();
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

  raiz.append(h("section", { clase: "panel recuperar" },
    h("header", { clase: "cosmos esq" }, h("div", null, h("h1", { tabindex: "-1" }, t.paginas.recuperar), casillas.celdas), dibujo3d("candado")), cuerpo));
  escribir(false);
  // El navegador puede guardar la página entera al ir a otra: las palabras no van dentro.
  const fuera = () => {
    olvidar();
    escribir(false);
  };
  addEventListener("pagehide", fuera);
  return () => {
    vivo = false;
    removeEventListener("pagehide", fuera);
    olvidar();
  };
}
