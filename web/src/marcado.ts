// Pinta la respuesta de la IA: títulos, listas, tablas, código y negritas. Todo se crea como texto:
// una respuesta no puede meter enlaces vivos, imágenes ni programas en la página.
import { h } from "./dom.ts";
import { sinFormulas } from "./formulas.ts";

type Nodo = Node;

/** Negrita, cursiva, tachado y código dentro de una línea. */
export function enLinea(t: string, hondo = 0): Nodo[] {
  const r: Nodo[] = [];
  let suelto = "";
  const suelta = () => {
    if (suelto) r.push(document.createTextNode(suelto));
    suelto = "";
  };
  let i = 0;
  while (i < t.length) {
    const c = t[i]!;
    if (c === "\\" && /[\\`*_{}[\]()#+\-.!|~>]/.test(t[i + 1] ?? "")) {
      suelto += t[i + 1];
      i += 2;
      continue;
    }
    if (c === "`") {
      const n = /^`+/.exec(t.slice(i))![0].length;
      const fin = t.indexOf("`".repeat(n), i + n);
      if (fin > 0) {
        suelta();
        r.push(h("code", null, t.slice(i + n, fin).replace(/^ (.+) $/, "$1")));
        i = fin + n;
        continue;
      }
    }
    if ((c === "*" || c === "_" || c === "~") && hondo < 4) {
      const m = (["**", "__", "~~", "*", "_"] as const).find((x) => t.startsWith(x, i));
      const antes = t[i - 1] ?? " ";
      if (m && !/\s/.test(t[i + m.length] ?? " ") && (c !== "_" || !/[\p{L}\p{N}]/u.test(antes))) {
        let fin = t.indexOf(m, i + m.length + 1);
        // «*» no debe cerrar con la mitad de un «**».
        while (fin > 0 && m.length === 1 && (t[fin + 1] === m || t[fin - 1] === m)) fin = t.indexOf(m, fin + 2);
        if (fin > 0 && !/\s/.test(t[fin - 1]!) && (c !== "_" || !/[\p{L}\p{N}]/u.test(t[fin + m.length] ?? " "))) {
          suelta();
          const dentro = enLinea(t.slice(i + m.length, fin), hondo + 1);
          r.push(h(m === "~~" ? "s" : m.length === 2 ? "strong" : "em", null, dentro));
          i = fin + m.length;
          continue;
        }
      }
    }
    if (c === "[" || (c === "!" && t[i + 1] === "[")) {
      // Un enlace se enseña como texto con la dirección al lado: se ve a dónde iría.
      const m = /^!?\[([^\]\n]{1,300})\]\(\s*<?([^\s)>]{1,500})>?(?:\s+"[^"\n]{0,200}")?\s*\)/.exec(t.slice(i));
      if (m) {
        suelta();
        r.push(...enLinea(m[1]!, hondo + 1));
        if (m[2] !== m[1]) r.push(document.createTextNode(` (${m[2]})`));
        i += m[0].length;
        continue;
      }
    }
    suelto += c;
    i++;
  }
  suelta();
  return r;
}

const conSaltos = (lineas: string[]) =>
  lineas.flatMap((l, i) => (i ? [h("br"), ...enLinea(l.trim())] : enLinea(l.trim())));

const LISTA = /^(\s*)(?:([-*+•])|(\d{1,9})[.)])\s+(.*)$/;
const VALLA = /^\s*(```+|~~~+)\s*([\w+#.-]*)\s*$/; // con más texto detrás no es una valla: no se pierde nada
const FILA = /^\s*\|(.+)\|\s*$/;

const celdas = (l: string) =>
  FILA.exec(l)![1]!
    .replace(/\\\|/g, "\u0000")
    .split("|")
    .map((x) => x.replace(/\u0000/g, "|").trim());

/** Una respuesta que no se pueda pintar sale como texto corriente: con cualquier navegador y venga lo que venga, se lee entera. */
export function pintar(texto: string, copiarCodigo?: (t: string) => Node): Nodo[] {
  try {
    return pintarBien(texto, copiarCodigo);
  } catch (e) {
    console.error(e);
    return texto.split("\n").filter((l) => l.trim()).map((l) => h("p", null, l));
  }
}

const CITAS = 5; // una dentro de otra. Más no dicen nada, y con miles de «>» seguidos se cierra la pestaña: lo puede mandar cualquiera que conteste

function pintarBien(texto: string, copiarCodigo?: (t: string) => Node, dentro = 0): Nodo[] {
  const l = sinFormulas(texto.replace(/\r\n?/g, "\n")).split("\n");
  const r: Nodo[] = [];
  let i = 0;
  const especial = (x: string) => /^\s*(#{1,6}\s|>|([-*_])\s*(\2\s*){2,}$)/.test(x) || VALLA.test(x) || LISTA.test(x);

  const lista = (sangria: number): HTMLElement => {
    const m0 = LISTA.exec(l[i]!)!;
    const ol = m0[3] !== undefined;
    const e = h(ol ? "ol" : "ul", ol && m0[3] !== "1" ? { start: Number(m0[3]) } : null);
    while (i < l.length) {
      const m = LISTA.exec(l[i]!);
      if (!m || m[1]!.length < sangria || (m[3] !== undefined) !== ol) break;
      if (m[1]!.length > sangria + 1) {
        const ultimo = e.lastElementChild;
        if (!ultimo) break;
        ultimo.append(lista(m[1]!.length));
        continue;
      }
      i++;
      const lineas = [m[4]!];
      while (i < l.length && l[i]!.trim() && /^\s{2,}/.test(l[i]!) && !especial(l[i]!)) lineas.push(l[i++]!);
      const li = h("li", null, conSaltos(lineas));
      e.append(li);
      // Una línea vacía entre puntos no parte la lista.
      let j = i;
      while (j < l.length && !l[j]!.trim()) j++;
      const sig = j < l.length ? LISTA.exec(l[j]!) : null;
      if (j > i && sig && sig[1]!.length >= sangria && (sig[3] !== undefined) === ol) i = j;
    }
    return e;
  };

  while (i < l.length) {
    const x = l[i]!;
    if (!x.trim()) {
      i++;
      continue;
    }
    const valla = VALLA.exec(x);
    if (valla) {
      const c: string[] = [];
      i++;
      while (i < l.length && !l[i]!.trim().startsWith(valla[1]!)) c.push(l[i++]!);
      i++;
      const codigo = c.join("\n");
      r.push(h("div", { clase: "codigo" }, h("pre", { tabindex: "0" }, h("code", null, codigo)), copiarCodigo?.(codigo)));
      continue;
    }
    const t = /^\s*(#{1,6})\s+(.*?)\s*#*$/.exec(x);
    if (t) {
      r.push(h(t[1]!.length < 3 ? "h3" : "h4", null, enLinea(t[2]!)));
      i++;
      continue;
    }
    if (/^\s*([-*_])\s*(\1\s*){2,}$/.test(x)) {
      r.push(h("hr"));
      i++;
      continue;
    }
    if (/^\s*>/.test(x)) {
      const c: string[] = [];
      const fondo = dentro >= CITAS;
      while (i < l.length && /^\s*>/.test(l[i]!)) c.push(l[i++]!.replace(fondo ? /^[\s>]+/ : /^\s*>\s?/, ""));
      r.push(fondo ? h("p", null, conSaltos(c)) : h("blockquote", null, pintarBien(c.join("\n"), undefined, dentro + 1)));
      continue;
    }
    if (FILA.test(x) && /^\s*\|?\s*:?-{2,}/.test(l[i + 1] ?? "")) {
      const cab = celdas(x);
      const filas: string[][] = [];
      i += 2;
      while (i < l.length && FILA.test(l[i]!)) filas.push(celdas(l[i++]!));
      r.push(
        h("div", { clase: "tabla", tabindex: "0" },
          h("table", null,
            h("thead", null, h("tr", null, cab.map((c) => h("th", { scope: "col" }, enLinea(c))))),
            h("tbody", null, filas.map((f) => h("tr", null, cab.map((_, k) => h("td", null, enLinea(f[k] ?? "")))))),
          )),
      );
      continue;
    }
    if (LISTA.test(x)) {
      r.push(lista(LISTA.exec(x)![1]!.length));
      continue;
    }
    const p: string[] = [];
    while (i < l.length && l[i]!.trim() && (p.length === 0 || !especial(l[i]!))) p.push(l[i++]!);
    r.push(h("p", null, conSaltos(p)));
  }
  return r;
}
