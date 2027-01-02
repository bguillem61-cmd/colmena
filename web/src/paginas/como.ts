// «Qué es»: la historia entera, de menos a más. Arriba, el barrio (la portada enseña el planeta de lejos; aquí, de cerca) y cuatro respuestas.
// Después, tres tarjetas con el mismo corte: a un lado, el título y su dibujo; al otro, lo justo. Y lo largo, plegado con su conclusión a la
// vista. También lo que todavía no es: esa frase se lee sin abrir nada.
import { h, s, vaciar } from "../dom.ts";
import { dibujo3d, icono } from "../iconos.ts";
import { deIdioma, t } from "../idioma.ts";
import { esquiva, modeloDeHoy } from "../modelo.ts";
import { CELDA, celda, flecha, fuera, plegado, sello } from "../piezas.ts";
import { directorio } from "../red/directorio.ts";
import { json } from "../red/pedir.ts";
import { alLlegar, aparece } from "../vida.ts";
import { conColor } from "./portada.ts";
import { conIconos, conTitulo, dibujo, fraseModelo, renglones } from "./textos.ts";

/** Donde están publicadas las reglas, las preguntas y las respuestas de los exámenes. */
const DATOS = "https://github.com/bguillem61-cmd/colmena/tree/experimentos/resultados-2";

/** Los cinco momentos de lo que aprende, alrededor de la IA. Es adorno: los nombres y lo que pasa en cada uno van escritos al lado. */
function rueda(): HTMLElement {
  const R = 92;
  const pieza = (x: number, y: number, r: number, clase: string, i: number) => {
    const e = s("path", { clase, d: CELDA, transform: `translate(${x.toFixed(1)} ${y.toFixed(1)}) scale(${r})` });
    e.style.setProperty("--i", String(i));
    return e;
  };
  const sitio = (i: number, r = R): [number, number] => [r * Math.sin((i * 2 * Math.PI) / 5), -r * Math.cos((i * 2 * Math.PI) / 5)];
  const caja = h("div", { clase: "rueda", "aria-hidden": "true" }, s("svg", { viewBox: "-128 -126 256 234", focusable: "false" },
    s("circle", { clase: "via", r: R }), s("circle", { clase: "via anda", r: R, pathLength: 100, transform: "rotate(-90)" }),
    [60, 50].map((r, i) => pieza(0, 0, r, "crece-mas", i)), pieza(0, 0, 40, "centro", 0), s("path", { clase: "boca", d: "M-14-11H14V7H1L-8 15V7H-14z" }),
    Array.from({ length: 5 }, (_, i) => [pieza(...sitio(i), 27, "base", i), pieza(...sitio(i), 27, "paso", i), s("text", { x: sitio(i)[0].toFixed(1), y: (sitio(i)[1] + 7).toFixed(1), "text-anchor": "middle" }, i + 1)])));
  alLlegar(caja, () => caja.classList.add("visto"), 25);
  return caja;
}

const valor = (x: string) => Number(x.replace(",", "."));

/** De antes a después, en una línea fina: sube, o se queda como estaba. Las dos van de 0 a 100 aciertos, para que el dibujo no exagere, y los números, debajo. */
function cuesta([que, mas, antes, despues, cambio]: string[]): HTMLElement {
  const [a, b] = [antes!, despues!].map((x) => valor(x)) as [number, number];
  const punta = (clase: string, y: number) => {
    const e = h("i", { clase });
    e.style.setProperty("--y", `${y}%`);
    return e;
  };
  const extremo = (i: number, x: string) => h(i ? "strong" : "span", null, h("small", null, t.como.medido.columnas[i]), x);
  return h("div", { clase: `cuesta ${b > a + 5 ? "sube" : ""}`.trim() },
    h("dt", null, que, h("small", null, mas)),
    h("dd", null,
      h("div", { clase: "trazo", "aria-hidden": "true" }, h("div", null,
        s("svg", { viewBox: "0 0 100 100", preserveAspectRatio: "none", focusable: "false" }, s("path", { clase: "falda", d: `M0 ${100 - a}L100 ${100 - b}V100H0z` }), s("path", { clase: "raya", d: `M0 ${100 - a}L100 ${100 - b}` })),
        punta("de", a), punta("a", b))),
      h("div", { clase: "extremos" }, extremo(0, antes!), " ", extremo(1, despues!)),
      h("p", null, cambio)));
}

/** Lo que dice la flecha a quien no la ve: «Antes: 52,3. Después: 75,8». */
const dicho = (i: number) => h("span", { clase: "solo-lector" }, `${i ? ". " : ""}${t.como.medido.columnas[i]}: `);

/** Las demás pruebas, una por renglón: antes y después, con una línea de 0 a 100. En morado, solo las que mejoraron de verdad. */
const renglonesDe = (filas: string[][]): HTMLElement => h("dl", { clase: "antes-despues" }, filas.map(([que, antes, despues, cambio]) => {
  const linea = h("span", { clase: `linea-cien ${valor(despues!) > valor(antes!) + 3 ? "sube" : ""}`.trim(), "aria-hidden": "true" }, h("i"), h("b"), h("em"));
  linea.style.setProperty("--a", `${valor(antes!)}%`);
  linea.style.setProperty("--b", `${valor(despues!)}%`);
  linea.style.setProperty("--ancho", `${Math.abs(valor(despues!) - valor(antes!))}%`);
  linea.style.setProperty("--desde", `${Math.min(valor(antes!), valor(despues!))}%`);
  return h("div", null, h("dt", null, que), h("dd", null, h("span", null, dicho(0), antes, icono("flecha"), dicho(1), h("strong", null, despues)), linea, h("small", null, cambio)));
}));

/** Un capítulo: a un lado, su título y su dibujo; al otro, lo que hay que saber. */
const capitulo = (clase: string, titulo: string, lado: (Node | string)[], ...resto: Node[]): HTMLElement =>
  aparece(h("section", { clase: `capitulo ${clase}` }, h("header", null, h("h2", null, titulo), lado), ...resto), 8);

export function paginaComo(raiz: HTMLElement): () => void {
  const c = t.como;
  const m = c.medido;
  const modelo = h("span", null, t.cargando);
  const pendiente = h("div", null, h("p", null, t.cargando));
  raiz.append(
    h("header", { clase: "cosmos esq que-es" },
      h("div", null, sello(c.sello), conColor(c.titulo, c.palabra), h("p", { clase: "entrada" }, c.entrada)),
      h("div", { clase: "barrio" }, dibujo3d("barrio")),
      h("dl", null, c.cuatro.map(([ic, pregunta, respuesta]) => h("div", null, icono(ic!), h("dt", null, pregunta), h("dd", null, respuesta))))),

    capitulo("tus-preguntas", c.preguntasTitulo, [dibujo3d("candado")],
      h("div", null,
        h("ol", { clase: "recorrido" }, c.paradas.map(([a, b], i) => h("li", null, icono(["movil", "nube", "ordenador"][i]!), h("h3", null, a), h("p", null, b)))),
        conIconos(c.preguntas, "aviso"))),

    capitulo("como-aprende", c.aprendeTitulo, [rueda()],
      h("ol", { clase: "cinco" }, c.aprende.map(([a, b], i) => h("li", null, celda(i + 1, "medio"), h("h3", null, a), h("p", null, b))))),

    capitulo("mejora", m.titulo, [h("p", { clase: "conclusion" }, m.conclusion.map((x) => h("span", null, x, " "))), h("p", { clase: "tenue" }, m.nota)],
      h("dl", { clase: "cuestas" }, m.dos.map(cuesta)),
      h("div", { clase: "en-dos" }, plegado("mas-pruebas", m.otrasTitulo, m.otrasConclusion, { ic: "ias" }, h("p", null, m.entrada), renglonesDe(m.filas), h("h3", null, m.peroTitulo), conIconos(m.pero, "info"), h("p", { clase: "tenue" }, m.margen, " ", fuera(DATOS, m.ver))))),

    h("div", { clase: "plegados en-dos" },
      plegado("camino", c.caminoTitulo, c.caminoConclusion, { ic: "llave" }, h("div", { clase: "partido con-dibujo" }, dibujo(), h("ol", { clase: "pasos-grandes" }, conTitulo(c.pasos)))),
      plegado("quien-ensena", c.quienTitulo, c.quien, { ic: "rayo" }, [c.quienPrueba, c.quienRitmo, ...c.quienNo].map((x) => h("p", null, x)), flecha("#/ayudar", c.quienEnlace)),
      plegado("falta", c.faltaTitulo, c.faltaFrase, { ic: "reloj" }, pendiente, h("p", null, c.falta), flecha("#/estado", c.verEstado)),
      plegado("que-esperar", c.iaTitulo, c.iaConclusion, { ic: "idea" }, renglones([...(c.ia as [string, string][]), [c.modeloHoy, modelo], [c.masTitulo, c.mas]]))),

    h("section", { clase: "cierre cosmos esq tu-casa" },
      h("div", null, h("h2", null, t.portada.cierre.titulo), h("p", null, t.portada.cierre.texto),
        h("div", { clase: "botones" }, h("a", { href: "#/ayudar", clase: "boton principal gordo" }, t.portada.cierre.ayudar, icono("flecha")), h("a", { href: "#/preguntar", clase: "boton gordo" }, t.portada.cierre.preguntar))),
      dibujo3d("casa")),
  );
  void directorio().then(modeloDeHoy).then((x) => vaciar(modelo, `${fraseModelo(x)} ${esquiva(x)}`.trim()));
  // Lo que falta por hacer se escribe una sola vez, en hechos.json, y es lo mismo que enseña «Estado».
  void json("hechos.json").then((v) => {
    const l = v.clases.find((x: any) => x.clase === "falta").puntos.map(deIdioma);
    vaciar(pendiente, conIconos(l, "mal", "mal"));
  }).catch(() => vaciar(pendiente));
  return () => {};
}
