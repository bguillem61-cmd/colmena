// Las guías están con el código, y dónde está el código lo dice la lista de descargas: aquí no va escrito.
import { h } from "./dom.ts";
import { icono } from "./iconos.ts";
import { idioma, t } from "./idioma.ts";
import { leerDescargas } from "./paginas/ayudar.ts";
import { json } from "./red/pedir.ts";

let donde: Promise<string | null> | null = null;
const codigo = () => (donde ??= json("descargas.json").then((v) => leerDescargas(v).codigo, () => null));

/** Un enlace a una de las guías de docs/. Mientras no se sepa dónde está el código, no se ve. */
export function guia(fichero: string, texto: string): HTMLElement {
  const a = h("a", { clase: "flecha-enlace", target: "_blank", rel: "noopener noreferrer" }, idioma === "es" ? texto : `${texto} ${t.enEspanol}`, icono("fuera"), h("span", { clase: "solo-lector" }, ` (${t.abreFuera})`));
  a.hidden = true;
  void codigo().then((u) => {
    if (!u) return;
    a.href = /^https:\/\/github\.com\/[^/]+\/[^/]+\/?$/.test(u) ? `${u.replace(/\/$/, "")}/blob/main/docs/${fichero}` : u;
    a.hidden = false;
  });
  return a;
}
