// Ventanas de aviso con <dialog>: el navegador encierra el foco y Escape las cierra.
import { h } from "./dom.ts";

export interface Boton<T> {
  texto: string;
  valor: T;
  clase?: string;
  /** Se hace en el mismo toque, antes de cerrar: algunos navegadores solo dejan copiar así. */
  al?: () => void;
  /** Para cambiar el botón mientras la ventana está abierta. */
  nodo?: (b: HTMLButtonElement) => void;
  /** Si dice que no, la ventana sigue abierta: falta algo. */
  vale?: () => boolean;
}

let numero = 0;

/** Abre una ventana y espera a que se elija. Cerrar con Escape o tocando fuera devuelve null. */
export function dialogo<T>(
  titulo: string,
  contenido: (cerrar: (v: T | null) => void) => (Node | null)[],
  botones: Boton<T>[],
): Promise<T | null> {
  return new Promise((resolver) => {
    const antes = document.activeElement as HTMLElement | null;
    const id = `d${++numero}`;
    let v: T | null = null;
    const cerrar = (x: T | null) => {
      v = x;
      d.close();
    };
    const d = h(
      "dialog",
      { "aria-labelledby": id },
      h("form", { method: "dialog", clase: "ventana", onsubmit: (e: Event) => e.preventDefault() },
        h("h2", { id, tabindex: "-1" }, titulo),
        h("div", { clase: "ventana-texto" }, contenido(cerrar)),
        botones.length > 0 &&
          h("div", { clase: "botones" },
            botones.map((b) => {
              const n = h("button", { type: "button", clase: `boton ${b.clase ?? ""}`, onclick: () => void (b.vale?.() !== false && (b.al?.(), cerrar(b.valor))) }, b.texto);
              b.nodo?.(n);
              return n;
            }),
          ),
      ),
    );
    if (!d.showModal) {
      // Navegadores de antes de 2022: misma ventana, hecha a mano.
      d.setAttribute("role", "dialog");
      d.setAttribute("aria-modal", "true");
      d.className = "a-mano";
      d.showModal = () => d.setAttribute("open", "");
      d.close = () => d.dispatchEvent(new Event("close"));
      d.addEventListener("keydown", (e) => e.key === "Escape" && cerrar(null));
    }
    d.addEventListener("click", (e) => {
      if (e.target === d) cerrar(null);
    });
    // Si no cabe entera, se nota que sigue: lo último se desvanece hasta que se llega al final.
    const sigue = () => d.classList.toggle("sigue", d.scrollHeight - d.clientHeight - d.scrollTop > 8);
    d.addEventListener("scroll", sigue);
    d.addEventListener("toggle", sigue, true); // al abrir algo plegado de dentro
    d.addEventListener("close", () => {
      d.remove();
      if (antes?.isConnected) antes.focus();
      resolver(v);
    });
    document.body.append(d);
    d.showModal();
    sigue();
    // El foco va al título: así el lector de pantalla lee el aviso entero y no salta al botón.
    d.querySelector<HTMLElement>("h2")!.focus();
  });
}
