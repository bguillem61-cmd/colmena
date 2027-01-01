// «Las IA»: cuál contesta ahora, cuáles aspiran a su sitio, quién les enseña, qué nota sacaron y qué practican. Lo cuentan las puertas.
import { h, ponTexto, vaciar } from "../dom.ts";
import { icono } from "../iconos.ts";
import { fecha, hora, numero, t } from "../idioma.ts";
import { local, pedirLocal } from "../local.ts";
import { aparte, cabecera, cargando, corta, orden, panel } from "../piezas.ts";
import { directorio } from "../red/directorio.ts";
import { type Ia, lasIas, type Pide } from "../red/ias.ts";
import { Fallo } from "../red/pedir.ts";
import { ir } from "../ruta.ts";

/** Lo que hay que tener, como lo pone en la caja: el programa siempre ve algo menos. */
export const loQuePide = (p: Pide) => t.ias.pide(numero(p.tarjeta_gb), numero(p.memoria_gb + (p.memoria_gb % 2)));

/** Lo que se dice de su último examen. */
export function deExamen(x: Ia): string {
  const m = t.ias;
  const puntos = (n: number) => numero(n / 1000, 1);
  if (!x.nota) return m.sinExamen;
  const s = numero(x.nota.semana);
  if (x.contesta) return x.nota.mejora >= 50 ? m.mejora(s, puntos(x.nota.mejora)) : m.noMejora(s);
  return x.nota.supera >= 50 ? m.supera(s, puntos(x.nota.supera)) : m.noSupera(s);
}

/** Si le faltan examinadores: a los demás que les ha tocado puede que no les quepa. */
export const quienFalta = (x: Ia): string => (x.examen ? (x.examen.cerrado ? t.ias.faltaron(numero(x.examen.semana)) : t.ias.faltan(numero(x.examen.semana), numero(x.examen.hay))) : "");

/** Quién le enseña. De una que aspira no se da por seguro nunca, guarde o no esa puerta sus registros: su mesa la pone cualquiera, y puede apuntar en ella cuentas inventadas. Lo que hicieron se comprueba al acabar la semana. */
export function quienLeEnsena(x: Ia): string {
  const e = x.ensenan;
  return e ? (e.dice || !x.contesta ? t.ias.diceSuMesa : t.ias.ensenan)(e.cuentas, numero(e.cuentas), numero(e.paso)) : t.ias.nadie;
}

/** Los nombres de lo que practica, para una persona. Uno que esta página no conozca sale como lo llama el programa. */
export const loQuePractica = (x: Ia): string[] => x.practica.map((k) => (t.ias.tareas as Record<string, string>)[k] ?? k.replace(/_/g, " "));

const linea = (ic: string, texto: string) => h("li", null, icono(ic), h("span", null, texto));

function pintarUna(x: Ia, ensenarle: (x: Ia) => Node | null): Node {
  const m = t.ias;
  const de = [x.modelo.creador && m.creada(x.modelo.creador, x.modelo.licencia), !x.contesta && (x.cuenta ? m.presentada(corta(x.cuenta), x.ms ? fecha(x.ms) : t.sinDatos) : m.dentro)].filter(Boolean).join(" ");
  return h("article", { clase: "ia" },
    h("h3", null, x.nombre), h("p", { clase: "tenue" }, de),
    h("ul", { clase: "puntos" },
      linea("libro", quienLeEnsena(x)),
      linea("bandera", deExamen(x)),
      !!quienFalta(x) && linea("bandera", quienFalta(x)),
      linea("ordenador", loQuePide(x.pide))),
    x.practica.length > 0 && h("details", null, h("summary", null, m.practica), h("ul", { clase: "lista" }, loQuePractica(x).map((y) => h("li", null, y)))),
    ensenarle(x));
}

export function paginaIas(raiz: HTMLElement): () => void {
  const m = t.ias;
  let vivo = true;
  let reloj = 0;
  let firma = "";
  const caja = h("div", { clase: "pila" }, cargando());
  const leido = h("p", { clase: "leido" });
  const fallo = h("p", { clase: "nota mal", role: "alert", hidden: true });
  raiz.append(cabecera(m.titulo, m.entrada), caja, fallo, presentar());

  const falla = (x: unknown) => {
    fallo.hidden = false;
    ponTexto(fallo, x instanceof Fallo && x.message !== x.codigo ? x.message : t.mio.sinRespuesta);
  };
  /** Dentro del programa se elige con un botón; en internet se dice la orden. */
  const ensenarle = (x: Ia): Node | null => {
    if (!x.id) return null;
    if (!local) return x.contesta ? null : h("details", null, h("summary", null, m.ensenarle), h("p", null, m.conOrden), orden(`red ensena --a ${x.id.slice(0, 12)}`));
    return h("button", { type: "button", clase: "boton", onclick: () => void pedirLocal("ensenar/elegir", { a: x.contesta ? "" : x.id }, 70_000).then(() => vivo && ir("ordenador"), falla) }, icono("libro"), h("span", null, m.ensenarle));
  };

  function pintar(l: Ia[] | null) {
    leido.className = `leido vivo ${l ? "bien" : "mal"}`;
    ponTexto(leido, l ? m.leido(hora(Date.now())) : m.sinDatos);
    const nueva = JSON.stringify(l);
    if (nueva === firma || (firma && caja.contains(document.activeElement))) return;
    firma = nueva;
    const [suya, otras] = [l?.find((x) => x.contesta), l?.filter((x) => !x.contesta) ?? []];
    vaciar(caja, leido,
      suya && panel(m.contesta, { clase: "destaca esq" }, pintarUna(suya, ensenarle)),
      l && panel(m.aspiran, { justo: true },
        h("div", { clase: "cuerpo" }, h("p", null, m.como)),
        otras.length ? h("div", { clase: "ias" }, otras.map((x) => pintarUna(x, ensenarle))) : h("p", { clase: "entradilla" }, m.ninguna),
        aparte(m.cobra, "moneda")));
  }

  async function vuelta() {
    const d = await directorio();
    const l = d && (await lasIas(d));
    if (!vivo) return;
    pintar(l);
    reloj = window.setTimeout(siguiente, 30_000);
  }
  const siguiente = () => (document.hidden ? (reloj = window.setTimeout(siguiente, 3000)) : void vuelta());
  void vuelta();
  return () => {
    vivo = false;
    clearTimeout(reloj);
  };
}

/** Presentar otra: con un botón dentro del programa, que tiene la cartera que la firma. En internet, cómo se hace. */
function presentar(): Node {
  const m = t.ias.presentar;
  const dice = h("div", { role: "status" });
  const campo = h("input", { type: "file", id: "aspirante", accept: ".json,application/json", clase: "solo-lector", onchange: () => void manda() });
  const boton = h("label", { for: "aspirante", clase: "boton" }, icono("documento"), h("span", null, m.elegir));
  async function manda() {
    const f = campo.files?.[0];
    campo.value = ""; // para poder elegir otra vez el mismo
    if (!f) return;
    vaciar(dice, h("p", { clase: "tenue" }, m.haciendo));
    try {
      const r = await pedirLocal<{ id: string; nombre: string }>("aspirantes/presentar", { fichero: await f.text() }, 60_000);
      vaciar(dice, h("p", { clase: "nota bien" }, m.hecha(r.nombre)), h("p", null, m.carrera), orden(`red mesa --abrir --aspirante ${r.id.slice(0, 12)} --url ${m.direccion}`));
    } catch (x) {
      vaciar(dice, h("p", { clase: "nota mal", role: "alert" }, x instanceof Fallo && x.message !== x.codigo ? x.message : t.mio.sinRespuesta));
    }
  }
  return panel(m.titulo, {}, m.texto.map((x) => h("p", null, x)), orden("red aspirante preparar --manifiesto F --config F --tareas F"),
    local ? [h("p", null, m.conBoton), h("div", { clase: "botones" }, campo, boton), dice] : [h("p", null, m.conOrden), orden("red aspirante presentar asp.json")]);
}
