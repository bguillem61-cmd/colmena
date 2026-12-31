// «Enseñar a la IA», dentro de «Mi ordenador»: el ordenador entrena a la IA de la red con su tarjeta gráfica. Lo que se enseña sale de `ensenar`
// en /local/estado (API_LOCAL.md, apartado 12). Donde no se puede, el mismo sitio dice por qué.
import { dialogo } from "../dialogo.ts";
import { h, ponTexto, vaciar } from "../dom.ts";
import { icono } from "../iconos.ts";
import { duracion, idioma, numero, t, tamano } from "../idioma.ts";
import type { Ensenable, EnsenarLocal, EstadoLocal } from "../local.ts";
import { aparte, dato, panel } from "../piezas.ts";
import { loQuePide } from "./ias.ts";

export const AVISO_ENSENAR = "2026-12-30";
const ICONOS = ["enchufe", "bajar", "ordenador", "libro", "moneda", "ojo", "documento", "info"]; // en el orden de t.mio.ensenar.antes.puntos

export type OrdenEnsenar = "empezar" | "pausar" | "seguir" | "parar" | "borrar";

export interface VistaEnsenar {
  titular: string;
  texto: string[];
  /** La razón que da el programa, en español. */
  detalle: string;
  /** Lo hecho, si hay algo que contar. */
  cuenta: [nombre: string, valor: string][];
  botones: OrdenEnsenar[];
  mal: boolean;
}

/** A cuál se enseña, de las que se pueden elegir. */
export const elegida = (x: EnsenarLocal): Ensenable | undefined => x.cuales?.find((c) => c.id === (x.a ?? "")) ?? x.cuales?.[0];

/** Qué se dice y qué se puede pulsar en cada momento. null: este programa no enseña, o aún no se sabe si el ordenador puede. */
export function vistaEnsenar(e: EstadoLocal): VistaEnsenar | null {
  const x = e.ensenar;
  const m = t.mio.ensenar;
  if (!x || !e.funciones?.includes("ensenar")) return null;
  const v = (titular: string, texto: string[], botones: OrdenEnsenar[], mas: Partial<VistaEnsenar> = {}): VistaEnsenar =>
    ({ titular, texto: texto.filter(Boolean), detalle: "", cuenta: [], botones, mal: false, ...mas });
  const total = x.total;
  const c = x.carrera;
  const cuenta: VistaEnsenar["cuenta"] = c || total?.dentro || total?.repasos
    ? [[m.dentro, numero(total?.dentro ?? 0)], ...(c ? [[m.pendientes, numero(Math.max(0, c.aportes - c.dentro))] as [string, string]] : []), [m.repasos, numero(total?.repasos ?? 0)],
      ...(total?.fichas ? [[m.fichas, numero(total.fichas)] as [string, string]] : [])]
    : [];
  const borrar: OrdenEnsenar[] = x.bajado > 1e9 ? ["borrar"] : [];
  if (!x.puede && !x.encendido) {
    if (e.sistema && e.sistema !== "linux") return v(m.soloLinux, [m.otraCosa], [], { cuenta });
    const pide = x.cuales && x.cuales.length > 1 ? "" : loQuePide(elegida(x)?.pide ?? { tarjeta_gb: 24, memoria_gb: 32 }); // si se puede elegir, ya lo dice la lista
    return v(m.noPuede, [pide, m.otraCosa], borrar, { detalle: x.motivo, cuenta });
  }
  if (x.fase === "parando") return v(m.fases.parando!, [m.despues.parando!], [], { cuenta });
  if (!x.encendido) {
    if (x.error) return v(m.fases.error!, [], ["empezar", ...borrar], { detalle: x.error, cuenta, mal: true });
    return v(m.fases.parado!, [m.que, x.con_memoria ? m.despacio : ""], ["empezar", ...borrar], { cuenta });
  }
  if (x.fase === "pausado") return v(m.fases.pausado!, [m.despues.pausado!], ["seguir", "parar"], { cuenta });
  const botones: OrdenEnsenar[] = ["pausar", "parar"];
  if (x.fase === "error") return v(m.fases.error!, [m.despues.error!], botones, { detalle: x.error, cuenta, mal: true });
  const p = x.progreso;
  if (x.fase === "esperando" && !c) return v(m.sinCarrera, [m.sinCarreraTexto], botones, { cuenta });
  if (x.fase === "esperando" && x.detalle === "turno") return v(m.turno, [m.turnoTexto], botones, { cuenta });
  return v(m.fases[x.fase] ?? m.fases.preparando!, [
    p?.total ? `${t.mio.bajado(tamano(p.hechos), tamano(p.total))}. ${p.quedan_s ? t.mio.faltan(duracion(p.quedan_s)) : ""}`.trim() : "",
    m.despues[x.fase] ?? "",
    c?.no_paga ? m.noPaga : "",
  ], botones, { cuenta });
}

/** El aviso de antes de empezar. Dice si se ha aceptado. */
export async function avisoEnsenar(): Promise<boolean> {
  const a = t.mio.ensenar.antes;
  return (await dialogo<boolean>(a.titulo, () => [h("ul", { clase: "puntos" }, a.puntos.map((x, i) => h("li", null, icono(ICONOS[i]!), h("span", null, x))))], [
    { texto: a.no, valor: false },
    { texto: a.si, valor: true, clase: "principal" },
  ])) === true;
}

/** El panel. Los botones son siempre los mismos y solo se enseñan o se esconden: así lo demás puede cambiar aunque uno tenga el foco. */
export function montarEnsenar(al: (o: OrdenEnsenar) => void, elegir: (id: string) => void) {
  const m = t.mio.ensenar;
  const iconos: Record<OrdenEnsenar, string> = { empezar: "libro", seguir: "seguir", pausar: "pausa", parar: "parar", borrar: "mal" };
  const dice = h("div", { role: "status" });
  const avance = h("div");
  const fallo = h("div", { role: "alert" });
  const nota = h("div");
  const cuenta = h("div");
  const botones = (Object.keys(iconos) as OrdenEnsenar[]).map((o) => {
    const texto = h("span", null, o === "borrar" ? "" : m.botones[o]);
    const b = h("button", { type: "button", clase: `boton${o === "empezar" || o === "seguir" ? " principal" : o === "borrar" ? " enlace" : ""}`, hidden: true, onclick: () => al(o) }, icono(iconos[o]), texto);
    return { o, b, texto };
  });
  const fila = h("div", { clase: "botones" }, botones.map((x) => x.b));
  const lista = h("select", { id: "ensenar-a", onchange: () => elegir(lista.value) });
  const pide = h("small");
  const aCual = h("p", { clase: "a-cual", hidden: true }, h("label", { for: "ensenar-a" }, m.aCual), lista, pide, h("a", { href: "#/ias" }, m.verlas));
  const caja = panel(m.titulo, { id: "ensenar", justo: true }, h("div", { clase: "cuerpo" }, dice, avance, fallo, aCual, fila, nota), cuenta);
  caja.hidden = true;
  const antes = new Map<HTMLElement, string>();
  const pon = (en: HTMLElement, datos: unknown, hijos: () => Parameters<typeof vaciar>[1]) => {
    const ahora = JSON.stringify(datos) ?? "";
    if (antes.get(en) === ahora) return;
    antes.set(en, ahora);
    vaciar(en, hijos());
    en.hidden = en.childElementCount === 0; // vacío no ocupa sitio
  };
  return {
    caja,
    /** ocupado apaga los botones mientras se hace lo pulsado; mal es lo que ha contestado el programa si no ha podido. */
    pinta(e: EstadoLocal, ocupado: boolean, mal: string) {
      const v = vistaEnsenar(e);
      caja.hidden = !v;
      if (!v) return;
      const x = e.ensenar!;
      const p = x.progreso;
      // Lo que cuenta el programa está en español: en inglés solo se enseña si es la razón de que no se pueda.
      const razon = v.detalle && (idioma === "es" || v.mal || !x.puede) ? v.detalle : "";
      pon(dice, [v.titular, v.texto, razon, v.mal], () => [h("p", null, h("strong", null, v.titular)),
        razon && h("p", { lang: "es", clase: v.mal ? "senal mal" : undefined }, v.mal && icono("mal", "icono pequeno"), h("span", null, razon)), v.texto.map((y) => h("p", { clase: "tenue" }, y))]);
      const cuales = x.cuales ?? [];
      const suya = elegida(x);
      aCual.hidden = cuales.length < 2 || !suya;
      if (suya && document.activeElement !== lista) {
        const clave = JSON.stringify(cuales.map((c) => [c.id, c.nombre]));
        if (lista.dataset.son !== clave) {
          lista.dataset.son = clave;
          vaciar(lista, cuales.map((c) => h("option", { value: c.id }, c.id ? c.nombre : m.laDeLaRed(c.nombre))));
        }
        lista.value = suya.id;
      }
      lista.disabled = ocupado || x.encendido || x.fase === "parando";
      if (suya) ponTexto(pide, [loQuePide(suya.pide), suya.bytes ? m.ocupa(tamano(suya.bytes)) : "", suya.id ? t.ias.cobra : ""].filter(Boolean).join(" "));
      pon(avance, p, () => (p?.total ? h("progress", { max: 100, value: String((100 * p.hechos) / p.total), "aria-label": v.titular }) : null));
      pon(fallo, mal, () => mal && h("p", { clase: "nota mal" }, mal));
      pon(nota, x.encendido, () => x.encendido && aparte(m.tarjeta));
      pon(cuenta, v.cuenta, () => v.cuenta.length > 0 && h("dl", { clase: "marcador partes" }, v.cuenta.map(([n, y]) => dato(n, y))));
      const tenia = botones.some(({ b }) => b === document.activeElement);
      for (const { o, b, texto } of botones) {
        b.hidden = !v.botones.includes(o);
        b.disabled = ocupado;
        if (o === "borrar") ponTexto(texto, m.borrar(tamano(x.bajado)));
      }
      fila.hidden = v.botones.length === 0;
      const activo = document.activeElement as HTMLButtonElement | null;
      if (tenia && !ocupado && (!activo || activo.hidden || activo === (document.body as HTMLElement))) botones.find(({ b }) => !b.hidden)?.b.focus({ preventScroll: true });
    },
  };
}
