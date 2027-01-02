// Página «Ayudar»: lo primero, qué puede hacer TU ordenador. Dices qué tiene y se enciende lo que puede; lo demás cambia con él: qué se baja, qué
// pasa al encenderlo y qué cuesta. Cada cosa en su zona, y lo largo, plegado con su conclusión.
import { deIA, dePrograma } from "../ajenos.ts";
import { alPortapapeles, h, ponTexto } from "../dom.ts";
import { guia } from "../guias.ts";
import { dibujo3d, icono } from "../iconos.ts";
import { fecha, fechaIso, numero, tamano, t } from "../idioma.ts";
import { modeloDeHoy, modeloNormal, pide } from "../modelo.ts";
import { leerSituacion, semanaDe } from "../moneda.ts";
import { cabecera, cambia, celda, comoSeEscribe, deprisa, fuera, llegaLoDeHoy, orden, plegadoVivo, puntos, seEnvia } from "../piezas.ts";
import { directorio, noHayRed } from "../red/directorio.ts";
import { lasIas } from "../red/ias.ts";
import { json } from "../red/pedir.ts";
import { leerServidores } from "../red/puertas.ts";
import type { Modelo } from "../red/tipos.ts";
import { alLlegar } from "../vida.ts";
import { ordenadores } from "./estado.ts";

type Sistema = "windows" | "mac" | "linux";

interface Archivo {
  sistema: Sistema;
  arquitectura: string;
  tipo: "instalador" | "zip" | "deb" | "tar";
  nombre: string;
  url: string;
  bytes: number;
  sha256: string;
  firmado: boolean;
}

interface Descargas {
  version: string;
  fecha: string;
  codigo: string | null;
  /** La han aprobado los nueve puestos: la lista la hace la puerta que enseña la página, y los ficheros los da ella. */
  aprobada: boolean;
  archivos: Archivo[];
}

const urlBuena = (u: unknown): string | null => {
  try {
    const x = new URL(String(u), document.baseURI);
    return x.protocol === "https:" || x.origin === location.origin ? x.href : null;
  } catch {
    return null;
  }
};

/** Solo pasa lo que está completo: sin dirección o sin un SHA-256 entero, no se enseña. */
export function leerDescargas(v: any): Descargas {
  const l: any[] = Array.isArray(v?.archivos) ? v.archivos : [];
  return {
    version: typeof v?.version === "string" ? v.version : "",
    fecha: typeof v?.fecha === "string" ? v.fecha : "",
    codigo: v?.codigo ? urlBuena(v.codigo) : null,
    aprobada: Array.isArray(v?.aprueban) && v.aprueban.includes("puestos"),
    archivos: l.flatMap((a) => {
      const url = a?.url ? urlBuena(a.url) : null;
      if (!url || !["windows", "mac", "linux"].includes(a.sistema) || !/^[0-9a-f]{64}$/.test(a.sha256)) return [];
      return [{
        sistema: a.sistema, arquitectura: String(a.arquitectura ?? ""), nombre: String(a.nombre ?? url.split("/").pop()), url,
        tipo: ["instalador", "zip", "deb", "tar"].includes(a.tipo) ? a.tipo : "zip",
        bytes: Number(a.bytes) || 0, sha256: a.sha256, firmado: a.firmado === true,
      } as Archivo];
    }),
  };
}

// --- Qué puede hacer un ordenador ---

/** Lo que tiene, en gigas, como lo pone en la caja. null: todavía no se ha dicho. tarjeta: la de NVIDIA; 0 si no la hay o no sirve. */
export interface Equipo {
  sistema: Sistema | null;
  memoria: number | null;
  tarjeta: number | null;
}

/** Una IA a la que se puede enseñar, y lo que pide para ello. */
export interface Ensenable {
  nombre: string;
  tarjeta: number;
  memoria: number;
  disco: number;
  deLaRed: boolean;
}

/** si, no, o falta decir algo. */
export type Grado = "si" | "no" | "falta";

declare const REQUISITOS: { nombre: string; usar: number; ensenar: Omit<Ensenable, "nombre" | "deLaRed"> }[]; // de spec/requisitos.json, al construir: lo mismo que pide el programa

/** Las que trae el programa, primero la que pide la misma memoria que la de la red. Valen mientras no contesten los servidores. */
export const deSerie = (m: Modelo): Ensenable[] =>
  REQUISITOS.map((x) => ({ nombre: dePrograma(x.nombre), ...x.ensenar, deLaRed: x.usar === pide(m).memoria })).sort((a, b) => Number(b.deLaRed) - Number(a.deLaRed));

const USAR = 8; // la IA pequeña que trae el programa

/** Las reglas son las del programa: interno/motor/equipo.go (Apto) e interno/ensenar/puede.go (Puede). otra: a cuál puede enseñar, si no es a la de la red. */
export function quePuede(e: Equipo, m: { memoria: number; tarjeta: number | null }, ias: Ensenable[]) {
  const llega = (tiene: number | null, hace: number): Grado => (tiene === null ? "falta" : tiene >= hace ? "si" : "no");
  const todo = (...l: Grado[]): Grado => (l.includes("no") ? "no" : l.includes("falta") ? "falta" : "si");
  const alguno = (...l: Grado[]): Grado => (l.includes("si") ? "si" : l.includes("falta") ? "falta" : "no");
  const linux: Grado = e.sistema === null ? "falta" : e.sistema === "linux" ? "si" : "no";
  const ensena = (x: Ensenable) => todo(linux, llega(e.tarjeta, x.tarjeta), llega(e.memoria, x.memoria));
  const suya = ias.find((x) => x.deLaRed) ?? ias[0]!;
  const usa = llega(e.memoria, USAR);
  const puede = ensena(suya);
  return {
    usa, examina: todo(usa, alguno(llega(e.memoria, m.memoria), m.tarjeta === null ? "no" : llega(e.tarjeta, m.tarjeta))), ensena: puede, suya,
    otra: puede === "no" ? (ias.find((x) => ensena(x) === "si") ?? null) : null,
    porque: puede !== "no" ? null : linux === "no" ? "linux" as const : llega(e.tarjeta, suya.tarjeta) === "no" ? "tarjeta" as const : "memoria" as const,
  };
}

function miSistema(): Sistema | null {
  const u = `${(navigator as any).userAgentData?.platform ?? ""} ${navigator.userAgent}`;
  if (/android|iphone|ipad|mobile/i.test(u) || (/mac/i.test(u) && navigator.maxTouchPoints > 1)) return null; // un iPad dice que es un Mac
  return /windows/i.test(u) ? "windows" : /mac/i.test(u) ? "mac" : /linux|x11/i.test(u) ? "linux" : null;
}

// --- Las descargas ---

const ordenSha: Record<Sistema, (n: string) => string> = {
  windows: (n) => `Get-FileHash .\\${n}`,
  mac: (n) => `shasum -a 256 ${n}`,
  linux: (n) => `sha256sum ${n}`,
};

/** El primero que conviene de cada sistema; los demás también se enseñan, más abajo. */
const ORDEN = ["instalador", "deb", "zip", "tar"];
const SISTEMAS: Sistema[] = ["windows", "mac", "linux"];
const deSistema = (d: Descargas, s: Sistema) => d.archivos.filter((x) => x.sistema === s).sort((x, y) => ORDEN.indexOf(x.tipo) - ORDEN.indexOf(y.tipo));
const junto = (x: string) => x.replace(/ /g, "\u00a0"); // para que una cifra no se separe de lo que mide
const detalle = (x: Archivo) => [t.ayudar.tipos[x.tipo], x.arquitectura, x.bytes ? tamano(x.bytes) : ""].filter(Boolean).map(junto).join(" · ");
const baja = (x: Archivo, texto: string, clase: string) => h("a", { clase: `boton ${clase}`.trim(), href: x.url, download: x.nombre }, icono("bajar"), h("span", null, texto));

/** El aviso del Mac, dibujado: dos botones, y el que hay que pulsar. Las palabras van en los pasos. */
const avisoMac = (): Node => h("div", { clase: "aviso-mac", role: "img", "aria-label": t.ayudar.botonesMac }, icono("aviso"), h("span"), h("span", { clase: "corta" }), h("div", null, h("i", { clase: "este" }, icono("bien")), h("i", { clase: "no" }, icono("mal"))));

/** Un sistema: cómo se abre y sus ficheros, con el código para comprobarlos. */
function bloque(s: Sistema, l: Archivo[], mio: boolean): HTMLElement {
  const a = t.ayudar;
  const deb = l.find((x) => x.tipo === "deb");
  return h("details", { clase: "descarga", id: `para-${s}`, open: mio },
    h("summary", null, h("h3", null, a.sistemas[s], mio && h("span", { clase: "etiqueta" }, a.tuyo)), h("small", null, detalle(l[0]!))),
    h("div", { clase: "dos" },
      h("div", null,
        h("h4", null, a.pasosTitulo(a.sistemas[s])),
        s === "mac" && h("p", null, a.antesMac),
        h("ol", { clase: "pasos" }, a.pasos[s].map((x, i) => h("li", null, h("div", null, x, s === "mac" && i === 2 && avisoMac())))),
        s === "mac" && h("p", { clase: "tenue" }, a.despuesMac),
        deb && orden(`sudo apt install ./${deb.nombre}`),
        s !== "linux" && l.some((x) => !x.firmado) && h("p", { clase: "nota" }, a.sinFirma)),
      h("div", null, l.map((x) => h("div", { clase: "archivo" },
        h("p", null, h("strong", null, x.nombre), h("small", null, detalle(x))),
        baja(x, a.bajar, ""),
        h("details", null, h("summary", null, a.sha), orden(x.sha256), h("p", null, a.shaPara), orden(ordenSha[s](x.nombre))))))));
}

// --- La página ---

const conCifra = (titulo: string, [cifra, texto]: string[]) => [h("h2", null, titulo), h("p", { clase: "cifra-grande" }, h("strong", null, cifra), " ", h("span", null, `${texto}.`))];

const MEMORIAS = [4, 8, 16, 32];
const TARJETAS = [0, 16, 24];
const CARPETAS: Record<Sistema, string> = { windows: "%LocalAppData%\\Red", mac: "~/Library/Application Support/Red", linux: "~/.local/share/red" };

const equipo: Equipo = { sistema: null, memoria: null, tarjeta: null }; // se recuerda mientras no se cierre la página, y no sale de ella
let mirado = false;

/** Manda esta página a otro aparato: con lo que tenga el móvil para compartir o, si no, copiando el enlace. hay: ya hay un programa que bajar. */
function mandar(hay: boolean): HTMLButtonElement {
  const a = t.ayudar;
  const dice = hay ? a.mandar : a.mandarEnlace;
  const et = h("span", null, dice);
  return h("button", { type: "button", clase: "boton principal gordo", onclick: async () => {
    const url = new URL("#/ayudar", document.baseURI).href;
    if (navigator.share) return void navigator.share({ title: a.titulo, text: a.mandarTexto, url }).catch(() => {});
    ponTexto(et, (await alPortapapeles(url)) ? a.mandado : t.noCopiado);
    setTimeout(() => ponTexto(et, dice), 2500);
  } }, icono("compartir"), et);
}

export function paginaAyudar(raiz: HTMLElement): () => void {
  const a = t.ayudar;
  const yo = miSistema();
  if (!mirado) equipo.sistema = yo;
  mirado = true;
  let d: Descargas | null | undefined; // undefined = aún no ha llegado; null = no se puede leer
  let m = modeloNormal();
  let ias = deSerie(m);
  let ayudan: number | null = null; // en la última hora, los que examinan y los que enseñan; null = no se sabe

  // Lo que tiene.
  const elegir = <K extends keyof Equipo>(k: K, titulo: string, valores: NonNullable<Equipo[K]>[], nombres: string[], nota?: string | false) =>
    h("div", { clase: "tiene", role: "radiogroup", "aria-label": titulo }, h("p", null, titulo, nota && h("small", null, nota)),
      h("div", { clase: "segmentos" }, valores.map((v, i) => h("label", null,
        h("input", { type: "radio", name: k, value: String(v), marcado: equipo[k] === v, onchange: () => ((equipo[k] = v as Equipo[K]), pintar()) }), h("span", null, nombres[i])))));
  // Lo que puede: su celda, encendida o no, y con palabras si puede o qué le falta.
  const cosa = (nombre: string, ic: string) => {
    const [pideEsto, como] = [h("small"), h("span", { clase: "como" })];
    const nodo = h("li", null, h("i", { "aria-hidden": "true" }, celda("", ""), icono(ic)), h("strong", null, nombre), " ", como, " ", pideEsto);
    return { nodo, pideEsto, poner: (g: Grado, falta: keyof typeof a.leFalta | null) => {
      nodo.className = g;
      cambia(como, g === "si" ? [icono("bien"), a.puede] : g === "no" && falta ? a.leFalta[falta] : "");
    } };
  };
  const pasos = { usa: cosa(a.cosas.usa, "candado"), examina: cosa(a.cosas.examina, "ordenador"), ensena: cosa(a.cosas.ensena, "rayo") };
  const veredicto = h("div", { clase: "veredicto-tuyo", role: "status" });
  const hacer = h("section", { clase: "panel tu-descarga" });
  const encendido = h("section", { clase: "asi al-encender" });
  const cuesta = h("div");
  const pliegues = {
    pide: plegadoVivo("que-pide", a.pideTitulo, { ic: "ordenador" }),
    gasta: plegadoVivo("que-gasta", a.gastaTitulo, { ic: "enchufe" }),
    para: plegadoVivo("cuando-para", a.paraTitulo, { ic: "pausa" }),
    monedas: plegadoVivo("monedas", a.monedasTitulo, { ic: "moneda" }),
    siempre: plegadoVivo("siempre", a.siempreTitulo, { ic: "nube" }),
    sorteo: plegadoVivo("sorteo", a.sorteo.titulo, { ic: "bandera" }),
    descargar: plegadoVivo("descargar", a.descargarTitulo, { ic: "bajar" }),
  };
  raiz.append(
    cabecera(a.titulo, yo ? a.entrada : a.entradaMovil),
    h("section", { clase: "cosmos esq tu-ordenador" },
      h("div", { clase: "cosmos esq lo-que-tiene" },
        elegir("sistema", a.sistema, SISTEMAS, SISTEMAS.map((s) => a.sistemas[s]), yo !== null && a.parece(a.sistemas[yo])),
        elegir("memoria", a.memoria, MEMORIAS, a.memorias),
        elegir("tarjeta", a.tarjeta, TARJETAS, a.tarjetas)),
      h("div", { clase: "cosmos esq" },
        h("ul", { clase: "lo-que-puede" }, pasos.usa.nodo, pasos.examina.nodo, pasos.ensena.nodo),
        veredicto)),
    hacer,
    encendido,
    h("section", { clase: "panel cuesta-y-recibe" }, cuesta, h("div", null, conCifra(a.recibesTitulo, a.recibesCifra)),
      h("div", { clase: "a-la-vista" }, h("h2", null, icono("ojo"), a.publicoTitulo), puntos(a.publico))),
    h("div", { clase: "plegados en-dos" }, pliegues.sorteo.nodo, Object.values(pliegues).filter((x) => x !== pliegues.sorteo).map((x) => x.nodo)));
  pliegues.sorteo.nodo.hidden = pliegues.descargar.nodo.hidden = true; // salen si los hay

  let sinAbrir = false; // se sabe que todavía no hay ninguna red; hasta que se sepa, no se dice
  /** Lo que se puede hacer ahora: bajarlo, mandárselo al ordenador o saber que todavía no se puede. Al lado, lo que hay que saber antes. */
  function pintarHacer(): void {
    const pon = (letra: string, ...que: (Node | false)[]) => cambia(hacer, h("div", null, que), h("p", { clase: "letra-menuda" }, letra));
    const nota = (titulo: string, texto = "") => h("div", { clase: "sin-instalador" }, icono("reloj"), h("div", null, h("h2", null, titulo), texto && h("p", null, texto)));
    const ninguno = Boolean(d && !d.archivos.length) && nota(a.noPublicado, `${a.noPublicadoTexto}${sinAbrir ? ` ${a.redSinAbrir}` : ""}`);
    const antes = `${a.primera} ${a.protecciones}`;
    if (!yo) return pon(`${a.enMovil} ${a.protecciones}`, ninguno, mandar(!ninguno)); // en un móvil no se ofrece ninguno: no es para él
    if (d === undefined) return cambia(hacer, h("p", { clase: "tenue", role: "status" }, t.cargando));
    if (d === null) return pon(antes, nota(a.noSeSabe, a.noSeSabeTexto));
    if (ninguno) return pon(antes, ninguno);
    const s = equipo.sistema ?? yo;
    const suyo = deSistema(d, s)[0];
    if (!suyo) return pon(antes, nota(a.noHayPara(a.sistemas[s])));
    pon(`${detalle(suyo)}. ${antes}`, h("div", { clase: "botones" }, baja(suyo, a.descargar(a.sistemas[s]), "gordo principal"), h("button", { type: "button", clase: "boton gordo", onclick: () => ver(s) }, a.pasosTitulo(a.sistemas[s]))));
  }

  const ver = (s: Sistema) => {
    pliegues.descargar.nodo.open = true;
    const e = document.getElementById(`para-${s}`) as HTMLDetailsElement;
    e.open = true;
    e.scrollIntoView();
    e.querySelector("summary")!.focus({ preventScroll: true });
  };

  function pintar(): void {
    const p = pide(m);
    const x = quePuede(equipo, p, ias);
    ponTexto(pasos.usa.pideEsto, a.pideMemoria(USAR));
    ponTexto(pasos.examina.pideEsto, p.tarjeta ? a.pideMemoriaOTarjeta(p.memoria, p.tarjeta) : a.pideMemoria(p.memoria));
    ponTexto(pasos.ensena.pideEsto, a.pideEnsenar(x.suya.tarjeta));
    pasos.usa.poner(x.usa, "memoria");
    pasos.examina.poner(x.examina, "memoria");
    pasos.ensena.poner(x.ensena, x.porque);
    // Lo más que puede. Lo que le falta para más ya lo dice cada fila, menos a qué otra puede enseñar y cuánta memoria hace falta para hacerlo.
    const mas = x.ensena === "si" ? "ensena" : x.examina === "si" ? "examina" : x.usa === "si" ? "usa" : null;
    const v = mas ? a.veredicto[mas] : x.usa === "no" ? a.veredicto.nada : null;
    const porque = x.otra ? a.aOtra(x.otra.nombre) : mas && x.porque === "memoria" ? a.faltaMemoria(x.suya.memoria) : "";
    const ayuda = x.ensena === "si" || x.otra || x.examina === "si";
    cambia(veredicto, v && [h("p", { clase: "gran-frase" }, v[0]), h("p", null, [v[1], porque].filter(Boolean).join(" ")),
      ayuda && ayudan !== null && h("p", { clase: "contigo" }, h("i", { "aria-hidden": "true" }), h("span", null, a.contigo(ayudan, numero(ayudan), numero(ayudan + 1))))]);
    const que = mas ?? "examina";
    cambia(encendido, h("h2", null, a.alEncender), h("ul", null, a.pasosDe[que].map(([dibujo, nombre, texto], i) => h("li", null, h("span", { clase: "lamina" }, dibujo3d(dibujo!)), h("div", null, h("h3", null, h("b", { "aria-hidden": "true" }, i + 1), nombre), h("p", null, texto))))));
    const cifra = x.ensena === "si" || x.otra ? a.cuestaEnsenar : equipo.sistema !== "mac" && (equipo.tarjeta ?? 0) >= 16 ? a.cuestaTarjeta : a.cuestaCifra; // un Mac no lleva tarjeta de NVIDIA, aunque se hubiera marcado antes
    cambia(cuesta, conCifra(a.cuestaTitulo, cifra));
    pliegues.pide.poner(a.pideConclusion,
      puntos([a.necesitas[0]!, a.equipo(p.memoria, p.libres) + (p.tarjeta ? ` ${a.conTarjeta(p.tarjeta)}` : ""), ...(p.memoria > USAR ? [a.menos(USAR)] : []), a.necesitas[1]!]),
      h("h3", null, a.ensenarA),
      h("table", { clase: "control que-pide" },
        h("thead", null, h("tr", null, [a.cual, ...a.columnas].map((y) => h("th", { scope: "col" }, y)))),
        h("tbody", null, ias.slice(0, 6).map((y) => h("tr", null, h("th", { scope: "row" }, y.nombre, y.deLaRed && h("small", null, a.deLaRed)),
          [y.tarjeta, y.memoria, y.disco].map((n, i) => h("td", { "data-nombre": `${a.columnas[i]}: ` }, n ? `${numero(n)}\u00a0GB` : t.sinDatos)))))),
      h("p", null, a.ensenarAdemas), h("p", { clase: "tenue" }, a.necesitasNo), guia("ensenar.md", a.guiaEnsenar));
    pliegues.gasta.poner(a.gastaConclusion(junto(p.baja), p.libres),
      h("dl", { clase: "renglones" }, [...a.cuesta, [a.internetTitulo, a.internet(junto(p.baja))], [a.sitioTitulo, a.sitio(p.libres)]].map(([n, y]) => h("div", null, h("dt", null, n), h("dd", null, y)))));
    pintarHacer();
  }

  const [enviar, espera] = [h("dd", null, t.cargando), h("dd", null, t.cargando)];
  pliegues.para.poner(a.paraConclusion, h("p", null, a.para), h("h3", null, a.quitarTitulo), h("p", null, a.quitar), h("p", null, a.quitarDatos),
    h("dl", { clase: "renglones" }, SISTEMAS.map((s) => h("div", null, h("dt", null, a.sistemas[s]), h("dd", null, h("code", null, CARPETAS[s]))))));
  pliegues.monedas.poner(a.monedasConclusion, h("dl", { clase: "renglones" }, a.recibes.map(([n, y]) => h("div", null, h("dt", null, n), h("dd", null, y))), h("div", null, h("dt", null, a.enviarTitulo), enviar), h("div", null, h("dt", null, a.esperaTitulo), espera)));
  pliegues.siempre.poner(a.siempreConclusion,
    h("h3", null, a.siempre[0]![0]), h("p", null, a.siempre[0]![1]), orden(`red contesta --responsable "${a.tuNombre}" --contacto "${a.tuCorreo}" --pais ES`), guia("contestar.md", a.guiaContestar),
    h("h3", null, a.siempre[1]![0]), h("p", null, a.siempre[1]![1]), guia("montar-una-puerta.md", a.guiaEntrada), " ", guia("poner-una-mesa.md", a.guiaMesa), comoSeEscribe());
  pintar();
  alLlegar(encendido, () => encendido.classList.add("visto"));

  void directorio().then(async (dir) => {
    if ((sinAbrir = !dir && noHayRed())) pintarHacer();
    const red = dir?.red.contratos.moneda ? dir.red : null;
    const { cuenta, alPrincipio } = t.moneda.pagos;
    ponTexto(espera, [llegaLoDeHoy(red, red ? semanaDe(red) : 0), deprisa(red), cuenta, alPrincipio].filter(Boolean).join(" "));
    // De la primera red pública, que es de prueba, salen los nueve puestos. Se cuenta solo mientras se llega a tiempo de entrar en el sorteo.
    const hasta = red ? (red.contratos.genesis + 6 * 86_400) * 1000 : 0;
    if (red?.perfil.nombre === "ensayo-publico" && Date.now() < hasta) {
      const s = a.sorteo;
      pliegues.sorteo.poner(s.conclusion, h("p", null, s.texto), h("h3", null, s.pide), h("ul", { clase: "puntos" }, s.hacer.map(([ic, que]) => h("li", null, icono(ic!), h("span", null, que)))),
        h("p", null, s.cartera), h("p", null, h("strong", null, s.hasta(fecha(hasta)))), guia("nacer-sin-dueno.md#cómo-conseguir-un-puesto", s.guia));
      pliegues.sorteo.nodo.hidden = false;
    }
    void leerSituacion(red).then((s) => ponTexto(enviar, seEnvia(red, s)));
    // Se cuentan como en «Estado»: hasta donde llegan dos servidores. Va llegando; si no contesta ninguno, no se dice nada.
    if (dir) void leerServidores(dir, (l) => {
      const [a, b] = [ordenadores(l, "ensenan"), ordenadores(l)];
      const n = a || b ? (a ? a.nuestros + a.otros : 0) + (b ? b.nuestros + b.otros : 0) : null;
      if (n !== ayudan) (ayudan = n), pintar();
    }).catch(() => {});
    const suyo = await modeloDeHoy(dir);
    if (suyo?.bytes) {
      m = suyo;
      ias = deSerie(m);
      pintar();
    }
    // Lo que pide cada una lo dicen los servidores: puede haber otras, y cambia si cambia la IA de la red.
    const l = dir && (await lasIas(dir));
    if (!l?.some((x) => x.contesta)) return;
    ias = l.filter((x) => x.contesta || !x.cuenta).map((x) => { // de las que ha presentado alguien no se propone ninguna: su nombre lo escribe cualquiera
      const [tarjeta, memoria] = [x.pide.tarjeta_gb, x.pide.memoria_gb + (x.pide.memoria_gb % 2)];
      return { nombre: deIA(x.nombre, x.id.slice(0, 12), x.cuenta !== ""), tarjeta, memoria, disco: REQUISITOS.find((y) => y.ensenar.tarjeta === tarjeta)?.ensenar.disco ?? 0, deLaRed: x.contesta };
    });
    pintar();
  });

  json("descargas.json", 8000).then(leerDescargas).catch(() => null).then((v) => {
    d = v;
    const hay = v ? SISTEMAS.filter((s) => deSistema(v, s).length).sort((x, y) => Number(y === yo) - Number(x === yo)) : [];
    pliegues.descargar.nodo.hidden = !hay.length; // si no hay nada que bajar, ya lo dice la pieza de arriba
    if (v && hay.length) pliegues.descargar.poner(v.version ? a.descargarConclusion(v.version) : hay.map((s) => a.sistemas[s]).join(", "), h("div", { id: "descargar" },
      h("p", { clase: "tenue" }, v.version && a.version(v.version, v.fecha && fechaIso(v.fecha)), v.aprobada && ` · ${a.aprobada}`, v.codigo && [" · ", fuera(v.codigo, a.codigo)]),
      h("p", null, h("strong", null, a.protecciones)),
      hay.map((s) => bloque(s, deSistema(v, s), s === yo))));
    pintarHacer();
  });
  return () => {};
}
