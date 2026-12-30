// El trozo de «Preguntar» para gastar monedas. Solo se enseña dentro del programa y cuando la
// pregunta va a salir a la red. Vive bajo el campo de escribir, así que ocupa poco: el interruptor, lo que hay y
// una ventana para recargar. La explicación se abre sola al encenderlo y se recoge al preguntar.
import type { Turno } from "../charla.ts";
import { dialogo } from "../dialogo.ts";
import { h, ponTexto } from "../dom.ts";
import { leerMonedas, type Monedas, monedasYa, recargar, usarMonedas } from "../gastar.ts";
import { icono } from "../iconos.ts";
import { monedas, t } from "../idioma.ts";
import { gasto, leerSituacion } from "../moneda.ts";
import { ficha } from "../piezas.ts";
import { directorio } from "../red/directorio.ts";
import { Fallo } from "../red/pedir.ts";

const CANTIDADES = [1, 5, 20];
const UNA = 10n ** 18n;
const cuantas = (x: string | null) => (x === null ? t.sinDatos : monedas(x));
const frase = (x: unknown, defecto: string) => (x instanceof Fallo && x.message && x.message !== x.codigo ? x.message : defecto);

/** Lo que se dice debajo de una respuesta: lo que ha gastado o, si ha ido sin gastar, por qué. */
export function avisoGasto(x: Turno): Node | null {
  const m = t.preguntar.monedas;
  if (x.gastadas) return h("p", { clase: "gasto" }, icono("moneda"), m.gasto(monedas(BigInt(x.gastadas) * 5n * 10n ** 14n)));
  return !x.haciendo && typeof x.sinPagar === "string" ? h("p", { clase: "nota" }, `${m.sinGastar} ${x.sinPagar}`.trim()) : null;
}

export interface ZonaMonedas {
  nodo: HTMLElement;
  /** Enseña u oculta la zona entera: con «Solo en mi ordenador» no hay cola que adelantar. */
  ver(si: boolean): void;
  /** Vuelve a leer lo que hay, por ejemplo al acabar una respuesta. */
  refrescar(): void;
  soltar(): void;
}

export function zonaMonedas(): ZonaMonedas {
  const m = t.preguntar.monedas;
  let vivo = true;
  let visible = false;
  let ocupado = false;
  let reloj = 0;
  const casilla = h("input", {
    type: "checkbox", role: "switch", id: "usar-monedas",
    onchange: () => {
      const si = casilla.checked;
      casilla.disabled = true;
      void usarMonedas(si).then(() => (di(""), explicar(si))).catch((x) => {
        casilla.checked = !si;
        di(frase(x, t.mio.ajustes.noGuardado), "mal");
      }).finally(() => {
        casilla.disabled = false;
        pintar(monedasYa());
        casilla.focus();
      });
    },
  });
  const credito = h("dd");
  const tuyas = h("dd");
  const boton = h("button", { type: "button", clase: "boton menudo", onclick: () => void pedirRecarga() }, m.recargar);
  const info = h("button", { type: "button", clase: "boton menudo", title: m.quePasa, "aria-label": m.quePasa, "aria-expanded": "false", "aria-controls": "explica-monedas", onclick: () => explicar(explica.hidden !== false) }, icono("info"));
  const destino = h("p", null, t.moneda.gasto.no_se);
  const explica = h("div", { id: "explica-monedas", clase: "explica", hidden: true }, h("p", null, m.explica, " ", m.cuanto), destino, h("p", null, m.publico));
  void directorio().then(async (d) => d && ponTexto(destino, t.moneda.gasto[gasto(d.red, await leerSituacion(d.red))]));
  const cuerpo = h("div", { clase: "mi-cartera" },
    h("dl", null, h("div", null, h("dt", null, m.credito), credito), h("div", null, h("dt", null, m.tuyas), tuyas)), info, boton);
  const aviso = h("p", { clase: "nota", role: "status", hidden: true });
  const nodo = h("div", { clase: "gastar", hidden: true },
    h("label", { clase: "interruptor" }, casilla, h("span", { clase: "riel", "aria-hidden": "true" }), h("span", null, m.usar)),
    cuerpo, aviso, explica);

  function di(texto: string, clase = "") {
    aviso.hidden = !texto;
    aviso.className = `nota ${clase}`;
    ponTexto(aviso, texto);
  }

  function explicar(si: boolean) {
    explica.hidden = !si;
    info.setAttribute("aria-expanded", String(si));
  }

  async function pedirRecarga() {
    const x = monedasYa();
    let n = 1; // la menor: no se puede deshacer
    const confirma = h("p", { "aria-live": "polite" }, m.confirmar(n));
    const si = await dialogo<boolean>(m.titulo, () => [
      ficha([[m.tuyas, cuantas(x.saldo)], [m.credito, cuantas(x.credito)]]),
      h("fieldset", null, h("legend", null, m.cuantas), h("div", { clase: "segmentos" }, CANTIDADES.map((c) => h("label", null,
        h("input", {
          type: "radio", name: "cantidad", value: c, marcado: c === n, disabled: BigInt(x.saldo ?? 0) < BigInt(c) * UNA,
          onchange: () => ponTexto(confirma, m.confirmar((n = c))),
        }), h("span", null, c))))),
      h("p", { clase: "tenue" }, m.cuanto, " ", destino.textContent),
      h("div", { clase: "nota con-icono" }, icono("aviso"), confirma),
    ], [
      { texto: t.cancelar, valor: false },
      { texto: m.si, valor: true, clase: "principal" },
    ]);
    if (!si || ocupado) return;
    ocupado = true;
    pintar(monedasYa());
    di(m.recargando);
    try {
      await recargar(n);
      di(m.recargada, "bien");
    } catch (e) {
      di(frase(e, m.noRecarga), "mal");
    }
    ocupado = false;
    refrescar();
  }

  function pintar(x: Monedas) {
    if (!vivo) return;
    nodo.hidden = !visible || !x.puede;
    if (!casilla.disabled) casilla.checked = x.usar;
    cuerpo.hidden = !x.usar;
    if (!x.usar) explicar(false);
    ponTexto(credito, cuantas(x.credito));
    ponTexto(tuyas, cuantas(x.saldo));
    boton.disabled = ocupado || x.saldo === null || BigInt(x.saldo) < UNA;
  }

  function refrescar() {
    clearTimeout(reloj);
    if (!vivo || !visible) return;
    void leerMonedas().then(pintar).finally(() => {
      if (vivo && visible) reloj = window.setTimeout(refrescar, document.hidden ? 60_000 : 10_000);
    });
  }

  return {
    nodo,
    ver(si) {
      visible = si;
      nodo.closest("form")!.onsubmit = () => {
        explicar(false); // al preguntar, sitio para la respuesta
        if (!ocupado) di("");
      };
      pintar(monedasYa());
      refrescar();
    },
    refrescar,
    soltar() {
      vivo = false;
      clearTimeout(reloj);
    },
  };
}
