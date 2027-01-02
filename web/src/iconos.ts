// Iconos propios, dibujados a línea fina en una cuadrícula de 20. Siempre acompañan a un texto.
import { h, s } from "./dom.ts";

const circulo = "M10 2.75a7.25 7.25 0 1 1 0 14.5a7.25 7.25 0 0 1 0-14.5";
const pantalla = "M2.75 3.75h14.5v9.75H2.75zM7 16.75h6M10 13.5v3.25";
const trazos: Record<string, string> = {
  preguntar: "M3 3.5h14v10.25H9L5.5 17v-3.25H3z",
  ayudar: `${pantalla}M10 6.25V11M7.6 8.6h4.8`,
  estado: "M2 10.5h3.5L8 4l4 12.5 2.5-6H18",
  moneda: "M10 2.5l6.5 3.75v7.5L10 17.5l-6.5-3.75v-7.5zM10 6.75l2.8 1.62v3.26L10 13.25l-2.8-1.62V8.37z",
  mas: "M3 5.5h14M3 10h14M3 14.5h14",
  rayo: "M11 2.5L4.5 11.25H9.5L8.75 17.5 15.5 8.5h-5.25z",
  movil: "M6 2.5h8v15H6zM9 14.75h2",
  compartir: "M10 12.5V3M6.75 6L10 2.75 13.25 6M6.5 8.75h-3v8.5h13v-8.5h-3",
  como: `${circulo}M7.9 8a2.1 2.1 0 1 1 3 1.9c-.6.35-.9.75-.9 1.5M10 13.9v.1`,
  ias: "M3.25 16.75V11h3.5v5.75M8.25 16.75v-13h3.5v13M13.25 16.75V7.5h3.5v9.25M2 16.75h16",
  ordenador: `${pantalla}M6.75 8.9L9 11l4.25-4.4`,
  enviar: "M3.5 10h13M11.25 4.75L16.5 10l-5.25 5.25",
  flecha: "M3.5 10h13M11.25 4.75L16.5 10l-5.25 5.25",
  punta: "M7.5 4.5L13 10l-5.5 5.5",
  parar: "M5.5 5.5h9v9h-9z",
  pausa: "M6.25 5.25h1.5v9.5h-1.5zM12.25 5.25h1.5v9.5h-1.5z",
  copiar: "M7 7h9.5v9.5H7zM13 7V3.5H3.5V13H7",
  aviso: "M10 3.25l7.5 13.25h-15zM10 8.25v4M10 14.25v.25",
  info: `${circulo}M10 9.25V14M10 6.25v.25`,
  bien: "M3.75 10.5L8 14.75l8.25-9.25",
  mal: "M5 5l10 10M15 5L5 15",
  bajar: "M10 3v9.75M5.5 8.25L10 12.75l4.5-4.5M3.5 16.5h13",
  casa: "M3.25 9L10 3.25 16.75 9M5.25 7.5v9h9.5v-9",
  nube: "M5.75 15.25h8.75a3.25 3.25 0 0 0 .4-6.47A4.95 4.95 0 0 0 5.4 8.15a3.57 3.57 0 0 0 .35 7.1z",
  ojo: "M2 10s2.9-5.5 8-5.5S18 10 18 10s-2.9 5.5-8 5.5S2 10 2 10zM10 7.6a2.4 2.4 0 1 0 0 4.8 2.4 2.4 0 0 0 0-4.8z",
  nueva: "M16.75 10a6.75 6.75 0 1 1-2.1-4.9M16.75 2.5V6h-3.5",
  fuera: "M8 4.5H4V16h11.5v-4M11.25 4H16v4.75M16 4l-7 7",
  seguir: "M6 4l10 6-10 6z",
  candado: "M4 9h12v8H4zM6.5 9V6.5a3.5 3.5 0 0 1 7 0V9",
  llave: "M12.5 3.25a4.25 4.25 0 1 1-2.9 7.35L4 16.25H2.75V14l5.6-5.6a4.25 4.25 0 0 1 4.15-5.15zM13.5 6.4v.1",
  lapiz: "M12.9 3.6l3.5 3.5L7 16.5l-4.25.75.75-4.25zM10.8 5.7l3.5 3.5",
  libro: "M10 5.25C8.3 3.9 5.7 3.5 2.75 3.5v11.75c2.95 0 5.55.4 7.25 1.75 1.7-1.35 4.3-1.75 7.25-1.75V3.5C14.3 3.5 11.7 3.9 10 5.25zM10 5.25V17",
  idea: "M7.25 13.75h5.5M7.75 16.75h4.5M6.9 11.4a5.25 5.25 0 1 1 6.2 0c-.5.45-.85 1.15-.85 2.35h-4.5c0-1.2-.35-1.9-.85-2.35z",
  traducir: "M2.5 5h9M7 2.75V5M9.5 5C8.75 8.5 6.5 11.25 3 12.75M4.75 7.5c1 2 2.75 3.5 5 4.5M9.75 17.25l3.75-9 3.75 9M11 14.25h5",
  globo: `${circulo}M2.75 10h14.5M10 2.75c2.2 2 3.2 4.5 3.2 7.25s-1 5.25-3.2 7.25c-2.2-2-3.2-4.5-3.2-7.25s1-5.25 3.2-7.25z`,
  sol: "M10 6.75a3.25 3.25 0 1 1 0 6.5a3.25 3.25 0 0 1 0-6.5M10 1.75v2.5M10 15.75v2.5M1.75 10h2.5M15.75 10h2.5M4.17 4.17l1.76 1.76M14.07 14.07l1.76 1.76M4.17 15.83l1.76-1.76M14.07 5.93l1.76-1.76",
  luna: "M16.8 12.2A7.25 7.25 0 0 1 7.8 3.2a7.25 7.25 0 1 0 9 9z",
  bandera: "M4.5 17.5V3M4.5 3.5h11l-2.5 4 2.5 4h-11",
  escudo: "M10 2.75l6 2.25v4.5c0 3.75-2.4 6.5-6 7.75-3.6-1.25-6-4-6-7.75V5zM7.25 9.75l2 2 3.5-3.75",
  reloj: `${circulo}M10 6v4.25l2.75 1.75`,
  enchufe: "M7 2.75v4M13 2.75v4M4.75 6.75h10.5v2.5a5.25 5.25 0 0 1-10.5 0zM10 14.5v3",
  codigo: "M7 5.5L2.5 10 7 14.5M13 5.5l4.5 4.5-4.5 4.5",
  lupa: "M9 3.25a5.75 5.75 0 1 1 0 11.5a5.75 5.75 0 0 1 0-11.5M13.25 13.25L17 17",
  documento: "M5 2.75h7l3.5 3.5v11H5zM12 2.75v3.5h3.5M7.5 10h5M7.5 13h5",
  empresa: "M3.5 17V4.5h8V17M11.5 8.5h5V17M2.5 17h15M6 7.5h3M6 10.5h3M6 13.5h3",
};

export function icono(nombre: keyof typeof trazos | string, clase = "icono"): SVGElement {
  return s(
    "svg",
    { clase, viewBox: "0 0 20 20", width: 20, height: 20, "aria-hidden": "true", focusable: "false" },
    s("path", { d: trazos[nombre] ?? "", fill: ["parar", "pausa", "seguir"].includes(nombre) ? "currentColor" : "none", stroke: "currentColor", "stroke-width": 1.5, "stroke-linecap": "square", "stroke-linejoin": "miter" }),
  );
}

/** La marca: una celda abierta. */
let marcas = 0;
export function marca(clase = "marca"): SVGElement {
  const id = `m${++marcas}`; // el color va por referencia y no puede repetirse en la página
  return s("svg", { clase, viewBox: "0 0 22 24", width: 22, height: 24, "aria-hidden": "true", focusable: "false" },
    s("defs", null, s("linearGradient", { id, x1: 0, y1: 0, x2: 1, y2: 1 },
      s("stop", { offset: 0, "stop-color": "#cf8dfb" }), s("stop", { offset: .5, "stop-color": "#a34ae9" }), s("stop", { offset: 1, "stop-color": "#7a2bc4" }))),
    s("path", { d: "M11 2.2l8.5 4.9v9.8L11 21.8l-8.5-4.9V7.1z", fill: "none", stroke: `url(#${id})`, "stroke-width": 2.6, "stroke-linejoin": "round" }));
}

// Letras a línea para el rótulo: [ancho, trazo], en 13 de alto. Sale del nombre, así que cambia con él.
const LETRAS: Record<string, [number, string]> = {
  A: [9.4, "M0 12.2L4.7.8l4.7 11.4"], B: [8.6, "M.7.8v11.4h4.9a3 3 0 0 0 0-6H.7M5 6.2A2.7 2.7 0 0 0 5 .8H.7"], C: [10, "M9.9 2.6a5.7 5.7 0 1 0 0 7.8"],
  D: [10.1, "M.7.8v11.4h3.7a5.7 5.7 0 0 0 0-11.4z"], E: [7.6, "M7.6.8H.7v11.4h6.9M.7 6.5H7"], F: [7.4, "M7.4.8H.7v11.8M.7 6.5h5.9"],
  G: [11, "M9.9 2.6a5.7 5.7 0 1 0 1 4.4H6.6"], H: [9.7, "M.7.4v12.2M9 .4v12.2M.7 6.5H9"], I: [1.4, "M.7.4v12.2"], J: [6.5, "M5.8.4v8.4a3 3 0 0 1-5.6 1.2"],
  K: [8.6, "M.7.4v12.2M8.2.4L.9 7.4M3.4 5l5.2 7.6"], L: [7.4, "M.7.4v11.8h6.7"], M: [12, "M.7 12.7V1.7l5.3 7 5.3-7v11"], N: [9.7, "M.7 12.7V1.5l8.3 10V.3"],
  O: [12.4, "M6.2.8a5.7 5.7 0 1 0 0 11.4a5.7 5.7 0 0 0 0-11.4"], P: [8.6, "M.7 12.6V.8H5a3.3 3.3 0 0 1 0 6.6H.7"], Q: [12.4, "M6.2.8a5.7 5.7 0 1 0 0 11.4a5.7 5.7 0 0 0 0-11.4M8 8.6l3.6 3.8"],
  R: [8.8, "M.7 12.6V.8H5a3.3 3.3 0 0 1 0 6.6H.7M4.6 7.4l4 5.2"], S: [8.2, "M7.4 2.5C6.6 1.4 5.4.8 4.1.8 2.2.8.9 1.9.9 3.6c0 3.9 6.9 2 6.9 5.6 0 1.9-1.6 3-3.7 3-1.7 0-3.1-.8-3.8-2.2"],
  T: [8.8, "M0 .8h8.8M4.4.8v11.8"], U: [9.8, "M.7.4V8a4.2 4.2 0 0 0 8.4 0V.4"], V: [9.4, "M0 .5l4.7 11.4L9.4.5"], W: [14.4, "M0 .5l3.6 11.3L7.2 1.2l3.6 10.6L14.4.5"],
  X: [8.8, "M.4.5l8 12M8.4.5l-8 12"], Y: [9, "M0 .5l4.5 6.3L9 .5M4.5 6.8v5.8"], Z: [9, "M.5.8h7.8L.5 12.2h8"],
};

/** El nombre escrito a línea fina: es un dibujo, el enlace que lo contiene lleva el nombre de verdad. Si alguna letra no está dibujada, sale con la letra de siempre. */
export function rotulo(nombre: string): Element {
  const l = [...nombre.toUpperCase().normalize("NFD").replace(/[\u0300-\u036f]/g, "")];
  if (l.some((x) => !LETRAS[x])) return h("span", null, nombre);
  let x = 0;
  const trazos = l.map((k) => {
    const [ancho, d] = LETRAS[k]!;
    const g = s("path", { d, transform: `translate(${x.toFixed(1)} 0)` });
    x += ancho + 3.6;
    return g;
  });
  return s("svg", { clase: "rotulo", viewBox: `-1 0 ${(x - 1.6).toFixed(1)} 13`, "aria-hidden": "true", focusable: "false" }, trazos);
}

/**
 * Ilustración de publico/dibujos. Es adorno: no dice nada que no esté en el texto. Si no llega se esconde, sin mover lo demás, que un iPhone pondría en su sitio una imagen
 * rota. Y se vuelve a pedir: al recuperar la conexión o, si no se había perdido, un par de veces, que casi siempre es un corte pasajero.
 */
export function dibujo3d(nombre: string, clase = ""): HTMLImageElement {
  const src = `dibujos/${nombre}.webp`;
  const i = h("img", { src, alt: "", clase, loading: "lazy", decoding: "async" });
  const pide = () => {
    if (!i.isConnected) return;
    i.removeAttribute("src"); // Safari recuerda que falló: con la misma dirección puesta encima contesta «error» sin pedirla
    i.src = src;
  };
  let veces = 0;
  i.addEventListener("load", () => i.style.removeProperty("visibility"));
  i.addEventListener("error", () => {
    i.style.setProperty("visibility", "hidden");
    if (!navigator.onLine) addEventListener("online", pide, { once: true });
    else if (++veces < 3) setTimeout(pide, veces * 3000);
  });
  return i;
}
