// Página «Estado»: pregunta a cada puerta desde el navegador y enseña lo que dicen. Nunca inventa.
import { h, ponTexto, s, vaciar } from "../dom.ts";
import { icono } from "../iconos.ts";
import { deIdioma, fechaHora, fechaIso, fechaPlazo, fraseDe, hora, numero, t } from "../idioma.ts";
import { modeloDeHoy } from "../modelo.ts";
import { esPrueba, leerSituacion, type Lectura, PLAZOS } from "../moneda.ts";
import { aparte, cabecera, cargando, corta, dato, fichaModelo, panel, rato, seccion, seEnvia } from "../piezas.ts";
import { type Directorio, directorio } from "../red/directorio.ts";
import { json } from "../red/pedir.ts";
import { type Leido, leerServidores } from "../red/puertas.ts";
import type { Red } from "../red/tipos.ts";

type Contenido = Parameters<typeof h>[2];

/** Una cantidad o un instante. Más allá no hay fechas: quien lo manda no dice nada que se pueda enseñar. */
const num = (x: unknown): number | null => (typeof x === "number" && x >= 0 && x <= 8.64e15 ? x : null);
/** Los primeros de una lista que llega de fuera, si de verdad es una lista. */
const pocos = (x: unknown, n: number): any[] => (Array.isArray(x) ? x.slice(0, n) : []);

/** El número más alto de los que han contestado. No se suman: un ordenador habla con varias puertas. */
export function maximo(l: Leido[], saca: (v: any) => unknown): number | null {
  const n = l.map((x) => (x.v ? num(saca(x.v)) : null)).filter((x): x is number => x !== null);
  return n.length ? Math.max(...n) : null;
}

/** Cuántos puestos no son nuestros. Si no dicen lo mismo, el número más bajo: no se presume de más. null = no lo dicen. */
export function ajenos(l: Leido[]): number | null {
  const n = l.map((x) => num(x.v?.control?.puestos_ajenos)).filter((x): x is number => x !== null && x <= 9);
  return n.length ? Math.min(...n) : null;
}

export interface Averia {
  ms: number;
  fin_ms: number | null | undefined; // null = sigue
  texto: string;
}

/**
 * Las averías que cuentan las puertas, dichas con frases nuestras: su texto libre podría ser cualquier cosa. La misma la
 * ven varias, cada una a su hora: las que empiezan casi a la vez salen una sola vez, y sigue abierta si alguna lo dice.
 */
export function averias(l: Leido[]): Averia[] {
  const r: Averia[] = [];
  const todas = l.flatMap((x) => pocos(x.v?.incidencias, 50)).filter((a) => num(a?.ms) !== null).sort((a, b) => a.ms - b.ms);
  for (const a of todas) {
    const puesto = /^El puesto ([1-9]) /.exec(String(a.texto));
    const texto = puesto ? t.estado.averiaPuesto(Number(puesto[1])) : t.estado.averiaOtra;
    const fin_ms = a.fin_ms === null ? null : num(a.fin_ms) ?? undefined;
    const misma = r.find((x) => x.texto === texto && a.ms - x.ms < 5 * 60_000);
    if (!misma) r.push({ ms: a.ms, fin_ms, texto });
    else if (misma.fin_ms !== null) misma.fin_ms = fin_ms === null ? null : Math.max(misma.fin_ms ?? 0, fin_ms ?? 0) || undefined;
  }
  return r;
}

/** Los que examinan a la IA o los que le enseñan. nuestros y otros deben salir de la misma puerta para que cuadren. */
export function ordenadores(l: Leido[], cuales: "ordenadores" | "ensenan" = "ordenadores"): { nuestros: number; otros: number } | null {
  const v = l
    .map((x) => ({ nuestros: num(x.v?.[cuales]?.nuestros), otros: num(x.v?.[cuales]?.otros) }))
    .filter((x): x is { nuestros: number; otros: number } => x.nuestros !== null && x.otros !== null)
    .sort((a, b) => b.nuestros + b.otros - (a.nuestros + a.otros));
  return v[0] ?? null;
}

export interface Puesto {
  dir: string; // quien lo ocupa
  nuestro: boolean | null; // null = no se sabe
  enLinea: boolean | null; // null = nadie lo dice
  desde: number | null;
  hasta: number | null;
  callado: number | null; // su última señal
  ganado: boolean; // lo pidió con su trabajo
}

/**
 * Quién tiene cada uno de los nueve puestos, según las puertas: cambian de manos. Manda lo que dicen las que leen la
 * red pública («aviso» = no puede). Es de otra persona si lo dicen y no es una dirección de las nuestras; si no dicen
 * lo mismo, se enseña la nuestra: no se presume de más. Las puertas antiguas solo dicen la dirección.
 */
export function puestosDe(red: Red, l: Leido[]): Puesto[] {
  const propias = new Set(red.cuentas_empresa); // los nueve primeros no son nuestros por ser los primeros: pueden haber salido de un sorteo
  const alDia = l.filter((x) => x.v && !x.v.control?.aviso);
  const dichos = (alDia.length ? alDia : l)
    .flatMap((x) => pocos(x.v?.puestos, 9))
    .filter((p) => /^0x[0-9a-f]{40}$/i.test(p?.dir))
    .map((p) => ({ ...p, dir: p.dir.toLowerCase() as string }));
  return Array.from({ length: 9 }, (_, i) => {
    const suyos = dichos.filter((p) => (Number.isInteger(p.silla) ? p.silla : red.puestos.findIndex((x) => x.dir === p.dir)) === i);
    const p = suyos.find((x) => propias.has(x.dir)) ?? suyos[0];
    return {
      dir: p?.dir ?? "",
      nuestro: p ? propias.has(p.dir) || (typeof p.empresa === "boolean" ? p.empresa : null) : null,
      enLinea: p ? suyos.some((x) => x.dir === p.dir && x.en_linea === true) : null, // basta con que lo vea una puerta
      desde: num(p?.desde_ms), hasta: num(p?.caduca_ms), callado: num(p?.callado_desde_ms), ganado: p?.merito === true,
    };
  });
}

const n0 = (x: number | null) => (x === null ? null : numero(x));

const senal = (bien: boolean) =>
  h("span", { clase: `senal ${bien ? "bien" : "mal"}` }, icono(bien ? "bien" : "mal", "icono pequeno"), bien ? t.estado.enLinea : t.estado.noContesta);

function pintarCifras(d: Directorio, l: Leido[]): Node {
  const e = t.estado;
  const examinan = ordenadores(l);
  const ensenan = ordenadores(l, "ensenan");
  const uno = (x: typeof examinan) => (x ? x.nuestros + x.otros : 0);
  const o = examinan || ensenan ? { nuestros: (examinan?.nuestros ?? 0) + (ensenan?.nuestros ?? 0), otros: (examinan?.otros ?? 0) + (ensenan?.otros ?? 0) } : null;
  const total = uno(o);
  const paso = maximo(l, (v) => v.ensenan?.paso);
  const contestan = maximo(l, (v) => (Array.isArray(v.contestadores) ? v.contestadores.filter((x: any) => x?.en_linea === true).length : null));
  const deOtros = h("i");
  deOtros.style.width = `${total ? (100 * o!.otros) / total : 0}%`;
  return h("section", { clase: "panel esq" },
    h("dl", { clase: "cifras" },
      dato(e.ordenadores, o && numero(total), o && h("span", null, h("span", { clase: "medidor", "aria-hidden": "true" }, deOtros), e.ordenadoresDetalle(numero(o.nuestros), numero(o.otros))), "grande"),
      dato(e.ensenan, ensenan && numero(uno(ensenan)), ensenan && paso !== null ? e.ensenanDetalle(numero(paso)) : null),
      dato(e.examinan, examinan && numero(uno(examinan))),
      dato(e.tareas, n0(maximo(l, (v) => v.hoy?.tareas))),
      dato(e.repasos, n0(maximo(l, (v) => v.hoy?.repasos))),
      d.red.contestadores.length > 0 && dato(e.contestan, contestan === null ? null : t.deTantos(numero(contestan), numero(d.red.contestadores.length)), e.contestanDetalle), // si la página no trae ninguno, «0 de 0» parecería que no contesta nadie
      dato(e.preguntas, n0(maximo(l, (v) => v.hoy?.preguntas)), e.preguntasDetalle)),
    aparte(e.hoyNota));
}

function pintarServidores(l: Leido[]): Node {
  const e = t.estado;
  return h("ul", { clase: "filas" }, l.map((x) => h("li", null,
    h("span", { clase: "crece" }, h("strong", null, new URL(x.url).host),
      h("small", null, [
        x.ms !== null && e.tarda(numero(x.ms)),
        typeof x.v?.version === "string" && /^[\w.+-]{1,20}$/.test(x.v.version) && e.version(x.v.version),
        typeof x.v?.puerta?.responsable === "string" && e.lleva(x.v.puerta.responsable.slice(0, 80)),
      ].filter(Boolean).join(" · "))),
    senal(x.ms !== null))));
}

const celda = (n: number, clase: string) => s("svg", { clase: `celda ${clase}`, viewBox: "0 0 44 50", "aria-hidden": "true", focusable: "false" },
  s("path", { d: "M22 2L42 13.5v23L22 48 2 36.5v-23z" }), s("text", { x: 22, y: 31, "text-anchor": "middle" }, n));

function pintarPuestos(red: Red, l: Leido[]): Node {
  const e = t.estado;
  const fuera = ajenos(l);
  const deQuien = (p: Puesto) => (p.nuestro === null ? t.sinDatos : p.nuestro ? e.nuestro : e.deOtra);
  const silencio = Date.now() - 60 * red.perfil.dia * 1000; // el contrato deja pedir un puesto que lleva 60 días sin dar señales
  const plazo = (p: Puesto) => [
    p.ganado && e.ganado,
    p.callado !== null && p.callado < silencio ? e.callado(fechaPlazo(p.callado))
      : p.hasta !== null ? (p.hasta > Date.now() ? e.hasta : e.caduco)(fechaPlazo(p.hasta)) : p.desde !== null && e.desde(fechaPlazo(p.desde)),
  ].filter(Boolean).join(". ");
  return panel(e.puestos, { justo: true, extra: h("span", { clase: "tenue" }, fuera === null ? t.sinDatos : e.puestosAjenos(fuera)) },
    h("ol", { clase: "puestos" }, puestosDe(red, l).map((p, i) => h("li", null,
      celda(i + 1, p.enLinea === null ? "" : p.enLinea ? "bien" : "mal"),
      h("div", null,
        h("p", null, h("strong", { clase: p.nuestro === false ? "ajeno" : "" }, h("span", { clase: "solo-lector" }, `${e.puestoN(i + 1)}: `), deQuien(p)), p.enLinea !== null && senal(p.enLinea)),
        h("p", null, p.dir && h("code", { title: p.dir }, corta(p.dir)), h("span", null, plazo(p))))))),
    aparte(`${e.puestosDetalle} ${e.puestosCambian}`),
    l.some((x) => x.v) && l.every((x) => !x.v || x.v.control?.aviso) && aparte(e.puestosViejos, "aviso"));
}

/** Lo que se pagó por enseñar en una semana, o null si no se sabe. Lo cuenta una puerta: puede venir cualquier cosa. */
export function porEnsenar(x: any): { parte: number; carteras: number; mejora: number | null } | null {
  const y = x?.ensenar;
  const n = num(y?.cuentas);
  const bien = (u: unknown): u is string => typeof u === "string" && /^\d{1,40}$/.test(u);
  if (n === null || !bien(y.u) || !bien(x.u) || BigInt(x.u) === 0n || BigInt(y.u) > BigInt(x.u)) return null;
  const m = num(y.mejora);
  return { parte: Number((BigInt(y.u) * 1000n) / BigInt(x.u)) / 10, carteras: n, mejora: m === null ? null : m / 1000 };
}

function pintarSemanas(red: Red, l: Leido[], moneda: Lectura | null): Node {
  const e = t.estado;
  const con = l.map((x) => pocos(x.v?.epocas, 20)).sort((a, b) => b.length - a.length)[0] ?? [];
  const buenos = con.filter((x) => num(x?.epoca) !== null).slice(0, 12);
  const c = (nombre: string, x: unknown) => h("td", { clase: "cifra", "data-nombre": `${nombre}: ` }, n0(num(x)) ?? h("span", { clase: "tenue" }, t.sinDatos));
  const deEnsenar = (x: any) => {
    const y = ["ventana", "pagada"].includes(x.estado) ? porEnsenar(x) : null;
    return y && h("small", null, y.parte ? e.porEnsenar(numero(y.parte, 1), y.carteras, y.mejora === null ? null : numero(y.mejora, 2)) : e.sinPorEnsenar);
  };
  const [semana, espera, freno] = PLAZOS.map((d) => rato(red, d));
  return panel(e.semanas, { justo: true },
    !buenos.length ? h("p", { clase: "entradilla" }, e.sinSemanas) : h("div", { clase: "tabla", tabindex: "0", role: "region", "aria-label": e.semanas },
      h("table", { clase: "semanas" },
        h("thead", null, h("tr", null, h("th", { scope: "col" }, e.semana), h("th", { scope: "col" }, e.situacion), h("th", { scope: "col", clase: "cifra" }, e.ejercicios), h("th", { scope: "col", clase: "cifra" }, e.cuentas))),
        h("tbody", null, buenos.map((x) => h("tr", null,
          h("th", { scope: "row", "data-nombre": `${e.semana} ` }, numero(x.epoca)),
          h("td", null, fraseDe(e.situaciones, x.estado) || t.sinDatos, num(x.ms) !== null && h("small", null, fechaHora(x.ms)), deEnsenar(x)),
          c(e.ejercicios, x.tareas), c(e.cuentas, x.cuentas)))))),
    aparte(e.semanasNota(semana!, espera!, freno!)),
    moneda && aparte([seEnvia(red, moneda), " ", h("a", { href: "#/moneda" }, e.verMoneda)], "moneda"));
}

function sucesos(l: any[], vacio: string): Node {
  if (!l.length) return h("p", { clase: "tenue" }, vacio);
  return h("ul", { clase: "filas sucesos" }, l.slice(0, 20).map((x) => h("li", null,
    h("span", { clase: "crece" },
      h("small", null, x.fecha ? fechaIso(x.fecha) : num(x.ms) !== null ? fechaHora(x.ms) : t.sinDatos,
        num(x.fin_ms) !== null ? ` – ${hora(x.fin_ms)}` : x.fin_ms === null && !x.fecha ? ` · ${t.estado.sigue}` : ""),
      h("span", null, deIdioma(x.texto)),
      x.resultado && h("span", null, h("strong", null, `${t.estado.resultado}: `), deIdioma(x.resultado))))));
}

/** Lo que pasaría si faltáramos: se escribe a mano en hechos.json. */
function pintarSinEmpresa(x: any, ciertos: (l: any) => string[], ninguno: boolean): Node {
  const e = t.estado;
  const lista = (titulo: string, l: unknown, ic: string) => [h("h3", null, titulo),
    h("ul", { clase: `puntos ${ic}` }, ciertos(l).map((p) => h("li", null, icono(ic), h("span", null, p))))];
  return h("section", { clase: "panel destaca esq aun-no" }, h("div", { clase: "partido" },
    h("div", null, h("h2", null, e.sinEmpresa), h("p", { clase: "gran-frase" }, deIdioma((ninguno && x.frase_ajena) || x.frase)), h("p", null, deIdioma(x.nota))),
    h("div", null, lista(e.seguiria, x.sigue, "bien"), lista(e.pararia, x.para, "mal"))));
}

export function paginaEstado(raiz: HTMLElement): () => void {
  const e = t.estado;
  let vivo = true;
  let reloj = 0;
  const vivoCaja = h("div", { clase: "pila" }, cargando());
  const mano = h("div", { clase: "pila" });
  const modelo = h("div", null, h("p", null, t.cargando));
  raiz.append(cabecera(e.titulo, e.entrada), vivoCaja, mano);
  let hechos: any = null;
  let vivos: Leido[] = []; // lo último que contestaron las puertas
  let moneda: Lectura | null = null;
  let red: Red | null = null;
  let firma = ""; // para no volver a pintar lo mismo: movería el foco y la selección
  const leido = h("p", { clase: "leido" });

  function pintar(d: Directorio, l: Leido[]) {
    const bien = l.filter((x) => x.v);
    leido.className = `leido vivo ${bien.length ? "bien" : "mal"}`;
    ponTexto(leido, bien.length ? e.leido(hora(Date.now()), bien.length, l.length) : e.ninguno);
    const nueva = JSON.stringify([moneda, l.map((x) => [x.url, x.v && { ...x.v, ahora_ms: 0, turno: 0 }])]);
    if (nueva === firma || (firma && vivoCaja.contains(document.activeElement))) return;
    firma = nueva;
    vaciar(vivoCaja,
      leido,
      pintarCifras(d, l),
      h("div", { clase: "rejilla con-lado parejo" }, seccion(e.servidores, pintarServidores(l)), seccion(t.como.modeloHoy, modelo)),
      pintarPuestos(d.red, l),
      pintarSemanas(d.red, l, moneda));
    vivos = l;
    red = d.red;
    pintarMano();
  }

  function pintarMano() {
    // Solo se afirma lo que dice un dato. Sin él, «todavía no»; y si no se sabe (undefined), «sin datos».
    const fuera = ajenos(vivos);
    const algunoNuestro = fuera === null ? undefined : fuera < 9; // una red puede nacer con los nueve de otra gente
    const hay: Record<string, boolean | undefined> = {
      red: red !== null, definitiva: red !== null && !esPrueba(red), puestos: fuera === 0, claves: hechos?.datos?.claves_version === 3,
      cerrada: moneda?.estado === "cerrada" || (moneda && ["anunciada", "abierta"].includes(moneda.estado) ? false : undefined),
      sin_pagos: moneda?.ultima === undefined ? undefined : moneda.ultima === null && algunoNuestro !== false,
      copia: algunoNuestro && !(red && !esPrueba(red)) ? undefined : algunoNuestro, servidores: algunoNuestro,
      arbitro: red ? red.arbitros.length > 0 : undefined, equipos: red ? red.contestadores.length > 0 : undefined,
    };
    const vale = (si?: string) => !si || (si[0] === "!" ? hay[si.slice(1)] === false : hay[si]);
    const deHoy = (c: any): string => {
      if (!c.si || hay[c.si]) return deIdioma(c.hoy);
      if (c.si === "puestos" && fuera) return e.puestosAjenos(fuera);
      return c.no && hay[c.si] === false ? deIdioma(c.no) : red ? t.sinDatos : e.sinRed;
    };
    const ciertos = (l: any): string[] => pocos(l, 12).filter((p) => vale(p?.si)).map(deIdioma);
    const puntosDe = (c: any): string[] => {
      const l = ciertos(c.puntos);
      return l.length ? l : [e.sinRed];
    };
    const junta = (k: string, otras: any[] = []) => {
      const vistos = new Set<string>();
      return [...(Array.isArray(hechos?.[k]) ? hechos[k] : []), ...otras]
        .filter((x) => {
          const c = `${x.ms ?? x.fecha}|${deIdioma(x.texto)}`;
          return vistos.has(c) ? false : vistos.add(c);
        })
        .sort((a, b) => (b.ms ?? Date.parse(b.fecha)) - (a.ms ?? Date.parse(a.fecha)));
    };
    const clases = Array.isArray(hechos?.clases) ? hechos.clases : [];
    const control = Array.isArray(hechos?.control) ? hechos.control : [];
    // Lo que ya no controla nadie en especial, o ya no es nuestro, se ha terminado: no se dice cuándo terminará.
    const acabado = (c: any): boolean => (c.fuera ? (fuera ?? 0) >= c.fuera : c.si === "puestos" ? fuera === 9 : hay[c.si] === false && Boolean(c.no) && (c.si !== "claves" || (fuera ?? 0) >= 7));
    const finDe = (c: any) => (acabado(c) ? null : c.fin);
    const termina = (c: any): Contenido => (finDe(c) ? deIdioma(c.fin) : c.sin_fin ? [h("strong", null, `${e.noTermina}. `), deIdioma(c.sin_fin)] : e.deNadie);
    vaciar(mano,
      clases.length > 0 && panel(e.realTitulo, { justo: true, extra: hechos.revisado && h("span", { clase: "tenue" }, e.revisado(fechaIso(hechos.revisado))) },
        h("div", { clase: "clases" }, clases.map((c: any) => h("div", { clase: `clase ${c.clase}` },
          h("h3", null, (e.clases as Record<string, string>)[c.clase] ?? c.clase),
          h("ul", { clase: "frases" }, puntosDe(c).map((p) => h("li", null, p))))))),
      control.length > 0 && panel(e.controlTitulo, { justo: true }, h("p", { clase: "entradilla" }, e.controlEntrada),
        h("table", { clase: "control" },
          h("thead", null, h("tr", null, [e.parte, e.hoy, `${e.termina}…`].map((x) => h("th", { scope: "col" }, x)))),
          h("tbody", null, control.map((c: any) => h("tr", null,
            h("th", { scope: "row" }, deIdioma(c.parte)),
            h("td", { "data-nombre": `${e.hoy}: ` }, deHoy(c)),
            h("td", { "data-nombre": finDe(c) ? `${e.termina} ` : null }, termina(c))))))),
      hechos?.sin_empresa && red && pintarSinEmpresa(hechos.sin_empresa, ciertos, fuera === 9),
      h("div", { clase: "dos" },
        seccion(e.simulacros, h("p", { clase: "tenue" }, e.simulacrosNota), sucesos(junta("simulacros"), e.sinSimulacros)),
        seccion(e.incidencias, sucesos(junta("incidencias", averias(vivos)), e.sinIncidencias))));
  }

  async function vuelta() {
    const d = await directorio();
    if (!vivo) return;
    if (!d) vaciar(vivoCaja, h("div", { clase: "vacio" }, h("strong", null, e.sinRed), h("p", null, e.sinRedNota)));
    else {
      const lee = leerSituacion(d.red); // la red pública puede tardar más que los servidores: no se espera por ella
      const l = await leerServidores(d);
      if (!vivo) return;
      pintar(d, l);
      const [m, s] = await Promise.all([modeloDeHoy(d), lee]);
      if (!vivo) return;
      vaciar(modelo, fichaModelo(m));
      moneda = s;
      pintar(d, l);
    }
    if (vivo) reloj = window.setTimeout(siguiente, 15_000);
  }
  const siguiente = () => (document.hidden ? (reloj = window.setTimeout(siguiente, 3000)) : void vuelta());

  void json("hechos.json", 8000).catch(() => null).then((v) => {
    hechos = v;
    if (vivo) pintarMano();
  });
  void vuelta();
  return () => {
    vivo = false;
    clearTimeout(reloj);
  };
}
