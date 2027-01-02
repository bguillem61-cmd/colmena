// La ventana de antes de la primera pregunta: quién contesta, que puede leerla y qué no hay que poner. Es una sola: elegir a quién
// y aceptar es el mismo gesto. También sale al cambiar de persona. Cada una tiene la suya, aunque se llame igual que otra.
import { enFrase, suNombre } from "../ajenos.ts";
import { dialogo } from "../dialogo.ts";
import { h, ponTexto } from "../dom.ts";
import { guardar, leer } from "../guardar.ts";
import { icono } from "../iconos.ts";
import { comillas, duracion, pais, t } from "../idioma.ts";
import { local } from "../local.ts";
import { aQuien, CABEN, elegir, type Lista, type Responsable } from "../red/contestadores.ts";
import { contactoAjeno } from "../red/nombres.ts";

export const VERSION_AVISO = "2027-01-01";

interface Visto {
  v: string;
  responsable: string;
  id?: string;
  ajena?: string | null;
}

/** ajena: quién lleva el servidor que enseña esta página, si no está en la lista que trae ella. */
export const avisoVisto = (r: Responsable, ajena: string | null): boolean => {
  const a = leer<Visto>("aviso");
  return a?.v === VERSION_AVISO && a.responsable === r.nombre && (a.id ?? a.responsable) === r.id && (a.ajena ?? null) === ajena;
};

/** Lo que se sabe de quien se ofrece: el contacto y el código son lo único que distingue a dos que se llaman igual. */
const senas = (r: Responsable): string[] => {
  const q = t.preguntar.quienes;
  return [
    [pais(r.pais), !r.enLinea && q.noEnLinea, r.desde > 0 && q.desde(duracion((Date.now() - r.desde) / 1000))].filter(Boolean).join(" · "),
    [contactoAjeno(r.contacto, comillas), r.deRed ? q.deRed : q.codigo(r.codigo)].filter(Boolean).join(" · "),
  ];
};

/**
 * Enseña la ventana. enviar: al aceptar, la pregunta sale, y el botón lo dice; si no, solo se cambia de ordenador. Devuelve a quien se elige, o null si la
 * persona prefiere no seguir: entonces no se ha mandado nada.
 */
export async function pedirPermiso(l: Lista, ajena: string | null, enviar: boolean, primera = enviar): Promise<Responsable | null> {
  const p = t.preguntar.primera;
  const q = t.preguntar.quienes;
  const ya = aQuien(l);
  const salen = l.hay.filter((r) => r.enLinea || r.deRed).slice(0, CABEN);
  const hay = [...new Set([...salen, ...(ya ? [ya] : [])])];
  if (!hay.length) {
    await dialogo<never>(q.titulo, () => [h("p", null, q.nadie)], [{ texto: t.cerrar, valor: null as never }]);
    return null;
  }
  let quien = ya ?? (hay.length === 1 ? hay[0]! : null); // entre varios, lo dice la persona
  const falta = h("p", { clase: "nota mal", role: "alert" }, p.falta);
  falta.hidden = true;
  const suyo = h("span", null);
  let boton: HTMLButtonElement | null = null;
  const poner = () => {
    if (boton) ponTexto(boton.firstElementChild!, !enviar ? q.elegir : quien ? p.enviarA(enFrase(quien)) : p.enviar);
    ponTexto(suyo, quien?.deRed ? t.preguntar.aviso.guarda : p.ajeno);
  };
  const radios = hay.map((r) =>
    h("input", { type: "radio", name: "quien", value: r.id, marcado: r.id === quien?.id, onchange: () => ((quien = r), (falta.hidden = true), poner()) }));
  const filas = hay.map((r, i) =>
    h("label", { clase: "opcion quien" }, radios[i], h("span", null, h("strong", null, suNombre(r)), senas(r).map((x) => h("small", null, x)), r.parecido && h("small", { clase: "mal" }, q.parecido))));
  const punto = (ic: string, ...x: (Node | string | false)[]) => h("li", null, icono(ic), h("span", null, x));
  const ido = l.elegido && !ya ? q.yaNo(enFrase(l.elegido)) : "";
  const conExtranos = hay.some((r) => !r.deRed);
  const si = await dialogo<boolean>(
    primera ? p.titulo : q.titulo,
    (cerrar) => [h("div", { clase: "zonas-ventana" },
      ido ? h("p", { clase: "ido" }, icono("info"), h("span", null, ido)) : null,
      // Lo que hay que saber va delante de la lista: con mucha gente, detrás no se vería.
      h("ul", { clase: "puntos" }, punto("preguntar", p.ia), h("li", { clase: "ojo" }, icono("aviso"), h("span", null, p.lee, " ", h("strong", null, p.noPongas))), ajena !== null && punto("aviso", p.ajena(ajena && enFrase({ responsable: ajena })))),
      h("div", null, h("fieldset", { clase: "a-elegir" }, h("legend", null, p.cual),
        falta,
        conExtranos && h("p", { clase: "tenue" }, p.cualquiera, hay.length > 1 && hay[0]!.desde > 0 && ` ${p.siDudas}`),
        h("div", { clase: "lista-quien" }, filas))),
      h("details", { clase: "mas" }, h("summary", null, p.mas),
        h("ul", { clase: "puntos" },
          punto("candado", p.cifrada),
          punto("ojo", suyo),
          punto("lupa", p.filtro),
          local ? punto("casa", p.aquiYa) : punto("casa", p.aqui, " ", h("a", { href: "#/ayudar", onclick: () => cerrar(null) }, t.preguntar.aviso.programa)),
          punto("bandera", h("a", { href: "#/privacidad", onclick: () => cerrar(null) }, t.preguntar.aviso.privacidad)))),
      h("p", { clase: "tenue" }, t.preguntar.aviso.edad)),
    ],
    [
      { texto: p.volver, valor: false, clase: "enlace" },
      {
        texto: "", valor: true, clase: "principal con-quien", nodo: (b) => ((boton = b), b.replaceChildren(h("span", null, p.enviar)), poner()),
        vale: () => {
          if (quien) return true;
          falta.hidden = false;
          radios[0]!.focus();
          falta.scrollIntoView({ block: "nearest" });
          return false;
        },
      },
    ],
  );
  if (!si || !quien) return null;
  if (quien.id !== ya?.id || l.elegido === null) await elegir(quien);
  guardar("aviso", { v: VERSION_AVISO, responsable: quien.nombre, id: quien.id, ajena, ms: Date.now() });
  return quien;
}
