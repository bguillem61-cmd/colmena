// Ayudas mínimas para construir la página. Nunca se usa innerHTML: lo que llega de fuera es texto.

type Hijo = Node | string | number | false | null | undefined | Hijo[];
type Props = Record<string, unknown> | null;

const SVG = "http://www.w3.org/2000/svg";

function poner(e: Element, props: Props, hijos: Hijo[]): void {
  for (const [k, v] of Object.entries(props ?? {})) {
    if (v === undefined || v === null || v === false) continue;
    if (k.startsWith("on") && typeof v === "function") e.addEventListener(k.slice(2), v as EventListener);
    else if (k === "clase") e.setAttribute("class", String(v));
    else if (k === "valor") (e as HTMLInputElement).value = String(v);
    else if (k === "marcado") (e as HTMLInputElement).checked = Boolean(v);
    else e.setAttribute(k, v === true ? "" : String(v));
  }
  anadir(e, hijos);
}

export function anadir(e: Node, hijos: Hijo[]): void {
  for (const x of hijos) {
    if (x === null || x === undefined || x === false) continue;
    if (Array.isArray(x)) anadir(e, x);
    else e.appendChild(x instanceof Node ? x : document.createTextNode(String(x)));
  }
}

export function h<K extends keyof HTMLElementTagNameMap>(
  etiqueta: K,
  props?: Props,
  ...hijos: Hijo[]
): HTMLElementTagNameMap[K] {
  const e = document.createElement(etiqueta);
  poner(e, props ?? null, hijos);
  return e;
}

export function s(etiqueta: string, props?: Props, ...hijos: Hijo[]): SVGElement {
  const e = document.createElementNS(SVG, etiqueta);
  poner(e, props ?? null, hijos);
  return e as SVGElement;
}

export function vaciar(e: Element, ...hijos: Hijo[]): void {
  e.textContent = "";
  anadir(e, hijos);
}

/** Cambia el contenido solo si es distinto, para no mover el foco ni repetir avisos de voz. */
export function ponTexto(e: Element, t: string): void {
  if (e.textContent !== t) e.textContent = t;
}

export async function alPortapapeles(texto: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(texto);
    return true;
  } catch {
    // Navegadores antiguos o sin permiso: se copia desde un campo escondido.
    const c = h("textarea", { clase: "solo-lector", readonly: true, valor: texto });
    document.body.append(c);
    c.select();
    let bien = false;
    try {
      bien = document.execCommand("copy");
    } catch {
      bien = false;
    }
    c.remove();
    return bien;
  }
}
