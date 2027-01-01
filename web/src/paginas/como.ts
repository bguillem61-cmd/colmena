// «Qué es»: la historia entera, de menos a más. Arriba, cuatro respuestas de una línea; después, por dónde va una pregunta, cómo aprende la
// IA y si de verdad mejora; y lo largo, plegado con su conclusión a la vista. También lo que todavía no es: esa frase se lee sin abrir nada.
import { h, s, vaciar } from "../dom.ts";
import { dibujo3d, icono } from "../iconos.ts";
import { deIdioma, t } from "../idioma.ts";
import { esquiva, modeloDeHoy } from "../modelo.ts";
import { flecha, fuera, plegado, sello } from "../piezas.ts";
import { directorio } from "../red/directorio.ts";
import { json } from "../red/pedir.ts";
import { alLlegar, aparece } from "../vida.ts";
import { conIconos, conTitulo, dibujo, fraseModelo, renglones } from "./textos.ts";

/** Donde están publicadas las reglas, las preguntas y las respuestas de los exámenes. */
const DATOS = "https://github.com/bguillem61-cmd/colmena/tree/experimentos/resultados-2";

/** Los cinco momentos de lo que aprende, alrededor de la IA. Es adorno: los nombres y lo que pasa en cada uno van escritos debajo. */
function rueda(): HTMLElement {
  const R = 92;
  const celda = (x: number, y: number, r: number, clase: string, i: number) => {
    const p = Array.from({ length: 6 }, (_, k) => `${(x + r * Math.sin((k * Math.PI) / 3)).toFixed(1)} ${(y - r * Math.cos((k * Math.PI) / 3)).toFixed(1)}`);
    const e = s("path", { clase, d: `M${p.join("L")}z` });
    e.style.setProperty("--i", String(i));
    return e;
  };
  const sitio = (i: number): [number, number] => [R * Math.sin((i * 2 * Math.PI) / 5), -R * Math.cos((i * 2 * Math.PI) / 5)];
  const caja = h("div", { clase: "rueda", "aria-hidden": "true" }, s("svg", { viewBox: "-140 -138 280 262", focusable: "false" },
    s("circle", { clase: "via", r: R, pathLength: 100 }), s("circle", { clase: "via anda", r: R, pathLength: 100, transform: "rotate(-90)" }),
    celda(0, 0, 40, "centro", 0), s("path", { clase: "boca", d: "M-14-11H14V7H1L-8 15V7H-14z" }),
    Array.from({ length: 5 }, (_, i) => [celda(...sitio(i), 30, "paso", i), s("text", { x: sitio(i)[0].toFixed(1), y: (sitio(i)[1] + 7).toFixed(1), "text-anchor": "middle" }, i + 1)])));
  alLlegar(caja, () => caja.classList.add("visto"), 25);
  return caja;
}

/** Antes y después, en una línea de 0 a 100: hueco antes y lleno después. Los números van escritos. */
function mejoras(filas: string[][]): HTMLElement {
  const m = t.como.medido;
  return h("dl", { clase: "antes-despues" }, filas.map(([que, antes, despues, cambio]) => {
    const [a, b] = [antes!, despues!].map((x) => Number(x.replace(",", "."))) as [number, number];
    const linea = h("span", { clase: `linea-cien ${b > a + 3 ? "sube" : ""}`, "aria-hidden": "true" }, h("i"), h("b"), h("em"));
    linea.style.setProperty("--a", `${Math.min(a, b)}%`);
    linea.style.setProperty("--b", `${Math.max(a, b)}%`);
    linea.style.setProperty("--desde", `${a}%`);
    linea.style.setProperty("--hasta", `${b}%`);
    return aparece(h("div", null, h("dt", null, que), h("dd", null, h("span", { clase: "de-a" }, h("span", { clase: "solo-lector" }, `${m.columnas[1]}: `), antes, h("span", { "aria-hidden": "true" }, " → "), h("span", { clase: "solo-lector" }, `. ${m.columnas[2]}: `), h("strong", null, despues)), linea, h("small", null, cambio))));
  }));
}

export function paginaComo(raiz: HTMLElement): () => void {
  const c = t.como;
  const m = c.medido;
  const modelo = h("span", null, t.cargando);
  const pendiente = h("div", null, h("p", null, t.cargando));
  const faltan = plegado("falta", c.faltaTitulo, c.faltaFrase, { ic: "reloj" }, pendiente, h("p", null, c.falta), flecha("#/estado", c.verEstado));
  raiz.append(
    h("header", { clase: "cosmos esq que-es" },
      sello(c.sello), h("h1", { tabindex: "-1" }, c.titulo), h("p", { clase: "entrada" }, c.entrada),
      h("dl", null, c.cuatro.map(([ic, pregunta, respuesta]) => h("div", null, icono(ic!), h("dt", null, pregunta), h("dd", null, respuesta))))),

    h("section", { clase: "panel tus-preguntas" }, h("h2", null, c.preguntasTitulo),
      h("ol", { clase: "recorrido" }, c.paradas.map(([a, b], i) => h("li", null, icono(["movil", "nube", "ordenador"][i]!), h("h3", null, a), h("p", null, b)))),
      h("div", { clase: "cuerpo" }, conIconos(c.preguntas, "aviso"))),

    h("section", { clase: "panel como-aprende" }, h("h2", null, c.aprendeTitulo),
      h("div", { clase: "partido" }, rueda(), h("ol", { clase: "pasos-grandes" }, conTitulo(c.aprende)))),

    h("section", { clase: "panel mejora" }, h("h2", null, m.titulo),
      h("div", { clase: "cuerpo" }, h("p", { clase: "gran-frase" }, m.conclusion), h("p", { clase: "tenue" }, m.entrada), mejoras(m.filas.slice(0, 2)))),

    h("div", { clase: "plegados" },
      plegado("mas-pruebas", m.otrasTitulo, m.otrasConclusion, { ic: "ias" }, mejoras(m.filas.slice(2)), h("h3", null, m.peroTitulo), conIconos(m.pero, "info"), h("p", { clase: "tenue" }, m.margen, " ", fuera(DATOS, m.ver))),
      plegado("camino", c.caminoTitulo, c.caminoConclusion, { ic: "llave" }, h("div", { clase: "partido con-dibujo" }, dibujo(), h("ol", { clase: "pasos-grandes" }, conTitulo(c.pasos)))),
      plegado("quien-ensena", c.quienTitulo, c.quien, { ic: "rayo" }, [c.quienPrueba, c.quienRitmo, ...c.quienNo].map((x) => h("p", null, x)), flecha("#/ayudar", c.quienEnlace)),
      faltan,
      plegado("que-esperar", c.iaTitulo, c.iaConclusion, { ic: "idea" }, renglones([...(c.ia as [string, string][]), [c.modeloHoy, modelo], [c.masTitulo, c.mas]]))),

    h("section", { clase: "cierre cosmos esq" },
      h("div", null, h("h2", null, t.portada.cierre.titulo), h("p", null, t.portada.cierre.texto),
        h("div", { clase: "botones" }, h("a", { href: "#/ayudar", clase: "boton principal gordo" }, t.portada.cierre.ayudar, icono("flecha")), h("a", { href: "#/preguntar", clase: "boton gordo" }, t.portada.cierre.preguntar))),
      dibujo3d("panal")),
  );
  void directorio().then(modeloDeHoy).then((x) => vaciar(modelo, `${fraseModelo(x)} ${esquiva(x)}`.trim()));
  // Lo que falta por hacer se escribe una sola vez, en hechos.json, y es lo mismo que enseña «Estado».
  void json("hechos.json").then((v) => {
    const l = v.clases.find((x: any) => x.clase === "falta").puntos.map(deIdioma);
    vaciar(pendiente, conIconos(l, "mal", "mal"));
  }).catch(() => vaciar(pendiente));
  return () => {};
}
