// «Comprobar una copia de llaves»: solo dentro del programa y para quien lleva los servidores del proyecto. Mira si sus 12 palabras abren
// la copia cerrada de las llaves de los puestos. El fichero y las palabras van al programa, en este mismo ordenador, y no se guardan.
import { doce } from "../doce.ts";
import { h, vaciar } from "../dom.ts";
import { dibujo3d, icono } from "../iconos.ts";
import { fechaHora, t } from "../idioma.ts";
import { type CopiaLocal, probarCopiaLocal } from "../local.ts";
import { ficha, frases, orden } from "../piezas.ts";
import { ir } from "../ruta.ts";
import { frase } from "./ordenador.ts";

const MAX_BYTES = 64 * 1024; // lo mismo que admite el programa

export function paginaCopia(raiz: HTMLElement): () => void {
  const m = t.mio;
  const k = m.copia;
  const r = m.recuperar;
  let vivo = true;
  let pregunta = 0;
  let fichero = "";
  const casillas = doce(() => void mirar());
  const { di, olvidar, mal } = casillas;
  const cuerpo = h("div", { clase: "cuerpo" });
  const boton = (texto: string, al: () => unknown, clase = "") => h("button", { type: "button", clase: `boton ${clase}`, onclick: al }, texto);

  function paso(...c: Parameters<typeof vaciar>[1][]) {
    di();
    vaciar(cuerpo, c);
    casillas.celdas.hidden = !cuerpo.contains(casillas.casillas); // solo mientras se escribe
  }

  async function mirar(completa = false): Promise<CopiaLocal | null> {
    const yo = ++pregunta;
    if (casillas.faltan() === casillas.palabras().length && !completa) return di(), null;
    let v: CopiaLocal;
    try {
      v = await probarCopiaLocal(fichero, casillas.palabras());
    } catch (x) {
      if (vivo && yo === pregunta) di(frase(x, m.sinRespuesta));
      return null;
    }
    if (!vivo || yo !== pregunta) return null;
    casillas.explica(v, completa);
    if (v.otra) di(k.otra);
    return v;
  }

  function elegir() {
    fichero = "";
    olvidar();
    const campo = h("input", { type: "file", id: "fichero-copia", accept: ".json,application/json", clase: "solo-lector", onchange: () => void leer(campo.files?.[0]) });
    paso(h("p", null, frases(k.entrada)),
      mal, h("div", { clase: "botones" }, h("label", { clase: "boton principal", for: "fichero-copia" }, campo, k.elegir), boton(t.cancelar, () => ir("ordenador"))));
  }

  async function leer(f?: File) {
    if (!f) return;
    if (f.size > MAX_BYTES) return di(k.noEs);
    const texto = await f.text();
    let v: CopiaLocal;
    try {
      v = await probarCopiaLocal(texto);
    } catch (x) {
      if (vivo) di(frase(x, m.sinRespuesta));
      return;
    }
    if (!vivo) return;
    fichero = texto;
    escribir(v);
  }

  function escribir(v: CopiaLocal) {
    const cuando = Date.parse(v.creada);
    paso(ficha([[k.creada, Number.isNaN(cuando) ? v.creada : fechaHora(cuando)], [k.puestos, v.entera ? k.nueve : k.faltanPuestos], [k.para, v.mia ? k.esta : k.noEsta]]),
      !v.entera && h("p", { clase: "nota mal" }, k.noVale),
      h("form", {
        clase: "separado", autocomplete: "off",
        onsubmit: async (e: Event) => {
          e.preventDefault();
          const w = await mirar(true);
          if (!w) return;
          if (w.abre) hecho(w);
          else if (!w.otra && w.entera) casillas.foco();
        },
      }, h("p", null, k.escribe), casillas.casillas, mal,
        h("div", { clase: "botones" }, h("button", { type: "submit", clase: "boton principal" }, h("span", null, k.comprobar), icono("flecha")), boton(k.otroFichero, elegir))),
      h("p", { clase: "aparte" }, icono("candado"), h("span", null, r.aqui)));
    casillas.casillas.querySelector("input")!.focus();
  }

  function hecho(v: CopiaLocal) {
    olvidar();
    const titulo = h("h2", { tabindex: "-1" }, k.abre);
    paso(titulo, h("p", { clase: "senal bien" }, icono("bien", "icono pequeno"), k.nadaFuera),
      h("p", null, k.huella), h("div", { clase: "huella" }, orden(v.huella)),
      h("ul", null, k.guarda.map((x) => h("li", null, x))),
      h("div", { clase: "botones" }, boton(r.volver, () => ir("ordenador"), "principal")));
    titulo.focus();
  }

  raiz.append(h("section", { clase: "panel recuperar" },
    h("header", { clase: "cosmos esq" }, h("div", null, h("h1", { tabindex: "-1" }, t.paginas.copia), casillas.celdas), dibujo3d("candado")), cuerpo));
  elegir();
  addEventListener("pagehide", elegir); // el navegador puede guardar la página entera al ir a otra: las palabras no van dentro
  return () => {
    vivo = false;
    removeEventListener("pagehide", elegir);
    olvidar();
  };
}
