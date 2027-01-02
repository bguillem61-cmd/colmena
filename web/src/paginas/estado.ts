// Página «Estado»: pregunta a cada puerta desde el navegador y enseña lo que dicen. Nunca inventa: lo que todavía no se sabe se dice,
// y lo que cuenta un solo servidor no sale arriba. Cada caja se pinta por su lado (cambia, en piezas.ts).
import { enFrase } from "../ajenos.ts";
import { h, ponTexto } from "../dom.ts";
import { icono } from "../iconos.ts";
import { deIdioma, fechaHora, fechaIso, fechaPlazo, fraseDe, hora, numero, t } from "../idioma.ts";
import { local } from "../local.ts";
import { modeloDeHoy } from "../modelo.ts";
import { esPrueba, leerSituacion, type Lectura, pagoDe, PLAZOS, proxima } from "../moneda.ts";
import { juzgar, type Momento } from "../momento.ts";
import { aparte, cabecera, cambia, cargando, celda, cifraViva, coloca, corta, fichaModelo, panalVivo, plegadoVivo, porCelda, rato, seEnvia, sello } from "../piezas.ts";
import { CABEN, quienes } from "../red/contestadores.ts";
import { type Directorio, directorio, noHayRed } from "../red/directorio.ts";
import { principio } from "../red/nombres.ts";
import { json } from "../red/pedir.ts";
import { cifra, confirmado, type Leido, leerServidores, semanasDe } from "../red/puertas.ts";
import { type Modelo, type Red, servidorDe } from "../red/tipos.ts";

type Contenido = Parameters<typeof h>[2];

/** Una cantidad o un instante. Más allá no hay fechas: quien lo manda no dice nada que se pueda enseñar. */
const num = (x: unknown): number | null => (typeof x === "number" && x >= 0 && x <= 8.64e15 ? x : null);
/** Los primeros de una lista que llega de fuera, si de verdad es una lista. */
const pocos = (x: unknown, n: number): any[] => (Array.isArray(x) ? x.slice(0, n) : []);

/** Cuántos puestos no son nuestros. Si no dicen lo mismo, el número más bajo: no se presume de más. null = no lo dicen. */
export function ajenos(l: Leido[]): number | null {
  const n = l.map((x) => num(x.v?.control?.puestos_ajenos)).filter((x): x is number => x !== null && x <= 9);
  return n.length ? Math.min(...n) : null;
}

export interface Averia {
  ms: number;
  fin_ms: number | null | undefined; // null = sigue
  /** De qué puesto hablan. null: de otra cosa; su texto podría ser cualquiera, y no se enseña. */
  puesto: number | null;
  /** En una semana hay más de una carrera con trabajo: qué semana, qué puestos las abrieron y el de la que vale (hayVarias, cmd/red/notas_solas.go). */
  carreras: { semana: number; puestos: number[]; vale: number } | null;
  /** Cuántos servidores distintos la cuentan, y cuántos de ellos dicen que sigue. */
  cuentan: number;
  siguen: number;
}

const A_LA_VEZ = 5 * 60_000; // dos que empiezan con menos diferencia son la misma

/**
 * Las averías que cuentan las puertas. La misma la ven varias, cada una a su hora: las que empiezan casi a la vez salen una sola vez, y sigue
 * abierta si alguna lo dice. La que empieza en el futuro no es una avería: taparía a las de verdad.
 */
export function averias(l: Leido[], ahora = Date.now()): Averia[] {
  const r: (Averia & { de: Set<string>; aun: Set<string> })[] = [];
  const todas = l.flatMap((x) => pocos(x.v?.incidencias, 50).map((a) => ({ a, de: servidorDe(x.url) })))
    .filter(({ a }) => num(a?.ms) !== null && a.ms <= ahora + A_LA_VEZ).sort((x, y) => x.a.ms - y.a.ms);
  for (const { a, de } of todas) {
    const n = /^El puesto ([1-9]) /.exec(String(a.texto));
    const puesto = n && Number(n[1]);
    const v = /en la semana (\d{1,5}) hay \d+ carreras con trabajo: ([^;]*?)\. Vale la primera, la del puesto ([1-9])\b/.exec(String(a.texto).slice(0, 2000));
    const carreras = v && { semana: Number(v[1]), puestos: [...new Set([...v[2]!.matchAll(/ puesto ([1-9])\b/g)].map((y) => Number(y[1])))].sort(), vale: Number(v[3]) };
    const fin_ms = a.fin_ms === null ? null : num(a.fin_ms) ?? undefined;
    let x = r.find((y) => y.puesto === puesto && y.carreras?.semana === carreras?.semana && (carreras !== null || a.ms - y.ms < A_LA_VEZ)); // de las carreras de una semana cada servidor se entera a su hora
    if (!x) r.push((x = { ms: a.ms, fin_ms, puesto, carreras, cuentan: 0, siguen: 0, de: new Set(), aun: new Set() }));
    else if (x.fin_ms !== null) x.fin_ms = fin_ms === null ? null : Math.max(x.fin_ms ?? 0, fin_ms ?? 0) || undefined;
    x.de.add(de);
    if (fin_ms === null) x.aun.add(de);
  }
  return r.map(({ de, aun, ...x }) => ({ ...x, cuentan: de.size, siguen: aun.size }));
}

/** Con una frase nuestra. */
const comoAveria = (x: Averia, sigue: boolean): string => (x.carreras ? t.estado.averiaCarreras(x.carreras.semana, x.carreras.puestos.slice(0, -1).join(", "), x.carreras.puestos.at(-1)!, x.carreras.vale, x.cuentan > 1, sigue) : x.puesto ? t.estado.averiaPuesto(x.puesto, x.cuentan > 1, sigue) : t.estado.averiaOtra(x.cuentan > 1, sigue));

/** Los que examinan a la IA o los que le enseñan, hasta donde llegan al menos dos servidores. nuestros y otros salen del mismo para que cuadren. */
export const ordenadores = (l: Leido[], cuales: "ordenadores" | "ensenan" = "ordenadores"): { nuestros: number; otros: number } | null =>
  confirmado(l, (v) => {
    const [nuestros, otros] = [num(v[cuales]?.nuestros), num(v[cuales]?.otros)];
    return nuestros === null || otros === null || !Number.isInteger(nuestros + otros) ? null : { nuestros, otros };
  }, (x) => x.nuestros + x.otros);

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

const senal = (bien: boolean) =>
  h("span", { clase: `senal ${bien ? "bien" : "mal"}` }, icono(bien ? "bien" : "mal", "icono pequeno"), bien ? t.estado.enLinea : t.estado.noContesta);

// --- Las semanas ---

/** Cómo va una semana: el color de su celda y cómo se dice. */
const COMO_VA: Record<string, [color: string, como: keyof typeof t.estado.comoVan]> = {
  pagada: ["bien", "pagada"], ventana: ["medio", "camino"], espera: ["medio", "camino"], abierta: ["ahora", "abierta"], sin_informe: ["mal", "nadie"], frenada: ["mal", "frenada"],
};
const comoVa = (x: any) => (typeof x?.estado === "string" && Object.prototype.hasOwnProperty.call(COMO_VA, x.estado) ? COMO_VA[x.estado]! : null);
const SEMANAS_VISTAS = 7;

/** Las que se dibujan, de la más antigua a la más nueva. */
const dibujadas = (semanas: any[]): any[] => semanas.filter(comoVa).slice(0, SEMANAS_VISTAS).reverse();

/** Lo mismo que se dibuja, dicho con palabras: una frase por cada manera de ir, con su color. Vale siempre, haya las que haya. */
export function enPalabras(semanas: any[]): [color: string, frase: string][] {
  const e = t.estado;
  const por = new Map<string, { color: string; l: number[] }>();
  for (const x of dibujadas(semanas)) {
    const [color, como] = comoVa(x)!;
    por.set(como, { color, l: [...(por.get(como)?.l ?? []), x.epoca] });
  }
  return [...por].map(([como, { color, l }]) => {
    const [primera, ultima] = [l[0]!, l.at(-1)!];
    const cuales = l.length === 1 ? numero(primera) : ultima - primera === l.length - 1 ? e.semanasSeguidas(numero(primera), numero(ultima)) : e.semanasSueltas(l.slice(0, -1).map((n) => numero(n)).join(", "), numero(ultima));
    return [color, `${cuales}, ${(e.comoVan as Record<string, string[]>)[como]![l.length > 1 ? 1 : 0]}`];
  });
}

interface Ensenado {
  parte: number;
  carteras: number;
  mejora: number | null;
}

/** Qué parte de las monedas de una semana, x, fue por lo que dice y. null si no se sabe: lo cuenta una puerta, y puede venir cualquier cosa. */
function parteDe(x: any, y: any): Ensenado | null {
  const n = num(y?.cuentas);
  const bien = (u: unknown): u is string => typeof u === "string" && /^\d{1,40}$/.test(u);
  if (n === null || !bien(y.u) || !bien(x.u) || BigInt(x.u) === 0n || BigInt(y.u) > BigInt(x.u)) return null;
  const m = num(y.mejora);
  return { parte: Number((BigInt(y.u) * 1000n) / BigInt(x.u)) / 10, carteras: n, mejora: m === null ? null : m / 1000 };
}

/** Lo que se pagó en una semana por enseñar a la IA de la red. */
export const porEnsenar = (x: any): Ensenado | null => parteDe(x, x?.ensenar);
/** Y por enseñar a otra que la superó, si la hubo. */
export const porLaQueSupero = (x: any): Ensenado | null => parteDe(x, x?.ensenar?.aspirante);

export type Pagos =
  | { como: "sin_moneda" | "aun_no" | "no_se_sabe" | "cargando" }
  | { como: "tarde" | "nadie" | "cerrada"; semana: number }
  | { como: "al_dia"; semana: number; carteras: number };

/**
 * Si siguen los pagos: la red pública dice cuál fue la última semana cerrada, y los servidores, si en ella cobró alguien. Una semana también se
 * cierra sin pagar a nadie: entonces no siguen. Una semana de retraso se perdona. semanas: null = los servidores todavía no han contestado.
 */
export function pagosDe(red: Red, m: Lectura | null, semanas: any[] | null, ahora = Date.now() / 1000): Pagos {
  if (!red.contratos.moneda) return { como: "sin_moneda" };
  if (!m) return { como: "cargando" };
  if (m.ultima === undefined) return { como: "no_se_sabe" };
  const toca = proxima(red, m.ultima, ahora);
  if (ahora > pagoDe(red, toca) + 7 * red.perfil.dia) return { como: "tarde", semana: toca };
  if (m.ultima === null) return { como: "aun_no" };
  if (!semanas) return { como: "cargando" };
  const semana = m.ultima;
  const x = semanas.find((y) => y.epoca === semana);
  const carteras = num(x?.cuentas) ?? 0;
  return x?.estado === "pagada" && carteras > 0 ? { como: "al_dia", semana, carteras } : { como: x?.estado === "sin_informe" ? "nadie" : "cerrada", semana };
}

// --- Lo primero: las dos preguntas que se hace quien entra aquí ---

type Como = "bien" | "mal" | "";
type Respuesta = [como: Como, corta: string, porque?: string];

/** Si se puede preguntar. null: todavía no se sabe. */
function sePuede(m: Momento | null): Respuesta {
  const e = t.estado;
  if (!m) return ["", t.cargando];
  switch (m.puede) {
    case "lista": case "elegir": return ["bien", e.si, e.puedeSi(Math.min(m.contestan, CABEN))]; // no salen más de una vez
    case "sin_conexion": return ["mal", e.no, t.sinConexion];
    case "sin_servidores": return ["", e.noSeSabe, e.puedeSinServidores];
    case "no_coincide": return ["mal", e.no, e.puedeNoCoincide];
    default: return ["mal", e.no, e.puedeNadie];
  }
}

function siguenLosPagos(red: Red, p: Pagos): Respuesta {
  const e = t.estado;
  switch (p.como) {
    case "cargando": return ["", t.cargando];
    case "sin_moneda": return ["", e.todaviaNo, e.pagosSinMoneda];
    case "aun_no": return ["", e.todaviaNo, e.pagosAunNo(fechaPlazo(pagoDe(red, 0) * 1000))];
    case "no_se_sabe": return ["", e.noSeSabe, e.pagosNoSe];
    case "tarde": return ["mal", e.pagosTardan, e.pagosTarde(numero(p.semana))];
    case "nadie": return ["mal", e.pagosLaUltimaNo, e.pagosNadie(numero(p.semana), red.perfil.min_nodos_pago)];
    case "cerrada": return ["", e.noSeSabe, e.pagosCerrada(numero(p.semana))];
    case "al_dia": return ["bien", e.si, e.pagosAlDia(numero(p.semana), p.carteras, numero(p.carteras))];
  }
}

const respuesta = (pregunta: string, [como, corta, porque]: Respuesta) =>
  h("div", { clase: como },
    h("dt", null, pregunta),
    h("dd", null, h("i", { "aria-hidden": "true" }, icono(como === "mal" ? "mal" : como ? "bien" : "reloj")), h("strong", null, corta), porque && h("small", null, porque)));

/** Las semanas, en una línea de celdas: lo que se dibuja y lo que se lee debajo es lo mismo, y lo de debajo hace de leyenda. */
function filaDeSemanas(semanas: any[]): Node | null {
  const l = dibujadas(semanas);
  return l.length ? h("div", { clase: "las-semanas" },
    h("dt", null, t.estado.lasSemanas),
    h("dd", null,
      h("div", { clase: "semanas-dibujo", "aria-hidden": "true" }, l.map((x) => celda(numero(x.epoca), comoVa(x)![0]))),
      h("ul", null, enPalabras(semanas).map(([color, frase]) => h("li", null, celda("", color), frase))))) : null;
}

/** Las averías abiertas que ven dos servidores distintos, arriba del todo: lo malo se ve sin buscarlo. Una sola puerta podría inventársela. */
function averiaAbierta(l: Averia[], sePregunta: boolean, ver: () => void): Node | null {
  const e = t.estado;
  const abiertas = l.filter((x) => x.siguen > 1);
  const a = abiertas.at(-1);
  return a ? h("div", { clase: "nota mal con-icono averia", role: "note" }, icono("aviso"),
    h("p", null, h("strong", null, `${e.averiaAbierta} `), [comoAveria(a, true), e.averiaDesde(fechaHora(a.ms)), abiertas.length > 1 && e.averiaMas(abiertas.length - 1), (a.puesto || a.carreras) && sePregunta && e.averiaIgual].filter(Boolean).join(" "), " ",
      h("button", { type: "button", clase: "boton enlace", onclick: ver }, e.averiaVer))) : null;
}

// --- La red, dibujada ---

/** La red de ahora: una celda por cada uno que ayuda, y la cifra. No se rehace: si entra otro, se enciende la suya. */
function redViva() {
  const e = t.estado;
  const dibujo = panalVivo();
  const total = cifraViva();
  const [ensenan, examinan, ejercicios] = [cifraViva(), cifraViva(), cifraViva()];
  const nota = h("p");
  const hecho = (x: ReturnType<typeof cifraViva>, nombre: string, color = "") => h("li", null, color && celda("", color), x.nodo, h("span", null, nombre));
  const otros = [hecho(ensenan, e.ensenan, "bien"), hecho(examinan, e.examinan, "suave"), hecho(ejercicios, e.ejerciciosHoy)];
  const hechos = h("ul", { clase: "hechos" }, h("li", null, total.nodo, " ", h("span", null, e.ayudando)), otros);
  const laTuya = h("span", null, e.tuCelda);
  dibujo.poner(0, 0);
  return {
    nodo: h("section", { clase: "red-viva cosmos esq" }, h("h2", { clase: "solo-lector" }, e.red), sello(e.enDirecto), dibujo.nodo, hechos,
      h("div", { clase: "la-siguiente" }, nota, h("a", { href: local ? "#/ordenador" : "#/ayudar", clase: "boton principal hondo" }, laTuya, icono("flecha")))),
    /** l: null = todavía no ha contestado ningún servidor. */
    poner(l: Leido[] | null): void {
      const suma = (x: { nuestros: number; otros: number } | null) => (x ? x.nuestros + x.otros : 0);
      const [a, b] = l ? [ordenadores(l, "ensenan"), ordenadores(l)] : [null, null];
      const n = a || b ? suma(a) + suma(b) : null;
      const hoy = l && cifra(l, (v) => v.hoy?.tareas);
      dibujo.poner(suma(a), suma(b));
      hechos.hidden = !n; // sin nadie, o sin saberlo, no hay cifras: lo dice una frase, al lado del botón
      otros[2]!.hidden = !hoy;
      hechos.classList.toggle("sin-hoy", !hoy);
      total.poner(n);
      ensenan.poner(a ? suma(a) : null);
      examinan.poner(b ? suma(b) : null);
      ejercicios.poner(hoy);
      const nuestros = (n ?? 0) - (a?.otros ?? 0) - (b?.otros ?? 0);
      nota.className = n ? "" : "sola";
      ponTexto(nota, n ? `${e.celda(porCelda(n))} ${e.deQuienes(nuestros, numero(nuestros))}` : n === 0 ? e.nadieAyuda : l ? e.sinCifras : e.mirando);
      ponTexto(laTuya, n === 0 ? e.tuCeldaPrimera : e.tuCelda);
    },
  };
}

const colorPuesto = (p: Puesto) => (p.enLinea === null ? "" : p.enLinea ? "bien" : "mal");

/** El dibujo de los nueve y lo que quiere decir. */
function losNueve(nueve: Puesto[], fuera: number | null, sinCadena: boolean): Contenido {
  const e = t.estado;
  const sabe = nueve.some((p) => p.enLinea !== null);
  return [
    h("div", { clase: "puestos-dibujo", "aria-hidden": "true" }, nueve.map((p, i) => celda(i + 1, `${colorPuesto(p)} ${p.nuestro ? "propio" : ""}`))),
    h("div", { clase: "dicen" },
      h("p", null, h("strong", null, sabe ? e.puestosContestan(nueve.filter((p) => p.enLinea).length) : e.noSeSabeAhora), " ", fuera !== null && e.puestosAjenos(fuera), fuera !== null && fuera > 0 && fuera < 9 && ` ${e.puestosGrises}`),
      h("p", { clase: "tenue" }, e.puestosDetalle),
      sinCadena && aparte(e.puestosViejos, "aviso")),
  ];
}

function unoAUno(red: Red, nueve: Puesto[]): Contenido {
  const e = t.estado;
  const deQuien = (p: Puesto) => (p.nuestro === null ? t.sinDatos : p.nuestro ? e.nuestro : e.deOtra);
  const silencio = Date.now() - 60 * red.perfil.dia * 1000; // el contrato deja pedir un puesto que lleva 60 días sin dar señales
  const plazo = (p: Puesto) => [
    p.ganado && e.ganado,
    p.callado !== null && p.callado < silencio ? e.callado(fechaPlazo(p.callado))
      : p.hasta !== null ? (p.hasta > Date.now() ? e.hasta : e.caduco)(fechaPlazo(p.hasta)) : p.desde !== null && e.desde(fechaPlazo(p.desde)),
  ].filter(Boolean).join(". ");
  return [
    h("ol", { clase: "puestos" }, nueve.map((p, i) => h("li", null,
      celda(i + 1, colorPuesto(p)),
      h("div", null,
        h("p", null, h("strong", { clase: p.nuestro === false ? "ajeno" : "" }, h("span", { clase: "solo-lector" }, `${e.puestoN(i + 1)}: `), deQuien(p)), p.enLinea !== null && senal(p.enLinea)),
        h("p", null, p.dir && h("code", { title: p.dir }, corta(p.dir)), h("span", null, plazo(p))))))),
    h("p", { clase: "tenue" }, e.puestosCambian),
  ];
}

function tablaDeSemanas(red: Red, semanas: any[], paso: number | null, moneda: Lectura | null): Contenido {
  const e = t.estado;
  const [semana, espera, freno] = PLAZOS.map((d) => rato(red, d));
  const c = (nombre: string, x: unknown) => h("td", { clase: "cifra", "data-nombre": `${nombre}: ` }, num(x) === null ? h("span", { clase: "tenue" }, t.sinDatos) : numero(num(x)!));
  /** Lo que hay que contar de una semana, debajo de su fila: por dónde va, o lo que se pagó por enseñar a la IA de la red y a la que la superó. */
  const mas = (x: any): string => {
    if (x.estado === "abierta") return paso === null ? "" : e.vaPorElPaso(numero(paso));
    if (!["ventana", "pagada"].includes(x.estado)) return "";
    const [suya, otra] = [porEnsenar(x), porLaQueSupero(x)];
    return [
      suya && (suya.parte > 0 || !otra?.parte) && (suya.parte ? e.porEnsenar(numero(suya.parte, 1), suya.carteras, suya.mejora === null ? null : numero(suya.mejora, 2)) : e.sinPorEnsenar),
      !!otra?.parte && e.porEnsenarAOtra(numero(otra.parte, 1), otra.carteras),
    ].filter(Boolean).join(" ");
  };
  return [
    semanas.length > 0 && h("div", { clase: "tabla", tabindex: "0", role: "region", "aria-label": e.semanas },
      h("table", { clase: "semanas" },
        h("thead", null, h("tr", null, h("th", { scope: "col" }, e.semana), h("th", { scope: "col" }, e.situacion), h("th", { scope: "col", clase: "cifra" }, e.ejercicios), h("th", { scope: "col", clase: "cifra" }, e.cuentas))),
        h("tbody", null, semanas.map((x) => [h("tr", null,
          h("th", { scope: "row", "data-nombre": `${e.semana} ` }, numero(x.epoca)),
          h("td", null, fraseDe(e.situaciones, x.estado) || t.sinDatos, num(x.ms) !== null && h("small", null, fechaHora(x.ms))),
          c(e.ejercicios, x.tareas), c(e.cuentas, x.cuentas)),
          mas(x) && h("tr", { clase: "y-ademas" }, h("td", { colspan: 4 }, mas(x)))])))),
    h("p", { clase: "tenue" }, e.semanasNota(semana!, espera!, freno!)),
    moneda && h("p", { clase: "tenue" }, seEnvia(red, moneda), " ", h("a", { href: "#/moneda" }, e.verMoneda)),
  ];
}

const listaDeServidores = (l: Leido[]): Node => {
  const e = t.estado;
  return h("ul", { clase: "filas" }, l.map((x) => h("li", null,
    h("span", { clase: "crece" }, h("strong", null, new URL(x.url).host),
      h("small", null, [
        typeof x.v?.puerta?.responsable === "string" && x.v.puerta.responsable.trim() && e.lleva(enFrase({ responsable: x.v.puerta.responsable, id: new URL(x.url).host })),
        x.ms !== null && (x.ms < 1500 ? e.alMomento : e.tarda(numero(x.ms / 1000))), // en segundos enteros: lo demás cambia en cada lectura y no dice nada
        typeof x.v?.version === "string" && /^[\w.+-]{1,20}$/.test(x.v.version) && e.version(x.v.version),
      ].filter(Boolean).join(" · "))),
    senal(x.ms !== null))));
};

/** Una avería o un simulacro, con su fecha. Si acaba otro día, se dice cuál. */
function sucesos(l: any[], vacio: string): Node {
  if (!l.length) return h("p", { clase: "tenue" }, vacio);
  const dia = (ms: number) => new Date(ms).toDateString();
  const fin = (x: any) => (num(x.fin_ms) !== null ? ` – ${(dia(x.ms) === dia(x.fin_ms) ? hora : fechaHora)(x.fin_ms)}` : x.fin_ms === null && !x.fecha ? ` · ${t.estado.sigue}` : "");
  return h("ul", { clase: "filas sucesos" }, l.slice(0, 20).map((x) => h("li", null,
    h("span", { clase: "crece" },
      h("small", null, x.fecha ? fechaIso(x.fecha) : num(x.ms) !== null ? fechaHora(x.ms) : t.sinDatos, fin(x)),
      h("span", null, deIdioma(x.texto)),
      x.resultado && h("span", null, h("strong", null, `${t.estado.resultado}: `), deIdioma(x.resultado))))));
}

/** hechos.json está escrito para la red de verdad. En una de prueba los días de la red duran menos, y un plazo de siete se dice con lo que dura allí: es el que hay para parar algo malo. */
export function conSuReloj(hechos: any, red: Red | null): any {
  if (!hechos || !red || red.perfil.dia >= 86_400) return hechos;
  return JSON.parse(JSON.stringify(hechos).replace(/\b7 (?:días|days)\b/g, rato(red, 7)));
}

/** Un plegado de los que salen de hechos.json: su conclusión y lo de dentro. */
interface Doblado {
  frase: Contenido;
  dentro: Contenido;
  mal?: boolean;
}

/** Por qué no hay nada que enseñar: o todavía no hay ninguna red, o no se llega a quien lo sabe. */
const sinNada = (): string => (noHayRed() ? t.estado.sinRed : t.estado.noLlego);

/**
 * Las partes de la red de la empresa o de nadie, y lo demás que se escribe a mano en hechos.json. Solo se afirma lo que dice un dato.
 * vivos: null = hay red, pero todavía no ha contestado ningún servidor.
 */
function deHechos(hechos: any, red: Red | null, sinAbrir: boolean, vivos: Leido[] | null, moneda: Lectura | null, vistas: Averia[]): Partial<Record<"sinEmpresa" | "control" | "real" | "averias", Doblado>> {
  const e = t.estado;
  const esperando = red !== null && vivos === null;
  const nadie = red !== null && vivos !== null && !vivos.some((x) => x.v); // no contesta ningún servidor
  const fuera = ajenos(vivos ?? []);
  const algunoNuestro = fuera === null ? undefined : fuera < 9; // una red puede nacer con los nueve de otra gente
  // Sin el dato, «todavía no»; y si no se sabe (undefined), «sin datos».
  const hay: Record<string, boolean | undefined> = {
    red: red !== null, definitiva: red !== null && !esPrueba(red), puestos: fuera === 0, claves: hechos?.datos?.claves_version === 3,
    cerrada: moneda?.estado === "cerrada" || (moneda && ["anunciada", "abierta"].includes(moneda.estado) ? false : undefined),
    sin_pagos: moneda?.ultima === undefined ? undefined : moneda.ultima === null && algunoNuestro !== false,
    copia: algunoNuestro && !(red && !esPrueba(red)) ? undefined : algunoNuestro, servidores: algunoNuestro,
    arbitro: red ? red.arbitros.length > 0 : undefined, equipos: red ? red.contestadores.length > 0 : undefined,
  };
  const vale = (si?: string) => !si || (si[0] === "!" ? hay[si.slice(1)] === false : hay[si]);
  const nunca = moneda?.estado === "caduca"; // una de prueba no se abre: ahí no decide nadie
  const deHoy = (c: any): string => {
    if (!c.si || hay[c.si]) return deIdioma(c.hoy);
    if (c.si === "cerrada" && nunca) return t.moneda.estados.caduca.frase;
    if (c.si === "puestos" && fuera) return e.puestosAjenos(fuera);
    return c.no && hay[c.si] === false ? deIdioma(c.no) : t.sinDatos;
  };
  const ciertos = (l: any): string[] => pocos(l, 12).filter((p) => vale(p?.si)).map(deIdioma);
  const junta = (k: string, otras: any[] = []) => {
    const vistos = new Set<string>();
    return [...(Array.isArray(hechos?.[k]) ? hechos[k] : []), ...otras]
      .filter((x) => {
        const c = `${x.ms ?? x.fecha}|${deIdioma(x.texto)}`;
        return vistos.has(c) ? false : vistos.add(c);
      })
      .sort((a, b) => (b.ms ?? Date.parse(b.fecha)) - (a.ms ?? Date.parse(a.fecha)));
  };
  const clases: any[] = Array.isArray(hechos?.clases) ? hechos.clases : [];
  const control: any[] = Array.isArray(hechos?.control) ? hechos.control : [];
  // Lo que ya no controla la empresa se ha terminado: no se dice cuándo terminará.
  const acabado = (c: any): boolean => (c.si === "cerrada" && nunca) || (c.fuera ? (fuera ?? 0) >= c.fuera : c.si === "puestos" ? fuera === 9 : hay[c.si] === false && Boolean(c.no) && (c.si !== "claves" || (fuera ?? 0) >= 7));
  const finDe = (c: any) => (acabado(c) ? null : c.fin);
  const termina = (c: any): Contenido => (finDe(c) ? deIdioma(c.fin) : c.sin_fin ? [h("strong", null, `${e.noTermina}. `), deIdioma(c.sin_fin)] : e.yaNoEmpresa);
  const yaNo = control.filter((c) => !finDe(c) && !c.sin_fin).length;
  const puntos = clases.map((c) => ({ c, l: ciertos(c.puntos) }));
  const reales = puntos.find((x) => x.c.clase === "real")?.l.length ?? 0;
  const falta = clases.find((c) => c.clase === "falta")?.resumen;
  const simulacros = junta("simulacros");
  const rotas = junta("incidencias", vistas.map((a) => ({ ms: a.ms, fin_ms: a.fin_ms, texto: comoAveria(a, a.fin_ms === null), deUno: a.siguen < 2 })));
  const abiertas = rotas.filter((x) => x.fin_ms === null);
  const deUno = abiertas.filter((x) => x.deUno).length;
  const s = hechos?.sin_empresa;
  const lista = (titulo: string, l: unknown, ic: string) => [h("h3", null, titulo), h("ul", { clase: `puntos ${ic}` }, ciertos(l).map((p) => h("li", null, icono(ic), h("span", null, p))))];
  const r: ReturnType<typeof deHechos> = {
    averias: {
      frase: esperando ? t.cargando : [nadie ? e.averiasNoSe : e.averiasResumen(abiertas.length - deUno, deUno, rotas.length), hechos && e.simulacrosHechos(simulacros.length)].filter(Boolean).join(" "),
      mal: abiertas.length > deUno,
      dentro: [h("h3", null, e.incidencias), nadie && !rotas.length ? h("p", { clase: "tenue" }, e.noSeSabeAhora) : sucesos(rotas, e.sinIncidencias),
        h("h3", null, e.simulacros), h("p", { clase: "tenue" }, e.simulacrosNota), sucesos(simulacros, hechos ? e.sinSimulacros : e.noSeSabeAhora)],
    },
  };
  if (s && red) r.sinEmpresa = {
    frase: esperando ? t.cargando : fuera === null ? e.noSeSabeAhora : deIdioma((fuera === 9 && s.frase_ajena) || s.frase),
    dentro: esperando ? cargando() : [
      h("div", { clase: "partido" }, h("div", null, lista(e.seguiria, s.sigue, "bien")), h("div", null, lista(e.pararia, s.para, "mal"))),
      h("p", { clase: "tenue" }, deIdioma(s.nota))],
  };
  // Sin red todavía no controla nadie nada: se cuenta cómo nacerá. Si es que no se llega a ella, no se dice ni una cosa ni la otra.
  if (!red && sinAbrir) r.control = {
    frase: e.controlNace,
    dentro: [h("p", null, e.controlNaceNota), h("table", { clase: "control" },
      h("thead", null, h("tr", null, [e.parte, e.primerDia].map((x) => h("th", { scope: "col" }, x)))),
      h("tbody", null, control.filter((c) => c.nace).map((c) => h("tr", null, h("th", { scope: "row" }, deIdioma(c.parte)), h("td", null, deIdioma(c.nace))))))],
  };
  if (control.length && red) r.control = {
    frase: esperando ? t.cargando : fuera === null ? e.noSeSabeAhora : e.controlResumen(yaNo, control.length),
    dentro: esperando ? cargando() : [
      h("p", null, e.controlEntrada),
      h("table", { clase: "control" },
        h("thead", null, h("tr", null, [e.parte, e.hoy, `${e.termina}…`].map((x) => h("th", { scope: "col" }, x)))),
        h("tbody", null, control.map((c) => h("tr", null,
          h("th", { scope: "row" }, deIdioma(c.parte)),
          h("td", { "data-nombre": `${e.hoy}: ` }, deHoy(c)),
          h("td", { "data-nombre": finDe(c) ? `${e.termina} ` : null }, termina(c))))))],
  };
  if (clases.length) r.real = {
    frase: [reales > 0 && e.realResumen(reales), falta && deIdioma(falta)].filter(Boolean).join(" ") || sinNada(),
    dentro: [
      h("div", { clase: "clases" }, puntos.map(({ c, l }) =>
        h("div", { clase: `clase ${c.clase}` }, h("h3", null, (e.clases as Record<string, string>)[c.clase] ?? c.clase), h("span", { clase: "celditas", "aria-hidden": "true" }, l.map(() => celda("", String(c.clase)))), h("ul", { clase: "frases" }, (l.length ? l : [sinNada()]).map((p) => h("li", null, p)))))),
      hechos.revisado && h("p", { clase: "tenue" }, e.revisado(fechaIso(hechos.revisado)))],
  };
  return r;
}

export function paginaEstado(raiz: HTMLElement): () => void {
  const e = t.estado;
  let vivo = true;
  let reloj = 0;
  let hechos: any; // undefined = aún no ha llegado; null = no se ha podido leer
  let d: Directorio | null | undefined; // undefined = todavía no se sabe si hay red
  let vivos: Leido[] | null = null; // lo último que contestaron los servidores; null = todavía nada
  let faltan = 0; // de cuántos no se sabe nada todavía
  let puede: Momento | null = null;
  let moneda: Lectura | null = null;
  let modelo: Modelo | null | undefined;

  const leido = h("p", { clase: "leido vivo" });
  const caja = h("div", { clase: "estado" }, cargando());
  raiz.append(h("div", { clase: "titular-estado" }, cabecera(e.titulo), leido), caja);
  leido.hidden = true;

  const frases = h("dl", { clase: "dos-frases esq" });
  const averia = h("div");
  const primero = h("div", { clase: "lo-primero" }, h("div", { role: "status" }, frases), averia);
  const red = redViva();
  const nueve = h("div", { clase: "cuerpo" });
  const cada = plegadoVivo("puestos", e.puestosUno, {});
  cada.nodo.querySelector("small")!.remove(); // su título ya lo dice todo
  const conLista = () => caja.classList.toggle("con-lista", cada.nodo.open); // abierta es larga: el panal se queda como estaba y acompaña
  cada.nodo.addEventListener("toggle", conLista);
  conLista();
  const pliegues = {
    semanas: plegadoVivo("semanas", e.semanas, { ic: "moneda" }),
    servidores: plegadoVivo("servidores", e.servidores, { ic: "nube" }),
    modelo: plegadoVivo("modelo", e.iaDeHoy, { ic: "ias" }),
    sinEmpresa: plegadoVivo("sin-empresa", e.sinEmpresa, { ic: "casa" }),
    control: plegadoVivo("control", e.controlTitulo, { ic: "llave" }),
    real: plegadoVivo("real", e.realTitulo, { ic: "bien" }),
    averias: plegadoVivo("averias", e.averiasTitulo, { ic: "aviso" }),
  };
  const puestos = h("section", { clase: "panel nueve" }, h("h2", null, e.puestos), nueve, cada.nodo);
  const sinRed = h("div", { clase: "panel esq sin-red" });
  const plegados = h("div", { clase: "plegados en-dos" });

  const verAverias = () => {
    const x = pliegues.averias.nodo;
    x.open = true;
    x.scrollIntoView({ block: "start" });
    x.querySelector("summary")!.focus({ preventScroll: true });
  };

  function pintar(): void {
    if (!vivo || d === undefined) return;
    const vistas = averias(vivos ?? []);
    const escrito = deHechos(conSuReloj(hechos, d?.red ?? null), d?.red ?? null, noHayRed(), vivos, moneda, vistas);
    const suyos = (["sinEmpresa", "control", "real", "averias"] as const).filter((k) => hechos !== undefined && escrito[k]);
    for (const k of suyos) {
      pliegues[k].poner(escrito[k]!.frase, escrito[k]!.dentro);
      pliegues[k].nodo.classList.toggle("con-mal", escrito[k]!.mal === true);
    }
    coloca(plegados, [...(d ? ([pliegues.semanas, pliegues.servidores, pliegues.modelo] as const) : []), ...suyos.map((k) => pliegues[k])].map((x) => x.nodo));
    leido.hidden = !d || !vivos;
    if (!d) {
      cambia(sinRed, celda("", "ahora"), h("strong", null, sinNada()), h("p", null, noHayRed() ? e.sinRedNota : e.noLlegoNota));
      return coloca(caja, [sinRed, plegados]);
    }
    coloca(caja, [primero, red.nodo, puestos, plegados]); // antes de pintar: una cifra que ya se ve sube en el acto
    const semanas = vivos && semanasDe(vivos).slice(0, 12);
    const bien = vivos?.filter((x) => x.v).length ?? 0;
    if (vivos) {
      leido.className = `leido vivo ${bien ? "bien" : "mal"}`;
      ponTexto(leido, bien ? [e.leido(hora(Date.now())), faltan > 0 && e.faltan(faltan)].filter(Boolean).join(" ") : e.ninguno);
    }
    cambia(frases, respuesta(e.puede, sePuede(puede)), respuesta(e.pagos, siguenLosPagos(d.red, pagosDe(d.red, moneda, semanas))), semanas && filaDeSemanas(semanas));
    cambia(averia, averiaAbierta(vistas, puede?.puede === "lista" || puede?.puede === "elegir", verAverias));
    red.poner(vivos);
    const nueves = puestosDe(d.red, vivos ?? []);
    cambia(nueve, vivos ? losNueve(nueves, ajenos(vivos), bien > 0 && vivos.every((x) => !x.v || x.v.control?.aviso)) : cargando());
    cada.poner(null, vivos ? unoAUno(d.red, nueves) : cargando());
    pliegues.semanas.poner(semanas && !semanas.length ? e.noSeSabeAhora : e.semanasResumen(rato(d.red, PLAZOS[1]! + PLAZOS[2]!)),
      semanas ? tablaDeSemanas(d.red, semanas, vivos && cifra(vivos, (v) => v.ensenan?.paso), moneda) : cargando());
    pliegues.servidores.poner(vivos ? [bien ? e.servidoresResumen(bien, vivos.length) : e.ninguno, faltan > 0 && e.faltan(faltan)].filter(Boolean).join(" ") : t.cargando, vivos ? listaDeServidores(vivos) : cargando());
    // «Qwen3.5 4B (Q4_K_M)» y «Alibaba (equipo Qwen)»: lo de dentro del paréntesis, al abrirlo.
    const llano = (x: string) => principio(x, "", 40);
    pliegues.modelo.poner(modelo === undefined ? t.cargando : modelo ? (modelo.origen ? e.iaDe(llano(modelo.nombre), llano(modelo.origen)) : llano(modelo.nombre)) : e.noSeSabeAhora,
      modelo === undefined ? cargando() : modelo ? h("div", null, fichaModelo(modelo)) : h("p", { clase: "tenue" }, e.noSeSabeAhora));
  }

  async function vuelta() {
    const de = await directorio();
    if (!vivo) return;
    d = de;
    pintar();
    if (de) {
      const despues = <T>(p: Promise<T>, pon: (x: T) => void) => p.then((x) => vivo && (pon(x), pintar()), () => {});
      // Cada cosa sale cuando llega, y los servidores, según van contestando: nadie espera al más lento.
      await Promise.all([
        leerServidores(de, (l, n) => {
          [vivos, faltan] = [l, n];
          pintar();
        }).catch(() => {}),
        despues(leerSituacion(de.red), (s) => (moneda = s)),
        despues(modeloDeHoy(de), (m) => (modelo = m)),
        despues(de.contradice ? Promise.resolve(null) : quienes(de), (l) => (puede = juzgar(de, l))),
      ]);
    }
    if (vivo) reloj = window.setTimeout(siguiente, 15_000);
  }
  const siguiente = () => (document.hidden ? (reloj = window.setTimeout(siguiente, 3000)) : void vuelta());

  void json("hechos.json", 8000).catch(() => null).then((v) => {
    hechos = v;
    pintar();
  });
  void vuelta();
  // Al salir de una caja que estaba esperando, se pone al día sin aguardar a la siguiente lectura.
  const alSalir = () => void setTimeout(pintar, 300);
  caja.addEventListener("focusout", alSalir);
  return () => {
    vivo = false;
    clearTimeout(reloj);
  };
}
